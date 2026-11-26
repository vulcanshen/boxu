package ui

import (
	"bytes"
	"os"
	"strings"
	"testing"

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
		d := tdptest.Start(t, New(), 80, 40)
		d.Press("V")
		d.Advance(5 * 1e9)
		if !d.Has("Every container runtime in one place") || !d.Has("Press any key to close") {
			t.Fatal("no splash")
		}
		d.Press("q")
		if d.Quit() || d.Has("Press any key to close") || !d.Has("KINDS") {
			t.Error("q on the splash did more than close it")
		}
	})
}

// Browse is three panels: [1] KINDS and [2] the list side by side, [3]
// under them across the width; Monitor is the other screen (tdp screen.1,
// screen.3).
func TestBrowseLayout(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		for _, size := range [][2]int{{60, 32}, {80, 40}, {160, 50}} {
			d := tdptest.Start(t, New(), size[0], size[1])
			rows := d.Screen()
			if !strings.Contains(rows[0], "[B]ROWSE") || !strings.Contains(rows[0], "[M]ONITOR") {
				t.Errorf("%v: the chips are %q", size, rows[0])
			}
			top, bottom := -1, -1
			for i, row := range rows {
				if strings.Contains(row, "[1] KINDS") && strings.Contains(row, "[2] CONTAINERS") {
					top = i
				}
				// [3] has tabs: its [N] and its first tab are two parts of the
				// chain, a powerline symbol's width apart (tdp panel.4).
				if strings.Contains(row, "[3]") && strings.Contains(row, "INFO") {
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
// label, its columns' kind and [3]'s tabs change with the kind.
func TestListFollowsKind(t *testing.T) {
	d := tdptest.Start(t, New(), 100, 40)
	if !d.Has("[2] CONTAINERS") || !d.Has("RELATIVES") || !d.Has("LOG") {
		t.Fatal("boxu does not start on Containers")
	}
	d.Press("j")
	if !d.Has("[2] IMAGES") || !d.Has("No images") || d.Has("LOG") {
		t.Error("[2] did not follow [1] to Images")
	}
	d.Press("G")
	if !d.Has("[2] CONTEXTS") || d.Has("RELATIVES") {
		t.Error("[2] did not follow [1] to Contexts")
	}
	d.Press("g")
	d.Press("g")
	if !d.Has("[2] COMPOSE") {
		t.Error("[2] did not follow [1] to Compose")
	}
}

// Enter on a kind sends the focus to its list (tdp K3, the details).
func TestEnterOnKindGoesToList(t *testing.T) {
	d := tdptest.Start(t, New(), 100, 40)
	d.Press("Enter")
	d.Press("?")
	if !d.Has("CONTAINERS") || d.Has("go to its list") {
		t.Error("Enter on a kind did not move the focus to [2]")
	}
}

// B and M switch screens (tdp M4); Monitor says what to do while nothing is
// pinned (tdp screen.8).
func TestScreens(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		d := tdptest.Start(t, New(), 80, 40)
		d.Press("M")
		if !d.Has("Nothing pinned") || d.Has("[1] KINDS") {
			t.Error("M did not show Monitor")
		}
		d.Press("B")
		if !d.Has("[1] KINDS") {
			t.Error("B did not show Browse")
		}
		d.Press("Space")
		d.Press("G")
		d.Press("Enter")
		if !d.Has("[B]rowse") || !d.Has("[M]onitor") || !d.Has("[q]uit") {
			t.Error("the global operation popup leaves out a screen or quit")
		}
	})
}
