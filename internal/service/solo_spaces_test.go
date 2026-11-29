package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"metatrash.com/metatrash/extension"
)

// A solo space (0.108.0) is made once per account, at <username>/private,
// doesn't count against the allowance, is listed as the person's Private
// space, refuses every way of sharing it, and goes with the account.
func TestSoloSpacesAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	if !w.db.soloSpacesReady(ctx) {
		t.Skip("deploy/account-solo-spaces.sql not applied to the test database")
	}
	var host extension.Host = extensionHost{w.s}
	solo, ok := host.(extension.SoloSpaces)
	if !ok {
		t.Fatal("the Host doesn't offer SoloSpaces")
	}
	person := w.user("solo")
	space, err := solo.EnsureSoloSpace(ctx, person.ID, "Private space")
	if err != nil {
		t.Fatal(err)
	}
	if space.Space != person.Username+"/private" || space.Name != "Private space" || !idPattern.MatchString(space.ID) {
		t.Fatalf("solo space: %+v", space)
	}
	again, err := solo.EnsureSoloSpace(ctx, person.ID, "Another name")
	if err != nil || again != space {
		t.Fatalf("second ensure: %+v %v", again, err)
	}
	repo := w.s.ownedRepository(space.ID)
	if repo == nil || !repo.solo.Load() {
		t.Fatal("the solo space isn't loaded as solo")
	}

	// It doesn't count: the account's one allowed space can still be made.
	if _, err := w.s.createOwnedSpace(ctx, person.ID, "Work", randomName(t, "work-")); err != nil {
		t.Fatalf("first counted space refused: %v", err)
	}
	if _, err := w.s.createOwnedSpace(ctx, person.ID, "More", randomName(t, "more-")); err == nil || !strings.Contains(err.Error(), "allowance") {
		t.Fatalf("second counted space: %v", err)
	}

	// Lists mark it.
	spaces, err := w.db.accessibleSpaces(ctx, person)
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, s := range spaces {
		if s.Solo {
			marked++
			if s.ID != space.ID {
				t.Fatalf("wrong space marked: %+v", s)
			}
		}
	}
	if marked != 1 {
		t.Fatalf("%d spaces marked solo: %+v", marked, spaces)
	}
	session := siteJSON(t, siteCall(w, "GET", "/api/v1/site/session", "", w.session(person), ""))
	found := false
	for _, s := range session["spaces"].([]any) {
		item := s.(map[string]any)
		if item["space"] == space.Space {
			found = item["privateSpace"] == true
		} else if item["privateSpace"] != nil {
			t.Fatalf("another space marked private: %v", item)
		}
	}
	if !found {
		t.Fatalf("the session doesn't mark the Private space: %v", session)
	}
	overview := siteJSON(t, siteCall(w, "GET", "/api/v1/site/account", "", w.session(person), ""))
	if overview["canCreate"] == true {
		t.Fatalf("canCreate with the allowance used: %v", overview)
	}

	// Every way of sharing it is refused.
	refused := func(what string, err error) {
		t.Helper()
		if !soloRefusal(err) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err = w.db.inviteHuman(ctx, person.ID, space.ID, w.member.Email)
	refused("invite", err)
	refused("web", w.db.setSpaceVisibility(ctx, person.ID, space.ID, spaceWeb))
	if err := w.db.setSpaceVisibility(ctx, person.ID, space.ID, spacePrivate); err != nil {
		t.Fatalf("private stays allowed: %v", err)
	}
	_, err = w.db.moveSpace(ctx, person.ID, space.ID, w.member.Username, time.Now())
	refused("move", err)
	refused("offer", w.db.offerSpaceTransfer(ctx, person.ID, space.ID, w.member.ID, time.Now()))
	_, err = w.db.deleteOwnedSpace(ctx, person.ID, space.ID, "Private space", time.Now())
	refused("delete", err)
	if ok, err := w.db.isSoloSpace(ctx, w.ownedID); err != nil || ok {
		t.Fatalf("an ordinary space read as solo: %v %v", ok, err)
	}

	// The owner writes to it as to any space.
	head, err := repo.head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.mutate(ctx, repo, space.Space, "write", Input{Path: "note.md", Text: ptr("mine"), IfInState: head}); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Without a username there is none yet.
	nameless, err := w.db.FindOrCreate(ctx, randomName(t, "nameless-")+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := solo.EnsureSoloSpace(ctx, nameless.ID, "Private space"); !errors.Is(err, extension.ErrSoloNeedsUsername) {
		t.Fatalf("no username: %v", err)
	}

	// It goes with the account: deleting the account isn't blocked by it,
	// and the purge marks it deleted for the next purge of deleted spaces.
	loner := w.user("solo-loner")
	lonely, err := solo.EnsureSoloSpace(ctx, loner.ID, "Private space")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := w.db.requestAccountDeletion(ctx, loner.ID, now); err != nil {
		t.Fatalf("deletion blocked: %v", err)
	}
	if _, ok, err := w.db.purgeAccount(ctx, loner.ID, now.Add(time.Minute), now.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("purge: %v %v", ok, err)
	}
	var state string
	var deletedAt int64
	if err := w.db.db.QueryRowContext(ctx, "SELECT provisioning_state, deleted_at FROM metatrash_spaces WHERE space_id = ?", lonely.ID).Scan(&state, &deletedAt); err != nil {
		t.Fatal(err)
	}
	if state != "deleted" || deletedAt > now.Add(-deletedSpaceHold+time.Hour).Unix() {
		t.Fatalf("after the purge: %s at %d", state, deletedAt)
	}
}
