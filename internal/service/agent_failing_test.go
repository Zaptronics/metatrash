package service

import (
	"context"
	"testing"
	"time"
)

// TestFailingRuns: the account menu counts an action's failed runs since it
// last worked, within a week (0.152.0).
func TestFailingRuns(t *testing.T) {
	store := &memoryJobStore{jobs: map[string]agentJob{}}
	a := &agentRunner{store: store}
	ctx := context.Background()
	now := time.Now().UTC()
	add := func(id, folder, action, status string, ago time.Duration) {
		t.Helper()
		if err := store.add(ctx, agentJob{ID: id, SpaceID: "s1", Folder: folder, Action: action, File: "f.md", Status: status, QueuedAt: now.Add(-ago), FinishedAt: now.Add(-ago)}); err != nil {
			t.Fatal(err)
		}
	}
	add("1", "inbox/", "email_inbox", jobDone, 3*time.Hour)
	add("2", "inbox/", "email_inbox", jobFailed, 2*time.Hour)
	add("3", "inbox/", "email_inbox", jobFailed, time.Hour)
	add("4", "notes/", "tidy", jobFailed, 2*time.Hour)
	add("5", "notes/", "tidy", jobDone, time.Hour) // put right since
	add("6", "old/", "sort", jobFailed, 8*24*time.Hour)
	n, err := a.failingRuns(ctx, "s1", now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("failing runs: %d, want 2", n)
	}
	if n, _ := a.failingRuns(ctx, "s2", now); n != 0 {
		t.Fatalf("another space: %d", n)
	}
}
