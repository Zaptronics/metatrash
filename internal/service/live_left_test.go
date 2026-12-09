package service

import (
	"testing"
	"time"
)

// An editor that left isn't brought back by a long poll of its own still on
// the way (0.125.3): it showed as a second cursor of the same person.
func TestLiveLeftEditorStaysGone(t *testing.T) {
	now := time.Now()
	d := &liveDocument{clients: map[string]*liveClient{}, left: map[string]time.Time{}, wake: make(chan struct{})}
	user := userAccount{ID: "u1"}
	if err := d.touch(user, "abc-1", now); err != nil || d.clients["abc-1"] == nil {
		t.Fatalf("first touch: %v", err)
	}
	delete(d.clients, "abc-1")
	d.left["abc-1"] = now
	if err := d.touch(user, "abc-1", now); err == nil || d.clients["abc-1"] != nil {
		t.Fatalf("touch after leaving brought the editor back (err %v)", err)
	}
	if err := d.touch(user, "abc-2", now); err != nil || d.clients["abc-2"] == nil {
		t.Fatalf("a new editor of the same person: %v", err)
	}
}
