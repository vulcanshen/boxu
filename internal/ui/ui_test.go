package ui

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/terminu-go/tdptest"
)

// The splash draws internal/ui/icon.svg; docs/icon.svg is the original
// (tdp E6): the two are the same bytes.
func TestIconIsDocsIcon(t *testing.T) {
	docs, err := os.ReadFile("../../docs/icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(docs, icon) {
		t.Error("internal/ui/icon.svg is not docs/icon.svg")
	}
}

// V on a panel opens the splash, the app's name under its mark; any key
// closes it and does nothing else (tdp S1, S3).
func TestSplash(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 80, 40, "shop-web-1")
		d.Press("V")
		d.Advance(5 * time.Second)
		if !d.Has("Every container runtime in one place") || !d.Has("Press any key to close") {
			t.Fatal("no splash")
		}
		d.Press("q")
		if d.Quit() || d.Has("Press any key to close") || !d.Has("KINDS") {
			t.Error("q on the splash did more than close it")
		}
	})
}

// row is the first row of the screen that has every one of parts, "" when
// none does.
func row(d *tdptest.Driver, parts ...string) string {
	for _, r := range d.Screen() {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(r, p)
		}
		if all {
			return r
		}
	}
	return ""
}

// Browse is three panels: [1] KINDS and [2] the list side by side, [3]
// under them across the width; Monitor is the other screen (tdp screen.1,
// screen.3).
func TestBrowseLayout(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		for _, size := range [][2]int{{60, 32}, {80, 40}, {160, 50}} {
			_, d := startBoxu(t, shop(t.TempDir()), size[0], size[1], "shop-web-1")
			rows := d.Screen()
			if !strings.Contains(rows[0], "[B]ROWSE") || !strings.Contains(rows[0], "[M]ONITOR") {
				t.Errorf("%v: the chips are %q", size, rows[0])
			}
			top, bottom := -1, -1
			for i, r := range rows {
				if strings.Contains(r, "[1] KINDS") && strings.Contains(r, "[2] CONTAINERS") {
					top = i
				}
				// [3] has tabs: its [N] and its first tab are two parts of the
				// chain, a powerline symbol's width apart (tdp panel.4).
				if strings.Contains(r, "[3]") && strings.Contains(r, "INFO") {
					bottom = i
				}
			}
			if top != 2 || bottom <= top {
				t.Errorf("%v: [1] and [2] on row %d, [3] on row %d", size, top, bottom)
			}
		}
	})
}

// [2] follows [1]'s cursor without the focus moving (tdp panel.13): its
// label, its rows and [3]'s tabs change with the kind.
func TestListFollowsKind(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 100, 40, "shop-web-1")
	if !d.Has("[2] CONTAINERS") || !d.Has("RELATIVES") || !d.Has("LOG") {
		t.Fatal("boxu does not start on Containers")
	}
	d.Press("j")
	if !d.Has("[2] IMAGES") || !d.Has("postgres:16") || d.Has("LOG") {
		t.Error("[2] did not follow [1] to Images")
	}
	d.Press("G")
	if !d.Has("[2] CONTEXTS") || d.Has("RELATIVES") {
		t.Error("[2] did not follow [1] to Contexts")
	}
	d.Press("g", "g")
	if !d.Has("[2] COMPOSE") {
		t.Error("[2] did not follow [1] to Compose")
	}
	d.Press("?")
	if !d.Has("go to its list") {
		t.Error("the focus left [1]")
	}
}

// Enter on a kind sends the focus to its list (tdp K3, the details).
func TestEnterOnKindGoesToList(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 100, 40, "shop-web-1")
	d.Press("Enter", "?")
	if d.Has("go to its list") {
		t.Error("Enter on a kind did not move the focus to [2]")
	}
}

// B and M switch screens (tdp M4); Monitor says what to do while nothing is
// pinned (tdp screen.8).
func TestScreens(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 80, 40, "shop-web-1")
		d.Press("M")
		if !d.Has("Nothing pinned") || d.Has("[1] KINDS") {
			t.Error("M did not show Monitor")
		}
		d.Press("B")
		if !d.Has("[1] KINDS") {
			t.Error("B did not show Browse")
		}
		d.Press("Space", "G", "Enter")
		if !d.Has("[B]rowse") || !d.Has("[M]onitor") || !d.Has("[C]ontext") || !d.Has("[q]uit") {
			t.Error("the global operation popup leaves out a screen, the contexts or quit")
		}
	})
}

// [1] is the fixed list of kinds, each with how many there are; a kind no
// checked context has is still there, with no count, and [2] says why
// (tdp screen.8).
func TestKinds(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		_, d := startBoxu(t, shop(t.TempDir()), 110, 40, "shop-web-1")
		for kind, count := range map[string]string{"Compose": "1", "Containers": "3", "Images": "4", "Networks": "3", "Volumes": "2", "Contexts": "2"} {
			// The cursor's arrow comes right after the count of the row it is on.
			r := strings.ReplaceAll(row(d, kind+" ", "┃"), "\ue0b0", " ")
			cell := strings.Fields(strings.SplitN(r, "┃", 3)[1])
			if len(cell) < 3 || cell[len(cell)-1] != count {
				t.Errorf("%s: its row is %q, want the count %s", kind, r, count)
			}
		}
		pods := strings.Fields(strings.SplitN(row(d, "Pods", "┃"), "┃", 3)[1])
		if len(pods) != 2 {
			t.Errorf("Pods has a count with no context that has pods: %q", pods)
		}
		d.Press("k")
		if !d.Has("[2] PODS") || !d.Has("only Podman and CRI-O do") || !d.Has("Press [C] to check other contexts") {
			t.Error("[2] does not say why there are no pods")
		}
	})
}

// The Containers list: name, status, image, ports and owner, by name; the
// status of each in the engine's state and the exit code of one that
// exited (tdp panel.5).
func TestContainersList(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 120, 40, "shop-web-1")
	for _, title := range []string{"NAME", "STATUS", "IMAGE", "PORTS", "OWNER"} {
		if row(d, "NAME", title) == "" {
			t.Errorf("no %s column", title)
		}
	}
	if row(d, "NAME", "CONTEXT") != "" {
		t.Error("a CONTEXT column with one context checked")
	}
	if row(d, "api", "exited 1", "api:latest") == "" || row(d, "shop-db-1", "running", "postgres:16", "5432", "shop") == "" ||
		row(d, "shop-web-1", "running", "shop/web:dev", "8080→80", "shop") == "" {
		t.Error("a container's row is not what the engine holds")
	}
	rows := d.Screen()
	at := func(name string) int {
		for i, r := range rows {
			if strings.Contains(r, name+" ") && strings.Contains(r, "│") {
				return i
			}
		}
		return -1
	}
	if !(at("api") < at("shop-db-1") && at("shop-db-1") < at("shop-web-1")) {
		t.Error("the containers are not in the order of their names")
	}
}

// At 60 columns the list keeps NAME and STATUS and gives up the others in
// their order: OWNER, then IMAGE, then PORTS (tdp panel.5, L1).
func TestContainersNarrow(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 60, 32, "shop-web-1")
	if row(d, "NAME", "STATUS") == "" || row(d, "shop-web-1", "running") == "" {
		t.Fatal("NAME or STATUS is gone at 60 columns")
	}
	if row(d, "NAME", "OWNER") != "" {
		t.Error("OWNER, the first to go, is still there at 60 columns")
	}
}

// The / of a list filters it as the user types (tdp panel.14).
func TestFilter(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 120, 40, "shop-web-1")
	d.Press("Tab", "/")
	d.Type("db")
	if row(d, "shop-db-1", "running") == "" || row(d, "shop-web-1", "running") != "" || !d.Has("1/3") {
		t.Error("the filter did not leave shop-db-1 alone")
	}
}

// Images, Networks and Volumes: how many containers use each one (tdp
// panel.5).
func TestInUse(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 140, 40, "shop-web-1")
	d.Press("j")
	for _, title := range []string{"NAME:TAG", "IN USE", "SIZE", "CREATED", "ID"} {
		if row(d, "NAME:TAG", title) == "" {
			t.Errorf("Images has no %s column", title)
		}
	}
	if row(d, "postgres:16", " 1 ", "430.0 MB", "4d") == "" || row(d, "old:1", " 0 ", "9.0 MB", "1y") == "" {
		t.Error("an image's row is not what the engine holds")
	}
	d.Press("j")
	if row(d, "NAME", "IN USE", "DRIVER", "SUBNET") == "" || row(d, "shop_default", " 2 ", "bridge", "172.18.0.0/16") == "" ||
		row(d, "spare", " 0 ") == "" {
		t.Error("a network's row is not what the engine holds")
	}
	d.Press("j")
	if row(d, "NAME", "IN USE", "DRIVER", "MOUNTPOINT") == "" || row(d, "shop_pgdata", " 1 ", "local") == "" ||
		row(d, "leftover", " 0 ") == "" {
		t.Error("a volume's row is not what the engine holds")
	}
}

// The Compose list is the projects the containers' labels name, each with
// how many of its containers run and its compose file (tdp panel.5).
func TestComposeList(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 140, 40, "shop-web-1")
	d.Press("g", "g")
	if row(d, "NAME", "STATUS", "COMPOSE FILE", "CREATED") == "" || row(d, "shop", "2/2 running", "/srv/shop/compose.yaml", "3h") == "" {
		t.Error("the project's row is not what its containers say")
	}
}

// The Contexts list: every context of the machine, its runtime, how its
// connection is, its address and where it comes from (tdp panel.5).
func TestContextsList(t *testing.T) {
	_, d := startBoxu(t, shop(t.TempDir()), 140, 40, "shop-web-1")
	d.Press("G")
	if row(d, "NAME", "RUNTIME", "STATUS", "ADDRESS", "SOURCE") == "" ||
		row(d, "orbstack", "docker", "connected", "unix:///run/orbstack.sock", "auto") == "" ||
		row(d, "prod", "docker", "ssh://deploy@prod", "auto") == "" {
		t.Error("a context's row is not what the machine has")
	}
	if !strings.Contains(row(d, "orbstack", "connected"), "\U000F012C") || strings.Contains(row(d, "prod", "ssh://"), "\U000F012C") {
		t.Error("the checked context, and only it, has the flag")
	}
}
