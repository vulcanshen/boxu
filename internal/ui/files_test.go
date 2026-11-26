package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vulcanshen/terminu-go/tdptest"
)

// state.yaml that cannot be read: boxu asks to move it aside before anything
// else (tdp E3). Enter moves it to .bak and starts as a first start.
func TestStateCannotBeRead(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		writeFile(t, f.stateFile(), "contexts: [docker/orbstack\n")
		_, d := startBoxu(t, f, 100, 40, "MOVE ASIDE")
		if !d.Has("state.yaml can't be read") || !d.Has("Move it to state.yaml.bak and start fresh?") {
			t.Fatal("no question about state.yaml")
		}
		if d.Has("shop-web-1") {
			t.Error("boxu went on before the answer")
		}
		d.Press("Enter")
		waitFor(t, d, "shop-web-1")
		if got := readFile(t, f.stateFile()+".bak"); got != "contexts: [docker/orbstack\n" {
			t.Errorf("state.yaml.bak is %q", got)
		}
		if _, err := os.Stat(f.stateFile()); !errors.Is(err, os.ErrNotExist) {
			t.Error("state.yaml is still there")
		}
	})
}

// Esc on that question leaves boxu, the file as it was.
func TestStateCannotBeReadQuit(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, f.stateFile(), "contexts: [docker/orbstack\n")
	_, d := startBoxu(t, f, 100, 40, "MOVE ASIDE")
	d.Press("Esc")
	if !d.Quit() {
		t.Error("Esc on MOVE ASIDE did not leave")
	}
	if got := readFile(t, f.stateFile()); got != "contexts: [docker/orbstack\n" {
		t.Error("state.yaml was touched")
	}
}

// config.yaml with a value boxu cannot use: the file is kept aside, written
// again with the default, and a Warning says so; a key boxu does not read
// stays, told in the App Log (tdp E3).
func TestConfigValueDoesNotFit(t *testing.T) {
	f := shop(t.TempDir())
	path := filepath.Join(f.dir, "config", "config.yaml")
	writeFile(t, path, "input_tab_width: wide\nrefesh: 5\n")
	b, d := startBoxu(t, f, 120, 40, "did not fit")
	if b.a.InputTabWidth != 4 {
		t.Errorf("input_tab_width is %d, want the default 4", b.a.InputTabWidth)
	}
	if got := readFile(t, path+".bak"); got != "input_tab_width: wide\nrefesh: 5\n" {
		t.Errorf("config.yaml.bak is %q", got)
	}
	if got := readFile(t, path); !strings.Contains(got, "input_tab_width: 4") || !strings.Contains(got, "refesh: 5") {
		t.Errorf("config.yaml is %q", got)
	}
	d.Press("!")
	// The path is as long as the temp directory's: the entry folds where it
	// will, so its words are looked for with the folds taken out.
	log := strings.Join(strings.FieldsFunc(strings.Join(d.Screen(), " "), func(r rune) bool { return r == ' ' || r >= 0x2500 && r <= 0x257F }), " ")
	if !strings.Contains(log, "Not read: refesh in") || !strings.Contains(log, "delete it if you don't need it") || !strings.Contains(log, "input_tab_width") {
		t.Error("the App Log does not have the key that is not read, or the value that did not fit")
	}
}

// config.yaml sets input_tab_width.
func TestConfigTabWidth(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, filepath.Join(f.dir, "config", "config.yaml"), "input_tab_width: 8\n")
	b, _ := startBoxu(t, f, 120, 40, "shop-web-1")
	if b.a.InputTabWidth != 8 {
		t.Errorf("input_tab_width is %d, want 8", b.a.InputTabWidth)
	}
}

// Moving a line between panels keeps where it is in state.yaml, and the next
// start has it there; = puts it back (tdp screen.9).
func TestLinesKept(t *testing.T) {
	f := shop(t.TempDir())
	_, d := startBoxu(t, f, 100, 40, "shop-web-1")
	before := strings.Index(d.Screen()[2], "[2]")
	d.Press(">")
	after := strings.Index(d.Screen()[2], "[2]")
	if after <= before {
		t.Fatalf("> did not make [1] wider: [2] at %d, then %d", before, after)
	}
	if got := readFile(t, f.stateFile()); !strings.Contains(got, "lines:") || !strings.Contains(got, "docker/orbstack") {
		t.Errorf("state.yaml is %q", got)
	}
	_, again := startBoxu(t, f, 100, 40, "shop-web-1")
	if got := strings.Index(again.Screen()[2], "[2]"); got != after {
		t.Errorf("the next start has [2] at %d, want %d", got, after)
	}
	again.Press("=")
	if got := strings.Index(again.Screen()[2], "[2]"); got != before {
		t.Errorf("= left [2] at %d, want %d", got, before)
	}
}
