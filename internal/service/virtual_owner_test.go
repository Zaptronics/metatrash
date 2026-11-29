package service

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The sweep deletes only from a bucket whose owner marker names this
// server; the check lists current virtual files whose content is gone; the
// dry run deletes nothing.
func TestVirtualBucketOwnerAndCheck(t *testing.T) {
	w, _, objects, _ := webWorld(t)
	ctx := context.Background()
	head, err := w.repo.head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pic, err := w.s.putVirtual(ctx, w.repo, w.repo.id, "hr/logo.png", head, testPNG, "image/png", "", "")
	if err != nil {
		t.Fatal(err)
	}
	head = pic.NewState
	if _, err := w.s.putVirtual(ctx, w.repo, w.repo.id, "hr/notes.txt", head, []byte("hello\n"), "text/plain", "", ""); err != nil {
		t.Fatal(err)
	}
	prefix := "files/" + w.repo.id + "/"
	orphan := strings.Repeat("c", 64)
	objects.mu.Lock()
	objects.objects[prefix+orphan] = []byte("old")
	objects.mu.Unlock()

	// No marker: the sweep refuses and deletes nothing.
	if w.s.accounts == nil {
		w.s.accounts = &accounts{}
		t.Cleanup(func() { w.s.accounts = nil })
	}
	w.s.accounts.config.Origin = "https://collumii.example"
	now := time.Now().Add(48 * time.Hour)
	w.s.sweepVirtual(ctx, now)
	if len(objects.removed) != 0 {
		t.Fatalf("swept without an owner: %v", objects.removed)
	}
	if err := sweepAllowed(ctx, objects, "https://collumii.example"); err == nil || !strings.Contains(err.Error(), "claim") {
		t.Fatalf("no marker: %v", err)
	}

	// Another server's marker: refused, and claiming needs -force.
	if _, err := claimBucket(ctx, objects, "https://staging.example", now, false); err != nil {
		t.Fatal(err)
	}
	if err := sweepAllowed(ctx, objects, "https://collumii.example/"); err == nil || !strings.Contains(err.Error(), "staging.example") {
		t.Fatalf("other owner: %v", err)
	}
	w.s.sweepVirtual(ctx, now)
	if len(objects.removed) != 0 {
		t.Fatalf("swept another server's bucket: %v", objects.removed)
	}
	if _, err := claimBucket(ctx, objects, "https://collumii.example", now, false); err == nil {
		t.Fatal("claimed another server's bucket without force")
	}

	// The dry run reports the orphan and deletes nothing.
	space := AdminSpace{ID: w.repo.id, Owner: "dave", Slug: "hr"}
	vf := newVirtualFiles(objects, "https://collumii.example", "", []AdminSpace{space})
	dry := &dryRunSweeper{objectSweeper: objects}
	if _, err := sweepSpace(ctx, w.repo, dry, now); err != nil {
		t.Fatal(err)
	}
	if len(dry.removed) != 1 || dry.removed[0].Key != prefix+orphan || len(objects.removed) != 0 {
		t.Fatalf("dry run: %+v removed %v", dry.removed, objects.removed)
	}

	// Claimed by this server (with force): the sweep deletes the orphan only.
	if _, err := vf.Claim(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := vf.SweepAllowed(ctx); err != nil {
		t.Fatal(err)
	}
	w.s.sweepVirtual(ctx, now)
	if len(objects.removed) != 1 || objects.removed[0] != prefix+orphan {
		t.Fatalf("owner's sweep: %v", objects.removed)
	}
	if _, ok := objects.objects[bucketOwnerKey]; !ok {
		t.Fatal("the sweep removed the owner marker")
	}

	// The check: nothing missing, then the picture's content goes.
	missing, files, err := w.repo.missingVirtual(ctx, objects)
	if err != nil || files != 2 || len(missing) != 0 {
		t.Fatalf("check: %v %d %+v", err, files, missing)
	}
	var v *VirtualInfo
	index, err := w.repo.currentIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range index {
		if f.Path == "hr/logo.png" {
			v = f.Virtual
		}
	}
	objects.mu.Lock()
	delete(objects.objects, v.key(w.repo.id))
	objects.mu.Unlock()
	missing, _, err = w.repo.missingVirtual(ctx, objects)
	if err != nil || len(missing) != 1 || missing[0].Path != "hr/logo.png" || missing[0].Missing != "content" || missing[0].SHA256 != v.SHA256 || missing[0].Uploaded.IsZero() {
		t.Fatalf("missing: %v %+v", err, missing)
	}
}
