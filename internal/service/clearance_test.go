package service

import (
	"context"
	"strings"
	"testing"
)

// The clearance list on its own: a door's yes covers only that space and
// that level, and enforce mode refuses the rest as "not found".
func TestClearanceListRules(t *testing.T) {
	a := &repository{owned: true, id: strings.Repeat("a", 32)}
	b := &repository{owned: true, id: strings.Repeat("b", 32)}
	public := &repository{}
	breachAllowed.Store(a.id, true)
	breachAllowed.Store(b.id, true)
	defer breachAllowed.Delete(a.id)
	defer breachAllowed.Delete(b.id)
	defer setClearanceMode("")
	setClearanceMode("enforce")

	// Background work carries no list and is not checked.
	if err := a.clearedFor(context.Background(), "head", true); err != nil {
		t.Fatalf("background: %v", err)
	}
	ctx := withClearance(context.Background())
	if withClearance(ctx) != ctx {
		t.Fatal("a second withClearance must keep the request's list")
	}
	if err := a.clearedFor(ctx, "head", false); err == nil {
		t.Fatal("an empty list let a request read a space")
	}
	clearSpace(ctx, a.id, "read_only")
	if err := a.clearedFor(ctx, "blob", false); err != nil {
		t.Fatalf("cleared read: %v", err)
	}
	if err := a.clearedFor(ctx, "commit", true); err == nil {
		t.Fatal("read-only clearance let a request write")
	}
	if err := b.clearedFor(ctx, "blob", false); err == nil {
		t.Fatal("clearance for one space let a request read another")
	}
	clearSpace(ctx, a.id, "read_write")
	clearSpace(ctx, a.id, "read_only") // never lowers
	if err := a.clearedFor(ctx, "commit", true); err != nil {
		t.Fatalf("cleared write: %v", err)
	}
	if err := public.clearedFor(ctx, "commit", true); err != nil {
		t.Fatalf("configured spaces are not checked: %v", err)
	}
	if err := a.clearedFor(ctx, "commit", true); err != nil {
		t.Fatal(err)
	}
	// Log mode allows a breach (it is only written to the journal).
	setClearanceMode("log")
	if err := b.clearedFor(ctx, "blob", false); err != nil {
		t.Fatalf("log mode refused: %v", err)
	}
	setClearanceMode("off")
	if err := b.clearedFor(ctx, "blob", false); err != nil {
		t.Fatalf("off refused: %v", err)
	}
	if !setClearanceMode("enforce") || setClearanceMode("sometimes") {
		t.Fatal("setClearanceMode accepted the wrong values")
	}
}

// With enforce on, the ordinary ways in still work: every door writes its
// yes to the list before the space is read or changed.
func TestClearanceEnforcedDoorsAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	defer setClearanceMode("")
	setClearanceMode("enforce")
	stranger := w.user("stranger")
	ownerSession, memberSession, strangerSession := w.session(w.owner), w.session(w.member), w.session(stranger)

	// Apps and Sync (agentSpaceAccess): read and write.
	writePrivateReadme(w)
	token := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	if got := w.tool(token, "read", map[string]any{"space": w.ownedName, "path": "README.md"}, ""); !strings.Contains(readText(got), "# Private space") {
		t.Fatalf("app read: %v", got)
	}

	// The site API (siteSpaceLevel): the owner reads and writes, a member
	// reads the space they joined, a stranger finds nothing.
	owned := "/api/v1/site/spaces/" + w.ownedName
	if res := siteCall(w, "GET", owned+"/file?path=README.md", "", ownerSession, ""); res.Code != 200 {
		t.Fatalf("owner read: %d %s", res.Code, res.Body)
	}
	csrf := w.s.accounts.mac("site-api:" + ownerSession.Value)
	state := siteJSON(t, siteCall(w, "GET", owned+"/files", "", ownerSession, ""))["state"].(string)
	if res := siteCall(w, "PUT", owned+"/file?path=clearance.md", `{"text":"# Cleared\n","ifInState":"`+state+`"}`, ownerSession, csrf); res.Code != 201 {
		t.Fatalf("owner write: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "GET", "/api/v1/site/spaces/"+w.joinName+"/files", "", memberSession, ""); res.Code != 200 {
		t.Fatalf("member read: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "GET", owned+"/file?path=README.md", "", strangerSession, ""); res.Code != 404 {
		t.Fatalf("stranger read: %d", res.Code)
	}

	// The space's own pages (serveOwnedBrowser): the owner downloads the
	// space as a zip, which reads every file.
	if res := siteCall(w, "GET", "/spaces/"+w.ownedName+"/?export", "", ownerSession, ""); res.Code != 200 || res.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("owner zip: %d %v", res.Code, res.Header())
	}
}

// readText is the text in a read tool's answer.
func readText(got map[string]any) string {
	f, _ := got["file"].(map[string]any)
	return asString(f["text"])
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
