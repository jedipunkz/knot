package app

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jedipunkz/knot/internal/git"
	"github.com/jedipunkz/knot/internal/view"
)

// watchTimeout bounds one snapshot (git status + lstat of the changed files).
const watchTimeout = 30 * time.Second

// watchTimer schedules the next tick; tests replace it to step by hand.
var watchTimer = tea.Tick

// watchTickMsg starts a snapshot; watchMsg carries its result. Both are
// stamped with the watcher generation so a restart drops the old chain.
type (
	watchTickMsg struct{ gen int }
	watchMsg     struct {
		gen  int
		snap *git.Snapshot
		err  error
	}
)

// restartWatch drops the running watcher chain and its baseline and, while
// the watcher is on, starts a new chain. It runs on startup, after knot's
// own writes (the next snapshot becomes the baseline instead of triggering
// a reload), after a suspended process and when the option is toggled.
func (m *Model) restartWatch() tea.Cmd {
	m.watchGen++
	m.watchSnap = nil
	if !m.env.Opts.Watch {
		return nil
	}
	// Take the baseline right away: an edit made before a delayed first
	// snapshot would end up in the baseline and never be followed.
	gen := m.watchGen
	return func() tea.Msg { return watchTickMsg{gen: gen} }
}

func (m *Model) watchTick() tea.Cmd {
	gen := m.watchGen
	d := time.Duration(m.env.Cfg.Watch.Interval) * time.Millisecond
	return watchTimer(d, func(time.Time) tea.Msg { return watchTickMsg{gen: gen} })
}

// watching reports whether a snapshot is useful now: the TUI is not
// suspended, the location has a work tree and an open view follows changes.
func (m *Model) watching() bool {
	if m.watchPaused || m.env.Loc.TopLevel == "" {
		return false
	}
	for _, e := range m.stack {
		if _, ok := e.v.(view.LiveReloader); ok {
			return true
		}
	}
	return false
}

func (m *Model) handleWatchTick(msg watchTickMsg) tea.Cmd {
	if msg.gen != m.watchGen {
		return nil
	}
	if !m.watching() {
		// Views opened later load fresh content; start from a new baseline.
		m.watchSnap = nil
		return m.watchTick()
	}
	gen, r := m.watchGen, m.env.Git()
	root, gitDir := m.env.Loc.TopLevel, m.env.Loc.GitDir
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), watchTimeout)
		defer cancel()
		snap, err := git.ReadSnapshot(ctx, r, root, gitDir)
		return watchMsg{gen: gen, snap: snap, err: err}
	}
}

// handleWatch compares the snapshot with the baseline and live-reloads the
// following views when the working tree changed. The next tick is scheduled
// only now, so slow snapshots never overlap.
func (m *Model) handleWatch(msg watchMsg) tea.Cmd {
	if msg.gen != m.watchGen {
		return nil
	}
	next := m.watchTick()
	if msg.err != nil {
		// Transient (e.g. a concurrent git holding the index lock); retry
		// on the next tick without disturbing the status bar.
		return next
	}
	prev := m.watchSnap
	m.watchSnap = msg.snap
	if prev == nil || prev.Sum == msg.snap.Sum || !m.watching() {
		return next
	}
	focus := msg.snap.Changed(prev)
	cmds := []tea.Cmd{next}
	for _, e := range m.stack {
		if lr, ok := e.v.(view.LiveReloader); ok {
			cmds = append(cmds, lr.LiveReload(m.env, focus))
		}
	}
	return tea.Batch(cmds...)
}

// follow handles FollowMsg: the parent's split child shows the followed view.
// Focus and maximization stay as they are; a child that already shows the
// same content (same title) is left alone, it live-reloads itself.
func (m *Model) follow(msg view.FollowMsg) tea.Cmd {
	n := len(m.stack)
	switch {
	case n > 0 && m.stack[n-1].v.B().ID == msg.ParentID:
		cmd := m.push(msg.View, true)
		m.focusParent = true
		return cmd
	case n > 1 && m.stack[n-2].v.B().ID == msg.ParentID && m.stack[n-1].child:
		if m.stack[n-1].v.Title(m.env) == msg.View.Title(m.env) {
			return nil
		}
		focusParent, maximized := m.focusParent, m.maximized
		cmds := []tea.Cmd{m.closeTop(), m.push(msg.View, true)}
		m.focusParent, m.maximized = focusParent, maximized
		return tea.Batch(cmds...)
	}
	return nil
}
