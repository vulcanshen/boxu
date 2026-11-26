package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vulcanshen/boxu/internal/box"
	terminu "github.com/vulcanshen/terminu-go"
)

// conn is boxu's connection to one checked context.
type conn struct {
	ctx     box.Context
	engine  box.Engine
	state   box.State
	problem *box.Problem // why it is not connected
	said    string       // the failure last told in a toast: the same one is not told twice (tdp note.7)
	info    box.Info
	snap    box.Snapshot
	loaded  bool   // snap has been read at least once
	same    string // the name of an earlier checked context that is the same engine: this one is not listed
	gen     int    // messages from an older connection are dropped
	cancel  context.CancelFunc
	reading bool // a snapshot is on its way
	again   bool // something changed while it was: read once more

	usage      *box.Usage // its disk usage, once asked for and answered
	usageAsked bool
	usageErr   string
}

// listed reports whether what the connection holds is in the lists.
func (c *conn) listed() bool { return c.state == box.Connected && c.same == "" && c.loaded }

const (
	connectTimeout = 10 * time.Second
	retryEvery     = 5 * time.Second // a context that is not connected is tried again
	pollEvery      = 3 * time.Second // an engine with no event stream is read again
)

type (
	detectedMsg struct{ contexts []box.Context }
	infoMsg     struct {
		key    string
		gen    int
		engine box.Engine
		info   box.Info
		err    error
	}
	snapMsg struct {
		key  string
		gen  int
		snap box.Snapshot
		err  error
	}
	eventsMsg struct {
		key string
		gen int
		ch  <-chan struct{}
		err error
	}
	changedMsg struct {
		key  string
		gen  int
		ch   <-chan struct{}
		open bool
	}
	retryMsg struct {
		key string
		gen int
	}
	pollMsg struct {
		key string
		gen int
	}
)

// detect finds the machine's contexts again.
func (b *boxu) detect() tea.Cmd {
	return func() tea.Msg { return detectedMsg{b.found()} }
}

// onMsg takes the messages of boxu's own.
func (b *boxu) onMsg(msg tea.Msg) tea.Cmd {
	return b.flush(b.handle(msg))
}

func (b *boxu) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case logMsg:
		return b.gotLog(msg)
	case opMsg:
		return b.gotOp(msg)
	case monLogMsg:
		return b.grid.gotLog(msg)
	case usageMsg:
		b.gotUsage(msg)
		return nil
	case detectedMsg:
		return b.detected(msg.contexts)
	case infoMsg:
		return b.gotInfo(msg)
	case snapMsg:
		return b.gotSnap(msg)
	case eventsMsg:
		c := b.current(msg.key, msg.gen)
		if c == nil {
			return nil
		}
		if msg.err != nil || msg.ch == nil {
			return b.poll(c) // no event stream: read it again on a timer
		}
		return waitChange(msg.key, msg.gen, msg.ch)
	case changedMsg:
		c := b.current(msg.key, msg.gen)
		if c == nil {
			return nil
		}
		if !msg.open {
			return b.lost(c, &box.Problem{State: box.Unreachable, Why: "the connection to " + c.ctx.Name + " was lost", Fix: "boxu keeps trying"})
		}
		return tea.Batch(b.read(c), waitChange(msg.key, msg.gen, msg.ch))
	case retryMsg:
		if c := b.current(msg.key, msg.gen); c != nil && c.state != box.Connected {
			return b.connect(c)
		}
	case pollMsg:
		if c := b.current(msg.key, msg.gen); c != nil && c.state == box.Connected {
			return tea.Batch(b.read(c), b.poll(c))
		}
	}
	return nil
}

// current is the connection a message is for, nil when it has been replaced
// or unchecked since.
func (b *boxu) current(key string, gen int) *conn {
	if c := b.conns[key]; c != nil && c.gen == gen {
		return c
	}
	return nil
}

// detected takes the contexts found on the machine: the first time it checks
// the ones the state names, or the local ones on a first start, and connects
// to each.
func (b *boxu) detected(found []box.Context) tea.Cmd {
	changed := len(found) != len(b.contexts)
	for i := range found {
		if !changed && found[i] != b.contexts[i] {
			changed = true
		}
	}
	b.contexts = found
	var cmds []tea.Cmd
	if !b.started {
		b.started = true
		names := make([]string, len(found))
		for i, c := range found {
			names[i] = c.Name
		}
		switch len(found) {
		case 0:
			b.a.Log(terminu.Info, "Found no contexts")
		default:
			b.a.Log(terminu.Info, fmt.Sprintf("Found %s: %s", plural(len(found), "context"), strings.Join(names, ", ")))
		}
		if b.state.Contexts == nil {
			// The first start: every context that is there and answers (the
			// user's decision of 2026-11-26). Each is tried once; the ones
			// that do not answer are unchecked as they fail.
			b.state.Contexts = []string{}
			b.trial = map[string]bool{}
			for _, c := range found {
				b.state.Contexts = append(b.state.Contexts, c.Key())
				b.trial[c.Key()] = true
			}
		} else {
			// A checked context that is gone names something outside boxu
			// (tdp E3): go on without it, say so, and leave it out the next
			// time the state is written.
			var kept []string
			var notices []terminu.Notice
			for _, key := range b.state.Contexts {
				if b.context(key) == nil {
					notices = append(notices, terminu.Notice{Kind: terminu.Warning,
						Text: fmt.Sprintf("Context %s in state.yaml is gone: unchecked", contextName(key))})
					continue
				}
				kept = append(kept, key)
			}
			b.state.Contexts = append([]string{}, kept...)
			if len(notices) > 0 {
				cmds = append(cmds, b.a.Notify(notices...))
			}
		}
		cmds = append(cmds, b.syncConns())
	} else if changed {
		b.a.Log(terminu.Info, fmt.Sprintf("Found %s now", plural(len(found), "context")))
	}
	b.rebuild()
	return tea.Batch(cmds...)
}

// contextName is a context's name out of its key.
func contextName(key string) string {
	if _, name, ok := strings.Cut(key, "/"); ok {
		return name
	}
	return key
}

// context is the context with a key, nil when it is not on the machine.
func (b *boxu) context(key string) *box.Context {
	for i := range b.contexts {
		if b.contexts[i].Key() == key {
			return &b.contexts[i]
		}
	}
	return nil
}

// syncConns makes the connections the checked contexts: it closes those of
// contexts no longer checked and connects to the new ones.
func (b *boxu) syncConns() tea.Cmd {
	checked := map[string]bool{}
	for _, key := range b.state.Contexts {
		checked[key] = true
	}
	for key, c := range b.conns {
		if !checked[key] {
			b.drop(c)
			delete(b.conns, key)
		}
	}
	var cmds []tea.Cmd
	for _, key := range b.state.Contexts {
		ctx := b.context(key)
		if ctx == nil || b.conns[key] != nil {
			continue
		}
		c := &conn{ctx: *ctx}
		b.conns[key] = c
		cmds = append(cmds, b.connect(c))
	}
	b.findSame()
	return tea.Batch(cmds...)
}

// drop ends a connection.
func (b *boxu) drop(c *conn) {
	c.gen++
	if c.cancel != nil {
		c.cancel()
	}
	if c.engine != nil {
		c.engine.Close()
	}
	c.engine, c.cancel = nil, nil
	c.usage, c.usageAsked, c.usageErr = nil, false, ""
}

// connect opens the context's engine and asks who it is.
func (b *boxu) connect(c *conn) tea.Cmd {
	b.drop(c)
	if c.problem == nil {
		c.state = box.Connecting
	}
	key, gen, ctx := c.ctx.Key(), c.gen, c.ctx
	return func() tea.Msg {
		engine, err := b.w.Open(ctx)
		if err != nil {
			return infoMsg{key: key, gen: gen, err: err}
		}
		timeout, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		info, err := engine.Info(timeout)
		if err != nil {
			engine.Close()
			return infoMsg{key: key, gen: gen, err: err}
		}
		return infoMsg{key: key, gen: gen, engine: engine, info: info}
	}
}

// gotInfo takes a connection's answer: connected, it reads what the engine
// holds and listens for changes; not connected, it says why once and tries
// again later.
func (b *boxu) gotInfo(msg infoMsg) tea.Cmd {
	c := b.current(msg.key, msg.gen)
	if c == nil {
		if msg.engine != nil {
			msg.engine.Close()
		}
		return nil
	}
	trial := b.trial[msg.key]
	delete(b.trial, msg.key)
	if msg.err != nil && trial {
		// Checked on the first start only to see whether it answers.
		b.a.Log(terminu.Info, fmt.Sprintf("%s does not answer (%s): not checked", c.ctx.Name, box.AsProblem(msg.err).Why))
		b.drop(c)
		delete(b.conns, msg.key)
		b.state.Contexts = slices.DeleteFunc(b.state.Contexts, func(key string) bool { return key == msg.key })
		b.findSame()
		b.rebuild()
		return nil
	}
	if msg.err != nil {
		return b.lost(c, box.AsProblem(msg.err))
	}
	again := c.said != ""
	c.engine, c.info, c.state, c.problem, c.said = msg.engine, msg.info, box.Connected, nil, ""
	var ctx context.Context
	ctx, c.cancel = context.WithCancel(context.Background())
	b.findSame()
	if again {
		b.a.Log(terminu.Info, c.ctx.Name+" is connected again")
	} else {
		b.a.Log(terminu.Info, fmt.Sprintf("Connected to %s (%s %s)", c.ctx.Name, c.ctx.Runtime, c.info.Version))
	}
	b.rebuild()
	key, gen, engine := msg.key, msg.gen, c.engine
	return tea.Batch(b.read(c), func() tea.Msg {
		ch, err := engine.Events(ctx)
		return eventsMsg{key: key, gen: gen, ch: ch, err: err}
	})
}

// lost marks a connection as not connected and tries again later. It tells
// the failure in an Error toast the first time, and again only when it is
// another failure (tdp note.7); the App Log has each toast.
func (b *boxu) lost(c *conn, p *box.Problem) tea.Cmd {
	b.drop(c)
	c.state, c.problem = p.State, p
	if c.state == box.Connected || c.state == box.Connecting {
		c.state = box.Unreachable
	}
	b.findSame()
	b.rebuild()
	key, gen := c.ctx.Key(), c.gen
	retry := b.a.Tick(retryEvery, func(time.Time) tea.Msg { return retryMsg{key: key, gen: gen} })
	text := fmt.Sprintf("Cannot connect to %s: %s", c.ctx.Name, p.Why)
	if text == c.said {
		return retry
	}
	c.said = text
	return tea.Batch(retry, b.a.Toast(terminu.Error, text))
}

// read reads what the connection's engine holds; a change that comes while
// one read is on its way is read once it is back.
func (b *boxu) read(c *conn) tea.Cmd {
	if c.engine == nil {
		return nil
	}
	if c.reading {
		c.again = true
		return nil
	}
	c.reading = true
	b.rebuild()
	key, gen, engine := c.ctx.Key(), c.gen, c.engine
	return func() tea.Msg {
		timeout, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		snap, err := engine.Snapshot(timeout)
		return snapMsg{key: key, gen: gen, snap: snap, err: err}
	}
}

func (b *boxu) gotSnap(msg snapMsg) tea.Cmd {
	c := b.current(msg.key, msg.gen)
	if c == nil {
		return nil
	}
	c.reading = false
	if msg.err != nil {
		return b.lost(c, box.AsProblem(msg.err))
	}
	c.snap, c.loaded = msg.snap, true
	b.rebuild()
	if c.again {
		c.again = false
		return b.read(c)
	}
	return nil
}

// poll reads the engine again after a while: the way to follow one with no
// event stream.
func (b *boxu) poll(c *conn) tea.Cmd {
	key, gen := c.ctx.Key(), c.gen
	return b.a.Tick(pollEvery, func(time.Time) tea.Msg { return pollMsg{key: key, gen: gen} })
}

// waitChange waits for the engine's next change.
func waitChange(key string, gen int, ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		_, open := <-ch
		return changedMsg{key: key, gen: gen, ch: ch, open: open}
	}
}

// findSame marks the checked contexts that are an engine an earlier checked
// one already is (docker's default and desktop-linux on a Mac), by the ID the
// engine itself reports: what it holds is listed once.
func (b *boxu) findSame() {
	seen := map[string]string{}
	for _, key := range b.state.Contexts {
		c := b.conns[key]
		if c == nil {
			continue
		}
		c.same = ""
		if c.state != box.Connected || c.info.ID == "" {
			continue
		}
		id := string(c.ctx.Runtime) + "/" + c.info.ID
		if first, ok := seen[id]; ok {
			c.same = first
			continue
		}
		seen[id] = c.ctx.Name
	}
}

// checkedConns are the connections of the checked contexts, in their order,
// without those that are the same engine as an earlier one.
func (b *boxu) checkedConns() []*conn {
	var out []*conn
	for _, key := range b.state.Contexts {
		if c := b.conns[key]; c != nil && c.same == "" {
			out = append(out, c)
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
