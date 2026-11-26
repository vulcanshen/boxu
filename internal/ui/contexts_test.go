package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/terminu-go/tdptest"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// twoEngines is shop with prod answering too, an engine of its own holding
// one container.
func twoEngines(dir string) *fakeWorld {
	f := shop(dir)
	f.engines["docker/prod"] = &fakeEngine{
		info: box.Info{ID: "engine-2", Name: "prod", Version: "28.0.0"},
		snap: box.Snapshot{Containers: []box.Container{{ID: "p1", Name: "gateway", Image: "nginx:1", ImageID: "pi1", State: "running"}}},
	}
	return f
}

// The first start checks every context that answers, over ssh too, and not
// the ones that do not: those are tried once, with no toast, and the App Log
// says so. The statusbar names the checked ones (tdp screen.4); nothing is
// written until the user chooses.
func TestFirstStartChecksWhatAnswers(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := twoEngines(t.TempDir())
		f.contexts = append(f.contexts, box.Context{Name: "colima", Runtime: box.Docker, Address: "unix:///run/colima.sock"})
		_, d := startBoxu(t, f, 100, 40, "gateway")
		if !strings.HasSuffix(strings.TrimRight(d.Screen()[0], " "), "[C]ontext: orbstack +1") {
			t.Errorf("the statusbar is %q", d.Screen()[0])
		}
		if row(d, "gateway", "prod", "running") == "" || row(d, "shop-web-1", "orbstack") == "" {
			t.Error("the contexts that answer are not both listed")
		}
		if d.Has("Cannot connect to colima") {
			t.Error("a context that does not answer on a first start is told in a toast")
		}
		d.Advance(12 * time.Second)
		d.Press("C")
		if row(d, "colima", "docker", "\U000F0131") == "" || row(d, "prod", "docker", "\U000F0132") == "" {
			t.Error("the popup does not have what answers checked and the rest not")
		}
		d.Press("Esc", "!")
		if !d.Has("colima does not answer (nothing answers at unix:///run/colima.sock)") {
			t.Error("the App Log does not say why colima is not checked")
		}
		if _, err := os.Stat(f.stateFile()); !errors.Is(err, os.ErrNotExist) {
			t.Error("state.yaml was written before the user chose anything")
		}
	})
}

// C opens the checkbox popup with every context of the machine; Enter
// checks the set, connects to the new ones and keeps it in state.yaml, and
// the next start has it (tdp checkbox, E3).
func TestPickContexts(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := twoEngines(t.TempDir())
		writeFile(t, f.stateFile(), "contexts: [docker/orbstack]\n")
		_, d := startBoxu(t, f, 110, 40, "shop-web-1")
		d.Press("C")
		if !d.Has("CONTEXTS") || !d.Has("Select all") || row(d, "orbstack", "docker", "\U000F0132") == "" || row(d, "prod", "docker") == "" {
			t.Fatal("C did not open the contexts to check")
		}
		d.Press("G", "Space", "Enter")
		waitFor(t, d, "gateway")
		if !d.Has("Checked 2 contexts: orbstack, prod") {
			t.Error("no toast for the new set")
		}
		if !strings.HasSuffix(strings.TrimRight(d.Screen()[0], " "), "[C]ontext: orbstack +1") {
			t.Errorf("the statusbar is %q", d.Screen()[0])
		}
		// Two contexts checked: every list has a CONTEXT column after the name.
		if row(d, "NAME", "CONTEXT", "STATUS") == "" || row(d, "gateway", "prod", "running") == "" || row(d, "shop-web-1", "orbstack") == "" {
			t.Error("no CONTEXT column with two contexts checked")
		}
		if got := readFile(t, f.stateFile()); !strings.Contains(got, "- docker/orbstack\n") || !strings.Contains(got, "- docker/prod\n") {
			t.Errorf("state.yaml is %q", got)
		}

		_, again := startBoxu(t, f, 110, 40, "gateway")
		if !again.Has("shop-web-1") {
			t.Error("the next start does not have the checked contexts")
		}
	})
}

// Esc on the popup changes nothing.
func TestPickContextsCancelled(t *testing.T) {
	f := twoEngines(t.TempDir())
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack]\n")
	_, d := startBoxu(t, f, 110, 40, "shop-web-1")
	d.Press("C", "G", "Space", "Esc")
	d.Advance(time.Second)
	if d.Has("gateway") || row(d, "NAME", "CONTEXT") != "" {
		t.Error("Esc on the contexts popup checked one")
	}
}

// With no context checked, [2] says so and names the key (tdp screen.8).
func TestNoContextChecked(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, f.stateFile(), "contexts: []\n")
	_, d := startBoxu(t, f, 100, 40, "No context is checked")
	if !d.Has("Press [C] to check the contexts to show") || !strings.Contains(d.Screen()[0], "[C]ontext: none") {
		t.Error("[2] or the statusbar does not say that nothing is checked")
	}
}

// Two checked contexts that are the same engine, by the ID it reports, are
// listed once; the Contexts list says which one the other is.
func TestSameEngineListedOnce(t *testing.T) {
	f := shop(t.TempDir())
	f.contexts = append(f.contexts, box.Context{Name: "desktop-linux", Runtime: box.Docker, Address: "unix:///run/desktop.sock"})
	f.engines["docker/desktop-linux"] = f.engines["docker/orbstack"]
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack, docker/desktop-linux]\n")
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	if row(d, "NAME", "CONTEXT") != "" || !strings.HasSuffix(strings.TrimRight(d.Screen()[0], " "), "[C]ontext: orbstack") {
		t.Error("the same engine counts as two contexts")
	}
	if r := row(d, "Containers ", "┃"); !strings.Contains(r, " 3") {
		t.Errorf("the containers are counted twice: %q", r)
	}
	d.Press("G")
	if row(d, "desktop-linux", "same engine as orbstack") == "" {
		t.Error("the Contexts list does not say desktop-linux is orbstack's engine")
	}
}

// A checked context that is not on the machine any more is left out, with a
// Warning; the others go on (tdp E3, a value naming something outside).
func TestCheckedContextGone(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack, docker/colima]\n")
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	if !d.Has("Context colima in state.yaml is gone: unchecked") {
		t.Error("no Warning for the context that is gone")
	}
	if got := readFile(t, f.stateFile()); !strings.Contains(got, "colima") {
		t.Error("state.yaml was written again before the user changed anything")
	}
}

// A context that cannot be connected to: an Error toast says why, [2] shows
// the failure and what to do while no context is connected (tdp panel.15),
// and the Contexts list has its state. boxu tries again by itself; the same
// failure is not told twice, and once it answers the list fills (tdp note.7).
func TestCannotConnect(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		writeFile(t, f.stateFile(), "contexts: [docker/orbstack]\n")
		engine := f.engines["docker/orbstack"]
		engine.set(func(e *fakeEngine) {
			e.err = &box.Problem{State: box.NotRunning, Why: "nothing answers at unix:///run/orbstack.sock", Fix: "Start the engine"}
		})
		_, d := startBoxu(t, f, 120, 40, "Cannot connect to orbstack")
		if !d.Has("orbstack: nothing answers at unix:///run/orbstack.sock") || !d.Has("Start the engine") {
			t.Error("[2] does not show the failure and what to do")
		}
		d.Press("G")
		if row(d, "orbstack", "not running") == "" {
			t.Error("the Contexts list does not have the context's state")
		}
		d.Press("g", "g")
		d.Advance(12 * time.Second) // the toast leaves, boxu tries again twice
		if d.Has("Cannot connect to orbstack") {
			t.Error("the same failure was told again")
		}
		engine.set(func(e *fakeEngine) { e.err = nil })
		d.Advance(6 * time.Second)
		d.Press("j", "j")
		waitFor(t, d, "shop-web-1")
		d.Press("!")
		if !d.Has("orbstack is connected again") {
			t.Error("the App Log does not say the context is connected again")
		}
	})
}

// What the engine holds changes: the lists follow by themselves, the cursor
// staying on the item it was on, the focus where it was (tdp K3).
func TestListsFollowTheEngine(t *testing.T) {
	f := shop(t.TempDir())
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("Tab", "j") // the cursor on shop-db-1
	f.engines["docker/orbstack"].set(func(e *fakeEngine) {
		e.snap.Containers = append(e.snap.Containers, box.Container{ID: "c0", Name: "aaa-new", Image: "x:1", State: "running"})
	})
	d.Advance(4 * time.Second)
	waitFor(t, d, "aaa-new")
	if r := row(d, "Containers ", "┃"); !strings.Contains(r, " 4") {
		t.Errorf("the count did not follow: %q", r)
	}
	d.Press("?")
	if d.Has("go to its list") {
		t.Error("the focus moved by itself")
	}
	d.Press("Esc")
	if !d.Has("3 of 4") && !strings.Contains(strings.Join(d.Styled(), "\n"), "shop-db-1") {
		t.Error("the cursor left shop-db-1")
	}
}

// One checked context of two cannot be connected to: the other's things are
// listed, an Error toast says why once, and [2]'s frame says how many are
// unreachable (tdp panel.1).
func TestOneContextUnreachable(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := twoEngines(t.TempDir())
		f.engines["docker/prod"].set(func(e *fakeEngine) {
			e.err = &box.Problem{State: box.Unreachable, Why: "ssh: connect to host prod: Connection timed out", Fix: "Check the address and the network"}
		})
		writeFile(t, f.stateFile(), "contexts: [docker/orbstack, docker/prod]\n")
		_, d := startBoxu(t, f, 120, 40, "shop-web-1")
		waitFor(t, d, "Cannot connect to prod: ssh: connect to host prod: Connection timed out")
		if !strings.Contains(d.Screen()[2], "1 of 2 contexts unreachable") {
			t.Errorf("[2]'s frame is %q", d.Screen()[2])
		}
		if row(d, "NAME", "CONTEXT") == "" {
			t.Error("no CONTEXT column with two contexts checked")
		}
		f.engines["docker/prod"].set(func(e *fakeEngine) { e.err = nil })
		d.Advance(6 * time.Second)
		waitFor(t, d, "gateway")
		if strings.Contains(d.Screen()[2], "unreachable") {
			t.Error("the frame still says a context is unreachable")
		}
	})
}
