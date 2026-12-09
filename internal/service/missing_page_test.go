package service

import (
	"context"
	"strings"
	"testing"
)

// A person whose page has gone (a deleted file, a space they can't open, the
// last place a sign-in reopens) gets a page that says so and offers a way
// on, not a bare JSON 404 (0.108.1 redirected; 0.125.1 shows a 404 page,
// also in the public space). Programs still get the JSON 404.
func TestMissingPageShowsPage(t *testing.T) {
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
	wantPage := func(path string, cookie any, home string) {
		t.Helper()
		res := siteCall(w, "GET", path, "", session, "", navigate...)
		if cookie != nil {
			res = siteCall(w, "GET", path, "", strangerSession, "", navigate...)
		}
		body := res.Body.String()
		if res.Code != 404 || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/html") || !strings.Contains(body, "This page isn") || !strings.Contains(body, `href="/spaces/"`) || strings.Contains(body, "http-equiv=\"refresh\"") {
			t.Fatalf("%s: %d %q, want the 404 page (%s)", path, res.Code, res.Header().Get("Content-Type"), body)
		}
		offers := strings.Contains(body, "the space&#39;s home page") || strings.Contains(body, "the space's home page")
		// A guided tour's page goes back to the space home from here (0.83.0 Viewer).
		if (home != "") != strings.Contains(body, `/assets/tour-return.js`) {
			t.Fatalf("%s: tour-return script want %v: %s", path, home != "", body)
		}
		if home != "" && (!offers || !strings.Contains(body, `href="`+home+`"`)) || home == "" && offers {
			t.Fatalf("%s: space home link want %q: %s", path, home, body)
		}
	}
	root := "/spaces/" + name + "/"
	wantPage(root+"gone.md", nil, root)
	wantPage(root+"gone/", nil, root)
	wantPage(root+"gone.md?unknown", nil, "")
	wantPage("/spaces/"+owner.Username+"/"+randomName(t, "nothing-")+"/README.md", nil, "")
	wantPage(root+"README.md", true, "")
	// The public space's pages go away too (the nightly reset).
	wantPage("/spaces/public/gone-"+randomName(t, "p")+".md", nil, "/spaces/public/")
	wantPage("/spaces/public/gone-"+randomName(t, "p")+"/", nil, "/spaces/public/")
	// The page itself still opens, and programs still get the 404.
	if res := siteCall(w, "GET", root+"README.md", "", session, "", navigate...); res.Code != 200 {
		t.Fatalf("README page: %d", res.Code)
	}
	wantCode(t, siteCall(w, "GET", root+"gone.md", "", session, ""), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"gone.md?format=md", "", session, "", navigate...), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"gone.png?raw", "", session, "", navigate...), 404, "not_found")
	wantCode(t, siteCall(w, "GET", root+"README.md", "", strangerSession, ""), 404, "not_found")
	wantCode(t, siteCall(w, "GET", "/spaces/public/gone.md", "", session, ""), 404, "not_found")
}
