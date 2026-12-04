package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// execute_sql (Core 0.112.0, docs/data-sources.md): read-only SQL over a
// space's data sources. The engine is the DuckDB program (the CLI, 1.4 or
// later), run as a separate process for each query, so Metatrash stays a
// pure Go build and DuckDB never shares its memory. DuckDB is not a
// sandbox by itself; each run is locked down before the query starts:
//
//   - the sources the query names are written as CSV files into a new
//     folder, from the files at head, and become views by their logical
//     names; nothing else of the space is on disk there;
//   - file access is limited to that folder (allowed_directories,
//     enable_external_access false), extensions can't be installed or
//     loaded, memory and threads are capped, and lock_configuration stops
//     the query changing any of it;
//   - the SQL must be one SELECT (or WITH ... SELECT), checked by DuckDB's
//     own parser in a run of its own, before the real run;
//   - the process gets an empty environment, a time limit, and a cap on
//     its output, and the folder is removed afterwards.

const (
	maxSQLText        = 8000
	maxSQLRows        = 500
	maxSQLSources     = 10
	maxSQLOutputBytes = 8 << 20
	sqlResultAlias    = "metatrash_result"
)

// sqlConfig is global.sql in the spaces configuration.
type sqlConfig struct {
	Enabled bool `json:"enabled"`
	// DuckDB is the absolute path of the duckdb program.
	DuckDB string `json:"duckdb"`
	// MaxRunning is how many queries run at once (default 2, 1 to 16);
	// others wait their turn.
	MaxRunning int `json:"maxRunning,omitempty"`
	// TimeoutSeconds stops a query (default 20, 1 to 120).
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// MemoryMB is DuckDB's memory limit for one query (default 256, 32 to
	// 8192).
	MemoryMB int `json:"memoryMB,omitempty"`
	// TempDir holds each query's folder; the system's by default.
	TempDir string `json:"tempDir,omitempty"`
}

func (c *sqlConfig) check() error {
	if c == nil || !c.Enabled {
		return nil
	}
	if c.DuckDB == "" || !filepath.IsAbs(c.DuckDB) {
		return fmt.Errorf("sql.duckdb must be the absolute path of the duckdb program")
	}
	if c.MaxRunning == 0 {
		c.MaxRunning = 2
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 20
	}
	if c.MemoryMB == 0 {
		c.MemoryMB = 256
	}
	if c.MaxRunning < 1 || c.MaxRunning > 16 {
		return fmt.Errorf("sql.maxRunning must be 1 to 16")
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 120 {
		return fmt.Errorf("sql.timeoutSeconds must be 1 to 120")
	}
	if c.MemoryMB < 32 || c.MemoryMB > 8192 {
		return fmt.Errorf("sql.memoryMB must be 32 to 8192")
	}
	if c.TempDir != "" && !filepath.IsAbs(c.TempDir) {
		return fmt.Errorf("sql.tempDir must be an absolute path")
	}
	return nil
}

// sqlEngine runs DuckDB.
type sqlEngine struct {
	cfg     sqlConfig
	running chan struct{}
}

var duckdbVersionPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.`)

// newSQLEngine checks the program is DuckDB 1.4 or later.
func newSQLEngine(ctx context.Context, cfg sqlConfig) (*sqlEngine, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.DuckDB, "--version")
	cmd.Env = []string{}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("sql: %s --version: %w", cfg.DuckDB, err)
	}
	m := duckdbVersionPattern.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return nil, fmt.Errorf("sql: %s is not the duckdb program (%q)", cfg.DuckDB, strings.TrimSpace(string(out)))
	}
	major, minor := 0, 0
	fmt.Sscan(m[1], &major)
	fmt.Sscan(m[2], &minor)
	if major < 1 || major == 1 && minor < 4 {
		return nil, fmt.Errorf("sql: DuckDB 1.4 or later is needed, %s is %s", cfg.DuckDB, strings.TrimSpace(string(out)))
	}
	return &sqlEngine{cfg: cfg, running: make(chan struct{}, cfg.MaxRunning)}, nil
}

// SQLColumn is one column of a result.
type SQLColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// SQLResult answers execute_sql: the columns, then each row's values in
// column order.
type SQLResult struct {
	Space     string      `json:"space"`
	State     string      `json:"state"`
	Sources   []string    `json:"sources"`
	Columns   []SQLColumn `json:"columns"`
	Rows      [][]any     `json:"rows"`
	Truncated bool        `json:"truncated,omitempty"`
}

var sqlWordPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// sqlQuote is a SQL string literal.
func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// sqlIdent is a quoted SQL identifier.
func sqlIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func sqlUnavailable() *Error {
	return problem(503, "sql_unavailable", "SQL is not turned on for this server (global.sql in the spaces configuration). The query tool reads the same sources.")
}

// executeSQL runs one read-only SELECT over the sources under scope (a
// folder ending in /, or "" for the space). Sources are tables by their
// names from list_data_sources.
func (s *Service) executeSQL(ctx context.Context, r *repository, space, scope, sql string) (SQLResult, error) {
	if s.sql == nil {
		return SQLResult{}, sqlUnavailable()
	}
	scope, err := cleanScope(scope)
	if err != nil {
		return SQLResult{}, err
	}
	sql = strings.TrimSpace(sql)
	for strings.HasSuffix(sql, ";") {
		sql = strings.TrimSpace(strings.TrimSuffix(sql, ";"))
	}
	if sql == "" {
		return SQLResult{}, invalid("sql is one SELECT statement over the sources list_data_sources names.")
	}
	if len(sql) > maxSQLText {
		return SQLResult{}, invalid(fmt.Sprintf("sql is at most %d characters.", maxSQLText))
	}
	if strings.ContainsRune(sql, 0) {
		return SQLResult{}, invalid("sql can't hold a NUL character.")
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return SQLResult{}, err
	}
	all, err := s.dataCatalog(ctx, r, files)
	if err != nil {
		return SQLResult{}, err
	}
	// The sources the SQL names: words that are names of sources in scope.
	words := map[string]bool{}
	for _, w := range sqlWordPattern.FindAllString(sql, -1) {
		words[strings.ToLower(w)] = true
	}
	var used []DataSource
	for _, src := range all {
		if words[src.Name] && strings.HasPrefix(src.Path, scope) {
			used = append(used, src)
		}
	}
	if len(used) > maxSQLSources {
		return SQLResult{}, invalid(fmt.Sprintf("A query reads at most %d sources.", maxSQLSources))
	}
	// A trailing comment can't swallow the end of the wrapper.
	wrapped := "SELECT * FROM (\n" + sql + "\n) AS " + sqlResultAlias + " LIMIT " + fmt.Sprint(maxSQLRows+1)

	select {
	case s.sql.running <- struct{}{}:
		defer func() { <-s.sql.running }()
	case <-ctx.Done():
		return SQLResult{}, problem(503, "sql_busy", "SQL queries are busy; try again shortly.")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.sql.cfg.TimeoutSeconds)*time.Second)
	defer cancel()

	dir, err := os.MkdirTemp(s.sql.cfg.TempDir, "metatrash-sql-")
	if err != nil {
		return SQLResult{}, err
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return SQLResult{}, err
	}
	sources := filepath.Join(dir, "sources")
	if err := os.Mkdir(sources, 0o700); err != nil {
		return SQLResult{}, err
	}

	// One SELECT, by DuckDB's parser, with no files and nothing turned on.
	check, err := s.sql.run(ctx, dir, s.sql.lockdown(sources)+"SELECT json_serialize_sql("+sqlQuote(wrapped)+")::VARCHAR AS j;\n")
	if err != nil {
		return SQLResult{}, err
	}
	const oneSelect = " Send one SELECT statement (WITH ... SELECT is fine); nothing here can change data."
	var parsed []struct {
		J string `json:"j"`
	}
	if err := json.Unmarshal(check, &parsed); err != nil || len(parsed) != 1 {
		return SQLResult{}, problem(500, "internal_error", "SQL check failed.")
	}
	var tree struct {
		Error        bool              `json:"error"`
		ErrorMessage string            `json:"error_message"`
		Statements   []json.RawMessage `json:"statements"`
	}
	if err := json.Unmarshal([]byte(parsed[0].J), &tree); err != nil {
		return SQLResult{}, problem(500, "internal_error", "SQL check failed.")
	}
	if tree.Error {
		msg := tree.ErrorMessage
		return SQLResult{}, problem(400, "sql_error", "SQL: "+msg+oneSelect)
	}
	if len(tree.Statements) != 1 {
		return SQLResult{}, problem(400, "sql_error", "SQL:"+oneSelect)
	}

	// The sources, as CSV files of their rows.
	var script strings.Builder
	result := SQLResult{Space: space, State: state, Sources: []string{}, Columns: []SQLColumn{}, Rows: [][]any{}}
	for _, src := range used {
		kind := querySourceFolder
		if src.Kind == dataSourceCSV {
			kind = querySourceCSV
		}
		rows, err := s.loadQuerySource(ctx, r, files, src.Path, kind)
		if err != nil {
			return SQLResult{}, err
		}
		file := filepath.Join(sources, src.Name+".csv")
		if err := writeSQLSource(file, rows, scope); err != nil {
			return SQLResult{}, err
		}
		if len(rows.fields) == 0 {
			fmt.Fprintf(&script, "CREATE VIEW %s AS SELECT NULL AS empty WHERE false;\n", sqlIdent(src.Name))
		} else {
			fmt.Fprintf(&script, "CREATE VIEW %s AS SELECT * FROM read_csv(%s, header = true, auto_detect = true, sample_size = -1);\n", sqlIdent(src.Name), sqlQuote(file))
		}
		result.Sources = append(result.Sources, src.Name)
	}
	sort.Strings(result.Sources)
	// Views are bound when created, before the lockdown; they read their
	// files, inside the allowed folder, when the query runs.
	out, err := s.sql.run(ctx, dir, script.String()+s.sql.lockdown(sources)+"DESCRIBE "+wrapped+";\n"+wrapped+";\n")
	if err != nil {
		return SQLResult{}, err
	}
	d := json.NewDecoder(bytes.NewReader(out))
	d.UseNumber()
	var described []struct {
		Name string `json:"column_name"`
		Type string `json:"column_type"`
	}
	if err := d.Decode(&described); err != nil {
		return SQLResult{}, problem(500, "internal_error", "SQL result could not be read.")
	}
	for _, c := range described {
		result.Columns = append(result.Columns, SQLColumn{Name: c.Name, Type: c.Type})
	}
	// DuckDB prints nothing for no rows.
	var rows []map[string]any
	if err := d.Decode(&rows); err != nil && !errors.Is(err, io.EOF) {
		return SQLResult{}, problem(500, "internal_error", "SQL result could not be read.")
	}
	for _, row := range rows {
		if len(result.Rows) == maxSQLRows {
			result.Truncated = true
			break
		}
		values := make([]any, len(result.Columns))
		for i, c := range result.Columns {
			values[i] = row[c.Name]
		}
		result.Rows = append(result.Rows, values)
	}
	return result, nil
}

// lockdown is the settings every run starts its query with.
func (e *sqlEngine) lockdown(sources string) string {
	return "SET autoinstall_known_extensions = false;\n" +
		"SET autoload_known_extensions = false;\n" +
		"SET allowed_directories = [" + sqlQuote(sources+string(filepath.Separator)) + "];\n" +
		"SET enable_external_access = false;\n" +
		"SET allow_community_extensions = false;\n" +
		"SET memory_limit = '" + fmt.Sprint(e.cfg.MemoryMB) + "MB';\n" +
		"SET threads = 1;\n" +
		"SET lock_configuration = true;\n"
}

// run runs one script and returns what it printed. A script stops at its
// first error, which comes back as sql_error without the folder's path.
func (e *sqlEngine) run(ctx context.Context, dir, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, e.cfg.DuckDB, "-json", "-bail", ":memory:")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir}
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = maxSQLOutputBytes, 64<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, problem(408, "sql_timeout", fmt.Sprintf("SQL: the query ran longer than %d seconds.", e.cfg.TimeoutSeconds))
	}
	if stdout.full {
		return nil, problem(413, "result_too_large", "SQL: the result is too large; select fewer columns or rows.")
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "DuckDB stopped: " + err.Error()
		}
		msg = strings.ReplaceAll(msg, dir+string(filepath.Separator)+"sources"+string(filepath.Separator), "")
		msg = strings.ReplaceAll(msg, dir, "")
		if len(msg) > 1000 {
			msg = msg[:1000] + "…"
		}
		return nil, problem(400, "sql_error", "SQL: "+msg)
	}
	return stdout.Bytes(), nil
}

// writeSQLSource writes a source's rows as CSV: its fields as the header,
// several values joined with "; ", and file and folder from scope.
func writeSQLSource(file string, src *querySource, scope string) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	if len(src.fields) > 0 {
		_ = w.Write(src.fields)
	}
	for _, row := range src.rows {
		rec := make([]string, len(src.fields))
		for i, name := range src.fields {
			v := strings.Join(row.values[name], "; ")
			if scope != "" && (name == "file" || name == "folder") {
				v = strings.TrimPrefix(v, scope)
			}
			rec[i] = v
		}
		_ = w.Write(rec)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
