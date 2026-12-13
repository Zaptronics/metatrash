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
	"strconv"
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
//     folder, from the files at head, and loaded (by a run with no query
//     text in it, file access limited to that folder) into a database
//     file in the same folder, as tables by their logical names; nothing
//     else of the space is on disk there;
//   - the query itself runs in DuckDB's safe mode (-safe, 0.121.0) on
//     that database file, read-only: no file or shell access at all, and
//     none of the program's dot-commands (.read, .output, .shell ...).
//     Query text with a line starting with "." is refused before anything
//     runs. Extensions can't be installed or loaded, memory and threads
//     are capped, and lock_configuration stops the query changing any of
//     it;
//   - the SQL must be one SELECT (or WITH ... SELECT), checked by DuckDB's
//     own parser in a run of its own, before the real run;
//   - the process gets an empty environment, a time limit, and a cap on
//     its output, and the folder is removed afterwards;
//   - what DuckDB may write to its temp folder when a query outgrows its
//     memory is capped at the same size as the memory (0.142.0), so a
//     query can't fill the disk (or RAM, where the temp folder is tmpfs).

const (
	maxSQLText        = 8000
	maxSQLRows        = 500
	maxSQLSources     = 10
	maxSQLOutputBytes = 8 << 20
	sqlResultAlias    = "metatrash_result"
	sqlSlotWait       = 10 * time.Second
	// Each caller's SQL statements a minute (0.142.0): sqlPerMinute for
	// members and apps, sqlOutsiderPerMinute for people reading a space
	// only because it is shared on the web.
	sqlPerMinute         = 60
	sqlOutsiderPerMinute = 30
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
	// Total is how many rows the query gives before paging, for a page
	// (sqlPage); Offset is where the page starts.
	Total  *int `json:"total,omitempty"`
	Offset int  `json:"offset,omitempty"`
}

// sqlPage asks a read for one page of its rows, searched, filtered and
// sorted around the query (0.114.0, a dashboard grid card). Column names
// are only ever quoted identifiers and values quoted literals, so they
// can't change what the query is; the wrapped query is still checked as
// one SELECT and runs locked down like any other.
type sqlPage struct {
	Size   int    `json:"size"`
	Offset int    `json:"offset"`
	Sort   string `json:"sort"`
	Desc   bool   `json:"desc"`
	// Search looks for text, ignoring case, in the Columns named.
	Search  string   `json:"search"`
	Columns []string `json:"columns"`
	// Filters keep the rows whose column, as text, is the value given.
	Filters map[string]string `json:"filters"`
	// Values asks instead for a column's different values, for a filter's
	// choices: up to maxSQLValues of them, in order.
	Values string `json:"values"`
}

const (
	maxSQLPage    = 200
	maxSQLValues  = 200
	maxPageNames  = 20
	maxPageText   = 200
	maxPageOffset = 10_000_000
	sqlTotalName  = "metatrash_total"
)

// check refuses a page the grid could not have sent.
func (p *sqlPage) check() error {
	if p.Values == "" && (p.Size < 1 || p.Size > maxSQLPage) {
		return invalid(fmt.Sprintf("page.size is from 1 to %d rows.", maxSQLPage))
	}
	if p.Offset < 0 || p.Offset > maxPageOffset {
		return invalid("page.offset is out of range.")
	}
	if len(p.Columns) > maxPageNames || len(p.Filters) > maxPageNames {
		return invalid(fmt.Sprintf("A page searches and filters at most %d columns.", maxPageNames))
	}
	names := append([]string{p.Sort, p.Values}, p.Columns...)
	texts := []string{p.Search}
	for k, v := range p.Filters {
		names = append(names, k)
		texts = append(texts, v)
	}
	for _, n := range names {
		if len(n) > 128 || strings.ContainsRune(n, 0) {
			return invalid("A page names columns of the query's result.")
		}
	}
	for _, t := range texts {
		if len(t) > maxPageText || strings.ContainsRune(t, 0) {
			return invalid(fmt.Sprintf("Search and filter text is at most %d characters.", maxPageText))
		}
	}
	return nil
}

// wrap is the query around sql that answers the page.
func (p *sqlPage) wrap(sql string) string {
	from := "(\n" + sql + "\n) AS " + sqlResultAlias
	text := func(col string) string { return "CAST(" + sqlIdent(col) + " AS VARCHAR)" }
	if p.Values != "" {
		return "SELECT DISTINCT " + text(p.Values) + " AS " + sqlIdent("value") + " FROM " + from +
			" WHERE " + sqlIdent(p.Values) + " IS NOT NULL ORDER BY 1 LIMIT " + fmt.Sprint(maxSQLValues+1)
	}
	var where []string
	if s := strings.TrimSpace(p.Search); s != "" && len(p.Columns) > 0 {
		var ors []string
		for _, c := range p.Columns {
			ors = append(ors, "contains(lower("+text(c)+"), lower("+sqlQuote(s)+"))")
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	keys := make([]string, 0, len(p.Filters))
	for k := range p.Filters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		where = append(where, text(k)+" = "+sqlQuote(p.Filters[k]))
	}
	q := "SELECT *, count(*) OVER () AS " + sqlIdent(sqlTotalName) + " FROM " + from
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	if p.Sort != "" {
		dir := " ASC"
		if p.Desc {
			dir = " DESC"
		}
		q += " ORDER BY " + sqlIdent(p.Sort) + dir + " NULLS LAST"
	}
	return q + " LIMIT " + fmt.Sprint(p.Size) + " OFFSET " + fmt.Sprint(p.Offset)
}

var sqlWordPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// sqlQuote is a SQL string literal.
func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// sqlIdent is a quoted SQL identifier.
func sqlIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// dotLine reports query text with a line whose first non-blank character
// is ".": the DuckDB program would read such a line as one of its own
// commands, not as SQL, so it is refused before anything runs (0.121.0).
func dotLine(sql string) bool {
	for _, line := range strings.Split(sql, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t\r\f\v"), ".") {
			return true
		}
	}
	return false
}

const dotLineRefusal = "SQL: a line can't start with \".\"; join it to the line before."

func sqlUnavailable() *Error {
	return problem(503, "sql_unavailable", "SQL is not turned on for this server (global.sql in the spaces configuration). The query tool reads the same sources.")
}

// executeSQL runs one statement for the sources under scope (a folder
// ending in /, or "" for the space). A SELECT reads the sources, tables by
// their names from list_data_sources, through DuckDB (SQLResult). A write
// changes the space's database (SQLWriteResult); the caller has checked
// write access (sqlNeedsWrite).
func (s *Service) executeSQL(ctx context.Context, r *repository, space, scope, database, sql string) (any, error) {
	scope, err := cleanScope(scope)
	if err != nil {
		return nil, err
	}
	sql = strings.TrimSpace(sql)
	for strings.HasSuffix(sql, ";") {
		sql = strings.TrimSpace(strings.TrimSuffix(sql, ";"))
	}
	if sql == "" {
		return nil, invalid("sql is one statement: a SELECT over the sources list_data_sources names, or a change to the space's database.")
	}
	if len(sql) > maxSQLText {
		return nil, invalid(fmt.Sprintf("sql is at most %d characters.", maxSQLText))
	}
	if strings.ContainsRune(sql, 0) {
		return nil, invalid("sql can't hold a NUL character.")
	}
	if dotLine(sql) {
		return nil, problem(400, "sql_error", dotLineRefusal)
	}
	st := sortSQL(sql)
	if st.write {
		if scope != "" {
			return nil, problem(403, "forbidden", "SQL: the database belongs to the whole space, and this agent works in one folder; it can only read the folder's files as sources.")
		}
		if err := checkSQLWrite(st); err != nil {
			return nil, err
		}
		if database != "" && !databaseNamePattern.MatchString(database) {
			return nil, invalid("database is a database's name from list_data_sources, such as main.")
		}
		return s.writeSQL(ctx, r, space, database, st)
	}
	return s.readSQL(ctx, r, space, scope, sql, nil)
}

// executeSQLPage is a read of one page (sqlPage) for a grid card; a change
// is refused.
func (s *Service) executeSQLPage(ctx context.Context, r *repository, space, sql string, page *sqlPage) (SQLResult, error) {
	sql = strings.TrimSpace(sql)
	for strings.HasSuffix(sql, ";") {
		sql = strings.TrimSpace(strings.TrimSuffix(sql, ";"))
	}
	if sql == "" || len(sql) > maxSQLText || strings.ContainsRune(sql, 0) {
		return SQLResult{}, invalid(fmt.Sprintf("sql is one SELECT of at most %d characters.", maxSQLText))
	}
	if dotLine(sql) {
		return SQLResult{}, problem(400, "sql_error", dotLineRefusal)
	}
	if sortSQL(sql).write {
		return SQLResult{}, problem(400, "sql_error", "SQL: a dashboard card only reads; send one SELECT.")
	}
	if err := page.check(); err != nil {
		return SQLResult{}, err
	}
	return s.readSQL(ctx, r, space, "", sql, page)
}

// sqlNeedsWrite reports whether execute_sql's text changes data, so the
// transport checks write access first.
func sqlNeedsWrite(sql string) bool { return sortSQL(strings.TrimSpace(sql)).write }

// readSQL runs one read-only SELECT through DuckDB.
func (s *Service) readSQL(ctx context.Context, r *repository, space, scope, sql string, page *sqlPage) (SQLResult, error) {
	if s.sql == nil {
		return SQLResult{}, sqlUnavailable()
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return SQLResult{}, err
	}
	all, err := s.spaceCatalog(ctx, r, files, scope)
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
		named := words[strings.ToLower(src.Name)]
		if src.Kind == dataSourceTable && src.Database != spaceDatabaseName {
			// <database>.<table>: both words.
			named = words[src.Database] && words[strings.ToLower(src.Table)]
		}
		if named && strings.HasPrefix(src.Path, scope) && (src.Kind != dataSourceTable || scope == "") {
			used = append(used, src)
		}
	}
	if len(used) > maxSQLSources {
		return SQLResult{}, invalid(fmt.Sprintf("A query reads at most %d sources.", maxSQLSources))
	}
	// A trailing comment can't swallow the end of the wrapper.
	wrapped := "SELECT * FROM (\n" + sql + "\n) AS " + sqlResultAlias + " LIMIT " + fmt.Sprint(maxSQLRows+1)
	if page != nil {
		wrapped = page.wrap(sql)
	}
	if dotLine(wrapped) {
		// A page's search or filter text with a line break in it.
		return SQLResult{}, problem(400, "sql_error", dotLineRefusal)
	}

	// A free slot is waited for at most sqlSlotWait (0.142.0), so callers
	// don't pile up behind long queries.
	wait := time.NewTimer(sqlSlotWait)
	defer wait.Stop()
	select {
	case s.sql.running <- struct{}{}:
		defer func() { <-s.sql.running }()
	case <-wait.C:
		return SQLResult{}, problem(503, "sql_busy", "SQL queries are busy; try again shortly.")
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

	// One SELECT, by DuckDB's parser, in safe mode with no files.
	check, err := s.sql.run(ctx, dir, sqlMemory, s.sql.limits()+"SELECT json_serialize_sql("+sqlQuote(wrapped)+")::VARCHAR AS j;\n")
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
	for i, src := range used {
		if src.Kind == dataSourceTable {
			db, err := s.databases.get(databaseKey(r), src.Database, false)
			if err != nil || db == nil {
				return SQLResult{}, problem(500, "internal_error", "The space's database could not be opened.")
			}
			file := filepath.Join(sources, fmt.Sprintf("t%d.csv", i))
			names, types, err := exportTable(ctx, db, src.Table, file)
			if err != nil {
				var p *Error
				if errors.As(err, &p) {
					return SQLResult{}, p
				}
				return SQLResult{}, sqliteProblem(err)
			}
			cols := make([]string, len(names))
			for j := range names {
				cols[j] = sqlQuote(names[j]) + ": " + sqlQuote(types[j])
			}
			view := sqlIdent(src.Table)
			if src.Database != spaceDatabaseName {
				fmt.Fprintf(&script, "CREATE SCHEMA IF NOT EXISTS %s;\n", sqlIdent(src.Database))
				view = sqlIdent(src.Database) + "." + view
			}
			fmt.Fprintf(&script, "CREATE TABLE %s AS SELECT * FROM read_csv(%s, header = true, auto_detect = false, delim = ',', quote = '\"', escape = '\"', new_line = '\\n', nullstr = '\\N', allow_quoted_nulls = false, columns = {%s});\n", view, sqlQuote(file), strings.Join(cols, ", "))
			result.Sources = append(result.Sources, src.Name)
			continue
		}
		kind := querySourceFolder
		if src.Kind == dataSourceCSV {
			kind = querySourceCSV
		}
		rows, err := s.loadQuerySource(ctx, r, files, src.Path, kind)
		if err != nil {
			return SQLResult{}, err
		}
		file := filepath.Join(sources, fmt.Sprintf("s%d.csv", i))
		if err := writeSQLSource(file, rows, scope); err != nil {
			return SQLResult{}, err
		}
		if len(rows.fields) == 0 {
			fmt.Fprintf(&script, "CREATE TABLE %s AS SELECT NULL AS empty WHERE false;\n", sqlIdent(src.Name))
		} else {
			fmt.Fprintf(&script, "CREATE TABLE %s AS SELECT * FROM read_csv(%s, header = true, auto_detect = true, sample_size = -1);\n", sqlIdent(src.Name), sqlQuote(file))
		}
		result.Sources = append(result.Sources, src.Name)
	}
	sort.Strings(result.Sources)
	// The sources go into a database file by a run that holds no query
	// text, file access limited to the sources folder; the query then runs
	// in safe mode on that file alone, read-only.
	db := filepath.Join(dir, "query.duckdb")
	load := s.sql.lockdown(sources) + script.String() + "CHECKPOINT;\n"
	if dotLine(load) {
		// Only a name (a table's, a column's) with a line break in it can
		// put a line starting with "." here.
		return SQLResult{}, problem(400, "sql_error", "SQL: a source's or column's name holds a line break; rename it.")
	}
	if _, err := s.sql.run(ctx, dir, db, load); err != nil {
		return SQLResult{}, err
	}
	out, err := s.sql.run(ctx, dir, db+sqlReadOnly, s.sql.limits()+"DESCRIBE "+wrapped+";\n"+wrapped+";\n")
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
		if page != nil && page.Values == "" && c.Name == sqlTotalName {
			continue
		}
		result.Columns = append(result.Columns, SQLColumn{Name: c.Name, Type: c.Type})
	}
	if page != nil && page.Values == "" {
		total := 0
		result.Total, result.Offset = &total, page.Offset
	}
	// DuckDB prints nothing for no rows.
	var rows []map[string]any
	if err := d.Decode(&rows); err != nil && !errors.Is(err, io.EOF) {
		return SQLResult{}, problem(500, "internal_error", "SQL result could not be read.")
	}
	for _, row := range rows {
		if page != nil && page.Values == "" && result.Total != nil && *result.Total == 0 {
			if n, err := strconv.Atoi(fmt.Sprint(row[sqlTotalName])); err == nil {
				*result.Total = n
			}
		}
		if page != nil && page.Values != "" && len(result.Rows) == maxSQLValues {
			result.Truncated = true
			break
		}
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

// lockdown is the settings the run that loads the sources starts with: file
// access only to the sources folder.
func (e *sqlEngine) lockdown(sources string) string {
	return "SET autoinstall_known_extensions = false;\n" +
		"SET autoload_known_extensions = false;\n" +
		"SET allowed_directories = [" + sqlQuote(sources+string(filepath.Separator)) + "];\n" +
		"SET enable_external_access = false;\n" +
		"SET allow_community_extensions = false;\n" +
		"SET memory_limit = '" + fmt.Sprint(e.cfg.MemoryMB) + "MB';\n" +
		"SET max_temp_directory_size = '" + fmt.Sprint(e.cfg.MemoryMB) + "MB';\n" +
		"SET threads = 1;\n" +
		"SET lock_configuration = true;\n"
}

// limits is the settings a safe-mode run starts with: safe mode has already
// turned off file access.
func (e *sqlEngine) limits() string {
	return "SET autoinstall_known_extensions = false;\n" +
		"SET autoload_known_extensions = false;\n" +
		"SET memory_limit = '" + fmt.Sprint(e.cfg.MemoryMB) + "MB';\n" +
		"SET max_temp_directory_size = '" + fmt.Sprint(e.cfg.MemoryMB) + "MB';\n" +
		"SET threads = 1;\n" +
		"SET lock_configuration = true;\n"
}

// What run opens: sqlMemory is an in-memory database in safe mode; a path
// ending in sqlReadOnly is that database file in safe mode, read-only; any
// other path is that file, read-write and not in safe mode, for loading the
// sources only (its script never holds query text).
const (
	sqlMemory   = ":memory:"
	sqlReadOnly = "?readonly"
)

// run runs one script and returns what it printed. A script stops at its
// first error, which comes back as sql_error without the folder's path.
func (e *sqlEngine) run(ctx context.Context, dir, database, script string) ([]byte, error) {
	args := []string{"-json", "-bail"}
	switch {
	case database == sqlMemory:
		args = append(args, "-safe", sqlMemory)
	case strings.HasSuffix(database, sqlReadOnly):
		args = append(args, "-safe", "-readonly", strings.TrimSuffix(database, sqlReadOnly))
	default:
		args = append(args, database)
	}
	cmd := exec.CommandContext(ctx, e.cfg.DuckDB, args...)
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
