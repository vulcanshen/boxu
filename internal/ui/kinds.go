package ui

import terminu "github.com/vulcanshen/terminu-go"

// kind is one of the kinds of things boxu lists: a row of [1].
type kind int

const (
	kindCompose kind = iota
	kindPods
	kindContainers
	kindImages
	kindNetworks
	kindVolumes
	kindContexts
	kindCount
)

// kindDef is how a kind is shown: its row in [1], its list in [2] and the
// tabs of [3] after INFO.
type kindDef struct {
	name    string // its row in [1] and [2]'s label
	glyph   string // the Nerd Font icon before its name (tdp P5: the domain's symbols are the app's)
	article string // "a container": how a hint names one of them
	empty   string // what its empty list says (tdp screen.8)
	columns []terminu.Column
	tabs    []int // [3]'s tabs in their order; INFO alone when there are none
}

// The columns of each kind's list. Drop is the order a column goes when the
// panel is narrow, 1 first, 0 never (tdp panel.5); the name is cut before any
// column goes.
var kindDefs = [kindCount]kindDef{
	kindCompose: {name: "Compose", glyph: "\U000F0328", article: "a project", empty: "No compose projects",
		columns: []terminu.Column{
			{Title: "Name", Shrink: true},
			{Title: "Status"},
			{Title: "Compose file", Shrink: true, Path: true, Drop: 2},
			{Title: "Created", Drop: 1},
		}},
	kindPods: {name: "Pods", glyph: "\U000F02D9", article: "a pod", empty: "No pods",
		columns: []terminu.Column{
			{Title: "Name", Shrink: true},
			{Title: "Status"},
			{Title: "Containers", Drop: 2},
			{Title: "Created", Drop: 1},
		}},
	kindContainers: {name: "Containers", glyph: "\U000F01A7", article: "a container", empty: "No containers",
		tabs: []int{tabLog, tabRelatives, tabInfo},
		columns: []terminu.Column{
			{Title: "Name", Shrink: true, Middle: true},
			{Title: "Status"},
			{Title: "Image", Shrink: true, Drop: 2},
			{Title: "Ports", Shrink: true, MinWidth: 9, Drop: 3},
			{Title: "Owner", Drop: 1},
		}},
	kindImages: {name: "Images", glyph: "\U000F03D7", article: "an image", empty: "No images",
		tabs: []int{tabRelatives, tabInfo},
		columns: []terminu.Column{
			{Title: "Name:Tag", Shrink: true},
			{Title: "In use", Number: true},
			{Title: "Size", Number: true, Drop: 3},
			{Title: "Created", Drop: 2},
			{Title: "ID", Drop: 1},
		}},
	kindNetworks: {name: "Networks", glyph: "\U000F0317", article: "a network", empty: "No networks",
		tabs: []int{tabRelatives, tabInfo},
		columns: []terminu.Column{
			{Title: "Name", Shrink: true},
			{Title: "In use", Number: true},
			{Title: "Driver", Drop: 2},
			{Title: "Subnet", Drop: 1},
		}},
	kindVolumes: {name: "Volumes", glyph: "\U000F01BC", article: "a volume", empty: "No volumes",
		tabs: []int{tabRelatives, tabInfo},
		columns: []terminu.Column{
			{Title: "Name", Shrink: true, Middle: true},
			{Title: "In use", Number: true},
			{Title: "Driver", Drop: 2},
			{Title: "Mountpoint", Shrink: true, Path: true, Drop: 1},
		}},
	kindContexts: {name: "Contexts", glyph: "\U000F048B", article: "a context", empty: "No contexts",
		columns: []terminu.Column{
			{Title: "Name", Shrink: true},
			{Title: "Runtime", Drop: 3},
			{Title: "Status"},
			{Title: "Address", Shrink: true, Path: true, Drop: 2},
			{Title: "Source", Drop: 1},
		}},
}
