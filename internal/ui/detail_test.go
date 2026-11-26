package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/terminu-go/tdptest"
)

// focusIs reports whether the panel with the focus is the one whose key
// reference says what.
func focusIs(d *tdptest.Driver, what string) bool {
	d.Press("?")
	has := d.Has(what)
	d.Press("?") // ? closes it too; Esc would take a toast first (tdp K4)
	return has
}

// Enter on a compose project goes into its containers: the location row
// names the project, the rows are its containers, [3] is a container's; Esc
// comes back out, the cursor on the project (tdp panel.10).
func TestDrillIntoCompose(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 120, 40, "shop-web-1")
		d.Press("g", "g", "Enter") // on Compose, then over to [2]
		if !d.Has("INFO: shop") || d.Has("RELATIVES") {
			t.Fatal("[3] is not the project's info")
		}
		if !d.Has("COMPOSE FILE  /srv/shop/compose.yaml") || !d.Has("2/2 running") || !d.Has("shop-db-1  running") {
			t.Error("the project's info leaves out its file, its status or its containers")
		}
		d.Press("Enter")
		if row(d, "\U000F0328 shop") == "" || row(d, "shop-db-1", "postgres:16") == "" || row(d, "shop-web-1", "shop/web:dev") == "" || d.Has("api:latest") {
			t.Fatal("Enter on the project did not go into its containers")
		}
		if !d.Has("[2] COMPOSE") || !d.Has("LOG: shop-db-1") || !d.Has("RELATIVES") || !d.Has("INFO") {
			t.Error("inside the project [3] is not a container's")
		}
		if !focusIs(d, "go into it, or to its details") {
			t.Error("the focus left [2]")
		}
		d.Press("Enter")
		if !focusIs(d, "these lines, to scroll, search and copy") {
			t.Error("Enter on a container of the project did not go to its details")
		}
		d.Press("2", "Esc")
		if row(d, "shop", "2/2 running") == "" || !d.Has("INFO: shop") || d.Has("LOG") {
			t.Error("Esc did not come back out to the projects")
		}
	})
}

// pods is a machine with a Podman context holding a pod of two containers.
func pods(dir string) *fakeWorld {
	return &fakeWorld{dir: dir,
		contexts: []box.Context{{Name: "podman-machine", Runtime: box.Podman, Address: "unix:///run/podman.sock"}},
		engines: map[string]*fakeEngine{"podman/podman-machine": {
			info: box.Info{ID: "pm", Version: "5.2.0"},
			snap: box.Snapshot{
				Pods: []box.Pod{{ID: "pod1", Name: "web", Status: "Running", Created: testNow.Add(-48 * 3600e9)}},
				Containers: []box.Container{
					{ID: "a", Name: "web-app", Image: "app:1", State: "running", Pod: "web"},
					{ID: "b", Name: "web-infra", Image: "pause:3", State: "exited", Pod: "web"},
					{ID: "c", Name: "alone", Image: "busybox", State: "running"},
				},
			},
		}},
	}
}

// The Pods list and going into a pod.
func TestPods(t *testing.T) {
	_, d := startBoxu(t, pods(t.TempDir()), 120, 40, "web-app")
	d.Press("k", "Enter")
	if row(d, "NAME", "STATUS", "CONTAINERS", "CREATED") == "" || row(d, "web", "running", "1/2", "2d") == "" {
		t.Fatal("the pod's row is not what the engine holds")
	}
	d.Press("Enter")
	if row(d, "\U000F02D9 web") == "" || row(d, "web-app", "running") == "" || row(d, "web-infra", "exited 0") == "" || d.Has("busybox") {
		t.Error("Enter on the pod did not go into its containers")
	}
	d.Press("Esc")
	if row(d, "web", "1/2") == "" {
		t.Error("Esc did not come back out to the pods")
	}
}

// [3]'s tabs are LOG, RELATIVES, INFO in that order, a kind having those
// that mean something for it; [3] opens on the first one, and the tab the
// user chose stays as [2] goes to other kinds that have it.
func TestDetailTabs(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 130, 44, "shop-web-1")
	d.Press("Enter", "G") // shop-web-1
	head := row(d, "LOG: shop-web-1")
	if r, i := strings.Index(head, "RELATIVES"), strings.Index(head, "INFO"); r < 0 || i < r {
		t.Fatalf("the tabs of a container are %q", head)
	}
	if d.Has("NAME      shop-web-1") {
		t.Error("a container does not open on its log")
	}
	d.Press("1", "j", "2") // Images: no log, so its relatives
	head = row(d, "RELATIVES: api:latest")
	if !strings.Contains(head, "INFO") || strings.Contains(head, "LOG") || !d.Has("DETAIL") {
		t.Errorf("an image opens on %q", head)
	}
	d.Press("3", "l") // INFO, chosen
	if d.Has("DETAIL") {
		t.Fatal("l did not go to INFO")
	}
	d.Press("1", "k", "2") // back on Containers: still INFO
	if !d.Has("LOG: shop-web-1") || !d.Has("STATE     Up 2 hours") {
		t.Error("the tab chosen did not stay")
	}
	d.Press("1", "g", "g") // Compose has INFO alone
	if !d.Has("INFO: shop") || d.Has("RELATIVES") {
		t.Error("a project has more than its info")
	}
}

// [3] INFO follows [2]'s cursor: a container, an image, a network, a volume
// (tdp panel.13).
func TestInfo(t *testing.T) {
	f := shop(t.TempDir())
	f.engines["docker/orbstack"].usage = box.Usage{Images: 639_000_000, Volume: map[string]int64{"leftover": 52_000_000}}
	_, d := startBoxu(t, f, 130, 44, "shop-web-1")
	d.Press("Enter", "G", "3", "l", "l") // shop-web-1, its info
	for _, line := range []string{"LOG: shop-web-1", "NAME      shop-web-1", "ID        c1", "CONTEXT   orbstack (docker)", "IMAGE     shop/web:dev",
		"STATE     Up 2 hours", "OWNER     shop", "PORTS     8080→80", "NETWORKS  shop_default", "com.docker.compose.project=shop"} {
		if !d.Has(line) {
			t.Errorf("the container's info leaves out %q", line)
		}
	}
	d.Press("1", "j", "2", "G") // Images, shop/web:dev
	if !d.Has("RELATIVES: shop/web:dev") || !d.Has("SIZE     120.0 MB") || !d.Has("IN USE   1 container") {
		t.Error("the image's info is not the image's")
	}
	d.Press("1", "j", "2", "G") // Networks, spare
	if !d.Has("RELATIVES: spare") || !d.Has("SUBNET   172.19.0.0/16") || !d.Has("IN USE   0 containers") {
		t.Error("the network's info is not the network's")
	}
	d.Press("1", "j", "2") // Volumes, leftover: its size is asked of the engine
	waitFor(t, d, "52.0 MB")
	if !d.Has("RELATIVES: leftover") || !d.Has("MOUNTPOINT  /var/lib/docker/volumes/leftover/_data") {
		t.Error("the volume's info is not the volume's")
	}
}

// Enter on a context goes to its info: the engine, its system and its disk
// usage for a connected one; why and what to do for one that is not; a
// context that is not checked says so.
func TestContextInfo(t *testing.T) {
	f := twoEngines(t.TempDir())
	f.contexts = append(f.contexts, box.Context{Name: "colima", Runtime: box.Docker, Address: "unix:///run/colima.sock"})
	f.engines["docker/orbstack"].usage = box.Usage{Images: 639_000_000, Volumes: 52_000_000}
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack, docker/colima]\n")
	_, d := startBoxu(t, f, 130, 44, "shop-web-1")
	d.Press("G", "Enter", "g", "g")
	waitFor(t, d, "639.0 MB")
	for _, line := range []string{"INFO: orbstack", "RUNTIME      docker", "ADDRESS      unix:///run/orbstack.sock", "STATUS       connected",
		"ENGINE       29.8.2", "SYSTEM       OrbStack aarch64", "VOLUMES      52.0 MB"} {
		if !d.Has(line) {
			t.Errorf("the context's info leaves out %q", line)
		}
	}
	d.Press("Enter")
	if !focusIs(d, "these lines, to scroll, search and copy") {
		t.Error("Enter on a context did not go to its info")
	}
	d.Press("2", "j") // prod: not checked
	if !d.Has("INFO: prod") || !d.Has("STATUS   not checked") {
		t.Error("a context that is not checked does not say so")
	}
	d.Press("j") // colima: nothing answers
	if !d.Has("STATUS      not running") || !d.Has("WHY         nothing answers at unix:///run/colima.sock") || !d.Has("WHAT TO DO  Start the engine") {
		t.Error("a context that is not connected does not say why and what to do")
	}
}

// [3] RELATIVES: what a container uses and belongs to, in groups; Enter on
// one takes [1] and [2] to it, the focus staying in [3]; Esc goes back to
// where it came from (tdp K3, K4).
func TestRelatives(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 130, 44, "shop-web-1")
		d.Press("Enter", "j", "3", "l") // shop-db-1, its relatives
		for _, group := range []string{"IMAGE", "NETWORKS", "VOLUMES", "COMPOSE"} {
			if row(d, group, "┃") == "" {
				t.Errorf("no %s group", group)
			}
		}
		if row(d, "postgres:16", "430.0 MB") == "" || row(d, "shop_default", "bridge 172.18.0.0/16") == "" || row(d, "shop_pgdata") == "" {
			t.Fatal("the container's relatives are not what it uses")
		}
		d.Press("j", "Enter") // the network
		if !d.Has("[2] NETWORKS") || !d.Has("RELATIVES: shop_default") || row(d, "CONTAINERS", "┃") == "" ||
			row(d, "shop-db-1", "running", "┃") == "" || row(d, "shop-web-1", "running", "┃") == "" {
			t.Fatal("Enter on a relative did not take [2] and [3] to it")
		}
		if !focusIs(d, "this one, in its own list") {
			t.Error("the focus left [3]")
		}
		d.Press("G", "Enter") // shop-web-1, from the network's containers
		if !d.Has("[2] CONTAINERS") || !d.Has("LOG: shop-web-1") {
			t.Error("Enter on a container among the relatives did not go to it")
		}
		d.Press("Esc")
		if !d.Has("[2] NETWORKS") || !d.Has("RELATIVES: shop_default") {
			t.Error("Esc did not go back one step")
		}
		d.Press("Esc")
		if !d.Has("[2] CONTAINERS") || !d.Has("LOG: shop-db-1") || row(d, "NETWORKS", "┃") == "" {
			t.Error("Esc did not go back to where the first jump came from")
		}
		d.Press("Esc")
		if !d.Has("LOG: shop-db-1") || d.Quit() {
			t.Error("Esc with nowhere to go back to did something")
		}
	})
}

// An image's relatives are the containers that use it.
func TestRelativesOfImage(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 130, 44, "shop-web-1")
	d.Press("j", "Enter", "j", "j", "3") // Images, postgres:16: its relatives come first
	if !d.Has("RELATIVES: postgres:16") || row(d, "shop-db-1", "running", "┃") == "" || d.Has("No relatives") {
		t.Error("the image's relatives are not the containers that use it")
	}
	d.Press("2", "k") // old:1, used by nobody
	if !d.Has("No relatives") {
		t.Error("an image nobody uses has relatives")
	}
}

// [3] LOG follows the container's log, the last line in sight; Enter opens
// the same lines in a viewer (tdp K3).
func TestLog(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		var log strings.Builder
		for i := range 60 {
			log.WriteString("GET /item/" + string(rune('A'+i%26)) + " 200 line " + strings.Repeat("x", i%7) + "\n")
		}
		log.WriteString("GET /cart 500 the last line\n")
		f.engines["docker/orbstack"].logs = map[string]string{"c1": log.String(), "c2": "ready for connections\n"}
		_, d := startBoxu(t, f, 120, 40, "shop-web-1")
		d.Press("Enter", "G", "3") // the log is the first tab
		waitFor(t, d, "GET /cart 500 the last line")
		if !d.Has("of 61") {
			t.Error("the log's scroll position is not there")
		}
		d.Press("Enter")
		if !d.Has("LOG") || !d.Has("Esc:close") || !d.Has("GET /cart 500 the last line") {
			t.Error("Enter on the log did not open it in a viewer")
		}
		d.Press("Esc", "2", "k") // shop-db-1: the log follows the cursor
		waitFor(t, d, "ready for connections")
		if d.Has("GET /cart 500") {
			t.Error("the log of the container before is still there")
		}
	})
}

// A log that cannot be read: [3] says so in its place, with what to do, and
// an Error toast tells it (tdp panel.15, F5).
func TestLogCannotBeRead(t *testing.T) {
	f := shop(t.TempDir())
	f.engines["docker/orbstack"].logErr = errors.New("the container has no log driver")
	_, d := startBoxu(t, f, 120, 40, "Cannot read the log of")
	if !d.Has("Cannot read the log of api: the container has no log driver") || !d.Has("Move to another container and back to try again") {
		t.Error("[3] does not say that the log cannot be read and what to do")
	}
	d.Press("!")
	if !d.Has("ERR") || !d.Has("Cannot read the log of api") {
		t.Error("the App Log does not have the error")
	}
}

// z draws the focused panel alone; z again brings the others back (tdp
// screen.6).
func TestZoom(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 100, 40, "shop-web-1")
		d.Press("Tab", "z")
		if d.Has("[1] KINDS") || !d.Has("[2] CONTAINERS") || d.Has("INFO") {
			t.Fatal("z did not leave [2] alone on the screen")
		}
		d.Press("Tab")
		if !d.Has("INFO") || d.Has("[2] CONTAINERS") {
			t.Error("Tab while zoomed did not go to the next panel, zoomed too")
		}
		d.Press("z")
		if !d.Has("[1] KINDS") || !d.Has("[2] CONTAINERS") {
			t.Error("z again did not bring the panels back")
		}
		d.Press("Space", "G", "Enter")
		if !d.Has("[z]oom") {
			t.Error("the global operation popup leaves out zoom")
		}
	})
}
