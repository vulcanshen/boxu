package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/store"
	terminu "github.com/vulcanshen/terminu-go"
)

const (
	maxPerPage = 4    // the cells of a page at most: more would fold every log line
	cellKeep   = 2000 // the lines of a log a cell keeps
)

// cell is one log of the Monitor: a pinned container that is running.
type cell struct {
	pin   store.Pin
	c     *conn
	ct    box.Container
	lines []string
	gen   int // messages of a log followed before are dropped
	stop  func()
	done  bool // its log ended: followed again when the container is still there
}

// grid is the Monitor's content (tdp panel.16, content of the app's own):
// the logs of the pinned containers that run, four to a page, each in a frame
// with the container's name. The user decided (2026-11-26) that it goes by
// idea.md where tdp K1, K2 and K12 say otherwise: the cells have no [N],
// h|j|k|l move among them and turn the page at its edge.
type grid struct {
	b     *boxu
	cells []*cell
	focus int  // the cell with the focus, among cells
	zoom  bool // only the focused cell is drawn
	held  bool // the focused cell is held by the Dragging mode

	before  []store.Pin // the pins as they were when the Dragging mode took one
	viewer  *terminu.Viewer
	viewing store.Pin
}

type monLogMsg struct {
	pin   store.Pin
	gen   int
	lines []string
	ch    <-chan string
	done  bool
}

// current is the cell with the focus, nil when there is none.
func (g *grid) current() *cell {
	if g.focus < 0 || g.focus >= len(g.cells) {
		return nil
	}
	return g.cells[g.focus]
}

// per is how many cells a page shows: what the user chose, 4 until then.
func (g *grid) per() int {
	if n := g.b.state.PerPage; n >= 1 && n <= maxPerPage {
		return n
	}
	return maxPerPage
}

func (g *grid) pages() int { return (len(g.cells) + g.per() - 1) / g.per() }

// sync makes the cells the pins whose container runs now, in the pins'
// order: a container that ended leaves its cell and the next ones move up; one
// that runs again under the same name is back where its pin is. The focus
// stays on the cell it was on.
func (g *grid) sync() {
	var focused store.Pin
	if cur := g.current(); cur != nil {
		focused = cur.pin
	}
	old := map[store.Pin]*cell{}
	for _, cl := range g.cells {
		old[cl.pin] = cl
	}
	var cells []*cell
	for _, p := range g.b.pins {
		c := g.b.conns[p.Context]
		if c == nil || !c.listed() {
			continue
		}
		for _, ct := range c.snap.Containers {
			if ct.Name != p.Name || !ct.Running() {
				continue
			}
			cl := old[p]
			delete(old, p)
			if cl == nil || cl.ct.ID != ct.ID || cl.done || cl.c != c {
				// New here, made again, or its log ended: follow it afresh.
				lines := []string(nil)
				if cl != nil {
					cl.end()
					if cl.ct.ID == ct.ID {
						lines = cl.lines
					}
				}
				cl = &cell{pin: p, lines: lines}
				g.b.queue(g.follow(cl, c.engine, ct.ID, len(lines) == 0))
			}
			cl.c, cl.ct = c, ct
			cells = append(cells, cl)
			break
		}
	}
	for _, cl := range old {
		cl.end()
	}
	g.cells = cells
	g.focus = min(g.focus, max(len(cells)-1, 0))
	for i, cl := range cells {
		if cl.pin == focused {
			g.focus = i
		}
	}
	if len(cells) == 0 {
		g.zoom = false
	}
}

func (cl *cell) end() {
	if cl.stop != nil {
		cl.stop()
		cl.stop = nil
	}
	cl.gen++
}

// follow starts following the cell's log.
func (g *grid) follow(cl *cell, engine box.Engine, id string, tail bool) tea.Cmd {
	if engine == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cl.stop = cancel
	n := 0
	if tail {
		n = logTail
	}
	return waitMonLog(cl.pin, cl.gen, streamLog(ctx, engine, id, n))
}

func waitMonLog(pin store.Pin, gen int, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		msg := waitLog(gen, ch)().(logMsg)
		for i, line := range msg.lines {
			if strings.HasPrefix(line, logFailed) { // a cell is not a panel: it says it where the log would be
				msg.lines[i] = "\x1b[38;2;243;139;168mCannot read the log: " + strings.TrimPrefix(line, logFailed) + "\x1b[39m"
			}
		}
		return monLogMsg{pin: pin, gen: gen, lines: msg.lines, ch: msg.ch, done: msg.done}
	}
}

func (g *grid) gotLog(msg monLogMsg) tea.Cmd {
	for _, cl := range g.cells {
		if cl.pin != msg.pin || cl.gen != msg.gen {
			continue
		}
		if len(msg.lines) > 0 {
			cl.lines = append(cl.lines, msg.lines...)
			if len(cl.lines) > cellKeep {
				cl.lines = append([]string(nil), cl.lines[len(cl.lines)-cellKeep*4/5:]...)
			}
			if g.viewer != nil && g.viewing == cl.pin {
				// The log open in a viewer goes on there too (tdp note.9).
				g.b.queue(g.b.a.ReadAgain(g.viewer, append([]string(nil), cl.lines...)))
			}
		}
		if msg.done {
			cl.done = true
			return nil
		}
		return waitMonLog(msg.pin, msg.gen, msg.ch)
	}
	return nil
}

// title is the name on a cell's frame: the container's, after its
// context's when more than one is checked.
func (g *grid) title(cl *cell) string {
	if len(g.b.checkedConns()) > 1 {
		return cl.c.ctx.Name + "/" + cl.pin.Name
	}
	return cl.pin.Name
}

// Draw draws the page the focused cell is on: one cell fills it, two are
// side by side, three are two over one, four are two by two.
func (g *grid) Draw(w, h int, focused bool) []string {
	if len(g.cells) == 0 && len(g.b.pins) > 0 {
		return terminu.EmptyState(w, h, "No pinned container is running", "Press [B] for Browse to start one, or [P] to unpin them all")
	}
	if len(g.cells) == 0 {
		return terminu.EmptyState(w, h, "Nothing pinned", "Press [B] for Browse, then [p] on a container to pin it here")
	}
	if g.zoom {
		return g.block(g.cells[g.focus], w, h, focused)
	}
	first := g.focus / g.per() * g.per()
	page := g.cells[first:min(first+g.per(), len(g.cells))]
	bands := [][]*cell{page}
	if len(page) > 2 {
		bands = [][]*cell{page[:2], page[2:]}
	}
	var out []string
	top := h / len(bands)
	for i, band := range bands {
		bh := top
		if i == len(bands)-1 {
			bh = h - top*i
		}
		blocks := make([][]string, len(band))
		left := w / len(band)
		for j, cl := range band {
			bw := left
			if j == len(band)-1 {
				bw = w - left*j
			}
			blocks[j] = g.block(cl, bw, bh, focused && cl == g.cells[g.focus])
		}
		for row := range bh {
			var line strings.Builder
			for _, b := range blocks {
				line.WriteString(b[row])
			}
			out = append(out, line.String())
		}
	}
	return out
}

// block is one cell, w × h: a frame with the container's name, the end of
// its log inside. The cell with the focus has the thick Blue frame of a
// focused panel, the others the thin one (tdp L5: not by colour alone); held
// by the Dragging mode it is the mode's Yellow.
func (g *grid) block(cl *cell, w, h int, lit bool) []string {
	if w < 4 || h < 3 {
		out := make([]string, h)
		for i := range out {
			out[i] = strings.Repeat(" ", w)
		}
		return out
	}
	line, name := terminu.Fg(terminu.Surface2), terminu.Fg(terminu.Surface2)
	tl, tr, bl, br, hz, vt := "┌", "┐", "└", "┘", "─", "│"
	if lit {
		color := terminu.Blue
		if g.held {
			color = terminu.Yellow
		}
		line, name = terminu.Fg(color), terminu.Fg(color).Bolded()
		tl, tr, bl, br, hz, vt = "┏", "┓", "┗", "┛", "━", "┃"
	}
	title := terminu.Truncate(" "+terminu.Escape(g.title(cl))+" ", w-3)
	out := make([]string, 0, h)
	out = append(out, line.Render(tl)+name.Render(title)+line.Render(strings.Repeat(hz, max(w-2-terminu.Width(title), 0))+tr))
	rows := terminu.Reading(cl.lines[max(len(cl.lines)-(h-2), 0):]...)
	rows = rows[max(len(rows)-(h-2), 0):]
	for i := range h - 2 {
		text := ""
		if i < len(rows) {
			text = rows[i]
		}
		out = append(out, line.Render(vt)+terminu.Fit(text, w-2)+"\x1b[0m"+line.Render(vt))
	}
	return append(out, line.Render(bl+strings.Repeat(hz, w-2)+br))
}

// Key takes the movement keys: h|l and j|k go to the cell that way; past
// the page's right edge l turns to the next page, past its left edge h to the
// one before, the last page going round to the first.
func (g *grid) Key(key string, _ tea.KeyMsg) (bool, tea.Cmd) {
	if len(g.cells) == 0 {
		return false, nil
	}
	switch key {
	case "l", "→":
		g.step(1, 0)
	case "h", "←":
		g.step(-1, 0)
	case "j", "↓":
		g.step(0, 1)
	case "k", "↑":
		g.step(0, -1)
	case "d", "PgDn":
		g.turn(g.focus/g.per() + 1)
	case "u", "PgUp":
		g.turn(g.focus/g.per() - 1)
	case "gg":
		g.turn(0)
	case "G":
		g.turn(g.pages() - 1)
	default:
		return false, nil
	}
	return true, nil
}

// turn goes to a page, the first cell of it: the pages are what the panel
// scrolls by (the user's decision of 2026-11-26). Past the first or the last
// page it stays there. The digits come here too (Panel.Digits).
func (g *grid) turn(page int) {
	if page = max(min(page, g.pages()-1), 0); page != g.focus/g.per() {
		g.focus = page * g.per()
	}
}

// step moves the focus a cell: across (dx) or down (dy).
func (g *grid) step(dx, dy int) {
	g.focus = g.next(g.focus, dx, dy)
}

// next is the cell a step from cell i.
func (g *grid) next(i, dx, dy int) int {
	total := len(g.cells)
	if g.zoom {
		return (i + dx + dy + total) % total // one cell in sight: the next one, the one before
	}
	first := i / g.per() * g.per()
	n := min(g.per(), total-first)
	at := i - first
	col, row := at%2, at/2
	wide := n == 3 && at == 2 // the one cell of the second row
	switch {
	case dx > 0 && col == 0 && !wide && at+1 < n:
		return i + 1
	case dx > 0:
		return (first + g.per()) % (g.pages() * g.per())
	case dx < 0 && col == 1:
		return i - 1
	case dx < 0:
		before := (first - g.per() + g.pages()*g.per()) % (g.pages() * g.per())
		return min(before+g.per(), total) - 1
	case dy > 0 && row == 0 && at+2 < n:
		return i + 2
	case dy > 0 && row == 0 && n == 3:
		return first + 2
	case dy < 0 && row == 1:
		return i - 2
	}
	return i
}

func (g *grid) HasItem() bool { return len(g.cells) > 0 }

// Scroll is the page of the pages while there is more than one: "2 of 3".
func (g *grid) Scroll() string {
	if g.pages() < 2 {
		return ""
	}
	return fmt.Sprintf("%d of %d", g.focus/g.per()+1, g.pages())
}

func (g *grid) MoveKeys() []terminu.KeyRow {
	if len(g.cells) < 2 {
		return nil
	}
	rows := []terminu.KeyRow{
		{Key: "h|l", Desc: "the log on the left, on the right; past the edge, the page before, after"},
		{Key: "j|k", Desc: "the log below, above"},
	}
	if g.pages() > 1 { // one page: no page to turn to, no row (tdp M6)
		rows = append(rows,
			terminu.KeyRow{Key: "u|d", Desc: "the page before, after"},
			terminu.KeyRow{Key: "gg|G", Desc: "the first page, the last"})
	}
	return rows
}

// reorder moves cell i to place j among the cells and keeps the pins so:
// the pins that are not on the screen stay where they are among the others.
func (g *grid) reorder(i, j int) {
	order := make([]store.Pin, len(g.cells))
	for k, cl := range g.cells {
		order[k] = cl.pin
	}
	moved := order[i]
	order = append(order[:i], order[i+1:]...)
	order = append(order[:j], append([]store.Pin{moved}, order[j:]...)...)
	shown := map[store.Pin]bool{}
	for _, p := range order {
		shown[p] = true
	}
	pins := append([]store.Pin(nil), g.b.pins...)
	k := 0
	for at, p := range pins {
		if shown[p] {
			pins[at] = order[k]
			k++
		}
	}
	g.b.pins = pins
}

// savePins writes the pins; an Error toast says when it cannot.
func (b *boxu) savePins() tea.Cmd {
	if err := store.WritePins(b.w.Dirs.PinsFile(), b.pins); err != nil {
		return b.a.Toast(terminu.Error, "pins.yaml could not be written: "+err.Error())
	}
	return nil
}

func (b *boxu) pinned(p store.Pin) bool {
	for _, have := range b.pins {
		if have == p {
			return true
		}
	}
	return false
}

// pin is [p]in to monitor on a container, and Pin all on a compose project
// or a pod: its running containers.
func (b *boxu) pin() tea.Cmd {
	it, _, ok := b.currentItem()
	if !ok || it.c == nil {
		return nil
	}
	var names []string
	switch it.kind {
	case kindContainers:
		names = []string{it.name}
	case kindCompose, kindPods:
		for _, ct := range it.c.snap.Containers {
			if ct.Running() && (it.kind == kindCompose && ct.Project == it.name || it.kind == kindPods && ct.Pod == it.name) {
				names = append(names, ct.Name)
			}
		}
	}
	if len(names) == 0 {
		return b.a.Toast(terminu.Info, "Nothing to pin: no container of "+it.name+" is running")
	}
	added := 0
	for _, name := range names {
		if p := (store.Pin{Context: it.c.ctx.Key(), Name: name}); !b.pinned(p) {
			b.pins = append(b.pins, p)
			added++
		}
	}
	if added == 0 {
		return b.a.Toast(terminu.Info, "Nothing new to pin: "+it.name+" is on the Monitor already")
	}
	if cmd := b.savePins(); cmd != nil {
		return cmd
	}
	b.grid.sync()
	text := "Pinned " + it.name + " to the Monitor"
	if it.kind != kindContainers {
		text = fmt.Sprintf("Pinned %s of %s to the Monitor", plural(added, "container"), it.name)
	}
	return b.flush(b.a.Toast(terminu.Success, text))
}

// monitorActions are the actions of the Monitor's panel.
func (b *boxu) monitorActions() []terminu.Action {
	g := b.grid
	none := func() bool { return g.current() == nil }
	return []terminu.Action{
		{Key: "Enter", Label: "View", Desc: "this log, to scroll, search and copy", Scope: terminu.ItemScope, Hint: "view", Do: func() tea.Cmd {
			cl := g.current()
			if cl == nil {
				return nil
			}
			g.viewer = &terminu.Viewer{Title: "Log", Subject: g.title(cl), Lines: append([]string(nil), cl.lines...)}
			g.viewing = cl.pin
			cmd := b.a.Viewer(g.viewer)
			g.viewer.ScrollTo(len(cl.lines) - 1)
			return cmd
		}},
		{Key: "z", Label: "Zoom", Desc: "this log alone, or the page again", Scope: terminu.ItemScope, Hint: "zoom", Do: func() tea.Cmd {
			g.zoom = !g.zoom
			return nil
		}},
		{Key: "m", Label: "Move to start", Desc: "the first place of the first page", Scope: terminu.ItemScope,
			Disabled: func() bool { return g.focus == 0 || none() }, Do: func() tea.Cmd {
				name := g.title(g.current())
				g.reorder(g.focus, 0)
				if cmd := b.savePins(); cmd != nil {
					return cmd
				}
				at := g.focus // the focus stays in its place, for the next one to send
				g.sync()
				g.focus = min(at, len(g.cells)-1)
				return b.flush(b.a.Toast(terminu.Success, "Moved "+name+" to the start"))
			}},
		{Key: "p", Label: "Unpin", Desc: "take this log off the Monitor", Scope: terminu.ItemScope, Do: func() tea.Cmd {
			cl := g.current()
			if cl == nil {
				return nil
			}
			name := g.title(cl)
			var pins []store.Pin
			for _, p := range b.pins {
				if p != cl.pin {
					pins = append(pins, p)
				}
			}
			b.pins = pins
			if cmd := b.savePins(); cmd != nil {
				return cmd
			}
			g.sync()
			return b.flush(b.a.Toast(terminu.Success, "Unpinned "+name))
		}},
		{Key: "D", Label: "Drag", Desc: "move this log among the others", Scope: terminu.ItemScope,
			Disabled: func() bool { return len(g.cells) < 2 }, Do: b.dragMode},
		{Key: "L", Label: "Logs per page", Desc: "how many logs a page shows, 1 to 4", Scope: terminu.PanelScope, Do: func() tea.Cmd {
			return b.a.Select(terminu.Select{Title: "Logs per page", Options: []string{"log", "logs", "logs", "logs"}, Keys: []string{"1", "2", "3", "4"}, // read with the key: [2] logs
				Selected: g.per() - 1,
				Commit: func(i int) error {
					state := b.state
					state.PerPage = i + 1
					if err := store.WriteState(b.w.Dirs.StateFile(), state); err != nil {
						return err
					}
					b.state = state // the focused log stays the focused one, on the page it falls on now
					return nil
				},
				Done: func(i int) tea.Cmd {
					b.a.Log(terminu.Info, "The Monitor shows "+plural(i+1, "log")+" a page")
					return nil
				}})
		}},
		// Every pin, the ones whose container is not running too: the list and
		// its order are the user's, so it asks first (tdp F6).
		{Key: "P", Label: "Unpin all", Desc: "take every log off the Monitor", Scope: terminu.PanelScope,
			Disabled: func() bool { return len(b.pins) == 0 },
			AskFor: func() *terminu.Ask {
				return &terminu.Ask{Title: "Unpin all", Verb: "unpin",
					Details:  []string{plural(len(b.pins), "container") + " pinned: every one is taken off the Monitor.", "The containers themselves are not touched."},
					Question: "Unpin all?"}
			},
			Do: func() tea.Cmd {
				n := len(b.pins)
				b.pins = nil
				if cmd := b.savePins(); cmd != nil {
					return cmd
				}
				g.sync()
				return b.flush(b.a.Toast(terminu.Success, "Unpinned "+plural(n, "container")))
			}},
	}
}

// dragMode is the Dragging mode over the grid (the user's decision of
// 2026-11-26, as idea.md has it): the focused cell is held, h|l move it a
// place back and on, across pages, j|k a row; Enter drops it there, Esc puts
// it back where it was.
func (b *boxu) dragMode() tea.Cmd {
	g := b.grid
	g.held, g.before = true, append([]store.Pin(nil), b.pins...)
	move := func(dx, dy int) func(string) tea.Cmd {
		return func(string) tea.Cmd {
			total := len(g.cells)
			to := g.focus
			switch {
			case dx != 0:
				to = (g.focus + dx + total) % total // past the last place it is the first (tdp K12)
			case g.focus+2*dy >= 0 && g.focus+2*dy < total:
				to = g.focus + 2*dy
			}
			if to != g.focus {
				g.reorder(g.focus, to)
				g.sync()
				g.focus = to
			}
			return b.flush(nil)
		}
	}
	b.pMonitor.EnterMode(&terminu.Mode{Name: "Dragging", Exit: "cancel", Pause: true,
		Keys: []terminu.ModeKey{
			{Key: "Enter", Desc: "drop", Label: "[Enter] Drop", MenuDesc: "leave it here", Do: func(string) tea.Cmd {
				g.held, g.before = false, nil
				b.pMonitor.LeaveMode()
				if cmd := b.savePins(); cmd != nil {
					return cmd
				}
				return nil
			}},
			{Key: "h", Keys: []string{"h", "←"}, Desc: "move it a place back", NoFooter: true, Do: move(-1, 0)},
			{Key: "l", Keys: []string{"l", "→"}, Desc: "move it a place on", NoFooter: true, Do: move(1, 0)},
			{Key: "j", Keys: []string{"j", "↓"}, Desc: "move it a row down", NoFooter: true, Do: move(0, 1)},
			{Key: "k", Keys: []string{"k", "↑"}, Desc: "move it a row up", NoFooter: true, Do: move(0, -1)},
		},
		OnExit: func() tea.Cmd {
			held := g.current()
			b.pins, g.held, g.before = g.before, false, nil
			g.sync()
			for i, cl := range g.cells {
				if held != nil && cl.pin == held.pin {
					g.focus = i
				}
			}
			return b.flush(nil)
		}})
	return nil
}
