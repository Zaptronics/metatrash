package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// The bucket owner (0.109.0). Before 14 Nov 2026 a staging server shared its
// bucket with production, and its daily sweep removed production uploads its
// own (older) copy of the spaces did not name. The sweep now deletes only
// when files/owner.json in the bucket names this server's origin (accounts
// config "origin"): a clone or a second server sharing the bucket has its own
// origin, so it refuses, says so in the log, and deletes nothing. Nothing
// claims a bucket by itself: `metatrash virtual-files claim` on the server
// that owns it writes the marker.

const bucketOwnerKey = "files/owner.json"

// BucketOwner is the marker naming the server whose sweep may delete.
type BucketOwner struct {
	Origin    string    `json:"origin"`
	ClaimedAt time.Time `json:"claimedAt"`
}

// bucketStore is a bucket that can be read, written, listed and swept.
type bucketStore interface {
	objectStore
	objectSweeper
}

func sameOrigin(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "/")) }
	return norm(a) != "" && norm(a) == norm(b)
}

// readBucketOwner reads the marker; ok is false when there is none.
func readBucketOwner(ctx context.Context, store bucketStore) (owner BucketOwner, ok bool, err error) {
	objects, err := store.list(ctx, bucketOwnerKey)
	if err != nil {
		return owner, false, err
	}
	found := false
	for _, o := range objects {
		found = found || o.Key == bucketOwnerKey
	}
	if !found {
		return owner, false, nil
	}
	b, err := store.get(ctx, bucketOwnerKey)
	if err != nil {
		return owner, false, err
	}
	if err := json.Unmarshal(b, &owner); err != nil || owner.Origin == "" {
		return owner, false, fmt.Errorf("%s cannot be read", bucketOwnerKey)
	}
	return owner, true, nil
}

// sweepAllowed is nil when the bucket's marker names origin, else why the
// sweep must not delete.
func sweepAllowed(ctx context.Context, store bucketStore, origin string) error {
	if strings.TrimSpace(origin) == "" {
		return fmt.Errorf("this server has no origin (accounts config), so it cannot tell whether the bucket is its own")
	}
	owner, ok, err := readBucketOwner(ctx, store)
	if err != nil {
		return fmt.Errorf("bucket owner unknown: %v", err)
	}
	if !ok {
		return fmt.Errorf("the bucket has no %s; run `metatrash virtual-files claim` on the server that owns it", bucketOwnerKey)
	}
	if !sameOrigin(owner.Origin, origin) {
		return fmt.Errorf("the bucket belongs to %s, not this server (%s); another server shares it", owner.Origin, origin)
	}
	return nil
}

// claimBucket writes the marker for origin. A marker naming another server
// is replaced only with force.
func claimBucket(ctx context.Context, store bucketStore, origin string, now time.Time, force bool) (BucketOwner, error) {
	if strings.TrimSpace(origin) == "" {
		return BucketOwner{}, fmt.Errorf("this server has no origin in its accounts config")
	}
	owner, ok, err := readBucketOwner(ctx, store)
	if err != nil && !force {
		return BucketOwner{}, err
	}
	if ok && sameOrigin(owner.Origin, origin) {
		return owner, nil
	}
	if ok && !force {
		return owner, fmt.Errorf("the bucket already belongs to %s; check no other server uses it, then claim again with -force", owner.Origin)
	}
	owner = BucketOwner{Origin: strings.TrimRight(strings.TrimSpace(origin), "/"), ClaimedAt: now.UTC().Truncate(time.Second)}
	b, _ := json.MarshalIndent(owner, "", "  ")
	if err := store.put(ctx, bucketOwnerKey, "application/json", append(b, '\n')); err != nil {
		return BucketOwner{}, err
	}
	return owner, nil
}

// dryRunSweeper lists as its bucket does but only records removals.
type dryRunSweeper struct {
	objectSweeper
	removed []storedObject
	sizes   map[string]storedObject
}

func (d *dryRunSweeper) list(ctx context.Context, prefix string) ([]storedObject, error) {
	objects, err := d.objectSweeper.list(ctx, prefix)
	if d.sizes == nil {
		d.sizes = map[string]storedObject{}
	}
	for _, o := range objects {
		d.sizes[o.Key] = o
	}
	return objects, err
}

func (d *dryRunSweeper) remove(_ context.Context, key string) error {
	d.removed = append(d.removed, d.sizes[key])
	return nil
}
