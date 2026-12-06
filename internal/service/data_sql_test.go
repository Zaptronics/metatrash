package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// testSQLEngine is DuckDB from METATRASH_TEST_DUCKDB (the duckdb program,
// 1.4 or later); the SQL tests skip without it.
func testSQLEngine(t *testing.T) *sqlEngine {
	t.Helper()
	path := os.Getenv("METATRASH_TEST_DUCKDB")
	if path == "" {
		t.Skip("METATRASH_TEST_DUCKDB not set")
	}
	cfg := sqlConfig{Enabled: true, DuckDB: path, TempDir: t.TempDir()}
	if err := cfg.check(); err != nil {
		t.Fatal(err)
	}
	e, err := newSQLEngine(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSQLConfigCheck(t *testing.T) {
	for _, c := range []sqlConfig{{Enabled: true}, {Enabled: true, DuckDB: "duckdb"}, {Enabled: true, DuckDB: "/x", MaxRunning: 17}, {Enabled: true, DuckDB: "/x", MemoryMB: 8}, {Enabled: true, DuckDB: "/x", TempDir: "tmp"}} {
		if err := c.check(); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	c := sqlConfig{Enabled: true, DuckDB: "/usr/bin/duckdb"}
	if err := c.check(); err != nil || c.MaxRunning != 2 || c.TimeoutSeconds != 20 || c.MemoryMB != 256 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	if _, err := newSQLEngine(context.Background(), sqlConfig{DuckDB: "/bin/echo"}); err == nil {
		t.Error("echo taken for DuckDB")
	}
}

func TestExecuteSQL(t *testing.T) {
	s := openPublicTestService(t)
	ctx := context.Background()
	r := s.repos["public"]
	sql := func(scope, text string) (SQLResult, error) {
		v, err := s.executeSQL(ctx, r, "public", scope, "", text)
		res, _ := v.(SQLResult)
		return res, err
	}
	if _, err := sql("", "SELECT 1"); err == nil || err.(*Error).Code != "sql_unavailable" {
		t.Fatalf("off: %v", err)
	}
	s.sql = testSQLEngine(t)
	state := func() string {
		v, err := s.Dispatch(ctx, "public", "list", Input{})
		if err != nil {
			t.Fatal(err)
		}
		return v.(ListResult).State
	}
	write := func(path, text string) {
		t.Helper()
		if _, err := s.Dispatch(ctx, "public", "write", Input{Path: path, Text: &text, IfInState: state()}); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write("service/jobs/fix-pump.md", "---\ntitle: Fix pump\nstate: open\ntype: Repair\nhours: 3\n---\n")
	write("service/jobs/paint.md", "---\ntitle: Paint\nstate: done\ntype: Repair\nhours: 2.5\n---\n")
	write("service/jobs/boiler.md", "---\ntitle: Boiler\nstate: open\ntype: Service\nhours: 1\n---\n")
	write("service/rates.csv", "type,rate\nRepair,90\nService,70\n")
	write("hr/leave.csv", "who,days\npat,3\n")
	write(".hidden/secret.csv", "pw\nhunter2\n")
	var big strings.Builder
	big.WriteString("n\n")
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&big, "%d\n", i)
	}
	write("numbers.csv", big.String())

	// Grouping over notes, a join with a CSV, columns in order with types.
	got, err := sql("", "SELECT j.type, count(*) AS jobs, sum(j.hours * r.rate) AS cost FROM service_jobs j JOIN service_rates r ON r.type = j.type GROUP BY j.type ORDER BY cost DESC;")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Columns) != 3 || got.Columns[0].Name != "type" || got.Columns[1] != (SQLColumn{"jobs", "BIGINT"}) || got.Columns[2].Name != "cost" || len(got.Rows) != 2 {
		t.Fatalf("join: %+v", got)
	}
	if fmt.Sprint(got.Rows[0][0]) != "Repair" || fmt.Sprint(got.Rows[0][1]) != "2" || fmt.Sprint(got.Rows[1]) != "[Service 1 70.0]" || strings.Join(got.Sources, ",") != "service_jobs,service_rates" {
		t.Fatalf("join rows: %v %v", got.Rows, got.Sources)
	}
	// WITH works; no rows still has columns.
	got, err = sql("", "WITH open AS (SELECT * FROM service_jobs WHERE state = 'open') SELECT title FROM open WHERE hours > 100")
	if err != nil || len(got.Rows) != 0 || len(got.Columns) != 1 || got.Columns[0].Name != "title" {
		t.Fatalf("with: %+v %v", got, err)
	}
	// At most 500 rows, then truncated.
	got, err = sql("", "SELECT n FROM numbers ORDER BY n")
	if err != nil || len(got.Rows) != 500 || !got.Truncated || fmt.Sprint(got.Rows[499][0]) != "500" {
		t.Fatalf("truncated: %d %v %v", len(got.Rows), got.Truncated, err)
	}

	// Only one SELECT, and nothing outside the sources.
	for _, bad := range []string{
		"DROP VIEW service_jobs",
		"SELECT 1; SELECT 2",
		"INSERT INTO service_rates VALUES ('x', 1)",
		"1) AS x; COPY (SELECT 1) TO 'out.csv'; SELECT * FROM (SELECT 1",
		"SELECT * FROM read_csv('/etc/passwd')",
		"SELECT * FROM read_text('/etc/hostname')",
		"SELECT getenv('HOME')",
		"SELECT * FROM hidden_secret",
		"SELECT * FROM read_csv('../.hidden/secret.csv')",
		"SELECT * FROM glob('*')",
		"SELECT * FROM duckdb_extensions() WHERE loaded AND extension_name = 'httpfs' UNION ALL SELECT * FROM read_csv('https://example.com/x.csv')",
		"SELECT current_setting('enable_external_access') AS v FROM (SELECT set_config('enable_external_access', 'true', false))",
	} {
		got, err := sql("", bad)
		if err == nil {
			// A harmless query may run; it must show nothing beyond the sources.
			b, _ := json.Marshal(got)
			if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "root:") || strings.Contains(string(b), "metatrash-sql") {
				t.Errorf("%s: %s", bad, b)
			}
			continue
		}
		e := err.(*Error)
		if e.Code != "sql_error" || strings.Contains(e.Message, s.sql.cfg.TempDir) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := sql("", "COPY (SELECT 1) TO 'x.csv'"); err == nil || !strings.Contains(err.Error(), "Send one SELECT") {
		t.Errorf("copy: %v", err)
	}
	// glob sees only the query's own sources, by file name.
	if got, err := sql("", "SELECT * FROM glob('*') UNION ALL SELECT 'x' FROM service_rates"); err == nil {
		for _, row := range got.Rows {
			if v := fmt.Sprint(row[0]); v != "x" && !strings.HasSuffix(v, "service_rates.csv") {
				t.Errorf("glob saw %s", v)
			}
		}
	}

	// A folder scope: sources outside it don't exist, files come from it.
	if _, err := sql("hr/", "SELECT * FROM service_rates"); err == nil || !strings.Contains(err.Error(), "service_rates") {
		t.Errorf("scope: %v", err)
	}
	got, err = sql("service/", "SELECT file FROM service_jobs ORDER BY file LIMIT 1")
	if err != nil || fmt.Sprint(got.Rows[0][0]) != "jobs/boiler.md" {
		t.Errorf("scoped file: %+v %v", got, err)
	}
	// Through Dispatch, as MCP and REST call it.
	if v, err := s.Dispatch(ctx, "public", "execute_sql", Input{SQL: "SELECT sum(days) AS d FROM hr_leave"}); err != nil || fmt.Sprint(v.(SQLResult).Rows) != "[[3]]" {
		t.Fatalf("dispatch: %v %v", v, err)
	}
	// A query that runs too long is stopped.
	s.sql.cfg.TimeoutSeconds = 1
	if _, err := sql("", "SELECT sum(a.range * b.range) AS x FROM range(1000000000) a, range(1000) b"); err == nil || err.(*Error).Code != "sql_timeout" {
		t.Errorf("timeout: %v", err)
	}
	s.sql.cfg.TimeoutSeconds = 20
	// list_data_sources says sql.
	list, _ := s.listDataSources(ctx, r, "public", "hr/")
	if len(list.Sources) != 1 || strings.Join(list.Sources[0].Capabilities, ",") != "query,sql" {
		t.Errorf("capabilities: %+v", list.Sources)
	}
}

func TestExecuteSQLPinnedAgent(t *testing.T) {
	w := newRunnerWorld(t)
	w.s.sql = testSQLEngine(t)
	ctx := context.Background()
	w.write("hr/leave.csv", "who,days\npat,3\nsam,2\n")
	w.write("finance/pay.csv", "who,amount\npat,100\n")
	call := func(sql string) (string, bool) {
		args, _ := json.Marshal(map[string]string{"sql": sql})
		text, isError, _, _ := w.runner.callTool(ctx, w.repo, w.repo.id, pinnedFolder("hr/"), "execute_sql", args)
		return text, isError
	}
	if text, isError := call("SELECT sum(days) AS total FROM hr_leave"); isError || !strings.Contains(text, `"rows":[[5]]`) && !strings.Contains(text, `"rows":[["5"]]`) {
		// DuckDB 2.0 sums to HUGEINT, which its JSON gives as a string.
		t.Fatalf("pinned: %s", text)
	}
	if text, isError := call("SELECT * FROM finance_pay"); !isError || strings.Contains(text, "100") {
		t.Fatalf("pinned agent read another folder: %s", text)
	}
}

// TestExecuteSQLDotLines: a line of query text starting with "." is refused
// before DuckDB runs, and every run that holds query text is in safe mode,
// where the program's own commands are off (0.121.0, security sweep S-01).
func TestExecuteSQLDotLines(t *testing.T) {
	s := openPublicTestService(t)
	ctx := context.Background()
	r := s.repos["public"]
	s.sql = testSQLEngine(t)
	for _, bad := range []string{
		"SELECT 1\n.read x.sql",
		"SELECT 1\n   .output out.txt",
		"SELECT 1\n\t.shell true",
		".tables",
		"SELECT 'a\n.read x' AS v",
		"SELECT 1 -- note\n.system true",
		"SELECT 1 /* \n.once x */",
		"SELECT 1\r\n.read x",
	} {
		v, err := s.executeSQL(ctx, r, "public", "", "", bad)
		var p *Error
		if !errors.As(err, &p) || p.Code != "sql_error" || !strings.Contains(p.Message, `start with "."`) {
			t.Errorf("%q: %v %v", bad, v, err)
		}
		if _, err := s.executeSQLPage(ctx, r, "public", bad, &sqlPage{Size: 10}); err == nil {
			t.Errorf("page %q accepted", bad)
		}
	}
	// A page's search text can't bring one in either.
	if _, err := s.executeSQLPage(ctx, r, "public", "SELECT 1 AS n", &sqlPage{Size: 10, Search: "x\n.read y", Columns: []string{"n"}}); err == nil {
		t.Error("page search with a dot line accepted")
	}
	// A dot later in a line is SQL as usual.
	if _, err := s.executeSQL(ctx, r, "public", "", "", "SELECT 1.5 AS n,\n  2 AS m"); err != nil {
		t.Fatal(err)
	}
	// The runs that hold query text are in safe mode.
	dir := t.TempDir()
	for _, cmd := range []string{".read " + dir + "/x.sql", ".output " + dir + "/o.txt", ".shell true", ".system true"} {
		if _, err := s.sql.run(ctx, dir, sqlMemory, cmd+"\nSELECT 1 AS n;\n"); err == nil {
			t.Errorf("%s ran outside safe mode", cmd)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("safe-mode run left files: %v", entries)
	}
}
