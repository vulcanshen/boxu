package ui

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/store"
	"github.com/vulcanshen/terminu-go/tdptest"
)

// fakeEngine is an engine of the test's own: what it holds is what the test
// gave it. It has no event stream, so boxu reads it again on its timer, which
// the test's clock moves (App.Tick).
type fakeEngine struct {
	mu     sync.Mutex
	info   box.Info
	snap   box.Snapshot
	err    error // what Info and Snapshot answer instead, when set
	logs   map[string]string
	logErr error // what Logs answers instead, when set
	usage  box.Usage
	done   []string // what boxu asked it to do
	opErr  error    // what it answers to that
}

func (f *fakeEngine) set(change func(*fakeEngine)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeEngine) Info(context.Context) (box.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.info, f.err
}

func (f *fakeEngine) Snapshot(context.Context) (box.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.err
}

func (f *fakeEngine) Events(context.Context) (<-chan struct{}, error) { return nil, nil }

// Logs gives the container's log and then stays open, as a running
// container's does, until ctx is done.
func (f *fakeEngine) Logs(ctx context.Context, id string, _ int) (io.ReadCloser, error) {
	f.mu.Lock()
	text, err := f.logs[id], f.logErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	r, w := io.Pipe()
	go func() {
		io.WriteString(w, text)
		<-ctx.Done()
		w.Close()
	}()
	return r, nil
}

func (f *fakeEngine) Usage(context.Context) (box.Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, f.err
}

// did records what boxu asked the engine to do and answers f.opErr.
func (f *fakeEngine) did(what string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done = append(f.done, what)
	return f.opErr
}

// asked is what boxu asked the engine to do so far.
func (f *fakeEngine) asked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.done, "; ")
}

func (f *fakeEngine) ContainerDo(_ context.Context, id string, what box.Verb) error {
	return f.did(string(what) + " " + id)
}
func (f *fakeEngine) RemoveContainer(_ context.Context, id string) error {
	return f.did("remove " + id)
}
func (f *fakeEngine) PodDo(_ context.Context, id string, what box.Verb) error {
	return f.did("pod " + string(what) + " " + id)
}
func (f *fakeEngine) RemovePod(_ context.Context, id string) error {
	return f.did("pod remove " + id)
}
func (f *fakeEngine) PullImage(_ context.Context, name string) error {
	return f.did("pull " + name)
}
func (f *fakeEngine) RemoveImage(_ context.Context, name string) error {
	return f.did("image remove " + name)
}
func (f *fakeEngine) PruneImages(context.Context) (box.Pruned, error) {
	return box.Pruned{Count: 2, Bytes: 5_000_000}, f.did("image prune")
}
func (f *fakeEngine) RemoveNetwork(_ context.Context, id string) error {
	return f.did("network remove " + id)
}
func (f *fakeEngine) PruneNetworks(context.Context) (box.Pruned, error) {
	return box.Pruned{Count: 1}, f.did("network prune")
}
func (f *fakeEngine) RemoveVolume(_ context.Context, name string) error {
	return f.did("volume remove " + name)
}
func (f *fakeEngine) PruneVolumes(context.Context) (box.Pruned, error) {
	return box.Pruned{Count: 1, Bytes: 52_000_000}, f.did("volume prune")
}

func (f *fakeEngine) Close() error { return nil }

// fakeWorld is a machine of the test's own: its contexts and their engines,
// boxu's files under dir.
type fakeWorld struct {
	dir      string
	contexts []box.Context
	engines  map[string]*fakeEngine // by context key

	ran        []string // the programs boxu ran: "<dir> $ <command line>"
	execLines  []string // what they print
	execErr    error    // how they end
	noPrograms bool     // nothing is on PATH
	missing    map[string]bool
}

var testNow = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func (f *fakeWorld) world() World {
	return World{
		Dirs:   store.Dirs{Config: filepath.Join(f.dir, "config"), State: filepath.Join(f.dir, "config"), Data: filepath.Join(f.dir, "data")},
		Detect: func() []box.Context { return append([]box.Context(nil), f.contexts...) },
		Open: func(c box.Context) (box.Engine, error) {
			if e := f.engines[c.Key()]; e != nil {
				return e, nil
			}
			return nil, &box.Problem{State: box.NotRunning, Why: "nothing answers at " + c.Address, Fix: "Start the engine"}
		},
		Now: func() time.Time { return testNow },
		Exec: func(_ context.Context, dir, name string, args ...string) ([]string, error) {
			f.ran = append(f.ran, strings.TrimSpace(dir+" $ "+name+" "+strings.Join(args, " ")))
			return f.execLines, f.execErr
		},
		HasProgram: func(name string) bool { return !f.noPrograms },
		FileExists: func(path string) bool { return !f.missing[path] },
		// A shell of the test's own: nothing of the machine's is run.
		ShellCommand: func(c box.Context, id string) []string {
			return []string{"sh", "-c", "echo in " + id + " of " + c.Name + "; sleep 30"}
		},
	}
}

func (f *fakeWorld) stateFile() string { return filepath.Join(f.dir, "config", "state.yaml") }

// shop is one local Docker context, orbstack, holding a compose project of
// two containers, one container by itself, and what they use.
func shop(dir string) *fakeWorld {
	hour := func(n int) time.Time { return testNow.Add(-time.Duration(n) * time.Hour) }
	return &fakeWorld{dir: dir,
		contexts: []box.Context{
			{Name: "orbstack", Runtime: box.Docker, Address: "unix:///run/orbstack.sock"},
			{Name: "prod", Runtime: box.Docker, Address: "ssh://deploy@prod"},
		},
		engines: map[string]*fakeEngine{
			"docker/orbstack": {
				info: box.Info{ID: "engine-1", Name: "orbstack", Version: "29.8.2", OS: "OrbStack", Arch: "aarch64"},
				snap: box.Snapshot{
					Containers: []box.Container{
						{ID: "c1", Name: "shop-web-1", Image: "shop/web:dev", ImageID: "i1", State: "running", Status: "Up 2 hours",
							Created: hour(2), Ports: []box.Port{{Public: 8080, Private: 80, Proto: "tcp"}}, Networks: []string{"shop_default"},
							Project: "shop", Labels: map[string]string{"com.docker.compose.project": "shop",
								"com.docker.compose.project.config_files": "/srv/shop/compose.yaml"}},
						{ID: "c2", Name: "shop-db-1", Image: "postgres:16", ImageID: "i2", State: "running", Status: "Up 2 hours",
							Created: hour(3), Ports: []box.Port{{Private: 5432, Proto: "tcp"}}, Networks: []string{"shop_default"},
							Volumes: []string{"shop_pgdata"}, Project: "shop", Labels: map[string]string{"com.docker.compose.project": "shop"}},
						{ID: "c3", Name: "api", Image: "api:latest", ImageID: "i3", State: "exited", Status: "Exited (1) 5 minutes ago",
							ExitCode: 1, Created: hour(30), Networks: []string{"bridge"}},
					},
					Images: []box.Image{
						{ID: "i1", Tags: []string{"shop/web:dev"}, Size: 120_000_000, Created: hour(5)},
						{ID: "i2", Tags: []string{"postgres:16"}, Size: 430_000_000, Created: hour(100)},
						{ID: "i3", Tags: []string{"api:latest"}, Size: 80_000_000, Created: hour(40)},
						{ID: "i4", Tags: []string{"old:1"}, Size: 9_000_000, Created: hour(9000)},
					},
					Networks: []box.Network{
						{ID: "n1", Name: "bridge", Driver: "bridge", Subnet: "172.17.0.0/16", Builtin: true},
						{ID: "n2", Name: "shop_default", Driver: "bridge", Subnet: "172.18.0.0/16"},
						{ID: "n3", Name: "spare", Driver: "bridge", Subnet: "172.19.0.0/16"},
					},
					Volumes: []box.Volume{
						{Name: "shop_pgdata", Driver: "local", Mountpoint: "/var/lib/docker/volumes/shop_pgdata/_data"},
						{Name: "leftover", Driver: "local", Mountpoint: "/var/lib/docker/volumes/leftover/_data"},
					},
				},
			},
		},
	}
}

// startBoxu is boxu on world, started on a w × h terminal and waited for
// until what it shows has what.
func startBoxu(t *testing.T, f *fakeWorld, w, h int, what string) (*boxu, *tdptest.Driver) {
	t.Helper()
	b := newBoxu(f.world())
	d := tdptest.Start(t, b.a, w, h)
	if what != "" {
		waitFor(t, d, what)
	}
	return b, d
}

// waitFor waits until the screen has what: the answers of the engines come
// back as commands finish.
func waitFor(t *testing.T, d *tdptest.Driver, what string) {
	t.Helper()
	d.WaitFor(func() bool { return d.Has(what) }, 3*time.Second)
	if !d.Has(what) {
		t.Fatalf("the screen never had %q", what)
	}
}
