package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/terminu-go/tdptest"
)

// onContainer starts boxu on shop with the focus on [2] and its cursor on
// the container with a name.
func onContainer(t *testing.T, f *fakeWorld, name string) *tdptest.Driver {
	t.Helper()
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("Enter")
	for range 5 {
		if d.Has("LOG: " + name) {
			return d
		}
		d.Press("j")
	}
	t.Fatalf("no container %s", name)
	return nil
}

// waitAsked waits until the engine has been asked to do what.
func waitAsked(t *testing.T, d *tdptest.Driver, e *fakeEngine, what string) {
	t.Helper()
	d.WaitFor(func() bool { return strings.Contains(e.asked(), what) }, 3*time.Second)
	if !strings.Contains(e.asked(), what) {
		t.Fatalf("the engine was asked %q, never %q", e.asked(), what)
	}
}

// A container's actions are in the Space menu of [2] and on their keys:
// start what is not running, stop what is, restart either; each says how it
// ended in a toast (tdp M3).
func TestContainerActions(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		engine := f.engines["docker/orbstack"]
		d := onContainer(t, f, "api") // exited
		d.Press("Space")
		for _, label := range []string{"[s]tart", "S[t]op", "[r]estart", "[S]hell", "[x] Delete", "ITEM OPERATION"} {
			if !d.Has(label) {
				t.Errorf("the Space menu leaves out %s", label)
			}
		}
		if d.Has("Open in browser") || d.Has("Prune") || d.Has("[U]p") {
			t.Error("the Space menu of a container has another kind's actions, or a browser with no published port")
		}
		d.Press("s") // from the menu
		waitAsked(t, d, engine, "start c3")
		waitFor(t, d, "Started api")
		d.Press("t") // api is not running: nothing to stop
		d.Press("r")
		waitAsked(t, d, engine, "restart c3")
		waitFor(t, d, "Restarted api")
		d.Press("j", "t") // shop-db-1 is running
		waitAsked(t, d, engine, "stop c2")
		waitFor(t, d, "Stopped shop-db-1")
		d.Press("s")
		d.Advance(time.Second)
		if got := engine.asked(); got != "start c3; restart c3; stop c2" {
			t.Errorf("the engine was asked %q", got)
		}
	})
}

// Delete asks first, saying that a running container is stopped; Esc
// leaves it, Enter removes it (tdp F6, K13).
func TestDeleteContainerAsks(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		engine := f.engines["docker/orbstack"]
		d := onContainer(t, f, "shop-db-1")
		d.Press("x")
		if !d.Has("DELETE: shop-db-1") || !d.Has("It is running: it is stopped first.") || !d.Has("Delete shop-db-1?") || !d.Has("Enter:delete Esc:cancel") {
			t.Fatal("x did not ask before deleting")
		}
		d.Press("Esc")
		d.Advance(time.Second)
		if engine.asked() != "" {
			t.Fatalf("Esc on the question did %q", engine.asked())
		}
		d.Press("Space", "x") // from the menu, it asks the same
		if !d.Has("Delete shop-db-1?") {
			t.Fatal("Delete from the menu did not ask")
		}
		d.Press("Enter")
		waitAsked(t, d, engine, "remove c2")
		waitFor(t, d, "Deleted shop-db-1")
		if d.Has("ITEM OPERATION") {
			t.Error("the menu stayed after its item was deleted")
		}
	})
}

// An action the engine refuses: an Error toast with the engine's words.
func TestActionFails(t *testing.T) {
	f := shop(t.TempDir())
	f.engines["docker/orbstack"].opErr = errors.New("permission denied while trying to stop the container")
	d := onContainer(t, f, "shop-db-1")
	d.Press("t")
	waitFor(t, d, "Cannot stop shop-db-1: permission denied while trying to stop the container")
}

// S opens a shell in the container in a terminal popup; a client that is
// not on PATH is an Error toast (tdp terminal).
func TestShell(t *testing.T) {
	f := shop(t.TempDir())
	d := onContainer(t, f, "shop-web-1")
	d.Press("S")
	waitFor(t, d, "in c1 of orbstack")
	if !d.Has("SHELL: shop-web-1") || !d.Has("Alt-Esc:exit") || !d.Has("Alt-v:select") {
		t.Error("the shell is not in a terminal popup of its own")
	}
	d.Press("Alt-Esc", "Enter")

	f = shop(t.TempDir())
	f.noPrograms = true
	d = onContainer(t, f, "shop-web-1")
	d.Press("S")
	if !d.Has("Cannot open a shell in shop-web-1: sh is not on PATH") {
		t.Error("no Error toast when the client is not on PATH")
	}
	d = onContainer(t, shop(t.TempDir()), "api") // not running: no shell to open
	d.Press("S")
	d.Advance(time.Second)
	if d.Has("SHELL") {
		t.Error("a shell opened in a container that is not running")
	}
}

// The command line of a shell, with each runtime's own client.
func TestShellCommand(t *testing.T) {
	for want, ctx := range map[string]box.Context{
		"docker --context prod exec -it c1 sh":                                                                  {Name: "prod", Runtime: box.Docker},
		"podman --url ssh://me@box --identity /k exec -it c1 sh":                                                {Name: "machine", Runtime: box.Podman, Address: "ssh://me@box", Identity: "/k"},
		"nerdctl --address /run/c.sock --namespace buildkit exec -it c1 sh":                                     {Name: "buildkit", Runtime: box.Containerd, Address: "unix:///run/c.sock", Namespace: "buildkit"},
		"crictl --runtime-endpoint unix:///run/crio.sock exec -it c1 sh":                                        {Name: "crio", Runtime: box.CRIO, Address: "unix:///run/crio.sock"},
		"ssh -o BatchMode=yes -o ConnectTimeout=10 -t -- root@box nerdctl --address /run/c.sock exec -it c1 sh": {Name: "far", Runtime: box.Containerd, Address: "ssh://root@box/run/c.sock"},
		"docker --context default exec -it c1 sh -c c":                                                          {Name: "default", Runtime: box.Docker},
	} {
		got := strings.Join(shellCommand(ctx, "c1"), " ")
		if !strings.HasPrefix(got, strings.TrimSuffix(want, " c")) {
			t.Errorf("%s: the shell is %q", ctx.Name, got)
		}
	}
}

// o opens the container's published port in the browser; with several it
// asks which; a container that publishes none has no such action (tdp M6).
func TestOpenInBrowser(t *testing.T) {
	f := shop(t.TempDir())
	d := onContainer(t, f, "shop-web-1")
	d.Press("Space")
	if !d.Has("[o]pen in browser") {
		t.Fatal("the Space menu leaves out the browser")
	}
	d.Press("o")
	waitFor(t, d, "Opened http://localhost:8080")
	if len(f.ran) != 1 || !strings.HasSuffix(f.ran[0], " http://localhost:8080") {
		t.Errorf("boxu ran %q", f.ran)
	}

	f = shop(t.TempDir())
	f.engines["docker/orbstack"].set(func(e *fakeEngine) {
		e.snap.Containers[0].Ports = append(e.snap.Containers[0].Ports, box.Port{Public: 9443, Private: 443, Proto: "tcp"})
	})
	d = onContainer(t, f, "shop-web-1")
	d.Press("o")
	if !d.Has("OPEN IN BROWSER: shop-web-1") || !d.Has("localhost:8080") || !d.Has("localhost:9443") {
		t.Fatal("o did not ask which port")
	}
	d.Press("j", "Enter")
	waitFor(t, d, "Opened http://localhost:9443")
}

// Images: pull one again, delete one nothing uses, prune the ones with no
// tag after asking how many.
func TestImageActions(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		engine := f.engines["docker/orbstack"]
		engine.set(func(e *fakeEngine) {
			e.snap.Images = append(e.snap.Images, box.Image{ID: "sha256:dddddddddddddddd", Size: 5_000_000})
		})
		_, d := startBoxu(t, f, 120, 40, "shop-web-1")
		d.Press("j", "Enter") // Images: <none>, api:latest, old:1, postgres:16, shop/web:dev
		d.Press("Space")
		for _, label := range []string{"[P]ull", "[x] Delete", "[X] Prune untagged", "PANEL OPERATION"} {
			if !d.Has(label) {
				t.Errorf("the Space menu leaves out %s", label)
			}
		}
		d.Press("Esc", "j", "x") // api:latest is in use: cannot be deleted
		d.Advance(time.Second)
		if d.Has("DELETE") {
			t.Fatal("x asked to delete an image a container uses")
		}
		d.Press("P")
		waitAsked(t, d, engine, "pull api:latest")
		waitFor(t, d, "Pulled api:latest")
		d.Press("j", "x") // old:1, used by nobody
		if !d.Has("Delete old:1?") {
			t.Fatal("x did not ask before deleting the image")
		}
		d.Press("Enter")
		waitAsked(t, d, engine, "image remove old:1")
		waitFor(t, d, "Deleted old:1")
		d.Press("X")
		if !d.Has("PRUNE") || !d.Has("Delete the 1 image with no tag?") {
			t.Fatal("X did not ask before pruning")
		}
		d.Press("Enter")
		waitAsked(t, d, engine, "image prune")
		waitFor(t, d, "Deleted 2 images with no tag, 5.0 MB")
	})
}

// Networks and volumes: delete one nothing uses, never a built-in network;
// prune all that nothing uses.
func TestNetworkAndVolumeActions(t *testing.T) {
	f := shop(t.TempDir())
	engine := f.engines["docker/orbstack"]
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("j", "j", "Enter", "x") // Networks: bridge is the engine's own
	d.Advance(time.Second)
	if d.Has("DELETE") {
		t.Fatal("x asked to delete the bridge network")
	}
	d.Press("G", "x") // spare
	if !d.Has("Delete spare?") {
		t.Fatal("x did not ask before deleting the network")
	}
	d.Press("Enter")
	waitAsked(t, d, engine, "network remove n3")
	d.Press("X")
	if !d.Has("Delete the 1 network nothing uses?") {
		t.Fatal("X did not ask before pruning the networks")
	}
	d.Press("Enter")
	waitAsked(t, d, engine, "network prune")
	waitFor(t, d, "Deleted 1 network nothing uses")

	d.Press("1", "j", "2", "x") // Volumes: leftover
	if !d.Has("Delete leftover?") || !d.Has("What it holds is gone.") {
		t.Fatal("x did not warn before deleting the volume")
	}
	d.Press("Enter")
	waitAsked(t, d, engine, "volume remove leftover")
	d.Press("j", "x") // shop_pgdata is in use
	d.Advance(time.Second)
	if d.Has("DELETE") {
		t.Fatal("x asked to delete a volume a container uses")
	}
	d.Press("X")
	if !d.Has("Delete the 1 volume nothing uses?") || !d.Has("What they hold is gone.") {
		t.Fatal("X did not ask before pruning the volumes")
	}
	d.Press("Enter")
	waitAsked(t, d, engine, "volume prune")
	waitFor(t, d, "Deleted 1 volume nothing uses, 52.0 MB")
}

// Compose: up, restart, pull and down run the engine's own compose on the
// project; down asks first, and X takes the volumes too.
func TestComposeActions(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		f.engines["docker/orbstack"].set(func(e *fakeEngine) {
			e.snap.Containers[0].Labels["com.docker.compose.project.working_dir"] = "/srv/shop"
		})
		_, d := startBoxu(t, f, 120, 40, "shop-web-1")
		d.Press("g", "g", "Enter", "Space")
		for _, label := range []string{"[U]p", "[r]estart", "[P]ull", "[x] Down", "[X] Down with volumes"} {
			if !d.Has(label) {
				t.Errorf("the Space menu leaves out %s", label)
			}
		}
		d.Press("U")
		waitFor(t, d, "Brought up shop")
		d.Press("P")
		waitFor(t, d, "Pulled the images of shop")
		d.Press("r")
		waitFor(t, d, "Restarted shop")
		d.Advance(5 * time.Second) // the three toasts leave: stacked, they reach the confirm
		d.Press("x")
		if !d.Has("DOWN: shop") || !d.Has("Its volumes stay.") || !d.Has("Take shop down?") || !d.Has("Enter:down Esc:cancel") {
			t.Fatal("x did not ask before taking the project down")
		}
		d.Press("Enter")
		waitFor(t, d, "Took down shop")
		d.Press("X")
		if !d.Has("Its volumes are removed too: what they hold is gone.") || !d.Has("Take shop down with its volumes?") {
			t.Fatal("X did not warn about the volumes")
		}
		d.Press("Enter")
		d.WaitFor(func() bool { return len(f.ran) == 5 }, 3*time.Second)
		want := []string{
			"/srv/shop $ docker --context orbstack compose -p shop -f /srv/shop/compose.yaml up -d",
			"/srv/shop $ docker --context orbstack compose -p shop -f /srv/shop/compose.yaml pull",
			"$ docker --context orbstack compose -p shop restart",
			"$ docker --context orbstack compose -p shop down",
			"$ docker --context orbstack compose -p shop down -v",
		}
		if strings.Join(f.ran, "\n") != strings.Join(want, "\n") {
			t.Errorf("boxu ran\n%s\nwant\n%s", strings.Join(f.ran, "\n"), strings.Join(want, "\n"))
		}
	})
}

// A project whose compose file is gone can be restarted and taken down, not
// brought up or pulled (tdp M6); a compose that fails says what it printed
// in an error popup.
func TestComposeFileGone(t *testing.T) {
	f := shop(t.TempDir())
	f.missing = map[string]bool{"/srv/shop/compose.yaml": true}
	f.execLines, f.execErr = []string{"no configuration file provided: not found"}, errors.New("exit status 1")
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("g", "g", "Enter", "U", "P")
	d.Advance(time.Second)
	if len(f.ran) != 0 {
		t.Fatalf("boxu ran %q with the compose file gone", f.ran)
	}
	d.Press("r")
	waitFor(t, d, "no configuration file provided: not found")
	if !d.Has("CANNOT RESTART SHOP") && !d.Has("Cannot restart shop") {
		t.Error("the failure is not in an error popup named after what failed")
	}
}

// A compose project of containerd is restarted and taken down through the
// engine, by what carries the project's label: nerdctl compose cannot find
// a project without its compose file, and does not note where that is.
func TestComposeOfContainerd(t *testing.T) {
	f := &fakeWorld{dir: t.TempDir(),
		contexts: []box.Context{{Name: "default", Runtime: box.Containerd, Address: "unix:///run/containerd/containerd.sock", Namespace: "default"}},
		engines: map[string]*fakeEngine{"containerd/default": {
			info: box.Info{ID: "cd/default", Version: "2.1.0", Features: box.Features{Compose: true, Networks: true, Volumes: true}},
			snap: box.Snapshot{
				Containers: []box.Container{
					{ID: "w", Name: "shop-web-1", Image: "nginx", State: "running", Project: "shop"},
					{ID: "t", Name: "shop-tick-1", Image: "alpine", State: "running", Project: "shop"},
					{ID: "s", Name: "solo", Image: "alpine", State: "running"},
				},
				Networks: []box.Network{{ID: "n1", Name: "shop_default", Project: "shop"}, {ID: "n2", Name: "bridge", Builtin: true}},
				Volumes:  []box.Volume{{Name: "shop_data", Project: "shop"}, {Name: "spare"}},
			},
		}},
	}
	engine := f.engines["containerd/default"]
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("g", "g", "Enter", "r")
	waitFor(t, d, "Restarted shop")
	if got := engine.asked(); got != "restart w; restart t" {
		t.Errorf("restart asked the engine %q", got)
	}
	d.Advance(5 * time.Second)
	d.Press("X", "Enter")
	waitFor(t, d, "Took down shop")
	if got := engine.asked(); got != "restart w; restart t; remove w; remove t; network remove n1; volume remove shop_data" {
		t.Errorf("down with volumes asked the engine %q", got)
	}
	if len(f.ran) != 0 {
		t.Errorf("boxu ran %q for a project of containerd", f.ran)
	}
}

// crio is a machine with a CRI-O context: what the kubelet manages.
func crio(dir string) *fakeWorld {
	return &fakeWorld{dir: dir,
		contexts: []box.Context{{Name: "crio", Runtime: box.CRIO, Address: "unix:///var/run/crio/crio.sock"}},
		engines: map[string]*fakeEngine{"cri-o/crio": {
			info: box.Info{ID: "crio", Version: "1.31"},
			snap: box.Snapshot{Containers: []box.Container{{ID: "k1", Name: "coredns", Image: "coredns:1", State: "running"}}},
		}},
	}
}

// What the kubelet manages can be looked at, not changed: the actions that
// change it are disabled, a shell still opens, and the item's note says why
// (tdp M6, panel.18).
func TestReadOnlyContext(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := crio(t.TempDir())
		_, d := startBoxu(t, f, 120, 40, "coredns")
		d.Press("Enter", "t", "r", "x")
		d.Advance(time.Second)
		if got := f.engines["cri-o/crio"].asked(); got != "" || d.Has("DELETE") {
			t.Fatalf("boxu changed what the kubelet manages: %q", got)
		}
		d.Press("i")
		if !d.Has("NOTE") || !d.Has("Managed by the kubelet: change it with kbu or kubectl") {
			t.Error("the item's note does not say why it cannot be changed")
		}
		d.Press("Esc", "S")
		waitFor(t, d, "in k1 of crio")
	})
}

// A pod's actions: stop a running one, delete it after asking.
func TestPodActions(t *testing.T) {
	f := pods(t.TempDir())
	engine := f.engines["podman/podman-machine"]
	_, d := startBoxu(t, f, 120, 40, "web-app")
	d.Press("k", "Enter", "s") // the pod runs: nothing to start
	d.Press("t")
	waitAsked(t, d, engine, "pod stop pod1")
	waitFor(t, d, "Stopped web")
	d.Press("x")
	if !d.Has("Delete web?") || !d.Has("Its containers are removed with it.") {
		t.Fatal("x did not ask before deleting the pod")
	}
	d.Press("Enter")
	waitAsked(t, d, engine, "pod remove pod1")
	if got := engine.asked(); got != "pod stop pod1; pod remove pod1" {
		t.Errorf("the engine was asked %q", got)
	}
}
