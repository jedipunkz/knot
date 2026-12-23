package view

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedipunkz/knot/internal/theme"
)

type fakeSummarizer struct {
	text    string
	partial bool
	err     error
	diff    []string
}

func (f *fakeSummarizer) Summarize(ctx context.Context, diff []string) (string, bool, error) {
	f.diff = diff
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	return f.text, f.partial, f.err
}

// loadUntilSummary drains the diff stream and returns the summary command.
func loadUntilSummary(t *testing.T, env *Env, v *DiffView) tea.Cmd {
	t.Helper()
	cmd := v.Load(env)
	for v.Loading {
		cmd = v.HandleMsg(env, cmd())
	}
	if v.Err != nil {
		t.Fatal(v.Err)
	}
	return cmd
}

func TestDiffSummaryBelowCommitHeader(t *testing.T) {
	env := headerEnv(t)
	plain := loadDiff(t, env, env.Head.Hash)
	fake := &fakeSummarizer{text: strings.Repeat("word ", 30), partial: true}
	env.Summarizer = fake
	v := NewDiff(env.Head.Hash, nil)
	cmd := loadUntilSummary(t, env, v)
	Render(env, v, 60, 20)

	at := len(headerLabels)
	if v.Len() != plain.Len()+summaryRows {
		t.Fatalf("len = %d, want %d", v.Len(), plain.Len()+summaryRows)
	}
	if got := plainRow(env, v, at); got != "AI Summary:  Generating…" {
		t.Errorf("pending row = %q", got)
	}
	v.HandleMsg(env, cmd())
	if got := plainRow(env, v, at); !strings.HasPrefix(got, "AI Summary:  (partial diff) word") {
		t.Errorf("summary row = %q", got)
	}
	if segs := v.Row(env, at); segs[0].Role != theme.SummaryDim || segs[1].Role != theme.Summary {
		t.Errorf("roles = %+v", segs)
	}
	if got := plainRow(env, v, at+1); !strings.HasPrefix(got, strings.Repeat(" ", 13)+"word") {
		t.Errorf("continuation row = %q", got)
	}
	// The other rows are the same as without a summary, moved down.
	for i := range plain.Len() {
		k := i
		if i >= at {
			k += summaryRows
		}
		if a, b := plainRow(env, plain, i), plainRow(env, v, k); a != b {
			t.Errorf("row %d = %q, want %q", k, b, a)
		}
	}
	if d := strings.Join(fake.diff, "\n"); !strings.Contains(d, "diff --git a/f.txt b/f.txt") || strings.Contains(d, "Author") {
		t.Errorf("summarized diff = %q", d)
	}
}

func TestDiffSummaryWorktree(t *testing.T) {
	env := headerEnv(t)
	env.Summarizer = &fakeSummarizer{text: "Adds a line."}
	// Without changes there is nothing to summarize.
	v := NewDiffWorktree(false)
	if cmd := loadUntilSummary(t, env, v); cmd != nil || v.Len() != 0 {
		t.Errorf("clean worktree: cmd=%v len=%d", cmd != nil, v.Len())
	}
	if err := os.WriteFile(filepath.Join(env.WorktreeDir(), "f.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v.HandleMsg(env, loadUntilSummary(t, env, v)())
	Render(env, v, 60, 20)
	if got := plainRow(env, v, 0); got != "AI Summary:  Adds a line." {
		t.Errorf("row 0 = %q", got)
	}
	if got := plainRow(env, v, summaryRows); got != "" {
		t.Errorf("separator = %q", got)
	}
	if got := plainRow(env, v, summaryRows+1); !strings.HasPrefix(got, " f.txt") {
		t.Errorf("first diff row = %q", got)
	}
}

func TestDiffSummaryStopErrorAndStale(t *testing.T) {
	env := headerEnv(t)
	fake := &fakeSummarizer{text: "Done."}
	env.Summarizer = fake
	v := NewDiff(env.Head.Hash, nil)
	v.Width = 80 // set by Render
	at := len(headerLabels)

	cmd := loadUntilSummary(t, env, v)
	v.Stop()
	v.HandleMsg(env, cmd())
	if got := plainRow(env, v, at); !strings.HasSuffix(got, "Stopped") {
		t.Errorf("after stop: %q", got)
	}

	fake.err = errors.New("no model")
	old := loadUntilSummary(t, env, v)()
	cmd = loadUntilSummary(t, env, v)
	v.HandleMsg(env, old)
	if got := plainRow(env, v, at); !strings.HasSuffix(got, "Generating…") {
		t.Errorf("a superseded summary was shown: %q", got)
	}
	v.HandleMsg(env, cmd())
	Render(env, v, 80, 20)
	if s := v.Row(env, at)[1]; s.Role != theme.Warning || s.Text != "Not available: no model" {
		t.Errorf("error row = %+v", s)
	}
}

func TestWrapRows(t *testing.T) {
	got := wrapRows("one two three four five", 9, 2)
	if len(got) != 2 || got[0] != "one two" || !strings.HasSuffix(got[1], "…") {
		t.Errorf("wrapRows = %q", got)
	}
	if got := wrapRows("short", 9, 2); len(got) != 1 || got[0] != "short" {
		t.Errorf("wrapRows = %q", got)
	}
}
