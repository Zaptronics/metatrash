package service

import (
	"context"
	"strings"
	"testing"
)

// The public space at its own address with its own title (0.149.0): pages
// at /spaces/demo/, old /spaces/public/ links redirect there, agents still
// call it "public", and nobody can take the address as a username.
func TestPublicSpaceAddressAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	sc := w.s.config.Spaces["public"]
	sc.Title, sc.Address = "Collumii demo", "demo"
	w.s.config.Spaces["public"] = sc
	session := w.session(w.owner)
	csrf := siteToken(t, w, session)

	for path, want := range map[string]string{
		"/spaces/public":                 "/spaces/demo/",
		"/spaces/public/":                "/spaces/demo/",
		"/spaces/public/notes/a%20b.md":  "/spaces/demo/notes/a%20b.md",
		"/spaces/public/README.md?raw":   "/spaces/demo/README.md?raw",
		"/spaces/public/?path=README.md": "/spaces/demo/?path=README.md",
	} {
		res := siteCall(w, "GET", path, "", nil, "")
		if res.Code != 301 || res.Header().Get("Location") != want {
			t.Fatalf("%s: %d %q, want 301 %q", path, res.Code, res.Header().Get("Location"), want)
		}
	}
	// A space owned by someone whose name starts with the address is not it.
	if res := siteCall(w, "GET", "/spaces/demonstration/x/", "", nil, ""); res.Code == 301 || strings.Contains(res.Header().Get("Location"), "/spaces/demo/") {
		t.Fatalf("prefix: %d %s", res.Code, res.Header().Get("Location"))
	}

	site := "/api/v1/site/spaces/public"
	state := siteJSON(t, siteCall(w, "GET", site+"/files", "", session, ""))["state"].(string)
	if res := siteCall(w, "PUT", site+"/file?path=README.md", `{"text": "# Welcome\n", "ifInState": "`+state+`"}`, session, csrf); res.Code != 201 {
		t.Fatalf("write README: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "GET", "/spaces/demo/README.md?format=md", "", nil, ""); res.Code != 200 || !strings.Contains(res.Body.String(), "# Welcome") {
		t.Fatalf("file at the address: %d %s", res.Code, res.Body)
	}
	// A browser gets the app, its files under /spaces/public inside and
	// the address bar under /spaces/demo.
	if appBuildOnce() != nil {
		res := siteCall(w, "GET", "/spaces/demo/README.md", "", nil, "", "Accept", "text/html")
		body := res.Body.String()
		if res.Code != 200 || !strings.Contains(body, `&#34;root&#34;:&#34;/spaces/public&#34;`) || !strings.Contains(body, `&#34;addressRoot&#34;:&#34;/spaces/demo&#34;`) || !strings.Contains(body, "README.md — Collumii demo") || !strings.Contains(res.Header().Get("Link"), "</spaces/demo/README.md?format=md>") {
			t.Fatalf("app page: %d %v %s", res.Code, res.Header(), body)
		}
	}
	// The address answers as the public space: its folder's Markdown names
	// the title and links at the address.
	res := siteCall(w, "GET", "/spaces/demo/llms.txt", "", nil, "")
	body := res.Body.String()
	if res.Code != 200 || !strings.Contains(body, "Collumii demo") || !strings.Contains(body, "/spaces/demo/") || strings.Contains(body, "/spaces/public/") {
		t.Fatalf("folder at the address: %d %s", res.Code, body)
	}
	// Its bare address gets the slash at the address, not /spaces/public/.
	if res := siteCall(w, "GET", "/spaces/demo", "", nil, ""); res.Code != 308 || res.Header().Get("Location") != "/spaces/demo/" {
		t.Fatalf("bare address: %d %s", res.Code, res.Header().Get("Location"))
	}
	// The site API and apps keep the name "public"; apps see the title.
	if res := siteCall(w, "GET", "/api/v1/site/spaces/public/files", "", nil, ""); res.Code != 200 {
		t.Fatalf("site API: %d %s", res.Code, res.Body)
	}
	spaces, err := w.s.listConnectedSpaces(context.Background(), oauthIdentity{})
	if err == nil && (spaces.Spaces[0].Space != "public" || spaces.Spaces[0].Name != "Collumii demo") {
		t.Fatalf("apps' list: %+v", spaces.Spaces[0])
	}

	// The address is a reserved username.
	fresh, err := w.db.FindOrCreate(context.Background(), randomName(t, "newcomer")+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	freshSession := w.session(fresh)
	check := siteJSON(t, siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"demo"}`, freshSession, siteToken(t, w, freshSession)))
	if check["available"] != false || !strings.Contains(check["message"].(string), "reserved") {
		t.Fatalf("check demo: %v", check)
	}
	if err := w.s.chooseUsername(context.Background(), fresh.ID, "Demo"); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("chose the demo's address: %v", err)
	}
}

// Getting started (0.149.0): a suggested username and a check as it's typed.
func TestUsernameSuggestionAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	local := randomName(t, "pat")
	fresh, err := w.db.FindOrCreate(ctx, local+"+news@example.com")
	if err != nil {
		t.Fatal(err)
	}
	session := w.session(fresh)
	csrf := siteToken(t, w, session)
	if s := siteJSON(t, siteCall(w, "GET", "/api/v1/site/session", "", session, "")); s["needsUsername"] != true {
		t.Fatalf("session of a new account: %v, want needsUsername", s)
	}
	got := siteJSON(t, siteCall(w, "GET", "/api/v1/site/account/username", "", session, ""))
	if got["suggestion"] != local || got["username"] != nil {
		t.Fatalf("suggestion: %v, want %s", got, local)
	}
	// Taken: the next one.
	other, err := w.db.FindOrCreate(ctx, randomName(t, "other")+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.db.ChooseUsername(ctx, other.ID, local); err != nil {
		t.Fatal(err)
	}
	if got := siteJSON(t, siteCall(w, "GET", "/api/v1/site/account/username", "", session, "")); got["suggestion"] != local+"-2" {
		t.Fatalf("after taken: %v", got)
	}
	for name, want := range map[string]any{local: false, local + "-2": true, "ab": false, "admin": false, "Bad Name": false} {
		check := siteJSON(t, siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"`+name+`"}`, session, csrf))
		if check["available"] != want {
			t.Fatalf("check %q: %v, want %v", name, check, want)
		}
	}
	// A refused name comes back with free ones close to it.
	taken := siteJSON(t, siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"`+local+`"}`, session, csrf))
	if others, _ := taken["suggestions"].([]any); len(others) != 3 || others[0] != local+"-2" || others[1] != local+"-3" {
		t.Fatalf("taken: %v", taken)
	}
	tidied := siteJSON(t, siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"`+strings.ToUpper(local)+` Bee!"}`, session, csrf))
	if others, _ := tidied["suggestions"].([]any); len(others) == 0 || others[0] != local+"-bee" {
		t.Fatalf("tidied: %v", tidied)
	}
	// A chosen username is what the route answers from then on.
	if err := w.db.ChooseUsername(ctx, fresh.ID, local+"-2"); err != nil {
		t.Fatal(err)
	}
	if got := siteJSON(t, siteCall(w, "GET", "/api/v1/site/account/username", "", session, "")); got["username"] != local+"-2" || got["suggestion"] != nil {
		t.Fatalf("chosen: %v", got)
	}
	if res := siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"zz-free"}`, session, csrf); res.Code != 409 {
		t.Fatalf("check after choosing: %d %s", res.Code, res.Body)
	}
	if s := siteJSON(t, siteCall(w, "GET", "/api/v1/site/session", "", session, "")); s["needsUsername"] != nil {
		t.Fatalf("session after choosing: %v", s)
	}
}

func TestUsernameBase(t *testing.T) {
	for email, want := range map[string]string{
		"Dave@example.com":             "dave",
		"dave.zap+news@example.com":    "dave-zap",
		"__x..y__@example.com":         "x-y",
		"jo@example.com":               "jo",
		strings.Repeat("a", 40) + "@x": strings.Repeat("a", 28),
	} {
		if got := usernameBase(email); got != want {
			t.Fatalf("%s: %q, want %q", email, got, want)
		}
	}
}

func TestPublicAddressConfig(t *testing.T) {
	for _, c := range []struct {
		title, address string
		ok             bool
	}{
		{"Collumii demo", "demo", true},
		{"", "", true},
		{"Two\nlines", "", false},
		{"", "public", false},
		{"", "admin", false},
		{"", "Demo", false},
		{"", "a", false},
	} {
		sc := SpaceConfig{Visibility: "public", Title: c.title, Address: c.address}
		err := checkPublicNaming("public", sc)
		if (err == nil) != c.ok {
			t.Fatalf("%q %q: %v", c.title, c.address, err)
		}
	}
	if checkPublicNaming("notes", SpaceConfig{Visibility: "private", Title: "x"}) == nil {
		t.Fatal("a private space took a title")
	}
}
