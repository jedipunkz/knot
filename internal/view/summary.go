package view

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jedipunkz/knot/internal/theme"
)

// Summarizer describes a diff in natural language. partial reports that
// only a part of the diff was read.
type Summarizer interface {
	Summarize(ctx context.Context, diff []string) (text string, partial bool, err error)
}

const (
	// summaryRows is the fixed height of the summary. The rows are
	// reserved with the first batch of the diff, so the text arriving
	// later does not move the lines below it.
	summaryRows  = 4
	summaryLabel = "AI Summary:"
)

// diffSummary is the summary block of a diff view.
type diffSummary struct {
	at   int // index of the first reserved row
	rows int // reserved rows; 0 = no summary
	text string
	role theme.Role
}

func (s *diffSummary) set(role theme.Role, text string) { s.role, s.text = role, text }

func (s *diffSummary) contains(i int) bool { return i >= s.at && i < s.at+s.rows }

type summaryMsg struct {
	id      int
	gen     int // load generation of the summarized diff
	text    string
	partial bool
	err     error
}

func (m summaryMsg) ViewID() int { return m.id }

// reserve adds the summary rows to the first batch of a diff: below the
// commit header, or at the top (with a separator) when there is none.
// Output without a patch, such as a clean merge, gets no summary.
func (s *diffSummary) reserve(lines []string) []string {
	*s = diffSummary{}
	hasPatch := func(l string) bool { return strings.HasPrefix(l, "diff --") }
	if len(lines) < streamBatch && !slices.ContainsFunc(lines, hasPatch) {
		return lines
	}
	add := summaryRows
	if strings.HasPrefix(lines[0], "commit ") {
		for s.at < len(lines) && isCommitHeaderLine(lines[s.at]) {
			s.at++
		}
	} else {
		add++
	}
	s.rows = summaryRows
	s.set(theme.SummaryDim, "Generating…")
	return slices.Concat(lines[:s.at], make([]string, add), lines[s.at:])
}

// summarize starts the summary of the loaded diff. Closing or reloading
// the view and stop-loading cancel it.
func (v *DiffView) summarize(env *Env) tea.Cmd {
	ctx, id, gen := v.background(), v.ID, v.gen
	// Loaded lines are never modified in place, so sharing them is safe.
	diff := v.lines[v.summary.at+v.summary.rows:]
	s := env.Summarizer
	return func() tea.Msg {
		text, partial, err := s.Summarize(ctx, diff)
		return summaryMsg{id: id, gen: gen, text: text, partial: partial, err: err}
	}
}

func (v *DiffView) handleSummary(m summaryMsg) {
	switch {
	case v.stale(m.gen):
	case errors.Is(m.err, context.Canceled):
		v.summary.set(theme.SummaryDim, "Stopped")
	case m.err != nil:
		v.summary.set(theme.Warning, "Not available: "+m.err.Error())
	case m.partial:
		v.summary.set(theme.Summary, "(partial diff) "+m.text)
	default:
		v.summary.set(theme.Summary, m.text)
	}
}

// Row draws the summary rows, wrapped to the current width, and leaves the
// others to the text view.
func (v *DiffView) Row(env *Env, i int) []Seg {
	if !v.summary.contains(i) {
		return v.textView.Row(env, i)
	}
	width := v.Width - headerLabelWidth - 1
	if env.Opts.LineNumbers {
		width -= lineNumberWidth(v.Len()) + 1
	}
	k := i - v.summary.at
	label := ""
	if k == 0 {
		label = summaryLabel
	}
	segs := []Seg{{theme.SummaryDim, Fit(label, headerLabelWidth) + " "}}
	if lines := wrapRows(v.summary.text, max(width, 10), summaryRows); k < len(lines) {
		segs = append(segs, Seg{v.summary.role, lines[k]})
	}
	return segs
}

// wrapRows wraps s to at most rows lines; the last one ends with "…" when
// the text does not fit.
func wrapRows(s string, width, rows int) []string {
	lines := strings.Split(ansi.Wrap(s, width, ""), "\n")
	if len(lines) > rows {
		lines[rows-1] = ansi.Truncate(strings.Join(lines[rows-1:], " "), width, "…")
		lines = lines[:rows]
	}
	return lines
}
