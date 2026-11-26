// Package cli is the engines boxu reaches through their own client:
// containerd through nerdctl, CRI-O through crictl. The client runs where the
// engine is: on this machine for a unix:// address, on the far side of ssh
// for an ssh:// one.
package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os/exec"
	"strings"

	"github.com/vulcanshen/boxu/internal/box"
)

// host is where a context's client runs.
type host struct {
	address string
	socket  string   // the engine's socket there
	ssh     []string // the ssh command up to the remote command; nil on this machine
	name    string   // the far machine, for what the user reads
}

func parse(address string) (host, error) {
	u, err := url.Parse(address)
	bad := &box.Problem{State: box.Unreachable, Why: "the address " + address + " is not one boxu can reach",
		Fix: "Write it as unix:///path/to.sock, or ssh://user@host/path/to.sock"}
	if err != nil {
		return host{}, bad
	}
	h := host{address: address, socket: u.Path}
	switch u.Scheme {
	case "unix":
		if h.socket == "" {
			h.socket = u.Host
		}
	case "ssh":
		h.ssh = []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10"}
		if u.Port() != "" {
			h.ssh = append(h.ssh, "-p", u.Port())
		}
		h.name = u.Hostname()
		if u.User != nil && u.User.Username() != "" {
			h.name = u.User.Username() + "@" + h.name
		}
	default:
		return host{}, bad
	}
	if h.socket == "" {
		return host{}, bad
	}
	return h, nil
}

// quote writes s so that a shell reads it as one word.
func quote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+,", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoted(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = quote(a)
	}
	return strings.Join(out, " ")
}

// client is the context's client with the flags that point it at the
// engine.
func client(c box.Context, h host) []string {
	if c.Runtime == box.CRIO {
		return []string{"crictl", "--runtime-endpoint", "unix://" + h.socket}
	}
	args := []string{"nerdctl", "--address", h.socket}
	if c.Namespace != "" {
		args = append(args, "--namespace", c.Namespace)
	}
	return args
}

// Argv is the command line that runs the client of a containerd or CRI-O
// context with args, from this machine; tty asks ssh for a terminal, for what
// the user types into.
func Argv(c box.Context, tty bool, args ...string) []string {
	h, err := parse(c.Address)
	if err != nil {
		return append(client(c, host{socket: c.Address}), args...)
	}
	argv := append(client(c, h), args...)
	if h.ssh == nil {
		return argv
	}
	out := append([]string(nil), h.ssh...)
	if tty {
		// What the user types into: the cells an icon and a powerline symbol
		// take here go along, for a family app run there (tdp E5).
		out = append(out, "-t", "-o", "SendEnv=LC_TERMINU_ICON_WIDTH LC_TERMINU_POWERLINE_WIDTH")
	}
	return append(out, "--", h.name, quoted(argv))
}

// engine is what the two engines share: running the client.
type engine struct {
	ctx    box.Context
	host   host
	client string // the client and its flags, as a shell reads them
	start  string // how to start the engine, for the user
}

func open(c box.Context, start string) (engine, error) {
	h, err := parse(c.Address)
	if err != nil {
		return engine{}, err
	}
	return engine{ctx: c, host: h, client: quoted(client(c, h)), start: start}, nil
}

// command is a shell script as a command: here, or over ssh.
func (e *engine) command(ctx context.Context, script string) *exec.Cmd {
	if e.host.ssh == nil {
		return exec.CommandContext(ctx, "sh", "-c", script)
	}
	args := append(append([]string(nil), e.host.ssh[1:]...), "--", e.host.name, "sh -c "+quote(script))
	return exec.CommandContext(ctx, "ssh", args...)
}

// sh runs a script where the engine is and returns what it printed; $C in
// it is the client.
func (e *engine) sh(ctx context.Context, script string) ([]byte, error) {
	cmd := e.command(ctx, "C="+quote(e.client)+"\n"+script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, e.problem(err, stderr.String())
	}
	return out, nil
}

// do runs the client once with args.
func (e *engine) do(ctx context.Context, args ...string) ([]byte, error) {
	return e.sh(ctx, "$C "+quoted(args))
}

// problem says what a failed client means and what to do about it.
func (e *engine) problem(err error, stderr string) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &box.Problem{State: box.Unreachable, Why: e.host.address + " did not answer in time", Fix: "Check the address and the network"}
	}
	why := ""
	for _, line := range strings.Split(stderr, "\n") {
		// The client's own words, without the time and level before them.
		if i := strings.Index(line, `msg="`); i >= 0 {
			line = strings.TrimSuffix(line[i+5:], `"`)
		}
		if line = strings.TrimSpace(line); line != "" {
			why = line
		}
	}
	if why == "" {
		why = err.Error()
	}
	name := strings.Fields(e.client)[0]
	low := strings.ToLower(stderr)
	var exit *exec.ExitError
	code := 0
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	there := "on this machine"
	if e.host.ssh != nil {
		there = "on " + e.host.name
	}
	switch {
	case e.host.ssh != nil && code == 255:
		return &box.Problem{State: box.Unreachable, Why: why,
			Fix: "Check that ssh reaches " + e.host.name + " without asking (its key, known_hosts)"}
	case code == 127 || strings.Contains(low, "command not found"):
		return &box.Problem{State: box.Unreachable, Why: name + " is not " + there, Fix: "Install " + name + " there: boxu reads the engine through it"}
	case strings.Contains(low, "permission denied") || strings.Contains(low, "rootless"):
		fix := "Run boxu with sudo"
		if e.host.ssh != nil {
			fix = "Use a user there who may use the socket (root)"
		}
		return &box.Problem{State: box.Denied, Why: "no permission to use " + e.host.socket + " " + there, Fix: fix}
	case strings.Contains(low, "connection refused") || strings.Contains(low, "no such file") || strings.Contains(low, "is not running") ||
		strings.Contains(low, "deadline exceeded") || strings.Contains(low, "cannot connect"):
		return &box.Problem{State: box.NotRunning, Why: "nothing answers at " + e.host.socket + " " + there, Fix: "Start the engine (`" + e.start + "`)"}
	}
	return errors.New(why)
}

// Logs is what the client's logs subcommand prints, followed.
func (e *engine) logs(ctx context.Context, args ...string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := e.command(ctx, "C="+quote(e.client)+"\nexec $C "+quoted(args)+" 2>&1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &stream{ReadCloser: out, cmd: cmd, cancel: cancel}, nil
}

type stream struct {
	io.ReadCloser
	cmd    *exec.Cmd
	cancel context.CancelFunc
}

func (s *stream) Close() error {
	s.cancel()
	s.ReadCloser.Close()
	go s.cmd.Wait()
	return nil
}

func (e *engine) Close() error { return nil }

// Events: neither client is read as a stream; the lists are read again on
// a timer.
func (e *engine) Events(context.Context) (<-chan struct{}, error) { return nil, nil }

// sections splits what a script printed at its "@@name" lines.
func sections(out []byte) map[string][]byte {
	parts := map[string][]byte{}
	name := ""
	for _, line := range bytes.SplitAfter(out, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("@@")) {
			name = string(bytes.TrimSpace(line[2:]))
			continue
		}
		parts[name] = append(parts[name], line...)
	}
	return parts
}
