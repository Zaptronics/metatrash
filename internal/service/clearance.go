package service

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
)

// Space clearance (0.146.0): a second, independent check that a request
// only ever touches the spaces it was let into.
//
// The three doors to a space (siteSpaceLevel, agentSpaceAccess and
// serveOwnedBrowser) decide who may read or change it. Until now nothing
// checked again afterwards, so a route that picked the wrong repository,
// or a new route that skipped its door, could have handed one account's
// space to another. Now every HTTP request carries a clearance list. Each
// door, once it has said yes, writes the space and the level it granted
// there. The repository's own read and write entry points (head,
// loadSnapshot, blob, blobBatch, commitFilesLocked) then look at that list:
// an owned space that isn't on it, or a write where only reading was
// granted, is a breach of this rule.
//
// Work that doesn't come from an HTTP request (schedules, the agent
// runner, mail in, GitHub pulls, start-up) carries no list and isn't
// checked here: it acts for the space it was started for.
//
// global.clearance in metatrash.json picks what a breach does:
//
//	"log" (the default): write a SECURITY line to the journal, allow it.
//	"enforce": also refuse it as "not found".
//	"off": don't check.
//
// The configured spaces (the public space) belong to nobody and are
// readable by everyone, so only owned spaces are checked.

type clearanceMode int32

const (
	clearanceLog clearanceMode = iota
	clearanceEnforce
	clearanceOff
)

// clearanceSetting is the mode, set from global.clearance at start-up.
var clearanceSetting atomic.Int32

func setClearanceMode(s string) bool {
	switch s {
	case "", "log":
		clearanceSetting.Store(int32(clearanceLog))
	case "enforce":
		clearanceSetting.Store(int32(clearanceEnforce))
	case "off":
		clearanceSetting.Store(int32(clearanceOff))
	default:
		return false
	}
	return true
}

// clearanceBreach is called on every breach, after logging. Tests set it
// to fail on any breach.
var clearanceBreach func(spaceID, op string, write bool, cleared map[string]string)

type clearanceKey struct{}

type clearanceList struct {
	mu     sync.Mutex
	spaces map[string]string // space ID -> "read_only" or "read_write"
}

// withClearance starts an empty clearance list for one request.
func withClearance(ctx context.Context) context.Context {
	if _, ok := ctx.Value(clearanceKey{}).(*clearanceList); ok {
		return ctx
	}
	return context.WithValue(ctx, clearanceKey{}, &clearanceList{spaces: map[string]string{}})
}

// clearSpace records that a door let this request into a space. A later
// door for the same space may raise read_only to read_write, never lower it.
func clearSpace(ctx context.Context, spaceID, level string) {
	c, ok := ctx.Value(clearanceKey{}).(*clearanceList)
	if !ok || spaceID == "" {
		return
	}
	if level != "read_write" {
		level = "read_only"
	}
	c.mu.Lock()
	if c.spaces[spaceID] != "read_write" {
		c.spaces[spaceID] = level
	}
	c.mu.Unlock()
}

// clearedFor reports whether ctx may read (or, with write, change) the
// repository. It logs a breach, and refuses one only in enforce mode.
func (r *repository) clearedFor(ctx context.Context, op string, write bool) error {
	if r == nil || !r.owned || r.id == "" {
		return nil
	}
	mode := clearanceMode(clearanceSetting.Load())
	if mode == clearanceOff {
		return nil
	}
	c, ok := ctx.Value(clearanceKey{}).(*clearanceList)
	if !ok {
		return nil
	}
	c.mu.Lock()
	level, found := c.spaces[r.id]
	var cleared map[string]string
	if !found || (write && level != "read_write") {
		cleared = make(map[string]string, len(c.spaces))
		for k, v := range c.spaces {
			cleared[k] = v
		}
	}
	c.mu.Unlock()
	if cleared == nil {
		return nil
	}
	log.Printf("SECURITY space-clearance breach: op=%s space=%s write=%t cleared=%d enforce=%t", op, r.id, write, len(cleared), mode == clearanceEnforce)
	if clearanceBreach != nil {
		clearanceBreach(r.id, op, write, cleared)
	}
	if mode == clearanceEnforce {
		return missing()
	}
	return nil
}
