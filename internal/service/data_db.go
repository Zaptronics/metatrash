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
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sqlite "modernc.org/sqlite"
)

// Space databases (Core 0.112.0, docs/data-sources.md). Every space has a
// SQLite database called main, created the first time something writes to
// it, kept under the data directory outside Git. The space's owner may add
// more (up to maxSpaceDatabases), whose tables are named <database>.<table>
// in reads. Its tables are data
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
	maxSpaceDatabases     = 10
	// maxWriteGrowth is how much one write may add to a database (0.142.0):
	// the storage gates are asked before a write about its text, so this
	// bounds what one statement can add past them (zeroblob, a recursive
	// INSERT ... SELECT). maxSQLValueBytes caps one value (SQLite's
	// SQLITE_LIMIT_LENGTH) during a write, so randomblob() and the like
	// can't take the server's memory. journalSizeLimit trims the WAL file
	// after a checkpoint, so a large change undone doesn't keep its space.
	maxWriteGrowth    = 64 << 20
	maxSQLValueBytes  = 32 << 20
	journalSizeLimit  = 64 << 20
	sqliteLimitLength = 0 // SQLITE_LIMIT_LENGTH
)

// databaseNamePattern is a database's name: lower case, as DuckDB schema
// names in reads. reservedDatabaseNames are DuckDB's own schemas.
var (
	databaseNamePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	reservedDatabaseNames = map[string]bool{"temp": true, "system": true, "information_schema": true, "pg_catalog": true, "memory": true}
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

func (d *spaceDatabases) file(key, name string) string {
	return filepath.Join(d.root, key, name+".sqlite")
}

// names lists key's databases, main first, then A to Z.
func (d *spaceDatabases) names(key string) []string {
	if d == nil || key == "" {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(d.root, key))
	var out []string
	main := false
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".sqlite")
		if !ok || !e.Type().IsRegular() || !databaseNamePattern.MatchString(n) {
			continue
		}
		if n == spaceDatabaseName {
			main = true
			continue
		}
		out = append(out, n)
	}
	sort.Strings(out)
	if main {
		out = append([]string{spaceDatabaseName}, out...)
	}
	return out
}

// get opens key's database name; create makes it when it is missing,
// otherwise a missing database is (nil, nil).
func (d *spaceDatabases) get(key, name string, create bool) (*sql.DB, error) {
	if d == nil || key == "" || !databaseNamePattern.MatchString(name) {
		return nil, problem(500, "internal_error", "Databases are not available.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if db := d.open[key+"/"+name]; db != nil {
		return db, nil
	}
	file := d.file(key, name)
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
		fmt.Sprintf("max_page_count(%d)", maxDatabaseBytes/4096), "page_size(4096)", fmt.Sprintf("journal_size_limit(%d)", journalSizeLimit)} {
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
	d.open[key+"/"+name] = db
	return db, nil
}

// bytes is what key's databases take up on disk, with their WAL files.
func (d *spaceDatabases) bytes(key string) int64 {
	if d == nil || key == "" {
		return 0
	}
	n, err := dirBytes(filepath.Join(d.root, key))
	if err != nil {
		return 0
	}
	return n
}

// writeLock is one database's one-writer lock (key/name).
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
	for k, db := range d.open {
		if strings.HasPrefix(k, key+"/") {
			db.Close()
			delete(d.open, k)
		}
	}
	d.mu.Unlock()
	_ = os.RemoveAll(filepath.Join(d.root, key))
}

// drop closes and deletes one database of key's, with its WAL files.
func (d *spaceDatabases) drop(key, name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if db := d.open[key+"/"+name]; db != nil {
		db.Close()
		delete(d.open, key+"/"+name)
	}
	file := d.file(key, name)
	for _, f := range []string{file + "-wal", file + "-shm", file} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// snapshot copies every database of key into a new folder under the root,
// consistently (VACUUM INTO), for a reset (space_reset.go). The caller
// removes the folder.
func (d *spaceDatabases) snapshot(ctx context.Context, key string) (string, int, error) {
	if d == nil {
		return "", 0, fmt.Errorf("databases are not available")
	}
	if err := os.MkdirAll(d.root, 0o700); err != nil {
		return "", 0, err
	}
	dir, err := os.MkdirTemp(d.root, ".reset-")
	if err != nil {
		return "", 0, err
	}
	n := 0
	for _, name := range d.names(key) {
		db, err := d.get(key, name, false)
		if err == nil && db != nil {
			_, err = db.ExecContext(ctx, "VACUUM INTO ?", filepath.Join(dir, name+".sqlite"))
		}
		if err != nil {
			os.RemoveAll(dir)
			return "", 0, fmt.Errorf("database %s: %w", name, err)
		}
		if db != nil {
			n++
		}
	}
	return dir, n, nil
}

// replace makes the databases in dir (from snapshot) key's, in place of the
// ones it has: each one's writes are held while they are swapped.
func (d *spaceDatabases) replace(key, dir string) error {
	if key == "" {
		return fmt.Errorf("databases are not available")
	}
	names := map[string]bool{}
	for _, n := range d.names(key) {
		names[n] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".sqlite"); ok && databaseNamePattern.MatchString(n) {
			names[n] = true
		}
	}
	ordered := make([]string, 0, len(names))
	for n := range names {
		ordered = append(ordered, n)
	}
	sort.Strings(ordered)
	for _, n := range ordered {
		m := d.writeLock(key + "/" + n)
		m.Lock()
		defer m.Unlock()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, db := range d.open {
		if strings.HasPrefix(k, key+"/") {
			db.Close()
			delete(d.open, k)
		}
	}
	target := filepath.Join(d.root, key)
	old := filepath.Join(d.root, ".reset-old-"+key)
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		if err := renameRetry(target, old); err != nil {
			return err
		}
	}
	if err := renameRetry(dir, target); err != nil {
		if _, statErr := os.Stat(old); statErr == nil {
			_ = renameRetry(old, target)
		}
		return err
	}
	return os.RemoveAll(old)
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
	// Database is the database it is in (main or one the owner added).
	Database string `json:"database"`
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

// databaseTables lists the space's tables: main's, then each other
// database's, A to Z; none before the first write.
func (s *Service) databaseTables(ctx context.Context, r *repository) ([]DatabaseTable, error) {
	if rules, err := s.databaseRules(ctx, r); err != nil || rules.Off {
		return nil, err
	}
	var out []DatabaseTable
	key := databaseKey(r)
	for _, name := range s.databases.names(key) {
		db, err := s.databases.get(key, name, false)
		if err != nil {
			return nil, err
		}
		if db == nil {
			continue
		}
		tables, err := listTables(ctx, db, name)
		if err != nil {
			return nil, err
		}
		out = append(out, tables...)
	}
	return s.visibleTables(ctx, r, out)
}

func listTables(ctx context.Context, db *sql.DB, database string) ([]DatabaseTable, error) {
	rows, err := db.QueryContext(ctx, `SELECT m.name, COALESCE(t.created_kind, ''), COALESCE(t.locked, 0) FROM sqlite_master m LEFT JOIN `+databaseRegistryTable+` t ON t.name = m.name WHERE m.type = 'table' ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DatabaseTable
	for rows.Next() {
		t := DatabaseTable{Database: database}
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
	db, err := s.databases.get(databaseKey(r), t.Database, false)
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
func (s *Service) writeSQL(ctx context.Context, r *repository, space, database string, stmt sqlStatement) (SQLWriteResult, error) {
	key := databaseKey(r)
	if database == "" {
		database = spaceDatabaseName
	}
	rules, err := s.databaseRules(ctx, r)
	if err != nil {
		return SQLWriteResult{}, err
	}
	if rules.Off {
		return SQLWriteResult{}, databasesOff()
	}
	kind, by := callerKind(ctx)
	if kind == "agent" {
		if err := rules.checkAgentWrite(stmt); err != nil {
			return SQLWriteResult{}, err
		}
	}
	// main is made on its first write; the others only by the owner.
	db, err := s.databases.get(key, database, database == spaceDatabaseName)
	if err != nil {
		return SQLWriteResult{}, err
	}
	if db == nil {
		return SQLWriteResult{}, problem(404, "not_found", "This space has no database named "+database+"; its owner adds databases in the space's settings.")
	}
	if err := s.checkOutsiderWrite(ctx, r, db, database, stmt); err != nil {
		return SQLWriteResult{}, err
	}
	// A connected app: rows need changeRows, anything else manageTables.
	if err := needAbility(ctx, sqlAbility(stmt.verb)); err != nil {
		return SQLWriteResult{}, err
	}
	m := s.databases.writeLock(key + "/" + database)
	m.Lock()
	defer m.Unlock()
	// The database counts toward the space's storage (storage.go), so a
	// change that may add to it asks the same gates a file change does:
	// the owner's limit for the space and the owner's allowance.
	if r.owned {
		onlyRemoves := stmt.verb == "DELETE" || stmt.verb == "DROP"
		r.quota.mu.Lock()
		err := s.checkWrite(ctx, r, int64(len(stmt.text)), onlyRemoves, false)
		r.quota.mu.Unlock()
		if err != nil {
			return SQLWriteResult{}, err
		}
		defer func() {
			if r.usage.setDatabases(s.databases.bytes(key)) {
				s.storageChanged(r)
			}
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// One connection for the write, so its caps apply to it (0.142.0).
	conn, err := db.Conn(ctx)
	if err != nil {
		return SQLWriteResult{}, err
	}
	defer conn.Close()
	growthCap, err := capWrite(ctx, conn, rules.maxBytes)
	if err != nil {
		return SQLWriteResult{}, err
	}
	defer uncapWrite(conn)
	tx, err := conn.BeginTx(ctx, nil)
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
		if growthCap && isSQLiteFull(err) {
			return SQLWriteResult{}, problem(507, "storage_limit", fmt.Sprintf("SQL: one change can add at most %d MB to the space's database; split it into smaller changes.", maxWriteGrowth>>20))
		}
		return SQLWriteResult{}, sqliteProblem(err)
	}
	// A temporary table, view or trigger would outlive this write on the
	// connection, out of sight of the checks below.
	var temps int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_temp_master`).Scan(&temps); err != nil {
		return SQLWriteResult{}, err
	}
	if temps != 0 {
		return SQLWriteResult{}, problem(400, "sql_error", "SQL: only tables and indexes can be created.")
	}
	// A cap below Core's own (database rules) is checked on the change's
	// pages before it commits; Core's own is SQLite's max_page_count.
	if rules.maxBytes < maxDatabaseBytes && stmt.verb != "DELETE" && stmt.verb != "DROP" {
		var pages int64
		if err := tx.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
			return SQLWriteResult{}, err
		}
		if pages*4096 > rules.maxBytes {
			return SQLWriteResult{}, databaseFull(rules.maxBytes)
		}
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
	out := SQLWriteResult{Space: space, Database: database}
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
		out.Created = append(out.Created, DatabaseTable{Name: o.name, Database: database, CreatedBy: kind, Locked: lock == 1})
	}
	if err := tx.Commit(); err != nil {
		return SQLWriteResult{}, sqliteProblem(err)
	}
	return out, nil
}

// capWrite sets conn's caps for one write: at most maxWriteGrowth more
// pages than the database has now (and never past maxBytes), and values of
// at most maxSQLValueBytes. growthCap reports whether the growth cap, not
// the database's own, is the nearer one.
func capWrite(ctx context.Context, conn *sql.Conn, maxBytes int64) (growthCap bool, err error) {
	var pages int64
	if err := conn.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		return false, err
	}
	limit := pages + maxWriteGrowth/4096
	if whole := int64(maxDatabaseBytes / 4096); limit >= whole {
		limit = whole
	} else {
		growthCap = true
	}
	if maxBytes > 0 && maxBytes < maxDatabaseBytes && maxBytes/4096 < limit {
		// The organisation's own cap is checked after the change
		// (databaseFull); let the change reach it so that check speaks.
		growthCap = false
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", limit)); err != nil {
		return false, err
	}
	if _, err := sqlite.Limit(conn, sqliteLimitLength, maxSQLValueBytes); err != nil {
		return false, err
	}
	return growthCap, nil
}

// uncapWrite puts conn's caps back to the database's own before it goes
// back to the pool.
func uncapWrite(conn *sql.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", maxDatabaseBytes/4096))
	_, _ = sqlite.Limit(conn, sqliteLimitLength, 1_000_000_000)
}

func isSQLiteFull(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 13
}

func tableLocked(name string) *Error {
	return problem(403, "table_locked", "SQL: "+name+" is locked by a person, so agents can't change its columns or drop it; a person can release the lock in the space's data source settings. Its rows can still be changed.")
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
func (s *Service) setTableLock(ctx context.Context, r *repository, database, table string, lock bool) (DatabaseTable, error) {
	if database == "" {
		database = spaceDatabaseName
	}
	if kind, _ := callerKind(ctx); kind != "person" {
		return DatabaseTable{}, problem(403, "forbidden", "Only a person can lock or release a table.")
	}
	if isOutsider(ctx) {
		return DatabaseTable{}, problem(403, "forbidden", "Only the space's members lock and release tables.")
	}
	if hiddenTable(table) {
		return DatabaseTable{}, missing()
	}
	key := databaseKey(r)
	if !databaseNamePattern.MatchString(database) {
		return DatabaseTable{}, missing()
	}
	db, err := s.databases.get(key, database, false)
	if err != nil {
		return DatabaseTable{}, err
	}
	if db == nil {
		return DatabaseTable{}, missing()
	}
	m := s.databases.writeLock(key + "/" + database)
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
	tables, err := listTables(ctx, db, database)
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

// SpaceDatabase is one of a space's databases, for its settings.
type SpaceDatabase struct {
	Name   string          `json:"name"`
	Bytes  int64           `json:"bytes"`
	Tables []DatabaseTable `json:"tables"`
}

type spaceDatabasesResult struct {
	Space     string          `json:"space"`
	Databases []SpaceDatabase `json:"databases"`
	// Max is how many databases a space may have.
	Max int `json:"max"`
	// MaxBytes is how large one database may grow.
	MaxBytes int64 `json:"maxBytes"`
	// Off: the owner's rules turn the databases off (data_rules.go).
	Off bool `json:"off,omitempty"`
	// AgentNoSchema and AgentReadOnly are the owner's rules for agents.
	AgentNoSchema bool `json:"agentNoSchema,omitempty"`
	AgentReadOnly bool `json:"agentReadOnly,omitempty"`
}

// listSpaceDatabases lists a space's databases with their tables; main is
// always listed, even before its first write.
func (s *Service) listSpaceDatabases(ctx context.Context, r *repository, space string) (spaceDatabasesResult, error) {
	rules, err := s.databaseRules(ctx, r)
	if err != nil {
		return spaceDatabasesResult{}, err
	}
	out := spaceDatabasesResult{Space: space, Databases: []SpaceDatabase{}, Max: rules.maxDatabases, MaxBytes: rules.maxBytes,
		Off: rules.Off, AgentNoSchema: rules.AgentNoSchema, AgentReadOnly: rules.AgentReadOnly}
	key := databaseKey(r)
	names := s.databases.names(key)
	if len(names) == 0 || names[0] != spaceDatabaseName {
		names = append([]string{spaceDatabaseName}, names...)
	}
	for _, name := range names {
		d := SpaceDatabase{Name: name, Tables: []DatabaseTable{}}
		db, err := s.databases.get(key, name, false)
		if err != nil {
			return out, err
		}
		if db != nil {
			if d.Tables, err = listTables(ctx, db, name); err != nil {
				return out, err
			}
			if d.Tables, err = s.visibleTables(ctx, r, d.Tables); err != nil {
				return out, err
			}
			if d.Tables == nil {
				d.Tables = []DatabaseTable{}
			}
			file := s.databases.file(key, name)
			for _, f := range []string{file, file + "-wal"} {
				if info, err := os.Stat(f); err == nil {
					d.Bytes += info.Size()
				}
			}
		}
		if isOutsider(ctx) && name != spaceDatabaseName && len(d.Tables) == 0 {
			continue // nothing in it is open to outsiders: not shown
		}
		if isOutsider(ctx) {
			d.Bytes = 0
		}
		out.Databases = append(out.Databases, d)
	}
	return out, nil
}

// manageDatabase adds a database to an owned space, or removes one with
// all its tables, for the space's owner (or someone who acts for them).
// main is always there.
func (s *Service) manageDatabase(ctx context.Context, r *repository, space, name string, remove bool) (spaceDatabasesResult, error) {
	if kind, _ := callerKind(ctx); kind != "person" {
		return spaceDatabasesResult{}, problem(403, "forbidden", "Only the space's owner adds or removes databases, in the space's settings.")
	}
	actor, owner := actorOf(ctx), s.repositoryOwner(r)
	if !r.owned || actor == "" || owner == "" || actor != owner && (s.ownedDB == nil || !s.ownedDB.actsFor(ctx, actor, owner)) {
		return spaceDatabasesResult{}, problem(403, "forbidden", "Only the space's owner adds or removes databases.")
	}
	if !databaseNamePattern.MatchString(name) || reservedDatabaseNames[name] {
		return spaceDatabasesResult{}, invalid("A database's name is 1 to 32 lower-case letters, digits and _, starting with a letter (not temp, system, memory, information_schema or pg_catalog).")
	}
	if name == spaceDatabaseName {
		return spaceDatabasesResult{}, invalid("main is the space's own database: it is always there and can't be added or removed.")
	}
	rules, err := s.databaseRules(ctx, r)
	if err != nil {
		return spaceDatabasesResult{}, err
	}
	if rules.Off && !remove {
		return spaceDatabasesResult{}, databasesOff()
	}
	key := databaseKey(r)
	m := s.databases.writeLock(key + "/" + name)
	m.Lock()
	existing := s.databases.names(key)
	exists := false
	for _, n := range existing {
		exists = exists || n == name
	}
	switch {
	case remove && !exists:
		err = missing()
	case remove:
		err = s.databases.drop(key, name)
	case exists:
		err = problem(409, "conflict", "This space already has a database named "+name+".")
	case len(existing) >= rules.maxDatabases || !slices.Contains(existing, spaceDatabaseName) && len(existing) >= rules.maxDatabases-1:
		err = problem(409, "database_limit", fmt.Sprintf("A space has at most %d databases, main included.", rules.maxDatabases))
	default:
		_, err = s.databases.get(key, name, true)
	}
	m.Unlock()
	if err != nil {
		return spaceDatabasesResult{}, err
	}
	if r.usage.setDatabases(s.databases.bytes(key)) {
		s.storageChanged(r)
	}
	return s.listSpaceDatabases(ctx, r, space)
}
