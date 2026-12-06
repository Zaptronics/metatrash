package service

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// metatrash spaces wipe-history (0.120.0): some files' history, history
// before a time, or all of it; files and IDs stay as they are now.
func TestWipeHistory(t *testing.T) {
	w := newRunnerWorld(t)
	ctx := context.Background()
	s, r := w.s, w.repo
	s.resets.dir = filepath.Join(t.TempDir(), "resets")
	g := func(args ...string) string {
		t.Helper()
		out, err := git(ctx, r.path, "", nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	contents := func(path string) []string {
		t.Helper()
		var out []string
		for _, c := range strings.Fields(g("rev-list", "--reverse", branch)) {
			if b, err := git(ctx, r.path, "", nil, "show", c+":"+path); err == nil {
				out = append(out, string(b))
			}
		}
		return out
	}
	snapshot := func() map[string]record {
		t.Helper()
		_, files, err := r.snapshot(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	w.write("a.md", "a1\n")
	w.write("Board/x.md", "x1\n")
	w.write("Board/x.md", "x2\n")
	w.write("gone.md", "soon gone\n")
	w.write("a.md", "a2\n")
	w.do(ctx, "delete", Input{Path: "gone.md"}, "")
	time.Sleep(1100 * time.Millisecond)
	cut := time.Now().Truncate(time.Second)
	w.write("Board/x.md", "x3\n")
	w.write("a.md", "a3\n")
	before := snapshot()
	tree := g("rev-parse", branch+"^{tree}")
	total := len(strings.Fields(g("rev-list", branch)))

	// Only Board's history before the cut: x.md is x2 in every commit until
	// then, so the commit that made x2 has nothing left to say.
	res, err := s.wipeHistory(ctx, r, cut, "Board")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(contents("Board/x.md"), ""); got != "x2\nx2\nx2\nx2\nx3\nx3\n" {
		t.Errorf("Board/x.md versions %q", got)
	}
	if got := strings.Join(contents("a.md"), ""); !strings.HasPrefix(got, "a1\n") || !strings.HasSuffix(got, "a3\n") {
		t.Errorf("a.md versions %q", got)
	}
	if res.After != total-1 || res.Backup == "" || g("rev-parse", branch+"^{tree}") != tree {
		t.Errorf("files wipe %+v (was %d commits)", res, total)
	}
	// Authors and times stay: the last commit is the one made after the cut.
	if at, _ := strconv.ParseInt(g("log", "-1", "--format=%ct", branch), 10, 64); at < cut.Unix() {
		t.Errorf("last commit's time %d", at)
	}

	// Everything before the cut: one commit, then the two after it.
	if _, err := s.wipeHistory(ctx, r, cut, ""); err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Fields(g("rev-list", branch))); n != 3 {
		t.Errorf("%d commits after wiping before the cut", n)
	}
	if first := g("log", "--reverse", "--format=%s", branch); !strings.HasPrefix(first, "History before ") {
		t.Errorf("first commit %q", first)
	}
	if got := strings.Join(contents("gone.md"), ""); got != "" {
		t.Errorf("a file deleted before the cut is still in history: %q", got)
	}
	if got := strings.Join(contents("a.md"), ""); got != "a2\na2\na3\n" {
		t.Errorf("a.md versions %q", got)
	}

	// All of it: one commit; the same files, IDs and text; writes go on.
	if _, err := s.wipeHistory(ctx, r, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if n := g("rev-list", "--count", branch); n != "1" {
		t.Errorf("%s commits after wiping all", n)
	}
	after := snapshot()
	for p, f := range before {
		if g, ok := after[p]; !ok || g.ID != f.ID || g.Blob != f.Blob {
			t.Errorf("%s changed", p)
		}
	}
	if len(after) != len(before) || w.read("a.md") != "a3\n" {
		t.Errorf("files after wiping: %d, a.md %q", len(after), w.read("a.md"))
	}
	w.write("a.md", "a4\n")
	if n := g("rev-list", "--count", branch); n != "2" {
		t.Errorf("%s commits after a write", n)
	}
	// Nothing to wipe: nothing changes, no backup.
	if res, err := s.wipeHistory(ctx, r, cut, ""); err != nil || res.Rewritten != 0 || res.Backup != "" {
		t.Errorf("second wipe %+v %v", res, err)
	}
}
