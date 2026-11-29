package service

import (
	"context"
	"testing"
)

// A person whose page has gone (a deleted file, a space they can't open, the
// last place a sign-in reopens) lands somewhere they can carry on, not on a
// bare JSON 404 (0.108.1). Programs still get the 404.
func TestMissingPageRedirects(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	owner, stranger := w.user("owner-"), w.user("stranger-")
	slug := randomName(t, "notes-")
	if _, err := w.s.createOwnedSpace(ctx, owner.ID, "Notes", slug); err != nil {
		t.Fatal(err)
	}
	name := owner.Username + "/" + slug
	site := "/api/v1/site/spaces/" + name
	session, strangerSession := w.session(owner), w.session(stranger)
	csrf := siteToken(t, w, session)
	state := siteJSON(t, siteCall(w, "GET", site+"/files", "", session, ""))["state"].(string)
	if res := siteCall(w, "PUT", site+"/file?path=README.md", `{"text": "# Notes\n", "ifInState": "`+state+`"}`, session, csrf); res.Code != 201 {
		t.Fatalf("write README: %d %s", res.Code, res.Body)
	}
	navigate := []string{"Sec-Fetch-Mode", "navigate", "Accept", "text/html"}
	wantRedirect := func(path string, cookie any, want string) {
		t.Helper()
		res := siteCall(w, "GET", path, "", session, "", navigate...)
		if cookie != nil {
			res = siteCall(w, "GET", path, "", strangerSession, "", navigate...)
		}
		if res.Code != 302 || res.Header().Get("Location") != want {
			t.Fatalf("%s: %d to %q, want 302 to %q (%s)", path, res.Code, res.Header().Get("Location"), want, res.Body)
		}
	}
	root := "/spaces/" + name + "/"
	wantRedirect(root+"gone.md", nil, root)
	wantRedirect(root+"gone/", nil, root)
	wantRedirect("/spaces/"+owner.Username+"/"+randomName(t, "nothing-")+"/README.md", nil, "/spaces/")
	wantRedirect(root+"README.md", true, "/spaces/")
	// The page itself still opens, and programs still get the 404.
	if res := siteCall(w, "GET", root+"README.md", "", session, "", navigate...); res.Code != 200 {
		t.Fatalf("README page: %d", res.Code)
	}
	wantCode(t, siteCall(w, "GET", root+"gone.md", "", session, ""), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"gone.md?format=md", "", session, "", navigate...), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"gone.png?raw", "", session, "", navigate...), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"README.md", "", strangerSession, ""), 404, "not_found")
}
