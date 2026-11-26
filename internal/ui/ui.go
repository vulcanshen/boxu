// Package ui is boxu's terminal UI, built on terminu-go: the Browse screen
// (kinds, the list of the kind under the cursor, the details of the item
// under that list's cursor) and the Monitor screen.
package ui

import (
	_ "embed"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/version"
	terminu "github.com/vulcanshen/terminu-go"
)

// icon is the family mark the splash draws (tdp S5): a copy of
// docs/icon.svg, which go:embed can't reach from here (a test holds the two
// to the same bytes, tdp E6).
//
//go:embed icon.svg
var icon []byte

// boxu is the app: the lib's App and what its panels show.
type boxu struct {
	a *terminu.App

	browse, monitor *terminu.Screen

	kinds  *terminu.List             // [1]: the fixed list of kinds
	lists  [kindCount]*terminu.List  // [2]'s body, one for each kind
	detail [kindCount]*terminu.Pager // [3]'s body, one for each kind

	pKinds, pList, pDetail *terminu.Panel
	pMonitor               *terminu.Panel

	kind kind // the kind under [1]'s cursor
}

// New makes boxu, all but Run.
func New() *terminu.App { return newBoxu().a }

func newBoxu() *boxu {
	b := &boxu{a: terminu.New("boxu")}
	b.a.Splash = splash()
	b.a.QuitDesc = "leave boxu"

	b.kinds = &terminu.List{
		Columns: []terminu.Column{{Title: "Kind"}, {Title: "Count", Number: true}},
		OnMove:  b.kindMoved,
	}
	for k := range kindCount {
		d := kindDefs[k]
		b.lists[k] = &terminu.List{Columns: d.columns, Filterable: true, EmptyFact: d.empty,
			EmptyHint: "Press [Space] to see what you can do here"}
		b.detail[k] = &terminu.Pager{EmptyFact: "Nothing to show", EmptyHint: "Move to " + d.article + " in [2]"}
	}

	b.pDetail = &terminu.Panel{MinWidth: 30, MinHeight: 5}
	b.pList = &terminu.Panel{MinWidth: 30, MinHeight: 5, Details: b.pDetail}
	b.pKinds = &terminu.Panel{Label: "Kinds", Body: b.kinds, MinWidth: 12, MinHeight: 5, Details: b.pList,
		Actions: []terminu.Action{{Key: "Enter", Label: "Open", Desc: "go to its list", Scope: terminu.ItemScope,
			Hint: "open", ToDetails: func() bool { return true }, Do: func() tea.Cmd { return nil }}}}
	b.browse = b.a.AddScreen(&terminu.Screen{Name: "Browse", Key: "B", Desc: "everything, kind by kind",
		Panels: []*terminu.Panel{b.pKinds, b.pList, b.pDetail}, Layout: browseLayout, NarrowBelow: 60})

	b.pMonitor = &terminu.Panel{Label: "Logs", Body: &terminu.Pager{EmptyFact: "Nothing pinned",
		EmptyHint: "Press [B] for Browse, then pin a container to follow its log here"}}
	b.monitor = b.a.AddScreen(&terminu.Screen{Name: "Monitor", Key: "M", Desc: "the logs of pinned containers",
		Panels: []*terminu.Panel{b.pMonitor}})

	b.setKindRows()
	b.showKind(kindContainers)
	b.kinds.Select(kindDefs[kindContainers].name)
	return b
}

// kindsWidth is [1]'s width in the default layout: the longest kind
// ("Containers" after its icon), two cells and the COUNT header, the frame,
// the margin and the cursor's arrow.
const kindsWidth = 23

// browseLayout is Browse's default layout: [1] KINDS and [2] the list side
// by side on top, [3] across the bottom, 4:6 (tdp L1: how a screen is laid
// out is the app's; the user moves the lines, tdp screen.9).
func browseLayout(w, h int) []terminu.Rect {
	top := max(h*4/10, 5)
	return []terminu.Rect{
		{X: 0, Y: 0, W: kindsWidth, H: top},
		{X: kindsWidth, Y: 0, W: w - kindsWidth, H: top},
		{X: 0, Y: top, W: w, H: h - top},
	}
}

// kindMoved runs as [1]'s cursor comes to another kind: [2] shows that kind
// in the same frame (tdp panel.13).
func (b *boxu) kindMoved(r terminu.Row) tea.Cmd {
	for k := range kindCount {
		if kindDefs[k].name == r.ID {
			b.showKind(k)
		}
	}
	return nil
}

// showKind makes [2] the list of kind k and [3] the details of its items.
func (b *boxu) showKind(k kind) {
	d := kindDefs[k]
	b.kind = k
	b.pList.Label = d.name
	b.pList.Body = b.lists[k]
	b.pDetail.Label = "Info"
	b.pDetail.Tabs = d.tabs
	b.pDetail.Tab = min(b.pDetail.Tab, len(d.tabs))
	b.pDetail.Body = b.detail[k]
}

// setKindRows writes [1]'s rows: every kind, always (the list is fixed), its
// icon before its name and how many there are after it.
func (b *boxu) setKindRows() {
	rows := make([]terminu.Row, 0, kindCount)
	for k := range kindCount {
		d := kindDefs[k]
		rows = append(rows, terminu.Row{ID: d.name, Cells: []string{d.glyph + " " + d.name, ""}})
	}
	b.kinds.SetRows(rows)
}

func splash() terminu.Splash {
	s, err := terminu.NewSplash(icon, "boxu", version.Display(), "Every container runtime in one place")
	if err != nil {
		panic(err) // the embedded icon is broken: a mistake in the program
	}
	return s
}
