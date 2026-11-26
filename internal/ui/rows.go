package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	terminu "github.com/vulcanshen/terminu-go"
)

// runtimeGlyphs are the icons before a context's name and its runtime
// (tdp P5: the domain's symbols are the app's).
var runtimeGlyphs = map[box.Runtime]string{
	box.Docker:     "\U000F0868", // nf-md-docker
	box.Podman:     "\U000F01A7", // nf-md-cube_outline
	box.Apple:      "\U000F0035", // nf-md-apple
	box.Containerd: "\U000F01A7",
	box.CRIO:       "\U000F01A7",
}

func dim(text string) []terminu.Span {
	return []terminu.Span{{Text: text, Style: terminu.Fg(terminu.Overlay0)}}
}

func colored(text string, c terminu.Color) []terminu.Span {
	return []terminu.Span{{Text: text, Style: terminu.Fg(c)}}
}

// rowKey is the ID of the row of something in a context.
func rowKey(c *conn, id string) string { return c.ctx.Key() + "\x00" + id }

// rebuild writes every list from what the checked contexts hold now: the
// rows of each kind, [1]'s counts, what an empty list says and the
// statusbar. The cursor of each list stays on the item it was on.
func (b *boxu) rebuild() {
	conns := b.checkedConns()
	multi := len(conns) >= 2
	now := b.w.Now()
	var rows [kindCount][]terminu.Row
	var inside []terminu.Row // the containers of the group drilled into
	b.items = map[string]item{}

	// with adds the CONTEXT cell after the name when more than one context
	// is checked.
	with := func(c *conn, name string, rest ...string) []string {
		cells := []string{name}
		if multi {
			cells = append(cells, runtimeGlyphs[c.ctx.Runtime]+" "+c.ctx.Name)
		}
		return append(cells, rest...)
	}
	// styled is a row's colours: plain, all dim, or one cell (counted without
	// the CONTEXT cell) in a colour of its own.
	styled := func(cells []string, allDim bool, cell int, color terminu.Color) [][]terminu.Span {
		if !allDim && cell < 0 {
			return nil
		}
		if multi && cell > 0 {
			cell++
		}
		out := make([][]terminu.Span, len(cells))
		for i, text := range cells {
			switch {
			case allDim:
				out[i] = dim(text)
			case i == cell:
				out[i] = colored(text, color)
			}
		}
		return out
	}

	for _, c := range conns {
		if !c.listed() {
			continue
		}
		usesImage, usesNetwork, usesVolume := map[string]int{}, map[string]int{}, map[string]int{}
		type group struct {
			running, total int
			files          string
			created        time.Time
		}
		projects, pods := map[string]*group{}, map[string]*group{}
		for _, ct := range c.snap.Containers {
			usesImage[ct.ImageID]++
			for _, n := range ct.Networks {
				usesNetwork[n]++
			}
			for _, v := range ct.Volumes {
				usesVolume[v]++
			}
			for name, groups := range map[string]map[string]*group{ct.Project: projects, ct.Pod: pods} {
				if name == "" {
					continue
				}
				g := groups[name]
				if g == nil {
					g = &group{created: ct.Created}
					groups[name] = g
				}
				g.total++
				if ct.Running() {
					g.running++
				}
				if ct.Created.Before(g.created) {
					g.created = ct.Created
				}
				if f := ct.Labels["com.docker.compose.project.config_files"]; f != "" {
					g.files = f
				}
			}

			status, color := ct.State, terminu.Overlay0
			switch {
			case ct.Running():
				color = terminu.Green
			case ct.State == "exited":
				status = "exited " + strconv.Itoa(ct.ExitCode)
				if ct.ExitCode != 0 {
					color = terminu.Red
				}
			case ct.State == "restarting", ct.State == "paused":
				color = terminu.Peach
			case ct.State == "dead":
				color = terminu.Red
			}
			cells := with(c, ct.Name, status, ct.Image, ct.PortsText(), ct.Owner())
			r := terminu.Row{ID: rowKey(c, ct.ID), Cells: cells, Styled: styled(cells, false, 1, color)}
			rows[kindContainers] = append(rows[kindContainers], r)
			b.items[r.ID] = item{kind: kindContainers, c: c, name: ct.Name, ct: ct}
			if d := b.drill; d != nil && d.conn == c.ctx.Key() && (d.kind == kindCompose && ct.Project == d.name || d.kind == kindPods && ct.Pod == d.name) {
				inside = append(inside, r)
			}
		}
		for name, g := range projects {
			status, color := fmt.Sprintf("%d/%d running", g.running, g.total), terminu.Green
			if g.running < g.total {
				color = terminu.Peach
			}
			if g.running == 0 {
				color = terminu.Overlay0
			}
			cells := with(c, name, status, g.files, box.Age(g.created, now))
			rows[kindCompose] = append(rows[kindCompose], terminu.Row{ID: rowKey(c, name), Cells: cells,
				Styled: styled(cells, false, 1, color), Sort: sortAge(cells, g.created)})
			b.items[rowKey(c, name)] = item{kind: kindCompose, c: c, name: name}
		}
		for _, p := range c.snap.Pods {
			g := pods[p.Name]
			if g == nil {
				g = &group{}
			}
			cells := with(c, p.Name, strings.ToLower(p.Status), fmt.Sprintf("%d/%d", g.running, g.total), box.Age(p.Created, now))
			rows[kindPods] = append(rows[kindPods], terminu.Row{ID: rowKey(c, p.ID), Cells: cells, Sort: sortAge(cells, p.Created)})
			b.items[rowKey(c, p.ID)] = item{kind: kindPods, c: c, name: p.Name, pod: p}
		}
		for _, im := range c.snap.Images {
			names := im.Tags
			if len(names) == 0 {
				names = []string{"<none>"}
			}
			for _, name := range names {
				n := usesImage[im.ID]
				cells := with(c, name, strconv.Itoa(n), box.HumanSize(im.Size), box.Age(im.Created, now), shortID(im.ID))
				row := terminu.Row{ID: rowKey(c, im.ID+"\x00"+name), Cells: cells, Styled: styled(cells, n == 0, -1, terminu.Color{}),
					Sort: append([]string(nil), cells...)}
				sizeAt := len(cells) - 3
				row.Sort[sizeAt] = strconv.FormatInt(im.Size, 10)
				row.Sort[sizeAt+1] = strconv.FormatInt(im.Created.Unix(), 10)
				rows[kindImages] = append(rows[kindImages], row)
				b.items[row.ID] = item{kind: kindImages, c: c, name: name, im: im, uses: n}
			}
		}
		for _, n := range c.snap.Networks {
			used := usesNetwork[n.Name]
			cells := with(c, n.Name, strconv.Itoa(used), n.Driver, n.Subnet)
			rows[kindNetworks] = append(rows[kindNetworks], terminu.Row{ID: rowKey(c, n.ID), Cells: cells,
				Styled: styled(cells, used == 0, -1, terminu.Color{})})
			b.items[rowKey(c, n.ID)] = item{kind: kindNetworks, c: c, name: n.Name, nw: n, uses: used}
		}
		for _, v := range c.snap.Volumes {
			used := usesVolume[v.Name]
			cells := with(c, v.Name, strconv.Itoa(used), v.Driver, v.Mountpoint)
			rows[kindVolumes] = append(rows[kindVolumes], terminu.Row{ID: rowKey(c, v.Name), Cells: cells,
				Styled: styled(cells, used == 0, -1, terminu.Color{})})
			b.items[rowKey(c, v.Name)] = item{kind: kindVolumes, c: c, name: v.Name, vol: v, uses: used}
		}
	}

	checked := map[string]bool{}
	for _, key := range b.state.Contexts {
		checked[key] = true
	}
	for _, ctx := range b.contexts {
		status, color := "", terminu.Overlay0
		if c := b.conns[ctx.Key()]; c != nil {
			status = c.state.String()
			switch {
			case c.same != "":
				status = "same engine as " + c.same
			case c.state == box.Connected:
				color = terminu.Green
			case c.state != box.Connecting:
				color = terminu.Red
			}
		}
		source := "auto"
		if ctx.Manual {
			source = "manual"
		}
		cells := []string{ctx.Name, runtimeGlyphs[ctx.Runtime] + " " + string(ctx.Runtime), status, ctx.Address, source}
		row := terminu.Row{ID: ctx.Key(), Cells: cells, Styled: [][]terminu.Span{nil, nil, colored(status, color), nil, nil}}
		if checked[ctx.Key()] {
			row.Flag = terminu.Span{Text: "\U000F012C", Style: terminu.Fg(terminu.Lavender)} // nf-md-check
		}
		rows[kindContexts] = append(rows[kindContexts], row)
		b.items[row.ID] = item{kind: kindContexts, c: b.conns[ctx.Key()], name: ctx.Name, ctx: ctx}
	}

	for k := range kindCount {
		if k != kindContexts {
			// A fixed order (tdp panel.5): by name, then by context.
			sort.SliceStable(rows[k], func(i, j int) bool {
				a, c := rows[k][i], rows[k][j]
				if a.Cells[0] != c.Cells[0] {
					return a.Cells[0] < c.Cells[0]
				}
				return a.ID < c.ID
			})
		}
		b.lists[k].Columns = columnsOf(k, multi)
		b.lists[k].SetRows(rows[k])
	}

	sort.SliceStable(inside, func(i, j int) bool { return inside[i].Cells[0] < inside[j].Cells[0] })
	b.inside.Columns = columnsOf(kindContainers, multi)
	b.inside.SetRows(inside)

	// [1]: how many of each, and which kinds no checked context has.
	b.supported = [kindCount]bool{kindContexts: true}
	for _, c := range conns {
		f := c.ctx.Runtime.Features()
		b.supported[kindContainers], b.supported[kindImages] = true, true
		b.supported[kindCompose] = b.supported[kindCompose] || f.Compose
		b.supported[kindPods] = b.supported[kindPods] || f.Pods
		b.supported[kindNetworks] = b.supported[kindNetworks] || f.Networks
		b.supported[kindVolumes] = b.supported[kindVolumes] || f.Volumes
	}
	b.loading = false
	b.failed = nil
	connected := 0
	for _, c := range conns {
		switch {
		case c.state == box.Connecting || c.state == box.Connected && !c.loaded:
			b.loading = true
		case c.state == box.Connected:
			connected++
		case b.failed == nil:
			b.failed = c
		}
	}
	// While some context shows its things, the others' trouble is on [2]'s
	// frame, not in its middle (tdp panel.1, a lasting status of the app's).
	b.pList.FrameStatus = terminu.FrameStatus{}
	if connected > 0 {
		b.failed = nil
		down := 0
		for _, c := range conns {
			if c.state != box.Connected && c.state != box.Connecting {
				down++
			}
		}
		if down > 0 {
			b.pList.FrameStatus = terminu.FrameStatus{Glyph: "\U000F0318", // nf-md-lan_disconnect
				Text: fmt.Sprintf("%d of %s unreachable", down, plural(len(conns), "context")), Corner: terminu.TopRight, Kind: terminu.StatusError}
		}
	}
	kindRows := make([]terminu.Row, 0, kindCount)
	for k := range kindCount {
		d := kindDefs[k]
		name := d.glyph + " " + d.name
		if !b.supported[k] {
			kindRows = append(kindRows, terminu.Row{ID: d.name, Cells: []string{name, ""}, Styled: [][]terminu.Span{dim(name), nil}})
			continue
		}
		count := strconv.Itoa(len(rows[k]))
		if k != kindContexts && connected == 0 {
			count = ""
		}
		kindRows = append(kindRows, terminu.Row{ID: d.name, Cells: []string{name, count}})
	}
	b.kinds.SetRows(kindRows)
	b.showKind(b.kind)
	b.showDetail()
	b.grid.sync()
}

// sortAge is a row's sort values with its last cell, an age, as the time it
// stands for, so that "3d" and "2h" sort by how long ago.
func sortAge(cells []string, t time.Time) []string {
	out := append([]string(nil), cells...)
	out[len(out)-1] = strconv.FormatInt(t.Unix(), 10)
	return out
}

// shortID is an image's ID as its list shows it: twelve digits, no "sha256:".
func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// columnsOf are the columns of a kind's list; with more than one context
// checked a CONTEXT column comes after the name, and stays (Drop 0).
func columnsOf(k kind, multi bool) []terminu.Column {
	cols := kindDefs[k].columns
	if !multi || k == kindContexts {
		return cols
	}
	out := make([]terminu.Column, 0, len(cols)+1)
	out = append(out, cols[0], terminu.Column{Title: "Context"})
	return append(out, cols[1:]...)
}

// unsupported is what [2] says for a kind none of the checked contexts has.
var unsupported = [kindCount]string{
	kindCompose:  "None of the checked contexts has compose projects: Docker, Podman and containerd do",
	kindPods:     "None of the checked contexts has pods: only Podman and CRI-O do",
	kindNetworks: "None of the checked contexts has networks of its own: CRI-O leaves them to CNI",
	kindVolumes:  "None of the checked contexts has volumes: CRI-O only has mounts",
}
