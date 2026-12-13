package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The caps of 0.142.0 (notes: SQL and DuckDB safety review, D-01 to D-03).

func TestSQLWriteCaps(t *testing.T) {
	s := openPublicTestService(t)
	r := s.repos["public"]
	person := withAuthor(context.Background(), func() changeAuthor { return changeAuthor{Name: "dave", Kind: "person"} })
	run := func(text string) error {
		t.Helper()
		_, err := s.executeSQL(person, r, "public", "", "", text)
		return err
	}
	code := func(err error) string {
		var p *Error
		if errors.As(err, &p) {
			return p.Code
		}
		return ""
	}
	if err := run("CREATE TABLE t (a)"); err != nil {
		t.Fatal(err)
	}
	// One huge value: refused, and the database stays small.
	if err := run("INSERT INTO t VALUES (zeroblob(900000000))"); err == nil {
		t.Fatal("900 MB zeroblob was written")
	}
	if err := run("INSERT INTO t VALUES (randomblob(100000000))"); err == nil {
		t.Fatal("100 MB randomblob was written")
	}
	// Many smaller values past the growth cap: storage_limit.
	err := run("INSERT INTO t WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 200) SELECT zeroblob(1000000) FROM n")
	if code(err) != "storage_limit" || !strings.Contains(err.Error(), "split it") {
		t.Fatalf("200 MB in one change: %v", err)
	}
	// Changes within the cap still go through, one after another.
	for i := 0; i < 3; i++ {
		if err := run("INSERT INTO t WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 30) SELECT zeroblob(1000000) FROM n"); err != nil {
			t.Fatalf("30 MB change %d: %v", i, err)
		}
	}
	file := s.databases.file(databaseKey(r), spaceDatabaseName)
	var total int64
	for _, f := range []string{file, file + "-wal"} {
		if st, err := os.Stat(f); err == nil {
			total += st.Size()
		}
	}
	if total > 400<<20 {
		t.Fatalf("database and WAL take %d MB", total>>20)
	}
	// The caps are put back on the connection afterwards.
	db, _ := s.databases.get(databaseKey(r), spaceDatabaseName, false)
	var pages int64
	if err := db.QueryRow("PRAGMA max_page_count").Scan(&pages); err != nil || pages != maxDatabaseBytes/4096 {
		t.Fatalf("max_page_count after: %d %v", pages, err)
	}
	// Parameters, and the TCL-style one that hid a second statement.
	for _, text := range []string{
		"INSERT INTO t VALUES (?)",
		"INSERT INTO t VALUES (:a)",
		"INSERT INTO t VALUES (@a)",
		"INSERT INTO t VALUES ($a(')) ; PRAGMA max_page_count=999999999 ; SELECT ')'",
	} {
		if err := run(text); code(err) != "sql_error" || !strings.Contains(err.Error(), "parameters") {
			t.Fatalf("%q: %v", text, err)
		}
	}
	// Text that only looks like a parameter is fine.
	if err := run("INSERT INTO t VALUES ('?:@$#')"); err != nil {
		t.Fatal(err)
	}
}

func TestSQLReadTempCap(t *testing.T) {
	s := openPublicTestService(t)
	s.sql = testSQLEngine(t)
	s.sql.cfg.TimeoutSeconds = 60
	r := s.repos["public"]
	// Sorting far more than the memory limit: refused by the temp cap, not
	// written to disk.
	_, err := s.executeSQL(context.Background(), r, "public", "", "", "SELECT count(*) FROM (SELECT i, repeat('x', 200) || i::VARCHAR AS s FROM range(30000000) t(i) ORDER BY s DESC)")
	var p *Error
	if !errors.As(err, &p) || p.Code != "sql_error" || !strings.Contains(p.Message, "max_temp_directory_size") {
		t.Fatalf("big sort: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(s.sql.cfg.TempDir, "*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
