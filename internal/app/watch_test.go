package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jedipunkz/knot/internal/view"
)

// manualWatch turns the watcher on with its timer disabled: the tests feed
// ticks with watchStep instead of waiting for (and driving) the timer.
func manualWatch(t *testing.T, m *Model) {
	t.Helper()
	orig := watchTimer
	watchTimer = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }
	t.Cleanup(func() { watchTimer = orig })
	m.env.Opts.Watch = true
	m.restartWatch()
}

// watchStep writes name with a modification time after the previous steps
// and feeds the resulting watcher snapshot to the model.
func watchStep(t *testing.T, m *Model, dir, name string, at time.Time) {
	t.Helper()
	if name != "" {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name+" "+at.String()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	_, snap := m.Update(watchTickMsg{gen: m.watchGen})
	msg := snap().(watchMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	_, cmd := m.Update(msg)
	drive(t, m, cmd, 0)
}

func stageChild(t *testing.T, m *Model) *view.StageView {
	t.Helper()
	if len(m.stack) != 2 || !m.split() {
		t.Fatalf("stack = %d views, split = %v", len(m.stack), m.split())
	}
	s, ok := m.stack[1].v.(*view.StageView)
	if !ok {
		t.Fatalf("child = %s", m.stack[1].v.Name())
	}
	return s
}

func TestWatchFollowsChangedFile(t *testing.T) {
	main, _ := setupRepo(t)
	m := newModel(t, main, nil, view.NewStatus())
	manualWatch(t, m)
	base := time.Now().Add(-time.Hour)

	watchStep(t, m, main, "", base) // baseline: nothing to reload
	if len(m.stack) != 1 {
		t.Fatalf("baseline opened %d views", len(m.stack))
	}

	watchStep(t, m, main, "new.txt", base.Add(time.Minute))
	if s := stageChild(t, m); s.Path != "new.txt" || s.Section != "untracked" {
		t.Fatalf("child = %s %s", s.Section, s.Path)
	}
	if !m.focusParent || m.focused().Name() != "status" {
		t.Error("the status view lost the focus")
	}
	if sel := m.stack[0].v.Selection(m.env); sel.File != "new.txt" {
		t.Errorf("status selection = %q", sel.File)
	}

	// A more recent edit of another file replaces the child.
	watchStep(t, m, main, "f.txt", base.Add(2*time.Minute))
	if s := stageChild(t, m); s.Path != "f.txt" || s.Section != "unstaged" {
		t.Fatalf("child = %s %s", s.Section, s.Path)
	}
	if sel := m.stack[0].v.Selection(m.env); sel.File != "f.txt" {
		t.Errorf("status selection = %q", sel.File)
	}

	// Editing the followed file again keeps the child and reloads it.
	child := m.stack[1].v
	watchStep(t, m, main, "f.txt", base.Add(3*time.Minute))
	if m.stack[1].v != child {
		t.Error("the child was replaced for the same file")
	}

	// No change: nothing reloads.
	gen := m.stack[1].v.B().ID
	watchStep(t, m, main, "", base)
	if m.stack[1].v.B().ID != gen {
		t.Error("an unchanged tree replaced the child")
	}
}

func TestWatchIndexChangeKeepsSelection(t *testing.T) {
	main, _ := setupRepo(t)
	if err := os.WriteFile(filepath.Join(main, "f.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newModel(t, main, nil, view.NewStatus())
	manualWatch(t, m)
	watchStep(t, m, main, "", time.Time{})
	// Staged outside knot: only the index changes, no file is followed.
	gitCmd(t, main, "add", "f.txt")
	watchStep(t, m, main, "", time.Time{})
	if len(m.stack) != 1 {
		t.Fatalf("an index change opened a child")
	}
	if sel := m.stack[0].v.Selection(m.env); sel.File != "f.txt" {
		t.Errorf("status selection = %q, want f.txt (by path)", sel.File)
	}
}

func TestWatchRestart(t *testing.T) {
	main, _ := setupRepo(t)
	m := newModel(t, main, nil, view.NewStatus())
	if m.restartWatch() != nil {
		t.Error("the watcher started while off")
	}
	m.env.Opts.Watch = true
	gen := m.watchGen
	if m.restartWatch() == nil || m.watchGen == gen {
		t.Error("the watcher did not start a new chain")
	}
	// A result of the old chain is dropped.
	if cmd := m.handleWatch(watchMsg{gen: gen}); cmd != nil {
		t.Error("a stale watcher result was handled")
	}
	// Suspended: no snapshot.
	m.watchPaused = true
	if m.watching() {
		t.Error("watching while suspended")
	}
}
