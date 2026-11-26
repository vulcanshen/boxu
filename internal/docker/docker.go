// Package docker talks to a Docker engine over its API: HTTP on a unix
// socket, on tcp, or through ssh (docker system dial-stdio on the far side).
// Podman's compatible API is the same one.
package docker

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

// Engine is a Docker engine at an address, or a Podman one: Podman answers
// the same API, and has pods besides (podman.go).
type Engine struct {
	podman   bool
	identity string // Podman: the ssh key of the connection
	address  string
	http     *http.Client
	stream   *http.Client // no timeout: events and logs stay open
	base     string
}

// Open makes the engine at address (unix://, tcp://, ssh://). It does not
// connect: Info does, and says what is wrong when it cannot.
func Open(address string) (*Engine, error) { return open(address, false, "") }

func open(address string, podman bool, identity string) (*Engine, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, &box.Problem{State: box.Unreachable, Why: "the address " + address + " is not one", Fix: "Write it as unix://, tcp:// or ssh://"}
	}
	var dial func(ctx context.Context) (net.Conn, error)
	base := "http://docker"
	switch u.Scheme {
	case "unix":
		path := u.Path
		if path == "" {
			path = u.Host
		}
		dial = func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}
	case "tcp", "http":
		dial = func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
		}
	case "ssh":
		dial = func(ctx context.Context) (net.Conn, error) { return dialSSH(ctx, u, podman, identity) }
	default:
		return nil, &box.Problem{State: box.Unreachable, Why: "the address " + address + " is not one boxu can reach", Fix: "Write it as unix://, tcp:// or ssh://"}
	}
	transport := func() *http.Transport {
		return &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }}
	}
	return &Engine{podman: podman, identity: identity, address: address, base: base,
		http:   &http.Client{Transport: transport(), Timeout: 15 * time.Second},
		stream: &http.Client{Transport: transport()}}, nil
}

// Close ends the engine's connections.
func (e *Engine) Close() error {
	e.http.CloseIdleConnections()
	e.stream.CloseIdleConnections()
	return nil
}

func (e *Engine) get(ctx context.Context, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return e.problem(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return apiError(resp)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// apiError is the engine's own message for a request it refused.
func apiError(resp *http.Response) error {
	var body struct {
		Message string `json:"message"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if json.Unmarshal(data, &body) == nil && body.Message != "" {
		return errors.New(body.Message)
	}
	return fmt.Errorf("the engine answered %s", resp.Status)
}

// problem says what a failed connection means and what to do about it.
func (e *Engine) problem(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	why := err.Error()
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Err != nil {
		why = opErr.Err.Error()
	}
	switch {
	case errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EACCES):
		fix := "Add yourself to the engine's group (docker), or run boxu with sudo"
		if e.podman {
			fix = "Use your own connection (rootless), or run boxu with sudo"
		}
		return &box.Problem{State: box.Denied, Why: "no permission to use " + e.address, Fix: fix}
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) || e.podman && errors.Is(err, io.ErrUnexpectedEOF):
		fix := "Start the engine (Docker Desktop, OrbStack, `colima start`, `systemctl start docker`)"
		if e.podman {
			fix = "Start the engine (`podman machine start`, `systemctl --user start podman.socket`)"
		}
		return &box.Problem{State: box.NotRunning, Why: "nothing answers at " + e.address, Fix: fix}
	case errors.Is(err, context.DeadlineExceeded):
		return &box.Problem{State: box.Unreachable, Why: e.address + " did not answer in time", Fix: "Check the address and the network"}
	}
	return &box.Problem{State: box.Unreachable, Why: why, Fix: "Check the address and the network"}
}

// Info asks the engine who it is.
func (e *Engine) Info(ctx context.Context) (box.Info, error) {
	var raw struct {
		ID, Name, ServerVersion, OperatingSystem, Architecture, DockerRootDir string
		NCPU                                                                  int
		MemTotal                                                              int64
	}
	if err := e.get(ctx, "/info", &raw); err != nil {
		return box.Info{}, box.AsProblem(err)
	}
	return box.Info{ID: raw.ID, Name: raw.Name, Version: raw.ServerVersion, OS: raw.OperatingSystem, Arch: raw.Architecture,
		RootDir: raw.DockerRootDir, CPUs: raw.NCPU, Memory: raw.MemTotal,
		Features: box.Features{Compose: true, Pods: e.podman, Networks: true, Volumes: true}}, nil
}

// Snapshot reads the engine's containers, images, networks and volumes.
func (e *Engine) Snapshot(ctx context.Context) (box.Snapshot, error) {
	var snap box.Snapshot
	var containers []struct {
		ID      string `json:"Id"`
		Names   []string
		Image   string
		ImageID string
		Command string
		Created int64
		State   string
		Status  string
		Ports   []struct {
			PrivatePort, PublicPort int
			Type                    string
		}
		Labels          map[string]string
		NetworkSettings struct {
			Networks map[string]json.RawMessage
		}
		Mounts []struct {
			Type, Name, Source, Destination string
		}
	}
	if err := e.get(ctx, "/containers/json?all=true", &containers); err != nil {
		return snap, err
	}
	for _, c := range containers {
		out := box.Container{ID: c.ID, Image: c.Image, ImageID: c.ImageID, Command: c.Command, State: c.State, Status: c.Status,
			Created: time.Unix(c.Created, 0), Labels: c.Labels,
			Project: c.Labels["com.docker.compose.project"], Pod: c.Labels["io.podman.pod.name"]}
		if len(c.Names) > 0 {
			out.Name = strings.TrimPrefix(c.Names[0], "/")
		}
		out.ExitCode = exitCode(c.Status)
		for _, p := range c.Ports {
			out.Ports = append(out.Ports, box.Port{Public: p.PublicPort, Private: p.PrivatePort, Proto: p.Type})
		}
		for name := range c.NetworkSettings.Networks {
			out.Networks = append(out.Networks, name)
		}
		sort.Strings(out.Networks)
		for _, m := range c.Mounts {
			out.Mounts = append(out.Mounts, box.Mount{Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination})
			if m.Type == "volume" && m.Name != "" {
				out.Volumes = append(out.Volumes, m.Name)
			}
		}
		snap.Containers = append(snap.Containers, out)
	}

	var images []struct {
		ID       string `json:"Id"`
		RepoTags []string
		Created  int64
		Size     int64
	}
	if err := e.get(ctx, "/images/json", &images); err != nil {
		return snap, err
	}
	for _, i := range images {
		var tags []string
		for _, t := range i.RepoTags {
			if t != "<none>:<none>" {
				tags = append(tags, t)
			}
		}
		snap.Images = append(snap.Images, box.Image{ID: i.ID, Tags: tags, Size: i.Size, Created: time.Unix(i.Created, 0)})
	}

	var networks []struct {
		ID     string `json:"Id"`
		Name   string
		Driver string
		IPAM   struct {
			Config []struct{ Subnet string }
		}
	}
	if err := e.get(ctx, "/networks", &networks); err != nil {
		return snap, err
	}
	for _, n := range networks {
		out := box.Network{ID: n.ID, Name: n.Name, Driver: n.Driver,
			Builtin: n.Name == "bridge" || n.Name == "host" || n.Name == "none" || e.podman && n.Name == "podman"}
		if len(n.IPAM.Config) > 0 {
			out.Subnet = n.IPAM.Config[0].Subnet
		}
		snap.Networks = append(snap.Networks, out)
	}

	var volumes struct {
		Volumes []struct {
			Name, Driver, Mountpoint, CreatedAt string
		}
	}
	if err := e.get(ctx, "/volumes", &volumes); err != nil {
		return snap, err
	}
	for _, v := range volumes.Volumes {
		out := box.Volume{Name: v.Name, Driver: v.Driver, Mountpoint: v.Mountpoint}
		out.Created, _ = time.Parse(time.RFC3339, v.CreatedAt)
		snap.Volumes = append(snap.Volumes, out)
	}
	if e.podman {
		return snap, e.pods(ctx, &snap)
	}
	return snap, nil
}

// Usage asks the engine how much disk it uses (docker system df).
func (e *Engine) Usage(ctx context.Context) (box.Usage, error) {
	var raw struct {
		LayersSize int64
		Containers []struct{ SizeRw int64 }
		Volumes    []struct {
			Name      string
			UsageData struct{ Size int64 }
		}
		BuildCache []struct{ Size int64 }
	}
	usage := box.Usage{Volume: map[string]int64{}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/system/df", nil)
	if err != nil {
		return usage, err
	}
	resp, err := e.stream.Do(req) // it may take longer than a list does
	if err != nil {
		return usage, e.problem(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return usage, apiError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return usage, err
	}
	usage.Images = raw.LayersSize
	for _, c := range raw.Containers {
		usage.Containers += c.SizeRw
	}
	for _, v := range raw.Volumes {
		if v.UsageData.Size > 0 {
			usage.Volumes += v.UsageData.Size
			usage.Volume[v.Name] = v.UsageData.Size
		}
	}
	for _, b := range raw.BuildCache {
		usage.BuildCache += b.Size
	}
	return usage, nil
}

// do sends a request that changes something and reads its answer into into,
// when there is one to read.
func (e *Engine) do(ctx context.Context, method, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := e.stream.Do(req) // a stop or a pull takes its time: ctx ends it
	if err != nil {
		return e.problem(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil // already so: started twice, stopped twice
	}
	if resp.StatusCode >= 300 {
		return apiError(resp)
	}
	if into == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

func (e *Engine) ContainerDo(ctx context.Context, id string, what box.Verb) error {
	return e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/"+string(what), nil)
}

func (e *Engine) RemoveContainer(ctx context.Context, id string) error {
	return e.do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id)+"?force=true", nil)
}

// PullImage pulls name; the engine answers with its progress, a line a
// step, an error among them when the pull fails.
func (e *Engine) PullImage(ctx context.Context, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/images/create?fromImage="+url.QueryEscape(name), nil)
	if err != nil {
		return err
	}
	resp, err := e.stream.Do(req)
	if err != nil {
		return e.problem(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return apiError(resp)
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var step struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&step); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if step.Error != "" {
			return errors.New(step.Error)
		}
	}
}

func (e *Engine) RemoveImage(ctx context.Context, name string) error {
	return e.do(ctx, http.MethodDelete, "/images/"+url.PathEscape(name), &[]json.RawMessage{})
}

func (e *Engine) PruneImages(ctx context.Context) (box.Pruned, error) {
	var out struct {
		ImagesDeleted  []struct{ Deleted string }
		SpaceReclaimed int64
	}
	err := e.do(ctx, http.MethodPost, "/images/prune?filters="+url.QueryEscape(`{"dangling":["true"]}`), &out)
	n := 0
	for _, d := range out.ImagesDeleted {
		if d.Deleted != "" {
			n++
		}
	}
	return box.Pruned{Count: n, Bytes: out.SpaceReclaimed}, err
}

func (e *Engine) RemoveNetwork(ctx context.Context, id string) error {
	return e.do(ctx, http.MethodDelete, "/networks/"+url.PathEscape(id), nil)
}

func (e *Engine) PruneNetworks(ctx context.Context) (box.Pruned, error) {
	var out struct{ NetworksDeleted []string }
	err := e.do(ctx, http.MethodPost, "/networks/prune", &out)
	return box.Pruned{Count: len(out.NetworksDeleted)}, err
}

func (e *Engine) RemoveVolume(ctx context.Context, name string) error {
	return e.do(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), nil)
}

func (e *Engine) PruneVolumes(ctx context.Context) (box.Pruned, error) {
	var out struct {
		VolumesDeleted []string
		SpaceReclaimed int64
	}
	// all: the named ones too, not only the anonymous ones.
	err := e.do(ctx, http.MethodPost, "/volumes/prune?filters="+url.QueryEscape(`{"all":["true"]}`), &out)
	return box.Pruned{Count: len(out.VolumesDeleted), Bytes: out.SpaceReclaimed}, err
}

// exitCode reads the exit code out of a status as the engine words it:
// "Exited (1) 3 minutes ago".
func exitCode(status string) int {
	var code int
	if _, err := fmt.Sscanf(status, "Exited (%d)", &code); err != nil {
		return 0
	}
	return code
}

// Events sends each time the engine reports that a container, an image,
// a network or a volume changed.
func (e *Engine) Events(ctx context.Context) (<-chan struct{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/events", nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.stream.Do(req)
	if err != nil {
		return nil, e.problem(err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	ch := make(chan struct{}, 1)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		dec := json.NewDecoder(resp.Body)
		for {
			var ev struct{ Type, Action string }
			if dec.Decode(&ev) != nil {
				return
			}
			// What a running container does by itself is not a change to
			// what the lists show.
			if strings.HasPrefix(ev.Action, "exec_") || strings.HasPrefix(ev.Action, "health_status") || ev.Action == "top" {
				continue
			}
			select {
			case ch <- struct{}{}:
			default: // one is waiting already
			}
		}
	}()
	return ch, nil
}

// Logs is the container's log from its last tail lines on, followed.
func (e *Engine) Logs(ctx context.Context, id string, tail int) (io.ReadCloser, error) {
	var inspect struct {
		Config struct{ Tty bool }
	}
	if err := e.get(ctx, "/containers/"+url.PathEscape(id)+"/json", &inspect); err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/containers/%s/logs?stdout=1&stderr=1&follow=1&tail=%d", url.PathEscape(id), tail)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.stream.Do(req)
	if err != nil {
		return nil, e.problem(err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	if inspect.Config.Tty {
		return resp.Body, nil
	}
	return &demux{body: resp.Body, r: bufio.NewReader(resp.Body)}, nil
}

// demux reads the engine's multiplexed stream (a container with no TTY):
// frames of an 8-byte header, the stream and the length, then the bytes.
type demux struct {
	body io.Closer
	r    *bufio.Reader
	left int
}

func (d *demux) Read(p []byte) (int, error) {
	for d.left == 0 {
		var header [8]byte
		if _, err := io.ReadFull(d.r, header[:]); err != nil {
			return 0, err
		}
		d.left = int(binary.BigEndian.Uint32(header[4:]))
	}
	if len(p) > d.left {
		p = p[:d.left]
	}
	n, err := d.r.Read(p)
	d.left -= n
	return n, err
}

func (d *demux) Close() error { return d.body.Close() }

// dialSSH reaches the engine on the far side of ssh, as docker's own ssh
// contexts do: the far docker's dial-stdio is the connection.
func dialSSH(ctx context.Context, u *url.URL, podman bool, identity string) (net.Conn, error) {
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10"}
	if identity != "" {
		args = append(args, "-i", identity)
	}
	if ip := net.ParseIP(u.Hostname()); podman && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		// A Podman machine on this computer: its host key is made anew with
		// each machine, and podman itself does not keep it.
		args = append(args, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR")
	}
	if u.Port() != "" {
		args = append(args, "-p", u.Port())
	}
	host := u.Hostname()
	if u.User != nil && u.User.Username() != "" {
		host = u.User.Username() + "@" + host
	}
	if podman {
		args = append(args, "--", host, "podman")
		if u.Path != "" {
			args = append(args, "--url", "unix://"+u.Path)
		}
		args = append(args, "system", "dial-stdio")
	} else {
		args = append(args, "--", host, "docker", "system", "dial-stdio")
	}
	cmd := exec.Command("ssh", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &stdioConn{cmd: cmd, in: stdin, out: stdout, stderr: &stderr}, nil
}

// stdioConn is a command's stdin and stdout as a connection.
type stdioConn struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	stderr *strings.Builder
}

func (c *stdioConn) Read(p []byte) (int, error) {
	n, err := c.out.Read(p)
	if err == io.EOF && n == 0 {
		if msg := strings.TrimSpace(c.stderr.String()); msg != "" {
			return 0, errors.New(msg)
		}
	}
	return n, err
}
func (c *stdioConn) Write(p []byte) (int, error) { return c.in.Write(p) }
func (c *stdioConn) Close() error {
	c.in.Close()
	c.out.Close()
	if c.cmd.Process != nil {
		c.cmd.Process.Kill()
	}
	go c.cmd.Wait()
	return nil
}
func (c *stdioConn) LocalAddr() net.Addr              { return stdioAddr{} }
func (c *stdioConn) RemoteAddr() net.Addr             { return stdioAddr{} }
func (c *stdioConn) SetDeadline(time.Time) error      { return nil }
func (c *stdioConn) SetReadDeadline(time.Time) error  { return nil }
func (c *stdioConn) SetWriteDeadline(time.Time) error { return nil }

type stdioAddr struct{}

func (stdioAddr) Network() string { return "ssh" }
func (stdioAddr) String() string  { return "ssh" }
