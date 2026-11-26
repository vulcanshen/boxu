package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/store"
	terminu "github.com/vulcanshen/terminu-go"
)

// status is the statusbar, right of the screen chips (tdp screen.4): which
// contexts are checked, the first by name and how many more.
func (b *boxu) status(int) []terminu.Span {
	quiet, here := terminu.Fg(terminu.Overlay0), terminu.Fg(terminu.Lavender)
	value := "none"
	if conns := b.checkedConns(); len(conns) > 0 {
		value = conns[0].ctx.Name
		if len(conns) > 1 {
			value += fmt.Sprintf(" +%d", len(conns)-1)
		}
	} else if !b.started {
		value = "…"
	}
	return []terminu.Span{{Text: "[C]ontext: ", Style: quiet}, {Text: value, Style: here}}
}

// pickContexts is [C]ontext: it finds the machine's contexts again and
// opens the checkbox popup to check which ones boxu shows.
func (b *boxu) pickContexts() tea.Cmd {
	b.detected(b.w.Detect())
	if len(b.contexts) == 0 {
		return b.a.Toast(terminu.Warning, "No contexts found on this machine")
	}
	options := make([]string, len(b.contexts))
	checked := make([]bool, len(b.contexts))
	width := 0
	for _, c := range b.contexts {
		width = max(width, terminu.Width(c.Name))
	}
	for i, c := range b.contexts {
		options[i] = terminu.Pad(c.Name, width) + "  " + string(c.Runtime)
		checked[i] = slices.Contains(b.state.Contexts, c.Key())
	}
	return b.a.Checks(terminu.Checks{Title: "Contexts", Options: options, Checked: checked,
		Commit: func(set []bool) error {
			// The ones still checked keep their order; the new ones come
			// after them, as the machine lists them.
			var keys []string
			for _, key := range b.state.Contexts {
				for i, c := range b.contexts {
					if c.Key() == key && set[i] {
						keys = append(keys, key)
					}
				}
			}
			for i, c := range b.contexts {
				if set[i] && !slices.Contains(keys, c.Key()) {
					keys = append(keys, c.Key())
				}
			}
			state := b.state
			state.Contexts = append([]string{}, keys...)
			if err := store.WriteState(b.w.Dirs.StateFile(), state); err != nil {
				return fmt.Errorf("state.yaml could not be written: %w", err)
			}
			b.state = state
			return nil
		},
		Done: func([]bool) tea.Cmd {
			names := make([]string, len(b.state.Contexts))
			for i, key := range b.state.Contexts {
				names[i] = contextName(key)
			}
			text := "Checked no context"
			if len(names) > 0 {
				text = "Checked " + plural(len(names), "context") + ": " + strings.Join(names, ", ")
			}
			cmd := b.syncConns()
			b.rebuild()
			return b.flush(tea.Batch(cmd, b.a.Toast(terminu.Success, text)))
		}})
}
