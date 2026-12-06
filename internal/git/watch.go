package git

import (
	"context"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// FileStamp is the lstat result of a changed file, used to notice edits
// that leave the git status output unchanged (a modified file modified
// again).
type FileStamp struct {
	ModTime time.Time
	Size    int64
}

// Snapshot fingerprints the working tree state of a worktree: git status,
// the stamps of the files it lists and the index modification time.
type Snapshot struct {
	Sum   uint64
	Files map[string]FileStamp // path (slash separated, relative to the root) → stamp
}

// ReadSnapshot runs git status in r and stats the listed files under root.
// Files that vanished between the status and the stat are left out.
func ReadSnapshot(ctx context.Context, r Runner, root, gitDir string) (*Snapshot, error) {
	out, err := r.Output(ctx, StatusArgs...)
	if err != nil {
		return nil, err
	}
	h := fnv.New64a()
	h.Write(out)
	snap := &Snapshot{Files: map[string]FileStamp{}}
	for _, f := range ParseStatus(out).Files {
		full, ok := insideRoot(root, f.Path)
		if !ok {
			continue
		}
		// Lstat: a symlink is stamped itself, its target is never read.
		fi, err := os.Lstat(full)
		if err != nil {
			continue
		}
		st := FileStamp{ModTime: fi.ModTime(), Size: fi.Size()}
		snap.Files[f.Path] = st
		writeStamp(h, f.Path, st)
	}
	if fi, err := os.Stat(filepath.Join(gitDir, "index")); err == nil {
		writeStamp(h, "\x00index", FileStamp{ModTime: fi.ModTime(), Size: fi.Size()})
	}
	snap.Sum = h.Sum64()
	return snap, nil
}

func writeStamp(h interface{ Write([]byte) (int, error) }, path string, st FileStamp) {
	h.Write([]byte(path + "\x00" + strconv.FormatInt(st.ModTime.UnixNano(), 10) + "\x00" + strconv.FormatInt(st.Size, 10) + "\x00"))
}

// insideRoot joins root and the git path p and reports whether the result
// stays inside root.
func insideRoot(root, p string) (string, bool) {
	full := filepath.Join(root, filepath.FromSlash(p))
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return full, true
}

// Changed returns the most recently modified file that is new in s or whose
// stamp differs from prev, or "" when no file changed that way (only
// removals or index updates).
func (s *Snapshot) Changed(prev *Snapshot) string {
	best := ""
	var bestTime time.Time
	for p, st := range s.Files {
		if prev != nil {
			if old, ok := prev.Files[p]; ok && old.ModTime.Equal(st.ModTime) && old.Size == st.Size {
				continue
			}
		}
		if best == "" || st.ModTime.After(bestTime) || (st.ModTime.Equal(bestTime) && p < best) {
			best, bestTime = p, st.ModTime
		}
	}
	return best
}
