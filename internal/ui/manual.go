package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/store"
	terminu "github.com/vulcanshen/terminu-go"
)

// found is every context boxu knows: the ones on the machine, then the ones
// the user added by hand (one whose runtime and name the machine already
// has is left out).
func (b *boxu) found() []box.Context {
	all := b.w.Detect()
	have := map[string]bool{}
	for _, c := range all {
		have[c.Key()] = true
	}
	for _, c := range b.manual {
		if !have[c.Key()] {
			all = append(all, c)
		}
	}
	return all
}

// test connects to a context once and says who answered.
func (b *boxu) test(ctx context.Context, c box.Context) (string, error) {
	engine, err := b.w.Open(c)
	if err != nil {
		return "", err
	}
	defer engine.Close()
	timeout, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	info, err := engine.Info(timeout)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(fmt.Sprintf("%s answers: %s %s", c.Name, c.Runtime, info.Version)), nil
}

// contextForm is the form a context is added and edited with: its name,
// its runtime, its address and, for containerd, its namespace. Test connects
// once with what is filled in; Save keeps it in contexts.yaml.
func (b *boxu) contextForm(old *box.Context) tea.Cmd {
	c := box.Context{Runtime: box.Docker, Manual: true}
	title, name := "New context", "the new context"
	if old != nil {
		c = *old
		title, name = "Edit", old.Name
	}
	runtimes := make([]string, len(store.Addable))
	for i, r := range store.Addable {
		runtimes[i] = string(r)
	}
	runtime := &terminu.FormField{Label: "Runtime", Options: runtimes}
	for i, r := range store.Addable {
		if r == c.Runtime {
			runtime.Selected = i
		}
	}
	chosen := func() box.Context {
		out := c
		out.Runtime = store.Addable[runtime.Selected]
		if out.Runtime != box.Containerd {
			out.Namespace = ""
		}
		return out
	}
	nameField := &terminu.FormField{Label: "Name", Value: func() string { return c.Name }, Empty: "not set",
		Edit: func() terminu.Input {
			return terminu.TextInput{Title: "Name", Prompt: "What to call this context", Verb: "set", Old: c.Name, MaxLen: 40,
				Check: func(v string) error { // a field that cannot be empty: held here too (tdp K3)
					if strings.TrimSpace(v) == "" {
						return errors.New("A context needs a name")
					}
					return nil
				},
				Done: func(v string) tea.Cmd { c.Name = strings.TrimSpace(v); return nil }}
		},
		Check: func() string {
			if c.Name == "" {
				return "A context needs a name"
			}
			for _, have := range b.contexts {
				if have.Key() == chosen().Key() && (old == nil || have.Key() != old.Key()) {
					return "There is a " + string(have.Runtime) + " context called " + c.Name + " already"
				}
			}
			return ""
		}}
	address := &terminu.FormField{Label: "Address", Stacked: true, Value: func() string { return c.Address }, Empty: "not set",
		Edit: func() terminu.Input {
			return terminu.TextInput{Title: "Address", Prompt: "unix://, tcp:// or ssh://", Verb: "set", Old: c.Address,
				// The field's own rule, held here: a value that is not an
				// address does not reach the form (tdp form.16).
				Check: func(v string) error {
					v = strings.TrimSpace(v)
					if v == "" {
						return errors.New("A context needs an address")
					}
					for _, scheme := range []string{"unix://", "tcp://", "ssh://"} {
						if strings.HasPrefix(v, scheme) && len(v) > len(scheme) {
							return nil
						}
					}
					return errors.New("An address starts with unix://, tcp:// or ssh://")
				},
				Done: func(v string) tea.Cmd { c.Address = strings.TrimSpace(v); return nil }}
		},
		Check: func() string {
			if c.Address == "" {
				return "A context needs an address"
			}
			return ""
		}}
	namespace := &terminu.FormField{Label: "Namespace", Value: func() string { return c.Namespace }, Empty: "default",
		Disabled: func() bool { return store.Addable[runtime.Selected] != box.Containerd },
		Edit: func() terminu.Input {
			return terminu.TextInput{Title: "Namespace", Prompt: "The containerd namespace this context is", Verb: "set", Old: c.Namespace, MaxLen: 60,
				Done: func(v string) tea.Cmd { c.Namespace = strings.TrimSpace(v); return nil }}
		}}

	return b.a.Form(&terminu.Form{Title: title, Subject: map[bool]string{true: c.Name}[old != nil], Name: name,
		Fields: []*terminu.FormField{nameField, runtime, address, namespace},
		Buttons: [][]*terminu.FormButton{{{Label: "Test", Needs: []*terminu.FormField{address},
			Run: func(ctx context.Context) terminu.FormResult {
				text, err := b.test(ctx, chosen())
				if err != nil {
					p := box.AsProblem(err)
					return terminu.FormResult{Err: fmt.Errorf("%s. %s", p.Why, p.Fix)}
				}
				return terminu.FormResult{Toast: text}
			}}}},
		Button: "Save",
		Submit: func() (tea.Cmd, error) {
			saved := chosen()
			var manual []box.Context
			replaced := false
			for _, have := range b.manual {
				if old != nil && have.Key() == old.Key() {
					manual = append(manual, saved)
					replaced = true
					continue
				}
				manual = append(manual, have)
			}
			if !replaced {
				manual = append(manual, saved)
			}
			if err := store.WriteContexts(b.w.Dirs.ContextsFile(), manual); err != nil {
				return nil, fmt.Errorf("contexts.yaml could not be written: %w", err)
			}
			b.manual = manual
			var cmds []tea.Cmd
			if old != nil && old.Key() != saved.Key() {
				cmds = append(cmds, b.uncheck(old.Key()))
			} else if conn := b.conns[saved.Key()]; conn != nil {
				// Its address may have changed: connect again.
				conn.ctx = saved
				cmds = append(cmds, b.connect(conn))
			}
			b.detected(b.found())
			b.lists[kindContexts].Select(saved.Key()) // the cursor on the one just saved (tdp K3)
			b.showDetail()
			verb := "Added"
			if old != nil {
				verb = "Saved"
			}
			return b.flush(tea.Batch(append(cmds, b.a.Toast(terminu.Success, verb+" context "+saved.Name))...)), nil
		}})
}

// uncheck takes a context out of the checked ones, in the state too.
func (b *boxu) uncheck(key string) tea.Cmd {
	var kept []string
	for _, k := range b.state.Contexts {
		if k != key {
			kept = append(kept, k)
		}
	}
	if len(kept) == len(b.state.Contexts) {
		return nil
	}
	b.state.Contexts = append([]string{}, kept...)
	var cmd tea.Cmd
	if err := store.WriteState(b.w.Dirs.StateFile(), b.state); err != nil {
		cmd = b.a.Toast(terminu.Error, "state.yaml could not be written: "+err.Error())
	}
	return tea.Batch(cmd, b.syncConns())
}

// contextActions are the actions of [2] on Contexts.
func (b *boxu) contextActions() []terminu.Action {
	cur := func() item { it, _, _ := b.currentItem(); return it }
	notManual := func() bool { return !cur().ctx.Manual }
	return []terminu.Action{
		{Key: "e", Label: "Edit", Desc: "a context you added", Scope: terminu.ItemScope, Hidden: b.on(kindContexts), Disabled: notManual,
			Do: func() tea.Cmd { c := cur().ctx; return b.contextForm(&c) }},
		{Key: "T", Label: "Test connection", Desc: "connect to it once and say who answers", Scope: terminu.ItemScope, Hidden: b.on(kindContexts),
			Do: func() tea.Cmd {
				c := cur().ctx
				b.working = append(b.working, "Testing "+c.Name+"…")
				b.showWork()
				return func() tea.Msg {
					text, err := b.test(context.Background(), c)
					return opMsg{done: text, fail: "Cannot connect to " + c.Name, err: err}
				}
			}},
		{Key: "x", Label: "Delete", Desc: "a context you added", Scope: terminu.ItemScope, Hidden: b.on(kindContexts), Disabled: notManual,
			AskFor: func() *terminu.Ask {
				c := cur().ctx
				return &terminu.Ask{Title: "Delete", Subject: c.Name, Verb: "delete", Question: "Delete context " + c.Name + "?",
					Details: []string{"boxu forgets it. What its engine holds stays."}}
			},
			Do: func() tea.Cmd {
				gone := cur().ctx
				var manual []box.Context
				for _, have := range b.manual {
					if have.Key() != gone.Key() {
						manual = append(manual, have)
					}
				}
				if err := store.WriteContexts(b.w.Dirs.ContextsFile(), manual); err != nil {
					return b.a.Toast(terminu.Error, "contexts.yaml could not be written: "+err.Error())
				}
				b.manual = manual
				cmd := b.uncheck(gone.Key())
				b.detected(b.found())
				return b.flush(tea.Batch(cmd, b.a.Toast(terminu.Success, "Deleted context "+gone.Name)))
			}},
		{Key: "A", Label: "Add", Desc: "a context by hand: a remote engine, another socket", Scope: terminu.PanelScope, Hidden: b.on(kindContexts),
			Do: func() tea.Cmd { return b.contextForm(nil) }},
	}
}
