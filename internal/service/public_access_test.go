package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// TestPublicConfig: "public" reads only on the space root, with known levels.
func TestPublicConfig(t *testing.T) {
	for _, bad := range []string{
		`{"public": {"tables": {"visits": "open"}}}`,
		`{"public": {"tables": {"sqlite_master": "read"}}}`,
		`{"public": {"tables": {"Bad DB.visits": "read"}}}`,
		`{"public": {"history": "yes"}}`,
		`{"public": {"other": true}}`,
	} {
		if _, err := parseFolderConfig(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	c, err := parseFolderConfig(`{"public": {"history": true, "tables": {"visits": "read", "sales.orders": "write", "Notes": "hidden"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	p := *c.Public
	if !p.historyOpen() || p.table("main", "VISITS") != tableRead || p.table("sales", "orders") != tableWrite || p.table("main", "orders") != tableHidden || p.table("main", "notes") != tableHidden || p.table("", "other") != tableHidden {
		t.Fatalf("levels: %+v", p)
	}
	if (publicConfig{}).historyOpen() {
		t.Fatal("history open by default")
	}

	s := openPublicTestService(t)
	ctx := context.Background()
	state := func() string {
		v, err := s.Dispatch(ctx, "public", "list", Input{})
		if err != nil {
			t.Fatal(err)
		}
		return v.(ListResult).State
	}
	text := "{\"inherit\": true, \"public\": {\"history\": true}}\n"
	if _, err := s.Dispatch(ctx, "public", "write", Input{Path: "notes/" + folderConfigName, Text: &text, IfInState: state()}); err == nil || !strings.Contains(err.Error(), "space root") {
		t.Fatalf("public below the root: %v", err)
	}
}

// TestPublicTablesForOutsiders: in the public space everyone is an outsider;
// tables are hidden unless the root opens them, and an outsider changes only
// rows of a "write" table (security sweep S-02).
func TestPublicTablesForOutsiders(t *testing.T) {
	s := openPublicTestService(t)
	ctx := context.Background()
	r := s.repos["public"]
	state := func() string {
		v, err := s.Dispatch(ctx, "public", "list", Input{})
		if err != nil {
			t.Fatal(err)
		}
		return v.(ListResult).State
	}
	member := func(text string) {
		t.Helper()
		if _, err := s.executeSQL(ctx, r, "public", "", "", text); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	member("CREATE TABLE prices (item TEXT, price REAL)")
	member("CREATE TABLE secrets (pw TEXT)")
	member("CREATE TABLE guestbook (name TEXT, note TEXT)")
	member("INSERT INTO secrets VALUES ('hunter2')")
	member("INSERT INTO prices VALUES ('tea', 4)")

	out := withAccessNote(ctx)
	noteOutsider(out)
	names := func() string {
		t.Helper()
		tables, err := s.databaseTables(out, r)
		if err != nil {
			t.Fatal(err)
		}
		var n []string
		for _, tb := range tables {
			n = append(n, tb.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != "" {
		t.Fatalf("hidden by default: %q", got)
	}
	dbs, err := s.listSpaceDatabases(out, r, "public")
	if err != nil || len(dbs.Databases) != 1 || len(dbs.Databases[0].Tables) != 0 {
		t.Fatalf("databases for an outsider: %+v %v", dbs, err)
	}
	if all, _ := s.databaseTables(ctx, r); len(all) != 3 {
		t.Fatalf("members see all: %v", all)
	}

	v, err := s.Dispatch(ctx, "public", "read", Input{Path: folderConfigName})
	if err != nil {
		t.Fatal(err)
	}
	root := v.(ReadResult).File.Text
	text := strings.Replace(root, "{", "{\"public\": {\"tables\": {\"prices\": \"read\", \"guestbook\": \"write\"}},", 1)
	person := context.WithValue(ctx, personWriteKey{}, true)
	visitor := withAccessNote(person)
	noteOutsider(visitor)
	if _, err := s.Dispatch(visitor, "public", "write", Input{Path: folderConfigName, Text: &text, IfInState: state()}); err == nil || !strings.Contains(err.Error(), "only the space's owner") {
		t.Fatalf("a visitor changed public: %v", err)
	}
	if _, err := s.Dispatch(ctx, "public", "write", Input{Path: folderConfigName, Text: &text, IfInState: state()}); err == nil {
		t.Fatal("an agent changed public")
	}
	if _, err := s.Dispatch(person, "public", "write", Input{Path: folderConfigName, Text: &text, IfInState: state()}); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "guestbook,prices" {
		t.Fatalf("opened: %q", got)
	}
	write := func(text, code string) {
		t.Helper()
		_, err := s.executeSQL(out, r, "public", "", "", text)
		var p *Error
		switch {
		case code == "" && err != nil:
			t.Fatalf("%s: %v", text, err)
		case code != "" && (!errors.As(err, &p) || p.Code != code):
			t.Fatalf("%s: wanted %s, got %v", text, code, err)
		}
	}
	write("INSERT INTO guestbook VALUES ('pat', 'hi')", "")
	write("UPDATE guestbook SET note = 'hello' WHERE name = 'pat'", "")
	write("DELETE FROM guestbook WHERE name = 'nobody'", "")
	write("INSERT INTO prices VALUES ('cake', 6)", "forbidden")
	write("UPDATE prices SET price = 0", "forbidden")
	write("INSERT INTO secrets VALUES ('x')", "sql_error")
	write("INSERT INTO guestbook SELECT pw, pw FROM secrets", "sql_error")
	write("INSERT INTO guestbook SELECT name, sql FROM pragma_table_info('secrets')", "sql_error")
	write("WITH g AS (SELECT * FROM guestbook) INSERT INTO prices SELECT name, 1 FROM g", "forbidden")
	write("INSERT INTO guestbook SELECT item, price FROM prices", "")
	write("CREATE TABLE mine (a TEXT)", "forbidden")
	write("DROP TABLE guestbook", "forbidden")
	write("ALTER TABLE guestbook ADD COLUMN x TEXT", "forbidden")
	if _, err := s.setTableLock(out, r, "", "guestbook", true); err == nil {
		t.Fatal("an outsider locked a table")
	}
	// Members are not affected.
	member("INSERT INTO secrets VALUES ('still mine')")

	// SQL reads see only open tables, when DuckDB is there.
	if testDuckDB() {
		s.sql = testSQLEngine(t)
		if _, err := s.executeSQL(out, r, "public", "", "", "SELECT * FROM prices"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.executeSQL(out, r, "public", "", "", "SELECT * FROM secrets"); err == nil {
			t.Fatal("an outsider read a hidden table")
		}
		if _, err := s.executeSQL(ctx, r, "public", "", "", "SELECT * FROM secrets"); err != nil {
			t.Fatalf("a member's read: %v", err)
		}
	}
}

// TestPublicAccessAgainstDatabase: a space shared on the web, through the
// site API: the owner's Share on the web summary and settings, hidden
// tables and History for outsiders, no presence or agent jobs for them
// (security sweep S-02, S-03, S-04).
func TestPublicAccessAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	site := "/api/v1/site/spaces/" + w.ownedName
	session := w.session(w.owner)
	csrf := siteToken(t, w, session)
	for _, q := range []string{"CREATE TABLE prices (item TEXT, price REAL)", "CREATE TABLE secrets (pw TEXT)", "INSERT INTO secrets VALUES ('hunter2')"} {
		if res := siteCall(w, "POST", site+"/sql", mustJSON(map[string]any{"sql": q}), session, csrf); res.Code != 200 {
			t.Fatalf("%s: %d %s", q, res.Code, res.Body)
		}
	}
	state := func() string {
		return siteJSON(t, siteCall(w, "GET", site+"/files", "", session, ""))["state"].(string)
	}
	put := func(path, text string) {
		t.Helper()
		res := siteCall(w, "PUT", site+"/file?path="+url.QueryEscape(path), mustJSON(map[string]any{"text": text, "ifInState": state()}), session, csrf)
		if res.Code >= 300 {
			t.Fatalf("put %s: %d %s", path, res.Code, res.Body)
		}
	}
	put("notes.md", "first\n")
	put("notes.md", "second\n")
	if _, err := w.db.db.ExecContext(context.Background(), "UPDATE metatrash_spaces SET visibility = 'web' WHERE space_id = ?", w.ownedID); err != nil {
		t.Fatal(err)
	}
	stranger := w.session(w.user("pub-stranger"))
	noteID := siteJSON(t, siteCall(w, "GET", site+"/file?path=notes.md", "", session, ""))["file"].(map[string]any)["id"].(string)

	// The owner's summary; nobody else gets it.
	sum := siteJSON(t, siteCall(w, "GET", site+"/publishing", "", session, ""))
	if sum["files"].(float64) < 1 || sum["commits"].(float64) < 2 || sum["history"] != false || len(sum["tables"].([]any)) != 2 {
		t.Fatalf("summary: %v", sum)
	}
	for _, tb := range sum["tables"].([]any) {
		if tb.(map[string]any)["public"] != tableHidden {
			t.Fatalf("a table open by default: %v", tb)
		}
	}
	if res := siteCall(w, "GET", site+"/publishing", "", stranger, ""); res.Code < 400 {
		t.Fatalf("a stranger read the summary: %d", res.Code)
	}
	if res := siteCall(w, "GET", site+"/publishing", "", nil, ""); res.Code < 400 {
		t.Fatalf("signed out read the summary: %d", res.Code)
	}

	// Outsiders: no tables, no History.
	outsiders := map[string]*http.Cookie{"signed out": nil, "stranger": stranger}
	for name, c := range outsiders {
		dbs := siteJSON(t, siteCall(w, "GET", site+"/databases", "", c, ""))["databases"].([]any)
		if len(dbs) != 1 || len(dbs[0].(map[string]any)["tables"].([]any)) != 0 {
			t.Fatalf("%s sees tables: %v", name, dbs)
		}
		wantCode(t, siteCall(w, "GET", site+"/history?id="+noteID, "", c, ""), 403, "history_hidden")
		// Deleted files and the usage split are history too (0.134.0).
		wantCode(t, siteCall(w, "GET", site+"/deleted", "", c, ""), 403, "history_hidden")
		wantCode(t, siteCall(w, "GET", site+"/usage", "", c, ""), 403, "history_hidden")
		files := siteJSON(t, siteCall(w, "GET", site+"/files", "", c, ""))
		if files["history"] != false {
			t.Fatalf("%s: list doesn't say history is hidden: %v", name, files["history"])
		}
	}
	hist := siteJSON(t, siteCall(w, "GET", site+"/history?id="+noteID, "", session, ""))
	entries := hist["entries"].([]any)
	if len(entries) < 2 {
		t.Fatalf("owner history: %v", hist)
	}
	old := entries[len(entries)-1].(map[string]any)["revision"].(string)
	wantCode(t, siteCall(w, "GET", site+"/file?path=notes.md&revision="+old, "", nil, ""), 403, "history_hidden")
	wantCode(t, siteCall(w, "GET", site+"/content?path=notes.md&revision="+old, "", nil, ""), 403, "history_hidden")
	if res := siteCall(w, "GET", site+"/file?path=notes.md&revision="+old, "", session, ""); res.Code != 200 {
		t.Fatalf("owner old revision: %d", res.Code)
	}
	if res := siteCall(w, "GET", site+"/deleted", "", session, ""); res.Code != 200 {
		t.Fatalf("owner deleted list: %d %s", res.Code, res.Body.String())
	}
	if files := siteJSON(t, siteCall(w, "GET", site+"/files", "", session, "")); files["history"] != nil {
		t.Fatalf("owner's list marks history: %v", files["history"])
	}

	// The owner opens History and one table.
	wantCode(t, siteCall(w, "POST", site+"/publishing", mustJSON(map[string]any{"ifInState": state(), "history": true, "tables": map[string]string{"prices": "read"}}), stranger, siteToken(t, w, stranger)), 403, "forbidden")
	res := siteCall(w, "POST", site+"/publishing", mustJSON(map[string]any{"ifInState": state(), "history": true, "tables": map[string]string{"prices": "read", "secrets": "hidden"}}), session, csrf)
	if res.Code != 200 {
		t.Fatalf("set: %d %s", res.Code, res.Body)
	}
	if got := siteJSON(t, res); got["history"] != true {
		t.Fatalf("after set: %v", got)
	}
	root := siteJSON(t, siteCall(w, "GET", site+"/file?path="+url.QueryEscape(folderConfigName), "", session, ""))["file"].(map[string]any)["text"].(string)
	if !strings.Contains(root, `"public"`) || !strings.Contains(root, `"prices": "read"`) || strings.Contains(root, "secrets") {
		t.Fatalf("root settings: %s", root)
	}
	for name, c := range outsiders {
		dbs := siteJSON(t, siteCall(w, "GET", site+"/databases", "", c, ""))["databases"].([]any)
		tables := dbs[0].(map[string]any)["tables"].([]any)
		if len(tables) != 1 || tables[0].(map[string]any)["name"] != "prices" {
			t.Fatalf("%s: %v", name, tables)
		}
		if res := siteCall(w, "GET", site+"/history?id="+noteID, "", c, ""); res.Code != 200 {
			t.Fatalf("%s history once open: %d", name, res.Code)
		}
		if files := siteJSON(t, siteCall(w, "GET", site+"/files", "", c, "")); files["history"] != nil {
			t.Fatalf("%s: history still marked hidden", name)
		}
	}
	// An agent can't change what is public.
	app := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	st := w.tool(app, "list", map[string]any{"space": w.ownedName}, "")["state"].(string)
	w.tool(app, "write", map[string]any{"space": w.ownedName, "path": folderConfigName, "text": "{\"public\": {\"tables\": {\"secrets\": \"read\"}}}\n", "ifInState": st}, "locked_setting")

	// Activity: outsiders don't see who is reading, and aren't seen.
	siteCall(w, "GET", site+"/activity?viewing=notes.md", "", session, "")
	for name, c := range outsiders {
		got := siteCall(w, "GET", site+"/activity?viewing=notes.md", "", c, "")
		if got.Code != 200 || strings.Contains(got.Body.String(), `"presence"`) {
			t.Fatalf("%s activity: %d %s", name, got.Code, got.Body)
		}
	}
	if got := siteCall(w, "GET", site+"/activity", "", session, ""); strings.Contains(got.Body.String(), "pub-stranger") {
		t.Fatalf("an outsider shown as reading: %s", got.Body)
	}
}

func testDuckDB() bool { return os.Getenv("METATRASH_TEST_DUCKDB") != "" }
