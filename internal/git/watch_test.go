package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadSnapshot(t *testing.T) {
	tr := newTestRepo(t)
	tr.commit("a.txt", "a\n", "first")
	tr.commit("b.txt", "b\n", "second")
	ctx := context.Background()
	gitDir := filepath.Join(tr.dir, ".git")
	snap := func() *Snapshot {
		t.Helper()
		s, err := ReadSnapshot(ctx, tr.r, tr.dir, gitDir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	touch := func(name, content string, at time.Time) {
		t.Helper()
		tr.write(name, content)
		if err := os.Chtimes(filepath.Join(tr.dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().Add(-time.Hour)

	clean := snap()
	if len(clean.Files) != 0 || clean.Changed(clean) != "" {
		t.Fatalf("clean snapshot = %+v", clean)
	}
	if again := snap(); again.Sum != clean.Sum {
		t.Error("unchanged tree gave a different sum")
	}

	touch("a.txt", "a2\n", base)
	s1 := snap()
	if s1.Sum == clean.Sum || s1.Changed(clean) != "a.txt" {
		t.Fatalf("modify: changed = %q", s1.Changed(clean))
	}

	// Modifying the already modified file keeps git status unchanged; the
	// stamp still changes the sum.
	touch("a.txt", "a3 longer\n", base.Add(time.Minute))
	s2 := snap()
	if s2.Sum == s1.Sum || s2.Changed(s1) != "a.txt" {
		t.Fatalf("second modify: changed = %q", s2.Changed(s1))
	}

	// The most recently modified of several changed files wins.
	touch("b.txt", "b2\n", base.Add(2*time.Minute))
	touch("new.txt", "n\n", base.Add(3*time.Minute))
	s3 := snap()
	if got := s3.Changed(s2); got != "new.txt" {
		t.Errorf("changed = %q, want new.txt", got)
	}

	// Staging changes the index but no file stamp.
	tr.git("add", "b.txt")
	s4 := snap()
	if s4.Sum == s3.Sum || s4.Changed(s3) != "" {
		t.Errorf("stage: sum equal %v, changed = %q", s4.Sum == s3.Sum, s4.Changed(s3))
	}
}

func TestInsideRoot(t *testing.T) {
	root := filepath.FromSlash("/repo")
	if _, ok := insideRoot(root, "dir/file"); !ok {
		t.Error("dir/file rejected")
	}
	for _, p := range []string{"../x", "dir/../../x"} {
		if _, ok := insideRoot(root, p); ok {
			t.Errorf("%s accepted", p)
		}
	}
}
