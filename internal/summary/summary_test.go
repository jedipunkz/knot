package summary

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var smallDiff = []string{
	"commit 0123456789", "Author: T <t@example.com>", "",
	"    secret message", "---",
	" f.txt | 2 +-", " 1 file changed, 1 insertion(+), 1 deletion(-)", "",
	"diff --git a/f.txt b/f.txt", "index 1..2 100644", "--- a/f.txt", "+++ b/f.txt",
	"@@ -1 +1 @@", "-        old", "+        new",
}

// fakeFM returns a summarizer that runs a shell script in place of fm. The
// script runs in dir, where it can leave files for the test.
func fakeFM(t *testing.T, script string) (s *Summarizer, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir = t.TempDir()
	path := filepath.Join(dir, "fm")
	body := "#!/bin/sh\ncd '" + dir + "' || exit 99\necho run >> runs\n" + script + "\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return newSummarizer(path, 0), dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBuildInput(t *testing.T) {
	in, partial := buildInput(smallDiff, inputBudget)
	want := " f.txt | 2 +-\n 1 file changed, 1 insertion(+), 1 deletion(-)\n\n" +
		"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1 +1 @@\n-\t\told\n+\t\tnew\n"
	if in != want || partial {
		t.Errorf("input = %q partial=%v\nwant %q", in, partial, want)
	}
	if in, _ := buildInput([]string{"commit 1", "", "    message"}, inputBudget); in != "" {
		t.Errorf("input without a patch = %q", in)
	}
}

func TestBuildInputTruncatesFairly(t *testing.T) {
	var lines []string
	for f, n := range []int{2000, 3, 2000} {
		lines = append(lines, fmt.Sprintf("diff --git a/f%d b/f%d", f, f))
		for i := range n {
			lines = append(lines, fmt.Sprintf("+file %d line %d", f, i))
		}
	}
	in, partial := buildInput(lines, 3000)
	if !partial || len(in) > 3000 || len(in) < 2500 {
		t.Fatalf("partial=%v len=%d", partial, len(in))
	}
	for _, s := range []string{"+file 0 line 50\n", "+file 1 line 2\n", "+file 2 line 50\n"} {
		if !strings.Contains(in, s) {
			t.Errorf("input misses %q", s)
		}
	}
	if n := strings.Count(in, truncatedMark); n != 2 {
		t.Errorf("%d truncation marks, want 2", n)
	}

	// Many files: the diffstat is limited too and nothing overflows.
	lines = nil
	for i := range 1000 {
		lines = append(lines, fmt.Sprintf(" file%d | 1 +", i))
	}
	for i := range 1000 {
		lines = append(lines, fmt.Sprintf("diff --git a/file%d b/file%d", i, i), "+x")
	}
	if in, partial := buildInput(lines, 3000); !partial || len(in) > 3000 || in == "" {
		t.Errorf("many files: partial=%v len=%d", partial, len(in))
	}
}

func TestSummarizeRunsOnDeviceModelAndCaches(t *testing.T) {
	s, dir := fakeFM(t, `printf '%s\n' "$@" > args; cat > stdin; printf 'Renames\n \033[31mold\033[0m to new.\n'`)
	for range 2 {
		text, partial, err := s.Summarize(context.Background(), smallDiff)
		if err != nil || partial || text != "Renames [31mold[0m to new." {
			t.Fatalf("text=%q partial=%v err=%v", text, partial, err)
		}
	}
	if got := read(t, dir, "runs"); got != "run\n" {
		t.Errorf("fm ran more than once: %q", got)
	}
	want := "respond\n--model\nsystem\n--no-stream\n--greedy\n-i\n" + instructions + "\n"
	if got := read(t, dir, "args"); got != want {
		t.Errorf("args = %q", got)
	}
	if got := read(t, dir, "stdin"); !strings.Contains(got, "+\t\tnew\n") || strings.Contains(got, "secret message") {
		t.Errorf("stdin = %q", got)
	}
}

func TestSummarizeRetriesSmallerInput(t *testing.T) {
	s, dir := fakeFM(t, `n=$(wc -c); if [ "$n" -gt 5000 ]; then
echo "The session's transcript exceeded the model's context size" >&2; exit 1; fi; echo ok`)
	diff := []string{"diff --git a/f b/f"}
	for i := range 700 {
		diff = append(diff, fmt.Sprintf("+line %d", i))
	}
	text, partial, err := s.Summarize(context.Background(), diff)
	if err != nil || text != "ok" || !partial {
		t.Errorf("text=%q partial=%v err=%v", text, partial, err)
	}
	if got := read(t, dir, "runs"); got != "run\nrun\n" {
		t.Errorf("runs = %q", got)
	}
}

func TestSummarizeErrors(t *testing.T) {
	for _, tc := range []struct{ script, want string }{
		{"exit 69", "sudo fm license"},
		{"echo 'YOU HAVE NOT AGREED TO THE TERMS.' >&2; exit 1", "sudo fm license"},
		{"echo 'Error: The model is not available. Try again later.' >&2; exit 1", "Apple Intelligence"},
		{"echo \"The model's safety guardrails were triggered\" >&2; exit 1", "guardrails"},
		{"echo 'context size exceeded' >&2; exit 1", "too large"},
		{"echo 'something else' >&2; exit 1", "something else"},
		{"exit 3", "exit status 3"},
		{"exit 0", "no text"},
	} {
		s, _ := fakeFM(t, "cat > /dev/null\n"+tc.script)
		_, _, err := s.Summarize(context.Background(), smallDiff)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.script, err, tc.want)
		}
	}
}

func TestSummarizeCancel(t *testing.T) {
	// During the start delay fm is not run at all.
	s, dir := fakeFM(t, "echo ok")
	s.delay = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Summarize(ctx, smallDiff); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs")); err == nil {
		t.Error("fm ran although the summary was cancelled")
	}

	// A running fm is killed.
	s, dir = fakeFM(t, "exec sleep 30")
	ctx, cancel = context.WithCancel(context.Background())
	go func() {
		for range 500 {
			if _, err := os.Stat(filepath.Join(dir, "runs")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	if _, _, err := s.Summarize(ctx, smallDiff); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("cancelling took %v", d)
	}
}

func TestClean(t *testing.T) {
	if got := clean(" a\x1b[2J\n\tb\u202ec\x00 "); got != "a[2J bc" {
		t.Errorf("clean = %q", got)
	}
}
