package service

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sqlite "modernc.org/sqlite"
)

// Space databases (Core 0.112.0, docs/data-sources.md). Every space has a
// SQLite database called main, created the first time something writes to
// it, kept under the data directory outside Git. Its tables are data
// sources by their own names. execute_sql changes it directly (never
// through DuckDB): rows by anyone who may write to the space; tables too,
// except that a table a person created is locked against agents changing
// its structure or dropping it, until a person releases the lock. Tables
// agents create stay theirs to change and drop.

const (
	spaceDatabaseName     = "main"
	maxTableExportRows    = 200000
	maxDatabaseBytes      = 1 << 30
	databaseRegistryTable = "_metatrash_tables"
)

// spaceDatabases opens and keeps each space's main database.
type spaceDatabases struct {
	root string
	mu   sync.Mutex
	open map[string]*sql.DB
	// writes takes one write at a time per database; SQLite has one writer.
	writes map[string]*sync.Mutex
}

func newSpaceDatabases(root string) *spaceDatabases {
	return &spaceDatabases{root: root, open: map[string]*sql.DB{}, writes: map[string]*sync.Mutex{}}
}

// databaseKey names a repository's databases folder, as the search index
// names its folder: c-<name> for a configured space, o-<id> for an owned
// one.
func databaseKey(r *repository) string { return searchIndexName(r) }

func (d *spaceDatabases) file(key string) string {
	return filepath.Join(d.root, key, spaceDatabaseName+".sqlite")
}

// get opens key's database; create makes it when it is missing, otherwise
// a missing database is (nil, nil).
func (d *spaceDatabases) get(key string, create bool) (*sql.DB, error) {
	if d == nil || key == "" {
		return nil, problem(500, "internal_error", "Databases are not available.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if db := d.open[key]; db != nil {
		return db, nil
	}
	file := d.file(key)
	if _, err := os.Stat(file); err != nil {
		if !os.IsNotExist(err) || !create {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return nil, err
		}
	}
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(1)", "trusted_schema(0)",
		fmt.Sprintf("max_page_count(%d)", maxDatabaseBytes/4096), "page_size(4096)"} {
		q.Add("_pragma", p)
	}
	// Defensive mode: no writable_schema or other ways to corrupt the file.
	q.Set("_defensive", "1")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + databaseRegistryTable + ` (name TEXT PRIMARY KEY COLLATE NOCASE, created_kind TEXT NOT NULL, created_by TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, locked INTEGER NOT NULL DEFAULT 0)`); err != nil {
		db.Close()
		return nil, err
	}
	d.open[key] = db
	return db, nil
}

// writeLock is key's one-writer lock.
func (d *spaceDatabases) writeLock(key string) *sync.Mutex {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := d.writes[key]
	if m == nil {
		m = &sync.Mutex{}
		d.writes[key] = m
	}
	return m
}

// remove closes and deletes key's databases, for a deleted space.
func (d *spaceDatabases) remove(key string) {
	if d == nil || key == "" {
		return
	}
	d.mu.Lock()
	if db := d.open[key]; db != nil {
		db.Close()
		delete(d.open, key)
	}
	d.mu.Unlock()
	_ = os.RemoveAll(filepath.Join(d.root, key))
}

func (d *spaceDatabases) close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, db := range d.open {
		db.Close()
		delete(d.open, k)
	}
}

// DatabaseTable is a table of a space's database, as get_schema and
// write results describe it.
type DatabaseTable struct {
	Name string `json:"name"`
	// CreatedBy is person or agent.
	CreatedBy string `json:"createdBy,omitempty"`
	// Locked: agents may not change the table's columns or drop it.
	Locked bool `json:"locked"`
}

// tableColumn is one column of a table.
type tableColumn struct {
	name, declared string
}

// hiddenTable reports names that are Metatrash's or SQLite's own.
func hiddenTable(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "_metatrash") || strings.HasPrefix(n, "sqlite_")
}

// databaseTables lists the space's tables, A to Z; none when it has no
// database yet.
func (s *Service) databaseTables(ctx context.Context, r *repository) ([]DatabaseTable, error) {
	db, err := s.databases.get(databaseKey(r), false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT m.name, COALESCE(t.created_kind, ''), COALESCE(t.locked, 0) FROM sqlite_master m LEFT JOIN `+databaseRegistryTable+` t ON t.name = m.name WHERE m.type = 'table' ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DatabaseTable
	for rows.Next() {
		var t DatabaseTable
		var locked int
		if err := rows.Scan(&t.Name, &t.CreatedBy, &locked); err != nil {
			return nil, err
		}
		if hiddenTable(t.Name) {
			continue
		}
		t.Locked = locked != 0
		out = append(out, t)
	}
	return out, rows.Err()
}

func tableColumns(ctx context.Context, db *sql.DB, table string) ([]tableColumn, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, type FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []tableColumn
	for rows.Next() {
		var c tableColumn
		if err := rows.Scan(&c.name, &c.declared); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// columnAffinity is SQLite's type affinity for a declared type.
func columnAffinity(declared string) string {
	t := strings.ToUpper(declared)
	switch {
	case strings.Contains(t, "INT"):
		return "integer"
	case strings.Contains(t, "CHAR") || strings.Contains(t, "CLOB") || strings.Contains(t, "TEXT"):
		return "text"
	case t == "" || strings.Contains(t, "BLOB"):
		return "blob"
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB"):
		return "real"
	}
	return "numeric"
}

// tableSchema describes one table for get_schema.
func (s *Service) tableSchema(ctx context.Context, r *repository, t DatabaseTable) ([]DataField, int, error) {
	db, err := s.databases.get(databaseKey(r), false)
	if err != nil || db == nil {
		return nil, 0, missing()
	}
	cols, err := tableColumns(ctx, db, t.Name)
	if err != nil {
		return nil, 0, err
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+sqlIdent(t.Name)).Scan(&count); err != nil {
		return nil, 0, err
	}
	fields := []DataField{}
	for _, c := range cols {
		f := DataField{Name: c.name, Type: fieldTypeOfAffinity(c.declared)}
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+sqlIdent(t.Name)+` WHERE `+sqlIdent(c.name)+` IS NOT NULL AND `+sqlIdent(c.name)+` <> ''`).Scan(&f.Filled); err != nil {
			return nil, 0, err
		}
		rows, err := db.QueryContext(ctx, `SELECT DISTINCT CAST(`+sqlIdent(c.name)+` AS TEXT) FROM `+sqlIdent(t.Name)+` WHERE `+sqlIdent(c.name)+` IS NOT NULL AND `+sqlIdent(c.name)+` <> '' AND typeof(`+sqlIdent(c.name)+`) <> 'blob' LIMIT ?`, dataSourceExamples)
		if err != nil {
			return nil, 0, err
		}
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				if rv := []rune(v); len(rv) > dataSourceExampleLen {
					v = strings.TrimSpace(string(rv[:dataSourceExampleLen])) + "…"
				}
				f.Examples = append(f.Examples, v)
			}
		}
		rows.Close()
		fields = append(fields, f)
	}
	return fields, count, nil
}

func fieldTypeOfAffinity(declared string) string {
	switch columnAffinity(declared) {
	case "integer", "real", "numeric":
		return "number"
	case "blob":
		if declared == "" {
			return "any"
		}
		return "blob"
	}
	t := strings.ToUpper(declared)
	if strings.Contains(t, "DATE") || strings.Contains(t, "TIME") {
		return "date"
	}
	return "text"
}

// exportTable writes a table as CSV for DuckDB, NULL as \N, and returns
// the DuckDB type of each column: its affinity's type when every value
// fits, else VARCHAR. Blobs are hex.
func exportTable(ctx context.Context, db *sql.DB, table, file string) ([]string, []string, error) {
	cols, err := tableColumns(ctx, db, table)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, len(cols))
	types := make([]string, len(cols))
	allInt := make([]bool, len(cols))
	allNum := make([]bool, len(cols))
	for i, c := range cols {
		names[i] = c.name
		allInt[i], allNum[i] = true, true
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	// Every value is quoted and NULL is a bare \N, so DuckDB (with
	// allow_quoted_nulls off) tells a NULL from the text \N.
	w := bufio.NewWriter(f)
	writeRow := func(rec []string, null []bool) {
		for i, v := range rec {
			if i > 0 {
				w.WriteByte(',')
			}
			if null != nil && null[i] {
				w.WriteString(`\N`)
				continue
			}
			w.WriteByte('"')
			w.WriteString(strings.ReplaceAll(v, `"`, `""`))
			w.WriteByte('"')
		}
		w.WriteByte('\n')
	}
	writeRow(names, nil)
	rows, err := db.QueryContext(ctx, `SELECT * FROM `+sqlIdent(table))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	n := 0
	rec := make([]string, len(cols))
	null := make([]bool, len(cols))
	for rows.Next() {
		if n++; n > maxTableExportRows {
			return nil, nil, problem(413, "result_too_large", fmt.Sprintf("SQL: %s has more than %d rows; a query reads at most that many from one table.", table, maxTableExportRows))
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		for i, v := range values {
			null[i] = v == nil
			switch x := v.(type) {
			case nil:
				continue
			case int64:
				rec[i] = strconv.FormatInt(x, 10)
				continue
			case float64:
				rec[i] = strconv.FormatFloat(x, 'g', -1, 64)
				allInt[i] = false
				continue
			case []byte:
				rec[i] = hex.EncodeToString(x)
			case string:
				rec[i] = x
			case time.Time:
				rec[i] = x.UTC().Format(time.RFC3339Nano)
			default:
				rec[i] = fmt.Sprint(x)
			}
			allInt[i], allNum[i] = false, false
		}
		writeRow(rec, null)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if err := w.Flush(); err != nil {
		return nil, nil, err
	}
	for i, c := range cols {
		switch aff := columnAffinity(c.declared); {
		case (aff == "integer" || aff == "numeric") && allInt[i]:
			types[i] = "BIGINT"
		case (aff == "real" || aff == "numeric" || aff == "integer") && allNum[i]:
			types[i] = "DOUBLE"
		default:
			types[i] = "VARCHAR"
		}
	}
	return names, types, f.Close()
}

// SQLWriteResult answers a write through execute_sql.
type SQLWriteResult struct {
	Space    string `json:"space"`
	Database string `json:"database"`
	// Changed is how many rows the statement inserted, updated or deleted.
	Changed int64           `json:"changed"`
	Created []DatabaseTable `json:"created,omitempty"`
	Altered []string        `json:"altered,omitempty"`
	Dropped []string        `json:"dropped,omitempty"`
}

type schemaObject struct {
	kind, name, table, sql string
}

func schemaObjects(ctx context.Context, tx *sql.Tx) (map[string]schemaObject, error) {
	rows, err := tx.QueryContext(ctx, `SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]schemaObject{}
	for rows.Next() {
		var o schemaObject
		if err := rows.Scan(&o.kind, &o.name, &o.table, &o.sql); err != nil {
			return nil, err
		}
		out[o.kind+"\x00"+strings.ToLower(o.name)] = o
	}
	return out, rows.Err()
}

// callerKind is person or agent: who made the request. Unknown callers
// count as agents.
func callerKind(ctx context.Context) (string, string) {
	if a, ok := authorOf(ctx); ok && a.Kind == "person" {
		return "person", a.Name
	}
	a, _ := authorOf(ctx)
	name := a.Name
	if a.App != "" {
		name = strings.TrimSpace(name + " (" + a.App + ")")
	}
	return "agent", name
}

// writeSQL runs one write statement on the space's database, inside a
// transaction that is rolled back when the change breaks a lock.
func (s *Service) writeSQL(ctx context.Context, r *repository, space string, stmt sqlStatement) (SQLWriteResult, error) {
	key := databaseKey(r)
	db, err := s.databases.get(key, true)
	if err != nil {
		return SQLWriteResult{}, err
	}
	m := s.databases.writeLock(key)
	m.Lock()
	defer m.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	kind, by := callerKind(ctx)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return SQLWriteResult{}, err
	}
	defer tx.Rollback()
	before, err := schemaObjects(ctx, tx)
	if err != nil {
		return SQLWriteResult{}, err
	}
	res, err := tx.ExecContext(ctx, stmt.text)
	if err != nil {
		return SQLWriteResult{}, sqliteProblem(err)
	}
	after, err := schemaObjects(ctx, tx)
	if err != nil {
		return SQLWriteResult{}, err
	}
	locked := func(name string) (bool, error) {
		var l int
		err := tx.QueryRowContext(ctx, `SELECT locked FROM `+databaseRegistryTable+` WHERE name = ?`, name).Scan(&l)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return l != 0, err
	}
	out := SQLWriteResult{Space: space, Database: spaceDatabaseName}
	if stmt.verb == "INSERT" || stmt.verb == "UPDATE" || stmt.verb == "DELETE" || stmt.verb == "REPLACE" {
		out.Changed, _ = res.RowsAffected()
	}
	var created, dropped []schemaObject
	for k, o := range after {
		if o.kind != "table" && o.kind != "index" {
			return SQLWriteResult{}, problem(400, "sql_error", "SQL: only tables and indexes can be created.")
		}
		if b, ok := before[k]; !ok {
			if o.kind == "table" {
				created = append(created, o)
			}
		} else if b.sql != o.sql && o.kind == "table" {
			if l, err := locked(o.name); err != nil {
				return SQLWriteResult{}, err
			} else if l && kind == "agent" {
				return SQLWriteResult{}, tableLocked(o.name)
			}
			out.Altered = append(out.Altered, o.name)
		}
	}
	for k, o := range before {
		if _, ok := after[k]; !ok && o.kind == "table" {
			dropped = append(dropped, o)
		}
	}
	sort.Slice(created, func(i, j int) bool { return created[i].name < created[j].name })
	sort.Slice(dropped, func(i, j int) bool { return dropped[i].name < dropped[j].name })
	now := time.Now().UTC().Format(time.RFC3339)
	// ALTER TABLE ... RENAME TO: one table gone, one new; the new name
	// keeps the old one's creator and lock.
	if stmt.verb == "ALTER" && len(created) == 1 && len(dropped) == 1 {
		old, renamed := dropped[0].name, created[0].name
		if l, err := locked(old); err != nil {
			return SQLWriteResult{}, err
		} else if l && kind == "agent" {
			return SQLWriteResult{}, tableLocked(old)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+databaseRegistryTable+` SET name = ? WHERE name = ?`, renamed, old); err != nil {
			return SQLWriteResult{}, err
		}
		out.Altered = append(out.Altered, old+" → "+renamed)
		created, dropped = nil, nil
	}
	for _, o := range dropped {
		if l, err := locked(o.name); err != nil {
			return SQLWriteResult{}, err
		} else if l && kind == "agent" {
			return SQLWriteResult{}, tableLocked(o.name)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+databaseRegistryTable+` WHERE name = ?`, o.name); err != nil {
			return SQLWriteResult{}, err
		}
		out.Dropped = append(out.Dropped, o.name)
	}
	for _, o := range created {
		if hiddenTable(o.name) {
			return SQLWriteResult{}, problem(400, "sql_error", "SQL: names starting with _metatrash or sqlite_ are reserved.")
		}
		lock := 0
		if kind == "person" {
			lock = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO `+databaseRegistryTable+` (name, created_kind, created_by, created_at, locked) VALUES (?, ?, ?, ?, ?)`, o.name, kind, by, now, lock); err != nil {
			return SQLWriteResult{}, err
		}
		out.Created = append(out.Created, DatabaseTable{Name: o.name, CreatedBy: kind, Locked: lock == 1})
	}
	if err := tx.Commit(); err != nil {
		return SQLWriteResult{}, sqliteProblem(err)
	}
	return out, nil
}

func tableLocked(name string) *Error {
	return problem(403, "table_locked", "SQL: "+name+" was made by a person, so agents can't change its columns or drop it; a person can release the lock in the space's data source settings. Its rows can still be changed.")
}

// sqliteProblem turns a SQLite error into sql_error, or storage_limit when
// the database is full.
func sqliteProblem(err error) error {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == 13 {
		return problem(507, "storage_limit", fmt.Sprintf("SQL: the space's database is full (%d MB).", maxDatabaseBytes>>20))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return problem(408, "sql_timeout", "SQL: the change ran too long and was undone.")
	}
	msg := err.Error()
	if len(msg) > 1000 {
		msg = msg[:1000] + "…"
	}
	return problem(400, "sql_error", "SQL: "+msg)
}

// setTableLock locks or releases a table, for a person.
func (s *Service) setTableLock(ctx context.Context, r *repository, table string, lock bool) (DatabaseTable, error) {
	if kind, _ := callerKind(ctx); kind != "person" {
		return DatabaseTable{}, problem(403, "forbidden", "Only a person can lock or release a table.")
	}
	if hiddenTable(table) {
		return DatabaseTable{}, missing()
	}
	key := databaseKey(r)
	db, err := s.databases.get(key, false)
	if err != nil {
		return DatabaseTable{}, err
	}
	if db == nil {
		return DatabaseTable{}, missing()
	}
	m := s.databases.writeLock(key)
	m.Lock()
	defer m.Unlock()
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name = ? COLLATE NOCASE`, table).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DatabaseTable{}, missing()
		}
		return DatabaseTable{}, err
	}
	l := 0
	if lock {
		l = 1
	}
	_, by := callerKind(ctx)
	if _, err := db.ExecContext(ctx, `INSERT INTO `+databaseRegistryTable+` (name, created_kind, created_by, created_at, locked) VALUES (?, 'person', ?, ?, ?) ON CONFLICT(name) DO UPDATE SET locked = excluded.locked`, name, by, time.Now().UTC().Format(time.RFC3339), l); err != nil {
		return DatabaseTable{}, err
	}
	tables, err := s.databaseTables(ctx, r)
	if err != nil {
		return DatabaseTable{}, err
	}
	for _, t := range tables {
		if t.Name == name {
			return t, nil
		}
	}
	return DatabaseTable{}, missing()
}
