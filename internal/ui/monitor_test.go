package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/terminu-go/tdptest"
)

// fleet is one context with n running containers, svc-1 … svc-n, each with a
// line of log of its own, the first pins of them pinned.
func fleet(t *testing.T, n, pins int) *fakeWorld {
	t.Helper()
	f := &fakeWorld{dir: t.TempDir(),
		contexts: []box.Context{{Name: "orbstack", Runtime: box.Docker, Address: "unix:///run/orbstack.sock"}},
		engines:  map[string]*fakeEngine{"docker/orbstack": {info: box.Info{ID: "e"}, logs: map[string]string{}}},
	}
	e := f.engines["docker/orbstack"]
	var file strings.Builder
	file.WriteString("pins:\n")
	for i := 1; i <= n; i++ {
		id, name := fmt.Sprintf("c%d", i), fmt.Sprintf("svc-%d", i)
		e.snap.Containers = append(e.snap.Containers, box.Container{ID: id, Name: name, Image: "svc:1", State: "running"})
		e.logs[id] = "hello from " + name + "\n"
		if i <= pins {
			file.WriteString("  - {context: docker/orbstack, name: " + name + "}\n")
		}
	}
	if pins > 0 {
		writeFile(t, f.pinsFile(), file.String())
	}
	return f
}

func (f *fakeWorld) pinsFile() string { return f.dir + "/data/pins.yaml" }

// monitor starts boxu on the fleet and goes to the Monitor.
func monitor(t *testing.T, f *fakeWorld, w, h int) *tdptest.Driver {
	t.Helper()
	_, d := startBoxu(t, f, w, h, "svc-1")
	d.Press("M")
	return d
}

// at is where text is on the screen: its row and its column, -1 when it is
// not there.
func at(d *tdptest.Driver, text string) (row, col int) {
	for i, r := range d.Screen() {
		if c := strings.Index(r, text); c >= 0 {
			return i, len([]rune(r[:c]))
		}
	}
	return -1, -1
}

// p on a container pins it: its log is on the Monitor, pins.yaml has it by
// context and name, and the next start has it too. Pinned, it cannot be
// pinned again.
func TestPinToMonitor(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := fleet(t, 3, 0)
		_, d := startBoxu(t, f, 100, 36, "svc-1")
		d.Press("M")
		if !d.Has("Nothing pinned") || !d.Has("Press [B] for Browse, then [p] on a container to pin it here") {
			t.Fatal("the Monitor with nothing pinned does not say what to do")
		}
		d.Press("B", "Enter", "j", "Space")
		if !d.Has("[p]in to monitor") {
			t.Fatal("the Space menu of a container leaves out the pin")
		}
		d.Press("p")
		if !d.Has("Pinned svc-2 to the Monitor") {
			t.Fatal("no toast for the pin")
		}
		if got := readFile(t, f.pinsFile()); !strings.Contains(got, "context: docker/orbstack") || !strings.Contains(got, "name: svc-2") {
			t.Errorf("pins.yaml is %q", got)
		}
		d.Press("p")
		d.Advance(time.Second)
		if strings.Count(readFile(t, f.pinsFile()), "svc-2") != 1 {
			t.Error("a pinned container was pinned again")
		}
		d.Press("M")
		waitFor(t, d, "hello from svc-2")
		if d.Has("hello from svc-1") || !d.Has(" svc-2 ") {
			t.Error("the Monitor does not show the pinned container alone")
		}

		_, again := startBoxu(t, f, 100, 36, "svc-1")
		again.Press("M")
		waitFor(t, again, "hello from svc-2")
	})
}

// A compose project none of whose containers runs has nothing to pin, and
// says so.
func TestPinAllOfStopped(t *testing.T) {
	f := shop(t.TempDir())
	cts := f.engines["docker/orbstack"].snap.Containers
	for i := range cts {
		cts[i].State = "exited"
	}
	_, d := startBoxu(t, f, 110, 36, "shop-web-1")
	d.Press("g", "g", "Enter", "p")
	if !d.Has("p:pin") {
		t.Error("the hints of [2] leave out p:pin")
	}
	if !d.Has("Nothing to pin: no container of shop is running") {
		t.Error("pinning a project that does not run does not say why nothing is pinned")
	}
}

// p on a compose project pins its running containers.
func TestPinAll(t *testing.T) {
	f := shop(t.TempDir())
	_, d := startBoxu(t, f, 110, 36, "shop-web-1")
	d.Press("g", "g", "Enter", "Space")
	if !d.Has("[p]in all to monitor") {
		t.Fatal("the Space menu of a project leaves out Pin all")
	}
	d.Press("p")
	if !d.Has("Pinned 2 containers of shop to the Monitor") {
		t.Fatal("no toast for the pins")
	}
	d.Press("M")
	if !d.Has(" shop-db-1 ") || !d.Has(" shop-web-1 ") {
		t.Error("the project's running containers are not on the Monitor")
	}
	d.Press("B", "p")
	if !d.Has("Nothing new to pin") {
		t.Error("pinning the project again does not say there is nothing new")
	}
}

// The grid: one cell fills the page, two are side by side, three are two
// over one, four are two by two; each has the container's name on its frame
// and no [N].
func TestMonitorGrid(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		for n := 1; n <= 4; n++ {
			d := monitor(t, fleet(t, 4, n), 100, 36)
			waitFor(t, d, fmt.Sprintf("hello from svc-%d", n))
			r1, c1 := at(d, " svc-1 ")
			if r1 != 3 || c1 > 3 {
				t.Fatalf("%d cells: svc-1 is at row %d, column %d", n, r1, c1)
			}
			if n >= 2 {
				if r, c := at(d, " svc-2 "); r != r1 || c < 40 {
					t.Errorf("%d cells: svc-2 is at row %d, column %d: not beside svc-1", n, r, c)
				}
			}
			if n >= 3 {
				if r, c := at(d, " svc-3 "); r <= r1+5 || c != c1 {
					t.Errorf("%d cells: svc-3 is at row %d, column %d: not under svc-1", n, r, c)
				}
			}
			if n == 4 {
				r3, _ := at(d, " svc-3 ")
				if r, c := at(d, " svc-4 "); r != r3 || c < 40 {
					t.Errorf("4 cells: svc-4 is at row %d, column %d: not beside svc-3", r, c)
				}
			}
			if d.Has("[2]") || d.Has(fmt.Sprintf(" svc-%d ", n+1)) {
				t.Errorf("%d cells: a cell has a number, or one too many is there", n)
			}
		}
	})
}

// h|j|k|l move among the cells; past the right edge l turns the page, past
// the left edge h turns it back.
func TestMonitorPages(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		d := monitor(t, fleet(t, 6, 6), 100, 36)
		waitFor(t, d, "hello from svc-4")
		if !strings.Contains(d.Screen()[2], "[1] PINS") || !d.Has(" 1 of 2 ") || d.Has(" svc-5 ") {
			t.Fatal("the first page is not the first four, or does not say which page it is")
		}
		d.Press("l", "l") // svc-2, then past the edge
		waitFor(t, d, "hello from svc-5")
		if !d.Has(" 2 of 2 ") || d.Has(" svc-1 ") || !d.Has(" svc-6 ") {
			t.Fatal("l past the right edge did not turn to the second page")
		}
		d.Press("h") // svc-5 is at the left edge
		if !d.Has(" 1 of 2 ") || !d.Has(" svc-4 ") {
			t.Error("h past the left edge did not turn the page back")
		}
		d.Press("k", "h", "h") // from svc-4 up to svc-2, left to svc-1, then round to the last page
		if !d.Has(" 2 of 2 ") {
			t.Error("h past the first page did not go round to the last")
		}
	})
}

// PgUp|PgDn and gg|G turn the pages, as a panel scrolls; the frame says
// which page of how many it is, and nothing while there is one page.
func TestMonitorScrollsByPage(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		d := monitor(t, fleet(t, 10, 10), 100, 36)
		waitFor(t, d, "hello from svc-4")
		d.Press("Space")
		if d.Has("[P]age") {
			t.Fatal("the Space menu has a row for the pages")
		}
		d.Press("Esc", "l", "PgDn") // from svc-2
		waitFor(t, d, "hello from svc-5")
		if !d.Has(" 2 of 3 ") || d.Has(" svc-4 ") {
			t.Fatal("PgDn did not turn to the second page")
		}
		d.Press("d", "d") // the last page, and it stays there
		waitFor(t, d, "hello from svc-9")
		if !d.Has(" 3 of 3 ") || !d.Has(" svc-10 ") {
			t.Fatal("d did not turn to the last page and stay")
		}
		d.Press("PgUp")
		if !d.Has(" 2 of 3 ") {
			t.Error("PgUp did not turn the page back")
		}
		d.Press("g", "g")
		if !d.Has(" 1 of 3 ") || !d.Has(" svc-1 ") {
			t.Error("gg did not go to the first page")
		}
		d.Press("u", "G")
		if !d.Has(" 3 of 3 ") {
			t.Error("G did not go to the last page")
		}
		// The digits go straight to a page, and the hint says so after Enter.
		if !d.Has("Enter:view 1–3:page z:zoom") {
			t.Errorf("the hint does not say what the digits do: %q", d.Screen()[34])
		}
		d.Press("2")
		waitFor(t, d, "hello from svc-5")
		if !d.Has(" 2 of 3 ") || !d.Has(" svc-8 ") {
			t.Error("2 did not go to the second page")
		}
		d.Press("1", "7") // there is no seventh page
		if !d.Has(" 1 of 3 ") {
			t.Error("1 did not go to the first page, or 7 left it")
		}
		d.Press("?")
		if !d.Has("the page before, after") || !d.Has("the first page, the last") || !d.Has("go to page N") {
			t.Error("? leaves out the keys that turn the pages")
		}
	})
	one := monitor(t, fleet(t, 3, 3), 100, 36)
	waitFor(t, one, "hello from svc-3")
	one.Press("PgDn", "G", "2")
	if one.Has(" 1 of 1 ") || !one.Has(" svc-1 ") || one.Has(":page") {
		t.Error("one page says which page it is, has a hint for the digits, or a page key left it")
	}
	many := monitor(t, fleet(t, 40, 40), 100, 36)
	waitFor(t, many, "hello from svc-4")
	many.Press("9")
	if !many.Has("1–9:page") || !many.Has(" 9 of 10 ") {
		t.Error("above nine pages the digits are not 1–9, or 9 did not go to the ninth")
	}
}

// A pinned container that ends leaves its cell, the next ones moving up;
// running again under the same name, it is back where its pin is.
func TestMonitorFollowsContainers(t *testing.T) {
	f := fleet(t, 3, 3)
	e := f.engines["docker/orbstack"]
	d := monitor(t, f, 100, 36)
	waitFor(t, d, "hello from svc-3")
	e.set(func(e *fakeEngine) { e.snap.Containers[0].State = "exited" })
	d.Advance(4 * time.Second)
	d.WaitFor(func() bool { return !d.Has(" svc-1 ") }, 3*time.Second)
	if r, c := at(d, " svc-2 "); d.Has(" svc-1 ") || r != 3 || c > 3 {
		t.Fatalf("svc-1 ended: svc-2 is at row %d, column %d", r, c)
	}
	// compose made it again: another ID, the same name.
	e.set(func(e *fakeEngine) {
		e.snap.Containers[0].State, e.snap.Containers[0].ID = "running", "c1b"
		e.logs["c1b"] = "hello again from svc-1\n"
	})
	d.Advance(4 * time.Second)
	waitFor(t, d, "hello again from svc-1")
	if r, c := at(d, " svc-1 "); r != 3 || c > 3 {
		t.Errorf("svc-1 is back at row %d, column %d: not in its place", r, c)
	}
}

// Enter opens the focused log in a viewer; z draws it alone, and again the
// page.
func TestMonitorViewAndZoom(t *testing.T) {
	d := monitor(t, fleet(t, 3, 3), 100, 36)
	waitFor(t, d, "hello from svc-3")
	d.Press("l", "Enter")
	if !d.Has("LOG — svc-2") || !d.Has("hello from svc-2") || !d.Has("v:viewing") {
		t.Fatal("Enter did not open the focused log in a viewer")
	}
	d.Press("Esc", "z")
	if d.Has(" svc-1 ") || d.Has(" svc-3 ") || !d.Has(" svc-2 ") {
		t.Fatal("z did not draw the focused log alone")
	}
	d.Press("l")
	if !d.Has(" svc-3 ") || d.Has(" svc-2 ") {
		t.Error("l while zoomed did not go to the next log")
	}
	d.Press("z")
	if !d.Has(" svc-1 ") || !d.Has(" svc-2 ") {
		t.Error("z again did not bring the page back")
	}
}

func pinOrder(t *testing.T, f *fakeWorld) string {
	t.Helper()
	var names []string
	for _, line := range strings.Split(readFile(t, f.pinsFile()), "\n") {
		if _, name, ok := strings.Cut(line, "name: "); ok {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return strings.Join(names, " ")
}

// Move to start puts the focused log first, the focus staying in its place;
// Unpin takes it off.
func TestMoveToStartAndUnpin(t *testing.T) {
	f := fleet(t, 4, 4)
	d := monitor(t, f, 100, 36)
	waitFor(t, d, "hello from svc-4")
	d.Press("Space")
	if !d.Has("[m]ove to start") || !d.Has("Un[p]in") || !d.Has("[D]rag") || !d.Has("[z]oom") {
		t.Fatal("the Space menu of the Monitor leaves out an action")
	}
	d.Press("Esc", "j", "m") // svc-3
	if !d.Has("Moved svc-3 to the start") || pinOrder(t, f) != "svc-3 svc-1 svc-2 svc-4" {
		t.Fatalf("Move to start left the pins %q", pinOrder(t, f))
	}
	d.Press("m") // the focus stayed in the third place: svc-2 now
	if pinOrder(t, f) != "svc-2 svc-3 svc-1 svc-4" {
		t.Errorf("the focus followed the log moved: the pins are %q", pinOrder(t, f))
	}
	d.Press("p")
	if !d.Has("Unpinned svc-1") || pinOrder(t, f) != "svc-2 svc-3 svc-4" || d.Has("hello from svc-1") {
		t.Errorf("Unpin left the pins %q", pinOrder(t, f))
	}
}

// With pins and none of their containers running, the Monitor says that,
// not that nothing is pinned (tdp screen.8).
func TestMonitorNothingRunning(t *testing.T) {
	f := fleet(t, 2, 2)
	cts := f.engines["docker/orbstack"].snap.Containers
	for i := range cts {
		cts[i].State = "exited"
	}
	d := monitor(t, f, 100, 36)
	if !d.Has("No pinned container is running") || !d.Has("Press [B] for Browse to start one, or [P] to unpin them all") || d.Has("Nothing pinned") {
		t.Error("the Monitor does not say that the pinned containers are not running")
	}
}

// P takes every pin off after asking; with nothing pinned it is off.
func TestUnpinAll(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := fleet(t, 4, 4)
		d := monitor(t, f, 100, 36)
		waitFor(t, d, "hello from svc-4")
		d.Press("Space")
		if !d.Has("Un[P]in all") || !d.Has("PANEL OPERATION") {
			t.Fatal("the Space menu of the Monitor leaves out Unpin all")
		}
		d.Press("Esc", "P")
		if !d.Has("UNPIN ALL") || !d.Has("4 containers pinned") || !d.Has("Unpin all?") || !d.Has("Enter:unpin Esc:cancel") {
			t.Fatal("P did not ask before unpinning all")
		}
		d.Press("Esc")
		if !d.Has("hello from svc-1") || d.Has("Unpinned") {
			t.Fatal("Esc on the question unpinned")
		}
		d.Press("P", "Enter")
		if !d.Has("Unpinned 4 containers") || pinOrder(t, f) != "" || !d.Has("Nothing pinned") || d.Has("hello from svc-1") {
			t.Errorf("Unpin all left the pins %q", pinOrder(t, f))
		}
		d.Press("Esc", "P")
		if d.Has("UNPIN ALL") {
			t.Error("with nothing pinned P still asks")
		}
	})
}

// D holds the focused log: h|l move it a place, j|k a row; Enter drops it
// and the order is kept; Esc puts it back.
func TestDragMode(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := fleet(t, 6, 6)
		d := monitor(t, f, 100, 36)
		waitFor(t, d, "hello from svc-4")
		d.Press("D")
		if !strings.Contains(d.Screen()[2], "Dragging") || !d.Has("Enter:drop") || !d.Has("Esc:cancel") {
			t.Fatalf("D did not enter the Dragging mode: %q", d.Screen()[35])
		}
		d.Press("l", "j") // svc-1 a place on, then a row down
		r2, _ := at(d, " svc-2 ")
		if r, c := at(d, " svc-1 "); r <= r2 || c < 40 {
			t.Fatalf("svc-1 is at row %d, column %d after l and j", r, c)
		}
		d.Press("Enter")
		if got := pinOrder(t, f); got != "svc-2 svc-3 svc-4 svc-1 svc-5 svc-6" {
			t.Fatalf("the drop left the pins %q", got)
		}
		d.Press("D", "l") // svc-1 across to the second page
		if !d.Has(" 2 of 2 ") || !d.Has(" svc-1 ") {
			t.Fatal("l past the page did not take the held log to the next one")
		}
		d.Press("Esc")
		if got := pinOrder(t, f); got != "svc-2 svc-3 svc-4 svc-1 svc-5 svc-6" || !d.Has(" 1 of 2 ") || strings.Contains(d.Screen()[2], "Dragging") {
			t.Errorf("Esc did not put the held log back: the pins are %q", got)
		}
	})
}

// L sets how many logs a page shows, 1 to 4: the pages are cut again, the
// focused log stays the focused one, and state.yaml keeps it for the next
// start.
func TestLogsPerPage(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := fleet(t, 6, 6)
		d := monitor(t, f, 100, 36)
		waitFor(t, d, "hello from svc-4")
		if !d.Has(" 1 of 2 ") {
			t.Fatal("six logs are not two pages of four")
		}
		d.Press("Space")
		if !d.Has("[L]ogs per page") {
			t.Fatal("the Space menu of the Monitor leaves out Logs per page")
		}
		d.Press("Esc", "l", "L") // svc-2 focused
		if !d.Has("LOGS PER PAGE") || row(d, "[1]") == "" || row(d, "[4]") == "" || d.Has("[5]") {
			t.Fatal("L did not open the choice of 1 to 4")
		}
		d.Press("2")
		if !d.Has(" 1 of 3 ") || !d.Has(" svc-1 ") || !d.Has(" svc-2 ") || d.Has(" svc-3 ") {
			t.Error("the pages are not of two logs")
		}
		if got := readFile(t, f.stateFile()); !strings.Contains(got, "monitor_per_page: 2\n") {
			t.Errorf("state.yaml is %q", got)
		}
		d.Press("L", "1")
		if !d.Has(" 2 of 6 ") || !d.Has(" svc-2 ") || d.Has(" svc-1 ") {
			t.Error("with one log a page the focused log is not the one in sight")
		}

		again := monitor(t, f, 100, 36)
		waitFor(t, again, "hello from svc-1")
		if !again.Has(" 1 of 6 ") {
			t.Error("the next start does not have the logs per page")
		}
	})
}

// A monitor_per_page that is not 1 to 4 is taken out of state.yaml, the file
// kept aside, with a Warning; 4 is used (tdp E3).
func TestLogsPerPageThatDoesNotFit(t *testing.T) {
	f := fleet(t, 6, 6)
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack]\nmonitor_per_page: 9\n")
	_, d := startBoxu(t, f, 110, 36, "did not fit")
	if got := readFile(t, f.stateFile()); strings.Contains(got, "monitor_per_page") || !strings.Contains(got, "docker/orbstack") {
		t.Errorf("state.yaml is %q", got)
	}
	if got := readFile(t, f.stateFile()+".bak"); !strings.Contains(got, "monitor_per_page: 9") {
		t.Errorf("state.yaml.bak is %q", got)
	}
	d.Press("M")
	waitFor(t, d, "hello from svc-4")
	if !d.Has(" 1 of 2 ") {
		t.Error("the pages are not of four logs")
	}
}

// A pin with no name, or there twice, is taken out of pins.yaml, the file
// kept aside, with a Warning (tdp E3).
func TestPinsThatDoNotFit(t *testing.T) {
	f := fleet(t, 2, 0)
	writeFile(t, f.pinsFile(), "pins:\n  - {context: docker/orbstack, name: svc-1}\n  - {context: docker/orbstack, name: svc-1}\n  - {context: docker/orbstack}\n")
	_, d := startBoxu(t, f, 110, 36, "did not fit")
	if got := readFile(t, f.pinsFile()); strings.Count(got, "svc-1") != 1 {
		t.Errorf("pins.yaml is %q", got)
	}
	if got := readFile(t, f.pinsFile()+".bak"); strings.Count(got, "svc-1") != 2 {
		t.Errorf("pins.yaml.bak is %q", got)
	}
	d.Press("M")
	waitFor(t, d, "hello from svc-1")
}
