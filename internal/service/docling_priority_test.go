package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"metatrash.com/metatrash/extension"
)

// TestDoclingUploadGoesFirst: an upload converts before a backlog of
// conversions that reads and the search index asked for, and a key queued
// in both lanes converts once (0.114.0).
func TestDoclingUploadGoesFirst(t *testing.T) {
	w, _, _, _ := webWorld(t)
	ctx := context.Background()
	var mu sync.Mutex
	var order []string
	started := make(chan struct{}, 1)
	gate := make(chan struct{})
	hook := &extension.Converter{Version: "test-compactor 1", Formats: []string{"pdf"},
		Convert: func(ctx context.Context, doc extension.ConvertDocument) (extension.Converted, error) {
			mu.Lock()
			order = append(order, doc.SHA256)
			first := len(order) == 1
			mu.Unlock()
			if first {
				started <- struct{}{}
				<-gate
			}
			return extension.Converted{Markdown: "# Converted\n"}, nil
		}}
	if err := w.s.validConverter(hook); err != nil {
		t.Fatal(err)
	}
	q := newDoclingQueue(w.s, converterSettings(hook))
	done := make(chan string, 20)
	q.done = func(key string, _ error) { done <- key }
	q.paired = func(int, error) {}
	w.runner.docling = q
	qctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); q.wait() }()
	q.start(qctx)

	bg := func(c string) VirtualInfo {
		v := VirtualInfo{SHA256: strings.Repeat(c, 64), Size: 10, Type: "application/pdf"}
		q.enqueue(w.repo, v)
		return v
	}
	bg("a")
	select {
	case <-started:
	case <-time.After(time.Minute):
		t.Fatal("the first background conversion did not start")
	}
	bg("b")
	bg("c")
	twice := bg("d")
	q.enqueueIn(w.repo, twice, true) // the same key, now urgent too
	head, _ := w.repo.head(ctx)
	if _, err := w.s.putVirtual(ctx, w.repo, w.repo.id, "uploads/report.pdf", head, []byte("%PDF-1.4 upload"), "", "", ""); err != nil {
		t.Fatal(err)
	}
	close(gate)
	for range 5 {
		select {
		case <-done:
		case <-time.After(time.Minute):
			t.Fatalf("conversions did not finish: %v", order)
		}
	}
	time.Sleep(200 * time.Millisecond) // a second copy of d would run now
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 5 {
		t.Fatalf("converted %d times, want 5 (d once): %v", len(order), order)
	}
	sha := func(c string) string { return strings.Repeat(c, 64) }
	upload := order[2]
	if order[0] != sha("a") || order[1] != sha("d") || upload == sha("b") || upload == sha("c") || order[3] != sha("b") || order[4] != sha("c") {
		t.Fatalf("want a, d (urgent), the upload, then b and c: %v", order)
	}
}
