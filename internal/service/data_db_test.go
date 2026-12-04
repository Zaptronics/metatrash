package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"metatrash.com/metatrash/extension"
)

func TestSortSQL(t *testing.T) {
	for _, c := range []struct {
		text, verb string
		write      bool
		count      int
	}{
		{"SELECT 1", "SELECT", false, 1},
		{"select 1;", "SELECT", false, 1},
		{"  -- note\n/* x */ insert into t values (1)", "INSERT", true, 1},
		{"WITH a AS (SELECT 1) INSERT INTO t SELECT * FROM a", "INSERT", true, 1},
		{"WITH a AS (DELETE FROM t) SELECT 1", "SELECT", false, 1},
		{"SELECT ';' AS x", "SELECT", false, 1},
		{`SELECT "a;b" FROM [c;d]`, "SELECT", false, 1},
		{"INSERT INTO t VALUES (1); DROP TABLE t", "INSERT", true, 2},
		{"INSERT INTO t VALUES ((1; ATTACH 'x' AS y", "INSERT", true, 2},
		{"ATTACH 'x' AS y", "ATTACH", false, 1},
		{"create table t (a)", "CREATE", true, 1},
		{"", "", false, 0},
	} {
		st := sortSQL(c.text)
		if st.verb != c.verb || st.write != c.write || st.count != c.count {
			t.Errorf("%q: %+v", c.text, st)
		}
	}
}

func TestSpaceDatabase(t *testing.T) {
	s := openPublicTestService(t)
	r := s.repos["public"]
	person := withAuthor(context.Background(), func() changeAuthor { return changeAuthor{Name: "dave", Kind: "person"} })
	agent := withAuthor(context.Background(), func() changeAuthor { return changeAuthor{Name: "dave", App: "Claude", Kind: "agent"} })
	run := func(ctx context.Context, text string) (SQLWriteResult, error) {
		t.Helper()
		v, err := s.executeSQL(ctx, r, "public", "", "", text)
		if err != nil {
			return SQLWriteResult{}, err
		}
		w, ok := v.(SQLWriteResult)
		if !ok {
			t.Fatalf("%q: not a write: %#v", text, v)
		}
		return w, nil
	}
	must := func(ctx context.Context, text string) SQLWriteResult {
		t.Helper()
		w, err := run(ctx, text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		return w
	}
	refused := func(ctx context.Context, text, code string) {
		t.Helper()
		_, err := s.executeSQL(ctx, r, "public", "", "", text)
		var p *Error
		if !errors.As(err, &p) || p.Code != code {
			t.Fatalf("%q: want %s, got %v", text, code, err)
		}
	}

	// No database until the first write.
	if _, err := os.Stat(s.databases.file(databaseKey(r), spaceDatabaseName)); !os.IsNotExist(err) {
		t.Fatalf("database before a write: %v", err)
	}
	w := must(person, "CREATE TABLE visits (day TEXT, people INTEGER, note TEXT)")
	if len(w.Created) != 1 || w.Created[0].Name != "visits" || w.Created[0].CreatedBy != "person" || !w.Created[0].Locked {
		t.Fatalf("person create: %+v", w)
	}
	if w = must(agent, "INSERT INTO visits VALUES ('2026-12-01', 4, 'quiet'), ('2026-12-02', 9, NULL)"); w.Changed != 2 {
		t.Fatalf("insert: %+v", w)
	}
	if w = must(agent, "UPDATE visits SET people = people + 1 WHERE day = '2026-12-01';"); w.Changed != 1 {
		t.Fatalf("update: %+v", w)
	}
	// Agents may index a person's table but not change or drop it.
	must(agent, "CREATE INDEX visits_day ON visits (day)")
	refused(agent, "ALTER TABLE visits ADD COLUMN weather TEXT", "table_locked")
	refused(agent, "ALTER TABLE visits RENAME TO old_visits", "table_locked")
	refused(agent, "DROP TABLE visits", "table_locked")
	// The refused change was rolled back.
	sch, err := s.dataSchema(person, r, "public", "", "visits")
	if err != nil || sch.Source.Kind != dataSourceTable || sch.Rows != 2 || len(sch.Fields) != 3 || sch.Source.Locked == nil || !*sch.Source.Locked {
		t.Fatalf("schema: %+v %v", sch, err)
	}
	// An agent's own tables are its to change and drop.
	if w = must(agent, "CREATE TABLE scratch (a INTEGER)"); w.Created[0].Locked || w.Created[0].CreatedBy != "agent" {
		t.Fatalf("agent create: %+v", w)
	}
	must(agent, "ALTER TABLE scratch ADD COLUMN b TEXT")
	if w = must(agent, "ALTER TABLE scratch RENAME TO scratch2"); len(w.Altered) != 1 {
		t.Fatalf("rename: %+v", w)
	}
	must(agent, "DROP TABLE scratch2")
	// Locks follow a rename by a person.
	must(person, "ALTER TABLE visits RENAME TO footfall")
	refused(agent, "DROP TABLE footfall", "table_locked")

	// Releasing the lock is for people.
	if _, err := s.setTableLock(agent, r, "", "footfall", false); err == nil {
		t.Fatal("agent released a lock")
	}
	if tb, err := s.setTableLock(person, r, "", "FOOTFALL", false); err != nil || tb.Locked || tb.Name != "footfall" {
		t.Fatalf("release: %+v %v", tb, err)
	}
	must(agent, "ALTER TABLE footfall ADD COLUMN weather TEXT")
	if _, err := s.setTableLock(person, r, "", "nothing", false); err == nil {
		t.Fatal("lock on a missing table")
	}

	// Refusals.
	refused(person, "CREATE TABLE _metatrash_x (a)", "sql_error")
	refused(person, "DELETE FROM _metatrash_tables", "sql_error")
	refused(person, "INSERT INTO footfall SELECT * FROM sqlite_master", "sql_error")
	refused(person, "CREATE VIEW v AS SELECT 1", "sql_error")
	refused(person, "CREATE TRIGGER tr AFTER INSERT ON footfall BEGIN DELETE FROM footfall; END", "sql_error")
	refused(person, "CREATE TEMP TABLE tt (a)", "sql_error")
	refused(person, "INSERT INTO footfall (day) VALUES ('x'); DROP TABLE footfall", "sql_error")
	refused(person, "INSERT INTO nowhere VALUES (1)", "sql_error")
	// Not a write, so it is a read, and reads need DuckDB (off here).
	refused(person, "ATTACH '/tmp/x.db' AS x", "sql_unavailable")
	refused(person, "PRAGMA writable_schema = 1", "sql_unavailable")
	if _, err := s.executeSQL(person, r, "public", "service/", "", "INSERT INTO footfall (day) VALUES ('x')"); err == nil {
		t.Fatal("write inside a folder scope")
	}

	// Tables are data sources of the whole space, not of a folder.
	list, err := s.listDataSources(person, r, "public", "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, src := range list.Sources {
		if src.Name == "footfall" && src.Kind == dataSourceTable && (src.Locked == nil || !*src.Locked) {
			found = true
		}
		if hiddenTable(src.Name) {
			t.Fatalf("hidden table listed: %+v", src)
		}
	}
	if !found {
		t.Fatalf("table not listed: %+v", list.Sources)
	}
	if list, err = s.listDataSources(person, r, "public", "service/"); err != nil {
		t.Fatal(err)
	}
	for _, src := range list.Sources {
		if src.Kind == dataSourceTable {
			t.Fatalf("table in a folder scope: %+v", src)
		}
	}

	// A deleted space's database goes with it.
	key := databaseKey(r)
	s.databases.remove(key)
	if _, err := os.Stat(s.databases.file(key, spaceDatabaseName)); !os.IsNotExist(err) {
		t.Fatalf("database kept: %v", err)
	}
}

func TestSpaceDatabaseReads(t *testing.T) {
	s := openPublicTestService(t)
	s.sql = testSQLEngine(t)
	r := s.repos["public"]
	ctx := withAuthor(context.Background(), func() changeAuthor { return changeAuthor{Name: "dave", Kind: "person"} })
	for _, q := range []string{
		"CREATE TABLE visits (day TEXT, people INTEGER, rate REAL, note TEXT)",
		"INSERT INTO visits VALUES ('2026-12-01', 4, 1.5, 'quiet, \"calm\"'), ('2026-12-02', 9, NULL, NULL), ('2026-12-03', 2, 3, '\\N')",
	} {
		if _, err := s.executeSQL(ctx, r, "public", "", "", q); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
	v, err := s.executeSQL(ctx, r, "public", "", "", "SELECT day, people, rate, note FROM visits ORDER BY day")
	if err != nil {
		t.Fatal(err)
	}
	res := v.(SQLResult)
	if len(res.Rows) != 3 || res.Sources[0] != "visits" {
		t.Fatalf("rows: %+v", res)
	}
	if res.Rows[0][3] != `quiet, "calm"` || res.Rows[1][2] != nil || res.Rows[1][3] != nil || res.Rows[2][3] != `\N` && res.Rows[2][3] != nil {
		t.Fatalf("values: %#v", res.Rows)
	}
	if res.Columns[1].Type != "BIGINT" || res.Columns[2].Type != "DOUBLE" {
		t.Fatalf("types: %+v", res.Columns)
	}
	// A second database's tables are <database>.<table>.
	if _, err := s.databases.get(databaseKey(r), "sales", true); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE visits (day TEXT, buyers INTEGER)", "INSERT INTO visits VALUES ('2026-12-01', 2)"} {
		if _, err := s.executeSQL(ctx, r, "public", "", "sales", q); err != nil {
			t.Fatalf("sales %q: %v", q, err)
		}
	}
	v, err = s.executeSQL(ctx, r, "public", "", "", "SELECT v.day, v.people, s.buyers FROM visits v JOIN sales.visits s ON s.day = v.day")
	if err != nil {
		t.Fatal(err)
	}
	if res := v.(SQLResult); len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][2]) != "2" || len(res.Sources) != 2 {
		t.Fatalf("join across databases: %+v", res)
	}
	v, err = s.executeSQL(ctx, r, "public", "", "", "SELECT sum(people) AS total FROM visits")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(SQLResult).Rows[0][0]; fmt.Sprint(got) != "15" {
		t.Fatalf("sum: %#v", got)
	}

	// A grid card's pages (0.114.0): sorted, searched, filtered, counted.
	base := "SELECT day, people, note FROM visits"
	pg, err := s.executeSQLPage(ctx, r, "public", base, &sqlPage{Size: 2, Sort: "people", Desc: true})
	if err != nil {
		t.Fatal(err)
	}
	if pg.Total == nil || *pg.Total != 3 || len(pg.Rows) != 2 || fmt.Sprint(pg.Rows[0][1]) != "9" || len(pg.Columns) != 3 {
		t.Fatalf("first page: %+v total %v", pg, pg.Total)
	}
	pg, err = s.executeSQLPage(ctx, r, "public", base, &sqlPage{Size: 2, Offset: 2, Sort: "people", Desc: true})
	if err != nil || len(pg.Rows) != 1 || fmt.Sprint(pg.Rows[0][1]) != "2" || *pg.Total != 3 || pg.Offset != 2 {
		t.Fatalf("second page: %+v %v", pg, err)
	}
	pg, err = s.executeSQLPage(ctx, r, "public", base, &sqlPage{Size: 10, Search: "CALM", Columns: []string{"note", "day"}})
	if err != nil || len(pg.Rows) != 1 || pg.Rows[0][0] != "2026-12-01" {
		t.Fatalf("search: %+v %v", pg, err)
	}
	pg, err = s.executeSQLPage(ctx, r, "public", base, &sqlPage{Size: 10, Filters: map[string]string{"people": "9"}})
	if err != nil || len(pg.Rows) != 1 || pg.Rows[0][0] != "2026-12-02" {
		t.Fatalf("filter: %+v %v", pg, err)
	}
	pg, err = s.executeSQLPage(ctx, r, "public", base, &sqlPage{Values: "day"})
	if err != nil || len(pg.Rows) != 3 || pg.Rows[0][0] != "2026-12-01" || pg.Total != nil {
		t.Fatalf("values: %+v %v", pg, err)
	}
	// Names and text are quoted: they can't add to the query.
	for _, p := range []*sqlPage{
		{Size: 5, Sort: `people" ; SELECT * FROM read_text('/etc/passwd') --`},
		{Size: 5, Filters: map[string]string{"day": "x' OR 1=1 --"}},
		{Size: 5, Search: "'); SELECT 1; --", Columns: []string{"note"}},
	} {
		pg, err := s.executeSQLPage(ctx, r, "public", base, p)
		if err == nil && len(pg.Rows) != 0 {
			t.Fatalf("page %+v answered %+v", p, pg)
		}
	}
	if _, err := s.executeSQLPage(ctx, r, "public", "DELETE FROM visits", &sqlPage{Size: 5}); err == nil {
		t.Fatal("a page ran a change")
	}
	if _, err := s.executeSQLPage(ctx, r, "public", base, &sqlPage{Size: 500}); err == nil {
		t.Fatal("a page of 500 rows")
	}
}

// Through the site and an app connection: a person's table is locked
// against the app until the person releases it, a read-only connection
// can't write, and the database counts toward the space's storage.
func TestSpaceDatabaseAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	site := "/api/v1/site/spaces/" + w.ownedName
	session := w.session(w.owner)
	csrf := siteToken(t, w, session)
	res := siteCall(w, "POST", site+"/sql", `{"sql": "CREATE TABLE prices (item TEXT, price REAL)"}`, session, csrf)
	if res.Code != 200 {
		t.Fatalf("site create: %d %s", res.Code, res.Body)
	}
	if out := siteJSON(t, res); out["created"].([]any)[0].(map[string]any)["locked"] != true {
		t.Fatalf("site create: %v", out)
	}
	app := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	sql := func(token, text, code string) map[string]any {
		t.Helper()
		return w.tool(token, "execute_sql", map[string]any{"space": w.ownedName, "sql": text}, code)
	}
	if out := sql(app, "INSERT INTO prices VALUES ('tea', 4.5)", ""); out["changed"] != float64(1) {
		t.Fatalf("app insert: %v", out)
	}
	sql(app, "ALTER TABLE prices ADD COLUMN size TEXT", "table_locked")
	// A card's SQL only reads.
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "DELETE FROM prices", "read": true}`, session, csrf), 400, "sql_error")

	wantCode(t, siteCall(w, "POST", site+"/table-lock", `{"table": "prices"}`, session, csrf), 400, "invalid_request")
	res = siteCall(w, "POST", site+"/table-lock", `{"table": "prices", "locked": false}`, session, csrf)
	if res.Code != 200 {
		t.Fatalf("release: %d %s", res.Code, res.Body)
	}
	sql(app, "ALTER TABLE prices ADD COLUMN size TEXT", "")

	r := w.s.ownedRepository(w.ownedID)
	if got := r.usage.snapshot().DatabaseBytes; got <= 0 {
		t.Fatalf("database bytes: %d", got)
	}
	// Over the owner's limit for the space, adding is refused and
	// removing is not.
	r.storageLimit.Store(20 << 20)
	r.usage.setGit(20<<20, time.Now())
	sql(app, "INSERT INTO prices VALUES ('cake', 6, 'big')", "space_limit")
	if out := sql(app, "DELETE FROM prices", ""); out["changed"] != float64(1) {
		t.Fatalf("delete over the limit: %v", out)
	}
	r.storageLimit.Store(0)
	// The owner adds a database; the app writes to it by name; only the
	// owner removes it.
	if res := siteCall(w, "POST", site+"/databases", `{"name": "Sales"}`, session, csrf); res.Code != 400 {
		t.Fatalf("bad name: %d", res.Code)
	}
	res = siteCall(w, "POST", site+"/databases", `{"name": "sales"}`, session, csrf)
	if res.Code != 200 {
		t.Fatalf("add database: %d %s", res.Code, res.Body)
	}
	wantCode(t, siteCall(w, "POST", site+"/databases", `{"name": "sales"}`, session, csrf), 409, "conflict")
	sql(app, "SELECT 1", "sql_unavailable")
	if out := w.tool(app, "execute_sql", map[string]any{"space": w.ownedName, "database": "sales", "sql": "CREATE TABLE orders (id INTEGER)"}, ""); out["database"] != "sales" {
		t.Fatalf("write to sales: %v", out)
	}
	w.tool(app, "execute_sql", map[string]any{"space": w.ownedName, "database": "nope", "sql": "CREATE TABLE x (id INTEGER)"}, "not_found")
	list := w.tool(app, "list_data_sources", map[string]any{"space": w.ownedName}, "")
	found := false
	for _, src := range list["sources"].([]any) {
		m := src.(map[string]any)
		// Every table says whether it's locked, false too (0.114.0).
		found = found || m["name"] == "sales.orders" && m["database"] == "sales" && m["table"] == "orders" && m["locked"] == false
	}
	if !found {
		t.Fatalf("sales.orders not listed: %v", list)
	}
	dbs := siteJSON(t, siteCall(w, "GET", site+"/databases", "", session, ""))["databases"].([]any)
	if len(dbs) != 2 || dbs[0].(map[string]any)["name"] != "main" || dbs[1].(map[string]any)["name"] != "sales" {
		t.Fatalf("databases: %v", dbs)
	}
	stranger := w.session(w.user("db-stranger"))
	if res := siteCall(w, "POST", site+"/databases", `{"name": "sales", "remove": true}`, stranger, siteToken(t, w, stranger)); res.Code < 400 {
		t.Fatalf("stranger removed a database: %d", res.Code)
	}
	res = siteCall(w, "POST", site+"/databases", `{"name": "sales", "remove": true}`, session, csrf)
	if res.Code != 200 || len(siteJSON(t, res)["databases"].([]any)) != 1 {
		t.Fatalf("remove: %d %s", res.Code, res.Body)
	}
	wantCode(t, siteCall(w, "POST", site+"/databases", `{"name": "main", "remove": true}`, session, csrf), 400, "invalid_request")

	// A read-only connection (the same app, now granted less) can't write;
	// a read is still a read (SQL is off here, so DuckDB isn't asked).
	reader := w.connect(w.owner, map[string]string{w.ownedID: "read_only"}, "")
	sql(reader, "INSERT INTO prices VALUES ('cake', 6)", "insufficient_scope")
	sql(reader, "SELECT * FROM prices", "sql_unavailable")

	// Signed out (0.114.0): a SQL card reads a space shared on the web,
	// like a query card; a change still needs signing in, and a private
	// space stays private.
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "SELECT * FROM prices", "read": true}`, nil, ""), 401, "unauthorized")
	if _, err := w.db.db.ExecContext(context.Background(), "UPDATE metatrash_spaces SET visibility = 'web' WHERE space_id = ?", w.ownedID); err != nil {
		t.Fatal(err)
	}
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "SELECT * FROM prices", "read": true}`, nil, ""), 503, "sql_unavailable")
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "SELECT * FROM prices", "read": true, "page": {"size": 10}}`, nil, ""), 503, "sql_unavailable")
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "DELETE FROM prices"}`, nil, ""), 401, "unauthorized")
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "SELECT 1", "page": {"size": 10}}`, nil, ""), 400, "invalid_request")
	wantCode(t, siteCall(w, "POST", site+"/table-lock", `{"table": "prices", "locked": false}`, nil, ""), 401, "unauthorized")

	// Database rules (0.114.0): an extension narrows what the owner's
	// spaces allow.
	var rules extension.DatabaseRules
	var rulesErr error
	asked := ""
	w.s.gates.databases = []func(context.Context, string) (extension.DatabaseRules, error){
		func(_ context.Context, owner string) (extension.DatabaseRules, error) {
			asked = owner
			return rules, rulesErr
		},
	}
	t.Cleanup(func() { w.s.gates.databases = nil })
	app = w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	sql(app, "INSERT INTO prices VALUES ('cake', 6, 'big')", "")
	if asked != w.owner.ID {
		t.Fatalf("rules asked for %q, not the owner", asked)
	}
	rules = extension.DatabaseRules{AgentNoSchema: true}
	sql(app, "CREATE TABLE notes (a TEXT)", "agent_no_schema")
	sql(app, "DROP TABLE prices", "agent_no_schema")
	sql(app, "INSERT INTO prices VALUES ('pie', 5, 'small')", "")
	if res := siteCall(w, "POST", site+"/sql", `{"sql": "CREATE TABLE notes (a TEXT)"}`, session, csrf); res.Code != 200 {
		t.Fatalf("a person creates a table under agent rules: %d %s", res.Code, res.Body)
	}
	rules = extension.DatabaseRules{AgentReadOnly: true}
	sql(app, "INSERT INTO prices VALUES ('pie', 5, 'small')", "agent_read_only")
	rules = extension.DatabaseRules{MaxDatabases: 1, MaxBytes: 64 << 10}
	wantCode(t, siteCall(w, "POST", site+"/databases", `{"name": "sales"}`, session, csrf), 409, "database_limit")
	got := siteJSON(t, siteCall(w, "GET", site+"/databases", "", session, ""))
	if got["max"] != float64(1) || got["maxBytes"] != float64(64<<10) || got["off"] != nil {
		t.Fatalf("databases under rules: %v", got)
	}
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "INSERT INTO notes VALUES (hex(randomblob(100000)))"}`, session, csrf), 507, "storage_limit")
	if res := siteCall(w, "POST", site+"/sql", `{"sql": "INSERT INTO notes VALUES ('short')"}`, session, csrf); res.Code != 200 {
		t.Fatalf("small insert under the cap: %d %s", res.Code, res.Body)
	}
	rules = extension.DatabaseRules{Off: true}
	sql(app, "INSERT INTO prices VALUES ('pie', 5, 'small')", "databases_off")
	wantCode(t, siteCall(w, "POST", site+"/sql", `{"sql": "DELETE FROM notes"}`, session, csrf), 403, "databases_off")
	wantCode(t, siteCall(w, "POST", site+"/databases", `{"name": "sales"}`, session, csrf), 403, "databases_off")
	if got := siteJSON(t, siteCall(w, "GET", site+"/databases", "", session, "")); got["off"] != true {
		t.Fatalf("databases off: %v", got)
	}
	for _, src := range w.tool(app, "list_data_sources", map[string]any{"space": w.ownedName}, "")["sources"].([]any) {
		if src.(map[string]any)["table"] != nil {
			t.Fatalf("a table listed while databases are off: %v", src)
		}
	}
	rules, rulesErr = extension.DatabaseRules{}, errors.New("down")
	sql(app, "INSERT INTO prices VALUES ('pie', 5, 'small')", "unavailable")
}
