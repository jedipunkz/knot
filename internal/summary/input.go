package summary

import (
	"slices"
	"strings"
)

const truncatedMark = "[truncated]\n"

// buildInput reduces git show / git diff output to the diffstat and the
// patch, in at most budget bytes. The commit header and message are left
// out so that the summary describes the change itself. When the patch does
// not fit, every file keeps its beginning; partial reports that something
// was cut. The result is empty when there is no patch.
func buildInput(lines []string, budget int) (input string, partial bool) {
	first := slices.IndexFunc(lines, isFileStart)
	if first < 0 {
		return "", false
	}
	var stat strings.Builder
	for _, l := range lines[:first] {
		// Diffstat lines are indented by one space, message lines by four.
		if strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "    ") {
			stat.WriteString(l + "\n")
		}
	}
	head, cut := cutLines(stat.String(), budget/2)

	var files []string
	var cur strings.Builder
	for i, l := range lines[first:] {
		if i > 0 && isFileStart(l) {
			files = append(files, cur.String())
			cur.Reset()
		}
		if strings.HasPrefix(l, "index ") {
			continue
		}
		// The view expands tabs; indentation would use up the budget.
		cur.WriteString(strings.ReplaceAll(l, "    ", "\t") + "\n")
	}
	files = append(files, cur.String())

	limit := fairLimit(files, budget-len(head)-1)
	var out strings.Builder
	out.WriteString(head + "\n")
	for _, f := range files {
		text, c := cutLines(f, limit)
		out.WriteString(text)
		cut = cut || c
	}
	return out.String(), cut
}

func isFileStart(l string) bool { return strings.HasPrefix(l, "diff --") }

// cutLines returns at most limit bytes of s, ending on a complete line.
func cutLines(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	n := limit - len(truncatedMark)
	if n <= 0 {
		return "", true
	}
	n = strings.LastIndexByte(s[:n], '\n') + 1
	if n == 0 {
		return "", true
	}
	return s[:n] + truncatedMark, true
}

// fairLimit returns the per-file size limit with which files fit in total:
// what small files do not use goes to the larger ones.
func fairLimit(files []string, total int) int {
	sizes := make([]int, len(files))
	for i, f := range files {
		sizes[i] = len(f)
	}
	slices.Sort(sizes)
	for i, n := range sizes {
		share := total / (len(sizes) - i)
		if n > share {
			return share
		}
		total -= n
	}
	return sizes[len(sizes)-1]
}
