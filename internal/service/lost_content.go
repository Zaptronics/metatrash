package service

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Virtual files whose stored copy is gone (0.154.0, Dave 2026-12-22). A
// fetch the bucket answers 404 used to say "could not be fetched; try again
// later", and trying again never helped. Now the answer says what to do, and
// the space's activity line lists the file with the failures until someone
// uploads it again (its content changes) or deletes it. The answer keeps
// 503 "unavailable", which mtsync 0.152.2 skips on.
//
// The set is per process and in memory, like the conversion notes: the
// first fetch after a restart finds a lost file again. `mt virtual-files
// check` (virtual_check.go) lists every one at once.

// errObjectMissing is the bucket saying it has no such object (404).
var errObjectMissing = errors.New("downloads bucket has no such object")

const lostContentMax = 500

// lostContent holds, per space ID, the content hashes found missing and
// when; the zero value is ready.
type lostContent struct {
	mu     sync.Mutex
	spaces map[string]map[string]time.Time
}

func (l *lostContent) add(space, sha string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.spaces == nil {
		l.spaces = map[string]map[string]time.Time{}
	}
	m := l.spaces[space]
	if m == nil {
		m = map[string]time.Time{}
		l.spaces[space] = m
	}
	if _, ok := m[sha]; !ok && len(m) >= lostContentMax {
		return
	}
	m[sha] = time.Now()
}

func (l *lostContent) list(space string) map[string]time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range l.spaces[space] {
		out[k] = v
	}
	return out
}

// forget drops hashes no file of the space names any more.
func (l *lostContent) forget(space string, keep map[string]bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for sha := range l.spaces[space] {
		if !keep[sha] {
			delete(l.spaces[space], sha)
		}
	}
	if len(l.spaces[space]) == 0 {
		delete(l.spaces, space)
	}
}

const lostContentHint = "Upload the file again under the same name to put it back, or delete it."

// contentFetchFailed is the answer when a virtual file's content can't be
// had: lost for good (noted for the activity line), or not just now.
func (s *Service) contentFetchFailed(r *repository, v VirtualInfo, err error) *Error {
	if errors.Is(err, errObjectMissing) {
		if r != nil && r.id != "" {
			s.lost.add(r.id, v.SHA256)
		}
		return problem(503, "unavailable", "This file's stored copy is missing, so it can't be opened. "+lostContentHint)
	}
	return problem(503, "unavailable", "The file's content could not be fetched just now; try again in a few minutes.")
}

// lostActivity lists the space's files whose stored copy was found missing,
// as failures on the activity line.
func (s *Service) lostActivity(ctx context.Context, r *repository) []ActivityItem {
	lost := s.lost.list(r.id)
	if len(lost) == 0 {
		return nil
	}
	index, err := r.currentIndex(ctx)
	if err != nil {
		return nil
	}
	var items []ActivityItem
	keep := map[string]bool{}
	for _, f := range index {
		if f.Virtual == nil {
			continue
		}
		at, ok := lost[f.Virtual.SHA256]
		if !ok {
			continue
		}
		keep[f.Virtual.SHA256] = true
		items = append(items, ActivityItem{Kind: "file", Path: f.Path, State: "failed", Since: stamp(at),
			Message: "Its stored copy is missing from storage, so it can't be opened or synced.", Hint: lostContentHint})
	}
	s.lost.forget(r.id, keep)
	return items
}
