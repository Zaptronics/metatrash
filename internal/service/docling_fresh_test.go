package service

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Convert again (0.109.0): a fresh conversion ignores the stored Markdown
// and a failure's rest, replaces the Markdown, and says how it went; types
// Docling can't read are refused in words; each person has a limit.
func TestDoclingConvertAgain(t *testing.T) {
	w, _, objects, _ := webWorld(t)
	ctx := context.Background()
	q := newDoclingQueue(w.s, &doclingSettings{command: "/opt/x", version: "metatrash-docling 4 formats pdf,docx", ident: "abcdef012345", ocr: "auto", timeout: time.Minute, maxPages: 10, workers: 1, threads: 1, maxBytes: 1 << 20})
	var runs atomic.Int32
	var fail atomic.Bool
	q.run = func(ctx context.Context, name string) (string, error) {
		n := runs.Add(1)
		if fail.Load() {
			return "", errors.New("no text")
		}
		return "# Version " + string(rune('0'+n)) + "\n", nil
	}
	finished := make(chan error, 10)
	q.done = func(_ string, err error) { finished <- err }
	w.runner.docling = q
	qctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); q.wait() }()
	q.start(qctx)
	wait := func() error {
		t.Helper()
		select {
		case err := <-finished:
			return err
		case <-time.After(10 * time.Second):
			t.Fatal("conversion did not finish")
			return nil
		}
	}
	head, _ := w.repo.head(ctx)
	put, err := w.s.putVirtual(ctx, w.repo, w.repo.id, "reports/q3.pdf", head, []byte("%PDF-1.4 a report"), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	key := q.key(w.repo, *put.File.Virtual)
	if string(objects.objects[key]) != "# Version 1\n" {
		t.Fatalf("first: %q", objects.objects[key])
	}

	// Asked again: converted afresh, the stored Markdown and the read replaced.
	st, err := w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u1", true)
	if err != nil || (st.State != "queued" && st.State != "converting") {
		t.Fatalf("start: %v %+v", err, st)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if string(objects.objects[key]) != "# Version 2\n" || runs.Load() != 2 {
		t.Fatalf("fresh: %d %q", runs.Load(), objects.objects[key])
	}
	if st, _ := w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u1", false); st.State != "converted" {
		t.Fatalf("status: %+v", st)
	}
	if got := w.do(ctx, "read", Input{Path: "reports/q3.pdf"}, "").(ReadResult); !strings.Contains(got.File.Text, "Version 2") {
		t.Fatalf("read after: %q", got.File.Text)
	}

	// A failure is reported with its reason, and a later fresh try runs
	// although the file is resting.
	fail.Store(true)
	if _, err := w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := wait(); err == nil {
		t.Fatal("expected a failure")
	}
	st, _ = w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u1", false)
	if st.State != "failed" || st.Reason != "no_text" {
		t.Fatalf("failed: %+v", st)
	}
	if items := q.activity(w.repo, mustFiles(t, w.repo)); len(items) != 1 || items[0].Reason != "no_text" {
		t.Fatalf("activity: %+v", items)
	}
	fail.Store(false)
	if _, err := w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if text, ok, _ := q.text(ctx, w.repo, *put.File.Virtual); !ok || !strings.Contains(text, "Version 4") {
		t.Fatalf("after a failure, success clears the rest: %v %q", ok, text)
	}

	// Pictures and text files are refused in words; so is a missing file.
	head, _ = w.repo.head(ctx)
	if _, err := w.s.putVirtual(ctx, w.repo, w.repo.id, "reports/logo.png", head, testPNG, "image/png", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.convertAgain(ctx, w.repo, "reports/logo.png", "u1", true); err == nil || !strings.Contains(err.Error(), "a picture") {
		t.Fatalf("picture: %v", err)
	}
	if _, err := w.s.convertAgain(ctx, w.repo, "reports/nope.pdf", "u1", true); err == nil {
		t.Fatal("missing file converted")
	}

	// The limit per person.
	q.mu.Lock()
	for range freshPerHour {
		q.freshUse["u2"] = append(q.freshUse["u2"], time.Now())
	}
	q.mu.Unlock()
	if _, err := w.s.convertAgain(ctx, w.repo, "reports/q3.pdf", "u2", true); err == nil || !strings.Contains(err.Error(), "most allowed") {
		t.Fatalf("limit: %v", err)
	}

	// Plain words for errors.
	for err, want := range map[error]string{
		doclingRetrySoon{errors.New("converter not reachable")}: "unreachable",
		doclingRetrySoon{errors.New("converter answered 503")}:  "busy",
		errors.New("took longer than 10m0s"):                    "timeout",
		errors.New("no text"):                                   "no_text",
		errors.New("The file's content could not be fetched"):   "missing_content",
		errors.New("This file's stored copy is missing"):        "missing_content",
		errors.New("odd"): "error",
	} {
		if got := doclingReason(err); got != want {
			t.Errorf("%v: %s", err, got)
		}
	}
}
