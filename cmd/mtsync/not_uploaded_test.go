package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A file the space refuses (here: the space at its storage limit) is kept in
// state.json and listed, named once in the log, tried again after
// retryRefused or at mtsync sync (poke), and cleared once it uploads or the
// local file goes.
func TestSyncKeepsRefusedUploads(t *testing.T) {
	fs, server := newFakeSpace(t)
	dir := t.TempDir()
	h := newVirtualHarness(t, server, dir)
	now := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	h.s.now = func() time.Time { return now }
	h.s.settle = 0
	full := "This space is limited to 1.0 GB by its owner and holds 1023.0 MB"
	fs.mu.Lock()
	fs.full = full
	fs.mu.Unlock()

	h.putBytes("pics/big.png", []byte("\x89PNG big"))
	h.put("notes.md", "notes\n")
	h.sync()
	if f := fs.files["notes.md"]; f == nil || f.text != "notes\n" {
		t.Fatalf("the rest did not upload: %+v; logs %v", f, h.logs)
	}
	list := h.s.notUploaded()
	if len(list) != 1 || list[0].Path != "pics/big.png" || list[0].Code != "space_limit" || list[0].Reason != full {
		t.Fatalf("notUploaded = %+v", list)
	}
	b, _ := os.ReadFile(h.s.statePath)
	if !strings.Contains(string(b), `"notUploaded"`) || !strings.Contains(string(b), `"pics/big.png"`) {
		t.Fatalf("state.json lacks the refused file: %s", b)
	}
	tries := fs.uploads["pics/big.png"]

	// Not offered again, nor named again, before retryRefused.
	h.sync()
	if fs.uploads["pics/big.png"] != tries {
		t.Fatal("offered again too soon")
	}
	if h.s.refusedDue(false) {
		t.Fatal("due too soon")
	}

	// After retryRefused it is offered again; still full, still listed,
	// named only once.
	now = now.Add(retryRefused + time.Second)
	if !h.s.refusedDue(false) {
		t.Fatal("not due after retryRefused")
	}
	h.sync()
	if fs.uploads["pics/big.png"] == tries {
		t.Fatal("not offered again after retryRefused")
	}
	named := 0
	for _, l := range h.logs {
		if strings.Contains(l, "pics/big.png was not uploaded: "+full) {
			named++
		}
	}
	if named != 1 || len(h.s.notUploaded()) != 1 {
		t.Fatalf("named %d times, list %+v; logs %v", named, h.s.notUploaded(), h.logs)
	}

	// mtsync sync (a poke) tries at once; with room made it uploads and
	// the notice clears.
	fs.mu.Lock()
	fs.full = ""
	fs.mu.Unlock()
	h.s.retryRefused = true
	if !h.s.refusedDue(false) {
		t.Fatal("a poke did not make it due")
	}
	h.sync()
	if _, ok := fs.files["pics/big.png"]; !ok {
		t.Fatalf("not uploaded once room was made; logs %v", h.logs)
	}
	if len(h.s.notUploaded()) != 0 {
		t.Fatalf("still listed: %+v", h.s.notUploaded())
	}

	// A refused file deleted locally is forgotten.
	fs.mu.Lock()
	fs.full = full
	fs.mu.Unlock()
	h.putBytes("gone.png", []byte("\x89PNG gone"))
	h.sync()
	if len(h.s.notUploaded()) != 1 {
		t.Fatalf("want gone.png listed: %+v", h.s.notUploaded())
	}
	os.Remove(h.dir + "/gone.png")
	h.sync()
	if len(h.s.notUploaded()) != 0 {
		t.Fatalf("deleted file still listed: %+v", h.s.notUploaded())
	}
}
