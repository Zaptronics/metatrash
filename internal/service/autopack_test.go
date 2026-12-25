package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// packTestSpace is an owned space with a minimal service around it: the
// write queue, which packSpace runs in.
func packTestSpace(t *testing.T) (*Service, *repository) {
	t.Helper()
	s := &Service{writes: newSerialWrites(64), stop: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-s.stop:
		default:
			close(s.stop)
		}
		s.stopPacker()
		s.writes.Close()
	})
	r, err := provision(t.Context(), filepath.Join(t.TempDir(), "r.git"), Storage{
		MaxFiles: 1000, MaxFileBytes: 1 << 20, MaxCurrentTextBytes: 16 << 20, MaxRepositoryBytes: 1 << 30,
	}, []byte("# Agents\n"), "test", true)
	if err != nil {
		t.Fatal(err)
	}
	r.id, r.owner = strings.Repeat("ab", 16), "owner"
	return s, r
}

// packTestBase is text that compresses badly on its own but differs by one
// line between versions, like a space's files.json.
func packTestBase(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	buf := make([]byte, 32)
	for range 3000 {
		if _, err := rand.Read(buf); err != nil {
			t.Fatal(err)
		}
		b.WriteString(hex.EncodeToString(buf) + "\n")
	}
	return b.String()
}

func packTestCommits(t *testing.T, r *repository, base string, from, n int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		if err := bytesTestCommit(t, r, fmt.Sprintf("version %d\n%s", i, base), ""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAutoPackPacksABusySpace(t *testing.T) {
	s, r := packTestSpace(t)
	s.packs.threshold, s.packs.gap = 1<<20, time.Millisecond
	done := make(chan error, 4)
	s.packs.packed = func(_ *repository, err error) { done <- err }
	s.startPacker()
	base := packTestBase(t)

	// One version is about 200 kB of text, 100 kB loose: below the threshold.
	packTestCommits(t, r, base, 0, 1)
	s.notePack(r)
	if len(s.packs.order) != 0 {
		t.Fatal("a quiet space was flagged")
	}
	packTestCommits(t, r, base, 1, 30)
	loose, err := looseObjectBytes(r.path)
	if err != nil {
		t.Fatal(err)
	}
	// The estimate counts what commits added; provisioning's few objects
	// are left to the next full measurement.
	if got := r.loose.Load(); got > loose || loose-got > 64<<10 {
		t.Fatalf("loose estimate %d, on disk %d", got, loose)
	}
	head, err := r.head(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := bytesTestOracle(t, r)
	// Flagged once, however many commits note it.
	s.notePack(r)
	s.notePack(r)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("space was not packed")
	}
	select {
	case <-done:
		t.Fatal("space packed twice for one flag")
	case <-time.After(50 * time.Millisecond):
	}
	after := bytesTestOracle(t, r)
	if after*4 > before {
		t.Fatalf("pack saved too little: %d -> %d bytes", before, after)
	}
	if r.loose.Load() != 0 {
		t.Fatalf("loose estimate %d after packing", r.loose.Load())
	}
	if u := r.usage.snapshot().GitBytes; u != after {
		t.Fatalf("usage %d, repository %d: not measured again", u, after)
	}
	if !r.quota.valid || r.quota.bytes != after {
		t.Fatal("quota not measured again")
	}
	if got, err := r.head(t.Context()); err != nil || got != head {
		t.Fatalf("head moved: %s -> %s (%v)", head, got, err)
	}
	// History is all there and commits carry on.
	out, err := git(t.Context(), r.path, "", nil, "rev-list", "--count", branch)
	if err != nil || strings.TrimSpace(string(out)) != "32" {
		t.Fatalf("history after packing: %q %v", out, err)
	}
	if _, err := git(t.Context(), r.path, "", nil, "fsck", "--no-progress"); err != nil {
		t.Fatal(err)
	}
	packTestCommits(t, r, base, 31, 1)
	if r.loose.Load() == 0 {
		t.Fatal("commit after packing not counted")
	}
}

func TestAutoPackCombinesPacks(t *testing.T) {
	s, r := packTestSpace(t)
	for i := range autoPackMaxPacks {
		if err := bytesTestCommit(t, r, fmt.Sprintf("text %d\n", i), ""); err != nil {
			t.Fatal(err)
		}
		if err := s.packSpace(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	if n := packFiles(r.path); n != autoPackMaxPacks {
		t.Fatalf("%d packs, want %d", n, autoPackMaxPacks)
	}
	if err := bytesTestCommit(t, r, "last\n", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.packSpace(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if n := packFiles(r.path); n != 1 {
		t.Fatalf("%d packs after combining, want 1", n)
	}
}

func TestAutoPackOneAtATime(t *testing.T) {
	s, a := packTestSpace(t)
	_, b := packTestSpace(t)
	s.packs.threshold = 1
	for _, r := range []*repository{a, b} {
		if err := bytesTestCommit(t, r, "text\n", ""); err != nil {
			t.Fatal(err)
		}
	}
	// Not started: flags queue up in order, once each.
	s.notePack(a)
	s.notePack(b)
	s.notePack(a)
	if got := s.packs.next(); got != a {
		t.Fatal("oldest flag not first")
	}
	if got := s.packs.next(); got != b {
		t.Fatal("second flag lost")
	}
	if s.packs.next() != nil {
		t.Fatal("a space was queued twice")
	}
	// A configured (not owned) repository is never flagged.
	c, err := provision(t.Context(), filepath.Join(t.TempDir(), "c.git"), a.limits, []byte("# Agents\n"), "test", false)
	if err != nil {
		t.Fatal(err)
	}
	c.loose.Store(1 << 40)
	s.notePack(c)
	if s.packs.next() != nil {
		t.Fatal("configured repository flagged")
	}
}
