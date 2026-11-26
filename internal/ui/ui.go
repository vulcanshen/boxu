// Package ui is boxu's terminal UI, built on terminu-go: the Browse screen
// (kinds, the list of the kind under the cursor, the details of the item
// under that list's cursor) and the Monitor screen.
package ui

import (
	_ "embed"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/store"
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
	w World

	config store.Config
	state  store.State
	// unreadable are the files of boxu's own that could not be read: Start
	// asks to move each aside (tdp E3).
	unreadable []unreadable
	notices    []terminu.Notice // what reading the files has to say at the start

	contexts []box.Context    // the contexts on this machine, as detected
	conns    map[string]*conn // the connections to the checked ones, by key
	trial    map[string]bool  // the contexts a first start checked to see whether they answer
	started  bool             // the contexts have been detected once

	supported [kindCount]bool // the kinds some checked context has
	loading   bool            // a checked context is still connecting or being read
	failed    *conn           // a checked context that is not connected, while none is

	browse, monitor *terminu.Screen

	kinds     *terminu.List            // [1]: the fixed list of kinds
	lists     [kindCount]*terminu.List // [2]'s body, one for each kind
	inside    *terminu.List            // [2]'s body inside a compose project or a pod: its containers
	info      *terminu.Pager           // [3] INFO
	relatives *terminu.List            // [3] RELATIVES
	tab       int                      // the tab of [3] the user last chose
	logErr    string                   // why the log [3] follows cannot be read
	logPager  *terminu.Pager           // [3] LOG

	items    map[string]item // what each row of [2] stands for, by the row's ID
	drill    *drill          // the group [2] is inside of
	steps    []step          // where the jumps from the relatives came from
	infoText string          // what INFO shows now
	logOf    string          // the row whose log is followed
	logGen   int
	logStop  func()
	queued   []tea.Cmd // commands for the running handler to return
	working  []string  // what boxu is doing in the background now, the newest last

	manual []box.Context // the contexts the user added by hand
	pins   []store.Pin   // the containers pinned to the Monitor, in their order
	grid   *grid         // the Monitor's content

	pKinds, pList, pDetail *terminu.Panel
	pMonitor               *terminu.Panel

	kind kind // the kind under [1]'s cursor
}

type unreadable struct {
	path string
	err  error
}

// New makes boxu, all but Run.
func New() *terminu.App { return newBoxu(realWorld()).a }

func newBoxu(w World) *boxu {
	b := &boxu{a: terminu.New("boxu"), w: w, conns: map[string]*conn{}}
	b.grid = &grid{b: b}
	b.a.Splash = splash()
	b.a.QuitDesc = "leave boxu"
	b.readFiles()
	b.a.InputTabWidth = b.config.InputTabWidth
	b.a.Lines = b.state.Lines
	b.a.OnLines = b.linesMoved
	b.a.Start = b.start
	b.a.OnMsg = b.onMsg
	b.a.Status = b.status
	b.a.Global = []terminu.Action{
		{Key: "C", Label: "Context", Desc: "check which contexts to show", Scope: terminu.GlobalScope, Do: b.pickContexts},
		{Key: "z", Label: "Zoom", Desc: "the focused panel alone, or all of them again", Scope: terminu.GlobalScope, Do: b.zoom},
	}

	b.kinds = &terminu.List{
		Columns: []terminu.Column{{Title: "Kind"}, {Title: "Count", Number: true}},
		OnMove:  b.kindMoved,
	}
	for k := range kindCount {
		d := kindDefs[k]
		b.lists[k] = &terminu.List{Columns: d.columns, Filterable: true, EmptyFact: d.empty, OnMove: b.itemMoved}
	}
	b.inside = &terminu.List{Columns: kindDefs[kindContainers].columns, Filterable: true, EmptyFact: "No containers", OnMove: b.itemMoved}
	b.info = &terminu.Pager{}
	b.logPager = &terminu.Pager{Follow: true}
	b.relatives = &terminu.List{Columns: []terminu.Column{{Title: "Name", Shrink: true}, {Title: "Detail", Shrink: true, Drop: 1}},
		EmptyFact: "No relatives"}

	onRelatives := func() bool { return b.detailTab() != tabRelatives }
	b.pDetail = &terminu.Panel{MinWidth: 30, MinHeight: 5, OnEsc: b.back, EscDesc: "back to where you came from",
		OnTab: func(int) tea.Cmd { b.tab = b.detailTab(); b.showDetail(); return b.flush(nil) },
		Actions: []terminu.Action{
			{Key: "Enter", Label: "View", Desc: "these lines, to scroll, search and copy", Scope: terminu.PanelScope, Hint: "view",
				Hidden: func() bool { _, _, ok := b.currentItem(); return !ok || !onRelatives() }, Do: b.view},
			{Key: "Enter", Label: "Go to", Desc: "this one, in its own list", Scope: terminu.ItemScope, Hint: "go to",
				Hidden: onRelatives, Clear: true, Do: b.jump},
		}}
	b.pList = &terminu.Panel{MinWidth: 30, MinHeight: 5, Details: b.pDetail, OnEsc: b.leave,
		Actions: append([]terminu.Action{{Key: "Enter", Label: "Open", Desc: "go into it, or to its details", Scope: terminu.ItemScope,
			Hint: "open", Clear: true, ToDetails: func() bool { return !b.drillable() }, Do: b.open}}, append(b.listActions(), b.contextActions()...)...),
		// Why the actions of an item the kubelet manages are off (tdp panel.18).
		Note: func() []string {
			if it, _, ok := b.currentItem(); ok && locked(it) && it.kind != kindContexts {
				return []string{lockedNote}
			}
			return nil
		}}
	b.pKinds = &terminu.Panel{Label: "Kinds", Body: b.kinds, MinWidth: 12, MinHeight: 5, Details: b.pList,
		Actions: []terminu.Action{{Key: "Enter", Label: "Open", Desc: "go to its list", Scope: terminu.ItemScope,
			Hint: "open", ToDetails: func() bool { return true }, Do: func() tea.Cmd { return nil }}}}
	b.browse = b.a.AddScreen(&terminu.Screen{Name: "Browse", Key: "B", Desc: "everything, kind by kind",
		Panels: []*terminu.Panel{b.pKinds, b.pList, b.pDetail}, Layout: browseLayout, NarrowBelow: 60})

	b.pMonitor = &terminu.Panel{Label: "Pins", Body: b.grid, Stream: true, Actions: b.monitorActions(),
		// The one panel of its screen: the digits are its pages (the user's
		// decision of 2026-11-26).
		Digits: &terminu.Digits{Count: b.grid.pages, Hint: "page", Desc: "go to page N",
			Do: func(n int) tea.Cmd { b.grid.turn(n - 1); return nil }}}
	b.monitor = b.a.AddScreen(&terminu.Screen{Name: "Monitor", Key: "M", Desc: "the logs of pinned containers",
		Panels: []*terminu.Panel{b.pMonitor}})

	b.lists[kindContexts].Flags = true
	b.kind = kindContainers
	b.rebuild()
	b.kinds.Select(kindDefs[kindContainers].name)
	return b
}

// readFiles reads boxu's own files (tdp E3). One that cannot be read is
// kept for Start to ask about; a value that does not fit is replaced by its
// default in the file, the file as it was kept aside.
func (b *boxu) readFiles() {
	b.unreadable, b.notices = nil, nil
	path := b.w.Dirs.ConfigFile()
	config, found, err := store.ReadConfig(path)
	if err != nil {
		b.unreadable = append(b.unreadable, unreadable{path, err})
	}
	b.config = config
	if len(found.Misfits) > 0 {
		copied, err := terminu.KeepAside(path)
		if err == nil {
			err = store.RepairConfig(path, found.Misfits)
		}
		if err != nil {
			// No copy, so the file stays as it is: the defaults are for
			// this run only.
			b.notices = append(b.notices, terminu.Notice{Kind: terminu.Error, Text: err.Error()})
			copied = ""
		}
		b.notices = append(b.notices, terminu.MisfitNotice(path, copied, found.Misfits...))
	}
	for _, key := range found.NotRead {
		// A key boxu does not read stays in the file, told in the App Log
		// at every start (tdp E3).
		b.a.Log(terminu.Info, "Not read: "+key+" in "+tilde(path)+"; delete it if you don't need it")
	}
	path = b.w.Dirs.StateFile()
	state, err := store.ReadState(path)
	if err != nil {
		b.unreadable = append(b.unreadable, unreadable{path, err})
	}
	if state.PerPage < 0 || state.PerPage > maxPerPage {
		// A value that does not fit (tdp E3): the file as it was is kept
		// aside, the value taken out, 4 used.
		was := state.PerPage
		state.PerPage = 0
		copied, err := terminu.KeepAside(path)
		if err == nil {
			err = store.WriteState(path, state)
		}
		if err != nil {
			b.notices = append(b.notices, terminu.Notice{Kind: terminu.Error, Text: err.Error()})
			copied = ""
		}
		b.notices = append(b.notices, terminu.MisfitNotice(path, copied, terminu.Misfit{Key: "monitor_per_page", Was: strconv.Itoa(was), Now: "4"}))
	}
	b.state = state

	// The contexts added by hand: an entry that does not fit is taken out
	// of the file, the file as it was kept aside.
	path = b.w.Dirs.ContextsFile()
	manual, wrong, err := store.ReadContexts(path)
	if err != nil {
		b.unreadable = append(b.unreadable, unreadable{path, err})
	}
	b.manual = manual
	if len(wrong) > 0 {
		copied, err := terminu.KeepAside(path)
		if err == nil {
			err = store.WriteContexts(path, manual)
		}
		if err != nil {
			b.notices = append(b.notices, terminu.Notice{Kind: terminu.Error, Text: err.Error()})
			copied = ""
		}
		b.notices = append(b.notices, terminu.MisfitNotice(path, copied, wrong...))
	}

	// The pins: an entry that does not fit (no name, there twice) is taken
	// out of the file, the file as it was kept aside.
	path = b.w.Dirs.PinsFile()
	pins, misfits, err := store.ReadPins(path)
	if err != nil {
		b.unreadable = append(b.unreadable, unreadable{path, err})
	}
	b.pins = pins
	if len(misfits) > 0 {
		copied, err := terminu.KeepAside(path)
		if err == nil {
			err = store.WritePins(path, pins)
		}
		if err != nil {
			b.notices = append(b.notices, terminu.Notice{Kind: terminu.Error, Text: err.Error()})
			copied = ""
		}
		b.notices = append(b.notices, terminu.MisfitNotice(path, copied, misfits...))
	}
}

// start runs as the program starts: it asks about each file that could not
// be read, tells what reading the others found, and finds the contexts.
func (b *boxu) start() tea.Cmd {
	if len(b.unreadable) > 0 {
		u := b.unreadable[0]
		return b.a.MoveAside(u.path, u.err, func() tea.Cmd {
			// Moved aside: read again, as on a first start.
			b.readFiles()
			b.a.InputTabWidth = b.config.InputTabWidth
			b.a.Lines = b.state.Lines
			return b.start()
		})
	}
	notices := b.notices
	b.notices = nil
	return tea.Batch(b.a.Notify(notices...), b.detect())
}

// linesMoved keeps where the user moved the lines between panels in
// state.yaml (tdp screen.9).
func (b *boxu) linesMoved(l terminu.Lines) tea.Cmd {
	b.state.Lines = l
	if err := store.WriteState(b.w.Dirs.StateFile(), b.state); err != nil {
		return b.a.Toast(terminu.Error, "state.yaml could not be written: "+err.Error())
	}
	return nil
}

// tilde is path with the home directory as ~.
func tilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(os.PathSeparator)) {
		return "~" + path[len(home):]
	}
	return path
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
		if kindDefs[k].name == r.ID && k != b.kind {
			b.drill = nil
			b.showKind(k)
			b.showDetail()
			if k == kindContexts && b.started {
				return b.flush(b.detect()) // coming to Contexts looks for them again
			}
			return b.flush(nil)
		}
	}
	return nil
}

// showKind makes [2] the list of kind k and [3] the details of its items.
func (b *boxu) showKind(k kind) {
	d := kindDefs[k]
	b.kind = k
	b.pList.Label = d.name
	b.pList.Body = b.shown()

	// What [2] says while it has nothing to show (tdp screen.8, panel.15).
	list := b.lists[k]
	list.EmptyFact, list.EmptyHint = d.empty, ""
	b.pList.Loading, b.pList.LoadingText, b.pList.Fail = false, "", nil
	switch {
	case k == kindContexts:
	case !b.started:
		b.pList.Loading, b.pList.LoadingText = true, "looking for contexts…"
	case len(b.state.Contexts) == 0:
		list.EmptyFact, list.EmptyHint = "No context is checked", "Press [C] to check the contexts to show"
	case !b.supported[k]:
		list.EmptyFact, list.EmptyHint = unsupported[k], "Press [C] to check other contexts"
	case b.loading:
		b.pList.Loading, b.pList.LoadingText = true, "loading "+strings.ToLower(d.name)+"…"
	case b.failed != nil:
		b.pList.Fail = &terminu.Failure{Fact: b.failed.ctx.Name + ": " + b.failed.problem.Why, Hint: b.failed.problem.Fix}
	}
}

func splash() terminu.Splash {
	s, err := terminu.NewSplash(icon, "boxu", version.Display(), "Every container runtime in one place")
	if err != nil {
		panic(err) // the embedded icon is broken: a mistake in the program
	}
	return s
}
