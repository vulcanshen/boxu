package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/cli"
	"github.com/vulcanshen/boxu/internal/store"
	terminu "github.com/vulcanshen/terminu-go"
)

// opMsg is how something boxu did in the background ended.
type opMsg struct {
	key   string // the context it was done in, to read again
	done  string // what the Success toast says
	fail  string // what could not be done: "Cannot stop api"
	err   error
	lines []string // what the program printed, for the App Log and the toast
}

// lockedNote is the note of an item in a context boxu only looks at (tdp
// panel.18): why its actions are off.
const lockedNote = "Managed by the kubelet: change it with kbu or kubectl"

// locked reports whether the item is in a context boxu does not change:
// CRI-O, and containerd's k8s.io, belong to the kubelet, which would put
// back whatever boxu stopped.
func locked(it item) bool {
	if it.c == nil {
		return false
	}
	ctx := it.c.ctx
	return ctx.Runtime.Features().ReadOnly || ctx.Runtime == box.Containerd && ctx.Namespace == "k8s.io"
}

// client is the command line that runs the context's own client with args:
// for what needs a terminal (tty) or a compose file. containerd's and CRI-O's
// run where the engine is, over ssh for a far one.
func client(ctx box.Context, tty bool, args ...string) []string {
	switch ctx.Runtime {
	case box.Podman:
		// By its address, not its name: a context added by hand in boxu is
		// not a connection podman knows.
		if ctx.Identity != "" {
			return append([]string{"podman", "--url", ctx.Address, "--identity", ctx.Identity}, args...)
		}
		return append([]string{"podman", "--url", ctx.Address}, args...)
	case box.Containerd, box.CRIO:
		return cli.Argv(ctx, tty, args...)
	case box.Apple:
		return append([]string{"container"}, args...)
	}
	return append([]string{"docker", "--context", ctx.Name}, args...)
}

// shellCommand is the command line of a shell in a container: bash where
// the container has it, else sh.
func shellCommand(ctx box.Context, id string) []string {
	return client(ctx, true, "exec", "-it", id, "sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh")
}

// run does op on the item's engine in the background: the location row of
// [2] says what is going on meanwhile (tdp panel.10), a Success toast or an
// Error toast how it ended, and the lists are read again.
func (b *boxu) run(c *conn, doing, done, fail string, limit time.Duration, op func(context.Context, box.Engine) error) tea.Cmd {
	if c == nil || c.engine == nil {
		return b.a.Toast(terminu.Error, fail+": its context is not connected")
	}
	b.working = append(b.working, doing)
	b.showWork()
	key, engine := c.ctx.Key(), c.engine
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		return opMsg{key: key, done: done, fail: fail, err: op(ctx, engine)}
	}
}

// showWork writes what is going on in the location row of [2].
func (b *boxu) showWork() {
	work := ""
	if n := len(b.working); n > 0 {
		work = b.working[n-1]
		if n > 1 {
			work += fmt.Sprintf(" (+%d)", n-1)
		}
	}
	b.inside.LocationWork, b.pList.LocationWork = "", ""
	if b.drill != nil {
		b.inside.LocationWork = work
	} else {
		b.pList.LocationWork = work
	}
}

func (b *boxu) gotOp(msg opMsg) tea.Cmd {
	if len(b.working) > 0 {
		b.working = b.working[:len(b.working)-1]
	}
	b.showWork()
	var cmds []tea.Cmd
	if c := b.conns[msg.key]; c != nil {
		cmds = append(cmds, b.read(c))
	}
	switch {
	case msg.err == nil:
		cmds = append(cmds, b.a.Toast(terminu.Success, msg.done))
	case len(msg.lines) > 0:
		// A program's own words (tdp components.5): the line that says why in
		// an Error toast, all it printed in the App Log. A toast, not an error
		// popup: the work ended in the background, and what ends there does
		// not take the focus (tdp K3).
		why := msg.lines[len(msg.lines)-1]
		for _, line := range msg.lines {
			if strings.TrimSpace(line) != "" {
				why = line
				b.a.Log(terminu.Info, line)
			}
		}
		cmds = append(cmds, b.a.Toast(terminu.Error, msg.fail+": "+why))
	default:
		cmds = append(cmds, b.a.Toast(terminu.Error, msg.fail+": "+box.AsProblem(msg.err).Why))
	}
	return tea.Batch(cmds...)
}

const (
	quick = 2 * time.Minute  // a start, a stop, a removal
	slow  = 20 * time.Minute // a pull, a compose up
)

// on makes the Hidden of an action of some kinds only: its row is there
// when [2] shows one of them (tdp M6: no object, no row).
func (b *boxu) on(kinds ...kind) func() bool {
	return func() bool {
		k := b.detailKind()
		for _, want := range kinds {
			if k == want {
				return false
			}
		}
		return true
	}
}

// off makes the Disabled of an item action: it cannot run while the item is
// in a context boxu only looks at, or while unless says so.
func (b *boxu) off(unless func(item) bool) func() bool {
	return func() bool {
		it, _, ok := b.currentItem()
		return !ok || locked(it) || unless != nil && unless(it)
	}
}

// listActions are the actions of [2]: the ones of the kind it shows are
// there, the others hidden.
func (b *boxu) listActions() []terminu.Action {
	cur := func() item { it, _, _ := b.currentItem(); return it }
	verb := func(what box.Verb, doing, done string) func() tea.Cmd {
		return func() tea.Cmd {
			it := cur()
			op := func(ctx context.Context, e box.Engine) error { return e.ContainerDo(ctx, it.ct.ID, what) }
			if it.kind == kindPods {
				op = func(ctx context.Context, e box.Engine) error { return e.PodDo(ctx, it.pod.ID, what) }
			}
			return b.run(it.c, doing+" "+it.name+"…", done+" "+it.name, "Cannot "+string(what)+" "+it.name, quick, op)
		}
	}
	running := func(it item) bool {
		if it.kind == kindPods {
			return strings.EqualFold(it.pod.Status, "running")
		}
		return it.ct.Running()
	}
	return []terminu.Action{
		{Key: "s", Label: "Start", Desc: "it, where it is not running", Scope: terminu.ItemScope,
			Hidden: b.on(kindContainers, kindPods), Disabled: b.off(running), Do: verb(box.Start, "Starting", "Started")},
		{Key: "t", Label: "Stop", Desc: "it, where it is running", Scope: terminu.ItemScope,
			Hidden: b.on(kindContainers, kindPods), Disabled: b.off(func(it item) bool { return !running(it) }), Do: verb(box.Stop, "Stopping", "Stopped")},
		{Key: "r", Label: "Restart", Desc: "stop it and start it again", Scope: terminu.ItemScope,
			Hidden: b.on(kindContainers, kindPods), Disabled: b.off(nil), Do: verb(box.Restart, "Restarting", "Restarted")},
		{Key: "S", Label: "Shell", Desc: "a shell in the container, here", Scope: terminu.ItemScope, Clear: true,
			Hidden: b.on(kindContainers), Disabled: func() bool { it := cur(); return !it.ct.Running() }, Do: b.shell},
		{Key: "o", Label: "Open in browser", Desc: "a port it publishes", Scope: terminu.ItemScope,
			Hidden: func() bool { return b.on(kindContainers)() || len(published(cur().ct)) == 0 }, Do: b.openBrowser},

		{Key: "p", Label: "Pin to monitor", Desc: "follow its log on the Monitor screen", Scope: terminu.ItemScope, Hint: "pin",
			Hidden: b.on(kindContainers), Do: b.pin,
			Disabled: func() bool {
				it := cur()
				return it.c == nil || b.pinned(store.Pin{Context: it.c.ctx.Key(), Name: it.name})
			}},
		{Key: "p", Label: "Pin all to monitor", Desc: "follow the logs of its running containers", Scope: terminu.ItemScope, Hint: "pin",
			Hidden: b.on(kindCompose, kindPods), Do: b.pin},

		{Key: "U", Label: "Up", Desc: "create and start its containers", Scope: terminu.ItemScope,
			Hidden: b.on(kindCompose), Disabled: b.off(func(it item) bool { return !b.hasComposeFiles(it) }), Do: b.compose("up", "Bringing up", "Brought up", "bring up")},
		{Key: "r", Label: "Restart", Desc: "its containers", Scope: terminu.ItemScope,
			Hidden: b.on(kindCompose), Disabled: b.off(nil), Do: b.compose("restart", "Restarting", "Restarted", "restart")},
		{Key: "P", Label: "Pull", Desc: "its images again", Scope: terminu.ItemScope,
			Hidden: b.on(kindCompose), Disabled: b.off(func(it item) bool { return !b.hasComposeFiles(it) }), Do: b.compose("pull", "Pulling the images of", "Pulled the images of", "pull the images of")},
		{Key: "x", Label: "Down", Desc: "remove its containers and networks", Scope: terminu.ItemScope,
			Hidden: b.on(kindCompose), Disabled: b.off(nil), Do: b.compose("down", "Taking down", "Took down", "take down"),
			AskFor: func() *terminu.Ask {
				return &terminu.Ask{Title: "Down", Subject: cur().name, Verb: "down",
					Details:  []string{"Its containers and its networks are removed.", "Its volumes stay."},
					Question: "Take " + cur().name + " down?"}
			}},
		{Key: "X", Label: "Down with volumes", Desc: "remove its volumes too", Scope: terminu.ItemScope,
			Hidden: b.on(kindCompose), Disabled: b.off(nil), Do: b.compose("down -v", "Taking down", "Took down", "take down"),
			AskFor: func() *terminu.Ask {
				return &terminu.Ask{Title: "Down", Subject: cur().name, Verb: "down",
					Details:  []string{"Its containers and its networks are removed.", "Its volumes are removed too: what they hold is gone."},
					Warn:     []int{1},
					Question: "Take " + cur().name + " down with its volumes?"}
			}},

		{Key: "P", Label: "Pull", Desc: "this image again, for a newer one", Scope: terminu.ItemScope,
			Hidden: b.on(kindImages), Disabled: b.off(func(it item) bool { return len(it.im.Tags) == 0 }),
			Do: func() tea.Cmd {
				it := cur()
				return b.run(it.c, "Pulling "+it.name+"…", "Pulled "+it.name, "Cannot pull "+it.name, slow,
					func(ctx context.Context, e box.Engine) error { return e.PullImage(ctx, it.name) })
			}},
		{Key: "x", Label: "Delete", Desc: "this one, where nothing uses it", Scope: terminu.ItemScope,
			Hidden: b.on(kindContainers, kindPods, kindImages, kindNetworks, kindVolumes),
			Disabled: b.off(func(it item) bool {
				switch it.kind {
				case kindImages, kindVolumes:
					return it.uses > 0
				case kindNetworks:
					return it.uses > 0 || it.nw.Builtin
				}
				return false
			}),
			AskFor: func() *terminu.Ask {
				it := cur()
				ask := &terminu.Ask{Title: "Delete", Subject: it.name, Verb: "delete", Question: "Delete " + it.name + "?"}
				switch {
				case it.kind == kindContainers && it.ct.Running():
					ask.Details, ask.Warn = []string{"It is running: it is stopped first."}, []int{0}
				case it.kind == kindPods:
					ask.Details = []string{"Its containers are removed with it."}
				case it.kind == kindVolumes:
					ask.Details, ask.Warn = []string{"What it holds is gone."}, []int{0}
				}
				return ask
			},
			Do: func() tea.Cmd {
				it := cur()
				op := func(ctx context.Context, e box.Engine) error { return e.RemoveContainer(ctx, it.ct.ID) }
				switch it.kind {
				case kindPods:
					op = func(ctx context.Context, e box.Engine) error { return e.RemovePod(ctx, it.pod.ID) }
				case kindImages:
					name := it.name
					if len(it.im.Tags) == 0 {
						name = it.im.ID
					}
					op = func(ctx context.Context, e box.Engine) error { return e.RemoveImage(ctx, name) }
				case kindNetworks:
					op = func(ctx context.Context, e box.Engine) error { return e.RemoveNetwork(ctx, it.nw.ID) }
				case kindVolumes:
					op = func(ctx context.Context, e box.Engine) error { return e.RemoveVolume(ctx, it.vol.Name) }
				}
				return b.run(it.c, "Deleting "+it.name+"…", "Deleted "+it.name, "Cannot delete "+it.name, quick, op)
			}},
		b.prune(kindImages, "Prune untagged", "every image with no tag", "image with no tag", "images with no tag",
			func(it item) bool { return len(it.im.Tags) == 0 && it.uses == 0 },
			func(ctx context.Context, e box.Engine) (box.Pruned, error) { return e.PruneImages(ctx) }),
		b.prune(kindNetworks, "Prune unused", "every network nothing uses", "network nothing uses", "networks nothing uses",
			func(it item) bool { return it.uses == 0 && !it.nw.Builtin },
			func(ctx context.Context, e box.Engine) (box.Pruned, error) { return e.PruneNetworks(ctx) }),
		b.prune(kindVolumes, "Prune unused", "every volume nothing uses", "volume nothing uses", "volumes nothing uses",
			func(it item) bool { return it.uses == 0 },
			func(ctx context.Context, e box.Engine) (box.Pruned, error) { return e.PruneVolumes(ctx) }),
	}
}

// prune is [X] of a kind: it removes every item of the kind that fits, in
// each checked context boxu may change, after asking with how many.
func (b *boxu) prune(k kind, label, desc, one, many string, fits func(item) bool, op func(context.Context, box.Engine) (box.Pruned, error)) terminu.Action {
	count := func() (n int, conns []*conn) {
		seen := map[*conn]bool{}
		for _, it := range b.items {
			if it.kind == k && !locked(it) && fits(it) {
				n++
				if !seen[it.c] {
					seen[it.c] = true
					conns = append(conns, it.c)
				}
			}
		}
		return n, conns
	}
	noun := func(n int) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	return terminu.Action{Key: "X", Label: label, Desc: desc, Scope: terminu.PanelScope,
		Hidden:   b.on(k),
		Disabled: func() bool { n, _ := count(); return n == 0 },
		AskFor: func() *terminu.Ask {
			n, conns := count()
			ask := &terminu.Ask{Title: "Prune", Verb: "delete", Question: "Delete the " + noun(n) + "?"}
			if len(conns) > 1 {
				ask.Details = []string{"In " + plural(len(conns), "context") + "."}
			}
			if k == kindVolumes {
				ask.Details, ask.Warn = append(ask.Details, "What they hold is gone."), []int{len(ask.Details)}
			}
			return ask
		},
		Do: func() tea.Cmd {
			_, conns := count()
			var cmds []tea.Cmd
			for _, c := range conns {
				c := c
				b.working = append(b.working, "Pruning…")
				key, engine := c.ctx.Key(), c.engine
				cmds = append(cmds, func() tea.Msg {
					ctx, cancel := context.WithTimeout(context.Background(), quick)
					defer cancel()
					pruned, err := op(ctx, engine)
					done := "Deleted " + noun(pruned.Count)
					if pruned.Bytes > 0 {
						done += ", " + box.HumanSize(pruned.Bytes)
					}
					return opMsg{key: key, done: done, fail: "Cannot prune in " + c.ctx.Name, err: err}
				})
			}
			b.showWork()
			return tea.Batch(cmds...)
		}}
}

// shell is [S]hell: a shell in the container, in a terminal popup (tdp
// terminal): bash where the container has it, sh otherwise. Its engine's own
// client runs it.
func (b *boxu) shell() tea.Cmd {
	it, _, ok := b.currentItem()
	if !ok || it.c == nil {
		return nil
	}
	command := b.w.ShellCommand(it.c.ctx, it.ct.ID)
	if !b.w.HasProgram(command[0]) {
		return b.a.Toast(terminu.Error, "Cannot open a shell in "+it.name+": "+command[0]+" is not on PATH")
	}
	b.a.Log(terminu.Info, "Opened a shell in "+it.name)
	// A shell reached over ssh takes the cells along in these (tdp E5); the
	// client asks ssh to send them.
	env := []string{terminu.RemoteIconWidth + "=" + strconv.Itoa(terminu.IconWidth()), terminu.RemotePowerlineWidth + "=" + strconv.Itoa(terminu.PowerlineWidth())}
	return b.a.OpenTerminal(&terminu.Terminal{Title: "Shell", Subject: it.name, Command: command, Env: env, Ends: true, Interactive: true})
}

// published are the ports of a container reachable from outside it, each
// once.
func published(ct box.Container) []int {
	var out []int
	seen := map[int]bool{}
	for _, p := range ct.Ports {
		if p.Public != 0 && !seen[p.Public] {
			seen[p.Public] = true
			out = append(out, p.Public)
		}
	}
	return out
}

// openBrowser is [o]pen in browser: the container's published port on the
// machine its engine is on; one of several is picked first.
func (b *boxu) openBrowser() tea.Cmd {
	it, _, ok := b.currentItem()
	ports := published(it.ct)
	if !ok || len(ports) == 0 {
		return nil
	}
	host := "localhost"
	if !it.c.ctx.Local() {
		if u, err := url.Parse(it.c.ctx.Address); err == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
	}
	open := func(port int) tea.Cmd {
		address := "http://" + host + ":" + strconv.Itoa(port)
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			lines, err := b.w.Exec(ctx, "", opener, address)
			return opMsg{done: "Opened " + address, fail: "Cannot open " + address, err: err, lines: lines}
		}
	}
	if len(ports) == 1 {
		b.working = append(b.working, "")
		return open(ports[0])
	}
	options := make([]string, len(ports))
	for i, p := range ports {
		options[i] = host + ":" + strconv.Itoa(p)
	}
	return b.a.Select(terminu.Select{Title: "Open in browser", Subject: it.name, Options: options,
		Done: func(i int) tea.Cmd {
			b.working = append(b.working, "")
			return open(ports[i])
		}})
}

// composeFiles are the project's compose files, from its containers'
// labels, and the directory they were run from.
func (b *boxu) composeFiles(it item) (files []string, dir string) {
	if it.c == nil {
		return nil, ""
	}
	for _, ct := range it.c.snap.Containers {
		if ct.Project != it.name {
			continue
		}
		if f := ct.Labels["com.docker.compose.project.config_files"]; f != "" && files == nil {
			files = strings.Split(f, ",")
		}
		if d := ct.Labels["com.docker.compose.project.working_dir"]; d != "" {
			dir = d
		}
	}
	return files, dir
}

// hasComposeFiles reports whether the project's compose files are still
// where its containers say: without them it can be stopped and taken down,
// not brought up or pulled.
func (b *boxu) hasComposeFiles(it item) bool {
	files, _ := b.composeFiles(it)
	if len(files) == 0 || !it.c.ctx.Local() {
		return false
	}
	for _, f := range files {
		if !b.w.FileExists(f) {
			return false
		}
	}
	return true
}

// compose runs a compose subcommand on the project with its engine's own
// client, in the background; what it printed goes in an error popup when it
// fails.
// composeByHand restarts or takes down a project of containerd through the
// engine: nerdctl compose finds a project only by its compose file, which it
// does not note on what it makes, so there is nothing to give it. What is the
// project's is what carries its label.
func (b *boxu) composeByHand(it item, sub, doing, done, fail string) tea.Cmd {
	snap, name := it.c.snap, it.name
	return b.run(it.c, doing+" "+name+"…", done+" "+name, "Cannot "+fail+" "+name, slow, func(ctx context.Context, e box.Engine) error {
		var errs []error
		for _, ct := range snap.Containers {
			if ct.Project != name {
				continue
			}
			if sub == "restart" {
				errs = append(errs, e.ContainerDo(ctx, ct.ID, box.Restart))
			} else {
				errs = append(errs, e.RemoveContainer(ctx, ct.ID))
			}
		}
		if sub == "restart" {
			return errors.Join(errs...)
		}
		for _, n := range snap.Networks {
			if n.Project == name {
				errs = append(errs, e.RemoveNetwork(ctx, n.ID))
			}
		}
		if sub == "down -v" {
			for _, v := range snap.Volumes {
				if v.Project == name {
					errs = append(errs, e.RemoveVolume(ctx, v.Name))
				}
			}
		}
		return errors.Join(errs...)
	})
}

func (b *boxu) compose(sub, doing, done, fail string) func() tea.Cmd {
	return func() tea.Cmd {
		it, _, ok := b.currentItem()
		if !ok || it.c == nil {
			return nil
		}
		if it.c.ctx.Runtime == box.Containerd && sub != "up" && sub != "pull" {
			return b.composeByHand(it, sub, doing, done, fail)
		}
		args := []string{"compose", "-p", it.name}
		files, dir := b.composeFiles(it)
		needsFiles := sub == "up" || sub == "pull"
		if needsFiles {
			for _, f := range files {
				args = append(args, "-f", f)
			}
		} else {
			dir = ""
		}
		args = append(args, strings.Fields(sub)...)
		if sub == "up" {
			args = append(args, "-d")
		}
		command := client(it.c.ctx, false, args...)
		if !b.w.HasProgram(command[0]) {
			return b.a.Toast(terminu.Error, "Cannot "+fail+" "+it.name+": "+command[0]+" is not on PATH")
		}
		b.working = append(b.working, doing+" "+it.name+"…")
		b.showWork()
		key := it.c.ctx.Key()
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), slow)
			defer cancel()
			lines, err := b.w.Exec(ctx, dir, command[0], command[1:]...)
			return opMsg{key: key, done: done + " " + it.name, fail: "Cannot " + fail + " " + it.name, err: err, lines: lines}
		}
	}
}
