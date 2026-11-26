package ui

import (
	"bufio"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	terminu "github.com/vulcanshen/terminu-go"
)

// item is what a row of [2] stands for.
type item struct {
	kind kind
	c    *conn // its context's connection; nil for a context that is not checked
	name string
	ct   box.Container
	im   box.Image
	nw   box.Network
	vol  box.Volume
	pod  box.Pod
	ctx  box.Context
	uses int // how many containers use it (an image, a network, a volume)
}

// drill is the group [2] is inside of: a compose project's or a pod's
// containers (tdp panel.10).
type drill struct {
	kind kind   // kindCompose or kindPods
	conn string // its context's key
	name string
	from string // the group's row, where Esc puts the cursor back
}

// step is a place a jump from the relatives left, to come back to.
type step struct {
	kind  kind
	drill *drill
	row   string
	tab   int
	to    string // the row the jump went to: Esc goes back only from there
}

// The tabs of [3], in the order they are drawn. A kind has some of them.
const (
	tabLog = iota
	tabRelatives
	tabInfo
)

var tabNames = [...]string{tabLog: "Log", tabRelatives: "Relatives", tabInfo: "Info"}

// detailTabs are the tabs [3] has for the kind [2] shows.
func (b *boxu) detailTabs() []int {
	if tabs := kindDefs[b.detailKind()].tabs; tabs != nil {
		return tabs
	}
	return []int{tabInfo}
}

// detailTab is the tab [3] is on.
func (b *boxu) detailTab() int {
	tabs := b.detailTabs()
	return tabs[min(b.pDetail.Tab, len(tabs)-1)]
}

const (
	logTail = 200  // the lines of a log shown as it opens
	logKeep = 5000 // the lines of a log kept
)

type logMsg struct {
	gen   int
	lines []string
	ch    <-chan string
	done  bool
}

type usageMsg struct {
	key   string
	usage box.Usage
	err   error
}

// queue keeps a command for the handler that is running to return: what a
// change of [3] sets off (a log to follow, a disk usage to ask for).
func (b *boxu) queue(cmd tea.Cmd) {
	if cmd != nil {
		b.queued = append(b.queued, cmd)
	}
}

// flush is the commands queued, with cmd.
func (b *boxu) flush(cmd tea.Cmd) tea.Cmd {
	cmds := append(b.queued, cmd)
	b.queued = nil
	return tea.Batch(cmds...)
}

// shown is the list [2] shows: the kind's, or the containers of the group
// drilled into.
func (b *boxu) shown() *terminu.List {
	if b.drill != nil {
		return b.inside
	}
	return b.lists[b.kind]
}

// detailKind is the kind of the items [2] shows.
func (b *boxu) detailKind() kind {
	if b.drill != nil {
		return kindContainers
	}
	return b.kind
}

// current is the item under [2]'s cursor.
func (b *boxu) currentItem() (item, string, bool) {
	r, ok := b.shown().Current()
	if !ok {
		return item{}, "", false
	}
	it, ok := b.items[r.ID]
	return it, r.ID, ok
}

// showDetail makes [3] the tab it is on of the item under [2]'s cursor
// (tdp panel.13): it follows the cursor, the focus staying where it is.
func (b *boxu) showDetail() {
	it, id, ok := b.currentItem()
	// The tab the user last chose where the kind has it, else the kind's first.
	tabs := b.detailTabs()
	b.pDetail.Label, b.pDetail.Tabs, b.pDetail.Tab = tabNames[tabs[0]], nil, 0
	for i, t := range tabs[1:] {
		b.pDetail.Tabs = append(b.pDetail.Tabs, tabNames[t])
		if t == b.tab {
			b.pDetail.Tab = i + 1
		}
	}
	b.pDetail.Name, b.pDetail.Stream, b.pDetail.Fail = "", false, nil
	b.pDetail.Loading, b.pDetail.LoadingText = false, ""
	if ok {
		b.pDetail.Name = it.name
	}
	tab := tabs[b.pDetail.Tab]
	if tab != tabLog || !ok {
		b.stopLog()
	}
	switch {
	case !ok:
		b.setInfo(nil)
		b.info.EmptyFact, b.info.EmptyHint = "Nothing to show", "Move to "+kindDefs[b.detailKind()].article+" in [2]"
		b.pDetail.Body = b.info
	case tab == tabRelatives:
		b.relatives.SetRows(b.relativeRows(it))
		b.pDetail.Body = b.relatives
	case tab == tabLog:
		b.pDetail.Body, b.pDetail.Stream = b.logPager, true
		if b.logOf != id {
			b.stopLog()
			b.logOf = id
			b.logPager.SetLines(nil)
			b.logPager.EmptyFact, b.logPager.EmptyHint = "No log yet", ""
			b.queue(b.followLog(it))
		}
		if b.logErr != "" {
			b.pDetail.Fail = &terminu.Failure{Fact: b.logErr, Hint: "Move to another container and back to try again"}
		}
	default:
		b.setInfo(b.infoLines(it))
		b.pDetail.Body = b.info
	}
}

// setInfo writes the INFO tab; lines that are the same leave it where the
// user scrolled it.
func (b *boxu) setInfo(lines []string) {
	text := strings.Join(lines, "\n")
	if text == b.infoText && len(b.info.Lines()) == len(lines) {
		return
	}
	b.infoText = text
	b.info.SetLines(lines)
}

// label is a line of the INFO tab: its label in Blue, upper case, and its
// value. The tab is reading content, so the colour is written as a
// terminal's (components, control characters).
func label(width int, name, value string) string {
	return "\x1b[38;2;137;180;250m" + terminu.Pad(strings.ToUpper(name), width) + "\x1b[39m  " + value
}

// infoLines are the INFO tab of an item: a label and a value a line, a list
// (ports, mounts, labels) one a line under its label.
func (b *boxu) infoLines(it item) []string {
	type pair struct{ name, value string }
	var pairs []pair
	add := func(name string, values ...string) {
		if len(values) == 0 {
			values = []string{""}
		}
		for i, v := range values {
			if i > 0 {
				name = ""
			}
			pairs = append(pairs, pair{name, v})
		}
	}
	now := b.w.Now()
	when := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Local().Format("2006-01-02 15:04") + " (" + box.Age(t, now) + ")"
	}
	context := ""
	if it.c != nil {
		context = it.c.ctx.Name + " (" + string(it.c.ctx.Runtime) + ")"
	}
	switch it.kind {
	case kindContainers:
		ct := it.ct
		add("Name", ct.Name)
		add("ID", ct.ID)
		add("Context", context)
		add("Image", ct.Image)
		add("Command", ct.Command)
		add("State", ct.Status)
		add("Created", when(ct.Created))
		if ct.Owner() != "" {
			add("Owner", ct.Owner())
		}
		add("Ports", strings.Fields(ct.PortsText())...)
		add("Networks", ct.Networks...)
		var mounts []string
		for _, m := range ct.Mounts {
			from := m.Source
			if m.Type == "volume" && m.Name != "" {
				from = m.Name
			}
			mounts = append(mounts, from+" → "+m.Destination+" ("+m.Type+")")
		}
		add("Mounts", mounts...)
		add("Labels", sortedPairs(ct.Labels)...)
	case kindImages:
		add("Name", it.name)
		add("ID", it.im.ID)
		add("Context", context)
		add("Tags", it.im.Tags...)
		add("Size", box.HumanSize(it.im.Size))
		add("Created", when(it.im.Created))
		add("In use", plural(it.uses, "container"))
	case kindNetworks:
		add("Name", it.nw.Name)
		add("ID", it.nw.ID)
		add("Context", context)
		add("Driver", it.nw.Driver)
		add("Subnet", it.nw.Subnet)
		add("In use", plural(it.uses, "container"))
	case kindVolumes:
		add("Name", it.vol.Name)
		add("Context", context)
		add("Driver", it.vol.Driver)
		add("Mountpoint", it.vol.Mountpoint)
		add("Created", when(it.vol.Created))
		add("In use", plural(it.uses, "container"))
		add("Size", b.usageText(it.c, func(u box.Usage) (int64, bool) { n, ok := u.Volume[it.vol.Name]; return n, ok }))
	case kindCompose, kindPods:
		add("Name", it.name)
		add("Context", context)
		var names, files, dir []string
		running := 0
		for _, ct := range it.c.snap.Containers {
			if it.kind == kindCompose && ct.Project != it.name || it.kind == kindPods && ct.Pod != it.name {
				continue
			}
			names = append(names, ct.Name+"  "+ct.State)
			if ct.Running() {
				running++
			}
			if f := ct.Labels["com.docker.compose.project.config_files"]; f != "" {
				files = strings.Split(f, ",")
			}
			if d := ct.Labels["com.docker.compose.project.working_dir"]; d != "" {
				dir = []string{d}
			}
		}
		sort.Strings(names)
		if it.kind == kindPods {
			add("ID", it.pod.ID)
			add("Status", it.pod.Status)
			add("Created", when(it.pod.Created))
		} else {
			add("Status", fmt.Sprintf("%d/%d running", running, len(names)))
			add("Compose file", files...)
			add("Working dir", dir...)
		}
		add("Containers", names...)
	case kindContexts:
		add("Name", it.ctx.Name)
		add("Runtime", string(it.ctx.Runtime))
		add("Address", it.ctx.Address)
		source := "found on this machine"
		if it.ctx.Manual {
			source = "added by hand"
		}
		add("Source", source)
		switch {
		case it.c == nil:
			add("Status", "not checked")
		case it.c.state != box.Connected:
			add("Status", it.c.state.String())
			if p := it.c.problem; p != nil {
				add("Why", p.Why)
				add("What to do", p.Fix)
			}
		default:
			add("Status", "connected")
			if it.c.same != "" {
				add("Same engine as", it.c.same)
			}
			info := it.c.info
			add("Engine", info.Version)
			add("System", strings.TrimSpace(info.OS+" "+info.Arch))
			add("CPUs", strconv.Itoa(info.CPUs))
			add("Memory", box.HumanSize(info.Memory))
			add("Root dir", info.RootDir)
			add("Images", b.usageText(it.c, func(u box.Usage) (int64, bool) { return u.Images, true }))
			add("Containers", b.usageText(it.c, func(u box.Usage) (int64, bool) { return u.Containers, true }))
			add("Volumes", b.usageText(it.c, func(u box.Usage) (int64, bool) { return u.Volumes, true }))
			add("Build cache", b.usageText(it.c, func(u box.Usage) (int64, bool) { return u.BuildCache, true }))
		}
	}
	width := 0
	for _, p := range pairs {
		width = max(width, terminu.Width(p.name))
	}
	lines := make([]string, len(pairs))
	for i, p := range pairs {
		lines[i] = label(width, p.name, p.value)
	}
	return lines
}

func sortedPairs(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// usageText is a size out of the context's disk usage: asked for the first
// time it is shown, "working it out…" until the engine answers.
func (b *boxu) usageText(c *conn, pick func(box.Usage) (int64, bool)) string {
	if c == nil || c.engine == nil {
		return ""
	}
	switch {
	case c.usageErr != "":
		return "unknown: " + c.usageErr
	case c.usage != nil:
		if n, ok := pick(*c.usage); ok {
			return box.HumanSize(n)
		}
		return "unknown"
	case !c.usageAsked:
		c.usageAsked = true
		key, engine := c.ctx.Key(), c.engine
		b.queue(func() tea.Msg {
			timeout, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			usage, err := engine.Usage(timeout)
			return usageMsg{key: key, usage: usage, err: err}
		})
	}
	b.pDetail.Loading = true
	return "working it out…"
}

func (b *boxu) gotUsage(msg usageMsg) {
	c := b.conns[msg.key]
	if c == nil {
		return
	}
	if msg.err != nil {
		c.usageErr = box.AsProblem(msg.err).Why
	} else {
		c.usage = &msg.usage
	}
	b.showDetail()
}

// relativeRows are the RELATIVES tab of an item: what a container uses and
// belongs to, or the containers that use an image, a network, a volume. Each
// row's ID is the row of [2] it stands for.
func (b *boxu) relativeRows(it item) []terminu.Row {
	var rows []terminu.Row
	// find is the row of the first item of a kind in the same context that
	// fits, by ID so that it is the same one every time.
	find := func(k kind, fits func(item) bool) (string, item, bool) {
		var ids []string
		for id, other := range b.items {
			if other.kind == k && other.c == it.c && fits(other) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return "", item{}, false
		}
		sort.Strings(ids)
		return ids[0], b.items[ids[0]], true
	}
	add := func(group, id, name, detail string) {
		rows = append(rows, terminu.Row{ID: id, Group: group, Cells: []string{name, detail}})
	}
	switch it.kind {
	case kindContainers:
		ct := it.ct
		if id, im, ok := find(kindImages, func(o item) bool { return o.im.ID == ct.ImageID }); ok {
			add("Image", id, im.name, box.HumanSize(im.im.Size))
		}
		for _, n := range ct.Networks {
			if id, nw, ok := find(kindNetworks, func(o item) bool { return o.nw.Name == n }); ok {
				add("Networks", id, n, strings.TrimSpace(nw.nw.Driver+" "+nw.nw.Subnet))
			}
		}
		for _, m := range ct.Mounts {
			if m.Type != "volume" {
				continue
			}
			if id, _, ok := find(kindVolumes, func(o item) bool { return o.vol.Name == m.Name }); ok {
				add("Volumes", id, m.Name, "at "+m.Destination)
			}
		}
		for _, v := range ct.Volumes { // an engine that names the volumes and not the mounts
			if id, _, ok := find(kindVolumes, func(o item) bool { return o.vol.Name == v }); ok && !hasRow(rows, id) {
				add("Volumes", id, v, "")
			}
		}
		if ct.Project != "" {
			if id, _, ok := find(kindCompose, func(o item) bool { return o.name == ct.Project }); ok {
				add("Compose", id, ct.Project, "")
			}
		}
		if ct.Pod != "" {
			if id, _, ok := find(kindPods, func(o item) bool { return o.name == ct.Pod }); ok {
				add("Pod", id, ct.Pod, "")
			}
		}
	case kindImages, kindNetworks, kindVolumes:
		var ids []string
		for id, o := range b.items {
			if o.kind != kindContainers || o.c != it.c {
				continue
			}
			uses := false
			switch it.kind {
			case kindImages:
				uses = o.ct.ImageID == it.im.ID
			case kindNetworks:
				uses = containsString(o.ct.Networks, it.nw.Name)
			case kindVolumes:
				uses = containsString(o.ct.Volumes, it.vol.Name)
			}
			if uses {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return b.items[ids[i]].name < b.items[ids[j]].name })
		for _, id := range ids {
			add("Containers", id, b.items[id].name, b.items[id].ct.State)
		}
	}
	return rows
}

func hasRow(rows []terminu.Row, id string) bool {
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// followLog starts following a container's log: its last lines, then each
// new one as it comes.
func (b *boxu) followLog(it item) tea.Cmd {
	if it.c == nil || it.c.engine == nil {
		return nil
	}
	b.logGen++
	gen, engine, id := b.logGen, it.c.engine, it.ct.ID
	ctx, cancel := context.WithCancel(context.Background())
	b.logStop = cancel
	return waitLog(gen, streamLog(ctx, engine, id, logTail))
}

// logFailed starts the one line streamLog sends when the log cannot be read:
// why, after it. No line of a log starts with a NUL.
const logFailed = "\x00"

// streamLog sends a container's log a line at a time, from its last tail
// lines on, until ctx is done or the log ends; then it closes the channel.
func streamLog(ctx context.Context, engine box.Engine, id string, tail int) <-chan string {
	ch := make(chan string, 512)
	go func() {
		defer close(ch)
		r, err := engine.Logs(ctx, id, tail)
		if err != nil {
			select {
			case ch <- logFailed + box.AsProblem(err).Why:
			case <-ctx.Done():
			}
			return
		}
		defer r.Close()
		scan := bufio.NewScanner(r)
		scan.Buffer(make([]byte, 64*1024), 1024*1024)
		for scan.Scan() {
			select {
			case ch <- strings.TrimRight(scan.Text(), "\r"):
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

// waitLog waits for the log's next lines and takes all that are there.
func waitLog(gen int, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		line, open := <-ch
		if !open {
			return logMsg{gen: gen, done: true}
		}
		lines := []string{line}
		for len(lines) < 500 {
			select {
			case line, open := <-ch:
				if !open {
					return logMsg{gen: gen, lines: lines, done: true}
				}
				lines = append(lines, line)
			default:
				return logMsg{gen: gen, lines: lines, ch: ch}
			}
		}
		return logMsg{gen: gen, lines: lines, ch: ch}
	}
}

func (b *boxu) gotLog(msg logMsg) tea.Cmd {
	if msg.gen != b.logGen {
		return nil
	}
	if n := len(msg.lines); n > 0 && strings.HasPrefix(msg.lines[n-1], logFailed) {
		// The log cannot be read: [3] says so in its place, a toast and the
		// App Log tell the error (tdp panel.15, F5).
		b.logErr = "Cannot read the log of " + b.pDetail.Name + ": " + strings.TrimPrefix(msg.lines[n-1], logFailed)
		b.showDetail()
		return b.flush(b.a.Toast(terminu.Error, b.logErr))
	}
	if len(msg.lines) > 0 {
		b.logPager.Append(msg.lines...)
		if all := b.logPager.Lines(); len(all) > logKeep {
			b.logPager.SetLines(append([]string(nil), all[len(all)-logKeep*4/5:]...))
		}
	}
	if msg.done {
		return nil
	}
	return waitLog(msg.gen, msg.ch)
}

// stopLog stops following the log.
func (b *boxu) stopLog() {
	if b.logStop != nil {
		b.logStop()
		b.logStop = nil
	}
	b.logGen++
	b.logOf, b.logErr = "", ""
}

// itemMoved runs as [2]'s cursor comes to another item: [3] shows it in the
// same frame.
func (b *boxu) itemMoved(terminu.Row) tea.Cmd {
	b.showDetail()
	return b.flush(nil)
}

// open is Enter on [2]: on a compose project or a pod it goes into its
// containers (tdp panel.10); on anything else the focus goes to [3], which
// the action's ToDetails says.
func (b *boxu) open() tea.Cmd {
	if !b.drillable() {
		return nil
	}
	it, id, ok := b.currentItem()
	if !ok {
		return nil
	}
	b.drill = &drill{kind: it.kind, conn: it.c.ctx.Key(), name: it.name, from: id}
	b.inside.ClearFilter()
	b.inside.Location, b.inside.LocationGlyph = it.name, kindDefs[it.kind].glyph
	b.rebuild()
	if rows := b.inside.Rows(); len(rows) > 0 {
		b.inside.Select(rows[0].ID)
	}
	b.showDetail()
	return b.flush(nil)
}

// drillable reports whether Enter on [2] goes into the item rather than to
// its details.
func (b *boxu) drillable() bool {
	return b.drill == nil && (b.kind == kindCompose || b.kind == kindPods)
}

// leave is Esc on [2]: out of the group it is inside of, the cursor back on
// the group (tdp panel.10, K4).
func (b *boxu) leave() tea.Cmd {
	if b.drill == nil {
		return nil
	}
	from := b.drill.from
	b.drill = nil
	b.showKind(b.kind)
	b.lists[b.kind].Select(from)
	b.showDetail()
	return b.flush(func() tea.Msg { return nil })
}

// jump is Enter on a relative: [1] and [2] go to its kind and its row, the
// focus staying in [3], which follows; where it came from is kept for Esc.
func (b *boxu) jump() tea.Cmd {
	r, ok := b.relatives.Current()
	if !ok {
		return nil
	}
	target, ok := b.items[r.ID]
	if !ok {
		return b.a.Toast(terminu.Warning, r.Cells[0]+" is not there any more")
	}
	_, from, _ := b.currentItem()
	b.steps = append(b.steps, step{kind: b.kind, drill: b.drill, row: from, tab: b.tab, to: r.ID})
	b.goTo(target.kind, nil, r.ID)
	return b.flush(nil)
}

// goTo puts [1] on a kind and [2] on a row of it. Its filter is cleared
// first, whether or not it hides the row (tdp panel.14).
func (b *boxu) goTo(k kind, d *drill, row string) {
	b.drill = d
	b.kind = k
	b.kinds.Select(kindDefs[k].name)
	b.rebuild()
	b.shown().ClearFilter()
	b.shown().Select(row)
	b.showKind(k)
	b.showDetail()
}

// back is Esc on [3]: back to where the last jump came from, while [2] is
// still where the jump left it.
func (b *boxu) back() tea.Cmd {
	for len(b.steps) > 0 {
		last := b.steps[len(b.steps)-1]
		b.steps = b.steps[:len(b.steps)-1]
		if _, id, ok := b.currentItem(); !ok || id != last.to {
			b.steps = nil // the user went elsewhere since: nothing to go back to
			return nil
		}
		b.tab = last.tab
		b.goTo(last.kind, last.drill, last.row)
		return b.flush(func() tea.Msg { return nil })
	}
	return nil
}

// view is Enter on the INFO and LOG tabs: the same lines in a viewer, to
// scroll, search and copy from (tdp K3: Enter on a panel with no item).
func (b *boxu) view() tea.Cmd {
	it, _, ok := b.currentItem()
	if !ok {
		return nil
	}
	title, lines := "Info", b.info.Lines()
	if b.detailTab() == tabLog {
		title, lines = "Log", b.logPager.Lines()
	}
	v := &terminu.Viewer{Title: title, Subject: it.name, Lines: append([]string(nil), lines...), NoNumbers: b.detailTab() != tabLog}
	cmd := b.a.Viewer(v)
	if b.detailTab() == tabLog {
		v.ScrollTo(len(lines) - 1) // a log is read from its end
	}
	return cmd
}

// zoom is [z]oom: only the panel with the focus is drawn, across the panel
// area, until z again (tdp screen.6, the default way).
func (b *boxu) zoom() tea.Cmd {
	b.a.ForceNarrow = !b.a.ForceNarrow
	return nil
}
