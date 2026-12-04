package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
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
		v, err := s.executeSQL(ctx, r, "public", "", text)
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
		_, err := s.executeSQL(ctx, r, "public", "", text)
		var p *Error
		if !errors.As(err, &p) || p.Code != code {
			t.Fatalf("%q: want %s, got %v", text, code, err)
		}
	}

	// No database until the first write.
	if _, err := os.Stat(s.databases.file(databaseKey(r))); !os.IsNotExist(err) {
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
	if err != nil || sch.Source.Kind != dataSourceTable || sch.Rows != 2 || len(sch.Fields) != 3 || !sch.Source.Locked {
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
	if _, err := s.setTableLock(agent, r, "footfall", false); err == nil {
		t.Fatal("agent released a lock")
	}
	if tb, err := s.setTableLock(person, r, "FOOTFALL", false); err != nil || tb.Locked || tb.Name != "footfall" {
		t.Fatalf("release: %+v %v", tb, err)
	}
	must(agent, "ALTER TABLE footfall ADD COLUMN weather TEXT")
	if _, err := s.setTableLock(person, r, "nothing", false); err == nil {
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
	if _, err := s.executeSQL(person, r, "public", "service/", "INSERT INTO footfall (day) VALUES ('x')"); err == nil {
		t.Fatal("write inside a folder scope")
	}

	// Tables are data sources of the whole space, not of a folder.
	list, err := s.listDataSources(person, r, "public", "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, src := range list.Sources {
		if src.Name == "footfall" && src.Kind == dataSourceTable && !src.Locked {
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
	if _, err := os.Stat(s.databases.file(key)); !os.IsNotExist(err) {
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
		if _, err := s.executeSQL(ctx, r, "public", "", q); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
	v, err := s.executeSQL(ctx, r, "public", "", "SELECT day, people, rate, note FROM visits ORDER BY day")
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
	v, err = s.executeSQL(ctx, r, "public", "", "SELECT sum(people) AS total FROM visits")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(SQLResult).Rows[0][0]; fmt.Sprint(got) != "15" {
		t.Fatalf("sum: %#v", got)
	}
}
