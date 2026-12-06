package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Public access (0.121.0, security sweep S-02/S-03). Someone who reads a space
// only because it is shared on the web (an "outsider": not its owner, not a
// member), and everyone in a spaces.json public space, sees what the space
// root's .metatrash.json "public" key allows beyond the current files:
//
//	"public": {"history": true, "tables": {"visits": "read", "sales.orders": "write"}}
//
//   - history: true lets outsiders read History and older versions of files.
//     Without it they get 403, and list answers "history": false so the site
//     app leaves the History buttons out.
//   - tables: each table's level for outsiders, by name for main and
//     database.table for the others: "hidden" (the default for any table
//     not named: outsiders can't see it exists), "read", or "write". Writing
//     still needs signing in and write access to the space (only the public
//     space gives that to outsiders), and outsiders never change a table's
//     columns, create or drop tables, or lock them.
//
// Members and the owner are not affected. Only a person sets or changes the
// key (locks.go), and only on the space root. The public space's nightly
// reset copies the key from its source with the rest of the settings.

type publicConfig struct {
	History *bool             `json:"history,omitempty"`
	Tables  map[string]string `json:"tables,omitempty"`
}

const (
	tableHidden     = "hidden"
	tableRead       = "read"
	tableWrite      = "write"
	maxPublicTables = 500
)

func (p *publicConfig) check() error {
	if len(p.Tables) > maxPublicTables {
		return folderConfigError(fmt.Sprintf("public tables names at most %d tables.", maxPublicTables))
	}
	for name, level := range p.Tables {
		if level != tableHidden && level != tableRead && level != tableWrite {
			return folderConfigError(fmt.Sprintf("public tables: %q is \"hidden\", \"read\" or \"write\", not %q.", name, level))
		}
		db, table, qualified := strings.Cut(name, ".")
		if !qualified {
			db, table = spaceDatabaseName, name
		}
		if !databaseNamePattern.MatchString(db) || table == "" || len(table) > 128 || strings.ContainsAny(table, ".\x00\r\n") || hiddenTable(table) {
			return folderConfigError(fmt.Sprintf("public tables: %q is a table's name (main's), or database.table.", name))
		}
	}
	return nil
}

// historyOpen: outsiders may read History.
func (p publicConfig) historyOpen() bool { return p.History != nil && *p.History }

// table is a table's level for outsiders.
func (p publicConfig) table(database, table string) string {
	if database == "" {
		database = spaceDatabaseName
	}
	for name, level := range p.Tables {
		db, t, qualified := strings.Cut(name, ".")
		if !qualified {
			db, t = spaceDatabaseName, name
		}
		if db == database && strings.EqualFold(t, table) {
			return level
		}
	}
	return tableHidden
}

// accessNote records, for one site request, whether the caller reads the
// space as an outsider. siteSpaceLevel fills it in.
type accessNote struct{ outsider bool }

type accessNoteKey struct{}

func withAccessNote(ctx context.Context) context.Context {
	return context.WithValue(ctx, accessNoteKey{}, &accessNote{})
}

func noteOutsider(ctx context.Context) {
	if n, ok := ctx.Value(accessNoteKey{}).(*accessNote); ok {
		n.outsider = true
	}
}

// isOutsider: the request reads the space only because it is shared on the
// web, or it is the public space.
func isOutsider(ctx context.Context) bool {
	n, ok := ctx.Value(accessNoteKey{}).(*accessNote)
	return ok && n.outsider
}

// publicSettings is the space root's "public" key at head.
func (s *Service) publicSettings(ctx context.Context, r *repository) (publicConfig, error) {
	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return publicConfig{}, err
	}
	return r.publicSettingsIn(ctx, files)
}

func (r *repository) publicSettingsIn(ctx context.Context, files map[string]record) (publicConfig, error) {
	f, ok := files[folderConfigName]
	if !ok {
		return publicConfig{}, nil
	}
	c, err := r.cachedConfig(ctx, f.Blob)
	if err != nil || c.Public == nil {
		// A root settings file that doesn't read opens nothing.
		return publicConfig{}, nil
	}
	return *c.Public, nil
}

// visibleTables drops the tables an outsider may not see.
func (s *Service) visibleTables(ctx context.Context, r *repository, tables []DatabaseTable) ([]DatabaseTable, error) {
	if !isOutsider(ctx) || len(tables) == 0 {
		return tables, nil
	}
	p, err := s.publicSettings(ctx, r)
	if err != nil {
		return nil, err
	}
	out := tables[:0:0]
	for _, t := range tables {
		if p.table(t.Database, t.Name) != tableHidden {
			out = append(out, t)
		}
	}
	return out, nil
}

// checkOutsiderWrite refuses an outsider's change unless it only changes
// rows of a "write" table, reading only tables they may see.
func (s *Service) checkOutsiderWrite(ctx context.Context, r *repository, db *sql.DB, database string, stmt sqlStatement) error {
	if !isOutsider(ctx) {
		return nil
	}
	if stmt.verb != "INSERT" && stmt.verb != "UPDATE" && stmt.verb != "DELETE" && stmt.verb != "REPLACE" {
		return problem(403, "forbidden", "SQL: only the space's members create, change or drop tables; you can add and change rows of the tables open to everyone.")
	}
	p, err := s.publicSettings(ctx, r)
	if err != nil {
		return err
	}
	tables, err := listTables(ctx, db, database)
	if err != nil {
		return err
	}
	known := map[string]string{}
	for _, t := range tables {
		known[strings.ToLower(t.Name)] = p.table(database, t.Name)
	}
	noSuch := problem(400, "sql_error", "SQL: no such table.")
	// The table changed is the first table named after the statement's verb
	// (outside a WITH's parentheses); every table named anywhere must be one
	// the outsider may see.
	target, afterVerb := "", false
	for _, t := range sqlTokens(stmt.text) {
		if t.depth == 0 && (t.word == "INSERT" || t.word == "UPDATE" || t.word == "DELETE" || t.word == "REPLACE") {
			afterVerb = true
		}
		if t.ident == "" {
			continue
		}
		name := strings.ToLower(t.ident)
		if strings.HasPrefix(name, "pragma_") {
			return noSuch
		}
		level, ok := known[name]
		if !ok {
			continue
		}
		if level == tableHidden {
			return noSuch
		}
		if afterVerb && target == "" {
			target = level
		}
	}
	if target != tableWrite {
		return problem(403, "forbidden", "SQL: this table is open to everyone for reading only.")
	}
	return nil
}

// publishingTable is one table in the publishing summary.
type publishingTable struct {
	Database string `json:"database"`
	Name     string `json:"name"`
	Rows     int64  `json:"rows"`
	Public   string `json:"public"`
}

// PublishingSummary answers GET .../publishing (0.121.0): what sharing the
// space on the web shows, for its owner's "Share on the web" window.
type PublishingSummary struct {
	Space        string            `json:"space"`
	State        string            `json:"state"`
	Files        int               `json:"files"`
	VirtualFiles int               `json:"virtualFiles"`
	Commits      int               `json:"commits"`
	Since        string            `json:"since,omitempty"`
	History      bool              `json:"history"`
	Databases    []string          `json:"databases"`
	Tables       []publishingTable `json:"tables"`
}

// ownerOnly refuses anyone but the space's owner (or someone acting for
// them), as a person.
func (s *Service) ownerOnly(ctx context.Context, r *repository) error {
	if kind, _ := callerKind(ctx); kind != "person" {
		return problem(403, "forbidden", "Only the space's owner decides what is shared on the web.")
	}
	actor, owner := actorOf(ctx), s.repositoryOwner(r)
	if !r.owned || actor == "" || owner == "" || actor != owner && (s.ownedDB == nil || !s.ownedDB.actsFor(ctx, actor, owner)) {
		return problem(403, "forbidden", "Only the space's owner decides what is shared on the web.")
	}
	return nil
}

func (s *Service) publishingSummary(ctx context.Context, r *repository, space string) (PublishingSummary, error) {
	if err := s.ownerOnly(ctx, r); err != nil {
		return PublishingSummary{}, err
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return PublishingSummary{}, err
	}
	p, err := r.publicSettingsIn(ctx, files)
	if err != nil {
		return PublishingSummary{}, err
	}
	out := PublishingSummary{Space: space, State: state, History: p.historyOpen(), Databases: []string{}, Tables: []publishingTable{}}
	for path, f := range files {
		if strings.HasSuffix(path, "/"+folderConfigName) || path == folderConfigName {
			continue
		}
		out.Files++
		if f.Virtual != nil {
			out.VirtualFiles++
		}
	}
	if b, err := git(ctx, r.path, "", nil, "rev-list", "--count", "HEAD"); err == nil {
		fmt.Sscan(strings.TrimSpace(string(b)), &out.Commits)
	}
	if b, err := git(ctx, r.path, "", nil, "log", "--reverse", "--format=%cI", "--max-parents=0", "HEAD"); err == nil {
		if first, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n"); first != "" {
			out.Since = first
		}
	}
	dbs, err := s.listSpaceDatabases(ctx, r, space)
	if err != nil {
		return PublishingSummary{}, err
	}
	key := databaseKey(r)
	for _, d := range dbs.Databases {
		out.Databases = append(out.Databases, d.Name)
		db, err := s.databases.get(key, d.Name, false)
		if err != nil || db == nil {
			continue
		}
		for _, t := range d.Tables {
			item := publishingTable{Database: d.Name, Name: t.Name, Public: p.table(d.Name, t.Name)}
			count, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = db.QueryRowContext(count, `SELECT count(*) FROM `+sqlIdent(t.Name)).Scan(&item.Rows)
			cancel()
			out.Tables = append(out.Tables, item)
		}
	}
	return out, nil
}

// setPublishing writes the space root's "public" key, as the owner, keeping
// the file's other keys in order.
func (s *Service) setPublishing(ctx context.Context, r *repository, space, ifInState string, p publicConfig) (PublishingSummary, error) {
	if err := s.ownerOnly(ctx, r); err != nil {
		return PublishingSummary{}, err
	}
	if err := p.check(); err != nil {
		return PublishingSummary{}, err
	}
	for name, level := range p.Tables {
		if level == tableHidden {
			delete(p.Tables, name) // hidden is the default
		}
	}
	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return PublishingSummary{}, err
	}
	text, err := r.configText(ctx, files, "")
	if err != nil {
		return PublishingSummary{}, err
	}
	keys, values, err := orderedConfig(text)
	if err != nil {
		return PublishingSummary{}, folderConfigError("the space root's settings don't read; fix them in Folder Properties first.")
	}
	empty := p.History == nil && len(p.Tables) == 0
	if _, ok := values["public"]; !ok && !empty {
		keys = append(keys, "public")
	}
	if empty {
		delete(values, "public")
	} else {
		values["public"], _ = json.Marshal(p)
	}
	var b bytes.Buffer
	b.WriteString("{")
	first := true
	for _, k := range keys {
		v, ok := values[k]
		if !ok {
			continue
		}
		if !first {
			b.WriteString(",")
		}
		first = false
		name, _ := json.Marshal(k)
		b.Write(name)
		b.WriteString(":")
		b.Write(v)
	}
	b.WriteString("}")
	var out bytes.Buffer
	if err := json.Indent(&out, b.Bytes(), "", "  "); err != nil {
		return PublishingSummary{}, err
	}
	out.WriteString("\n")
	if out.String() != text {
		updated := out.String()
		if _, err := s.dispatchRepository(ctx, r, space, "write", Input{Path: folderConfigName, Text: &updated, IfInState: ifInState}); err != nil {
			return PublishingSummary{}, err
		}
	}
	return s.publishingSummary(ctx, r, space)
}

// servePublishing answers GET and POST .../publishing for the space's owner.
func (h *httpAdapter) servePublishing(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	if r.Method == http.MethodGet {
		value, err := h.service.publishingSummary(r.Context(), repo, space)
		if err != nil {
			sendError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		sendJSON(w, 200, value)
		return
	}
	var in struct {
		IfInState string            `json:"ifInState"`
		History   *bool             `json:"history"`
		Tables    map[string]string `json:"tables"`
	}
	if err := readJSONBody(w, r, 64<<10, &in); err != nil || in.IfInState == "" {
		sendError(w, invalid(`Send {"ifInState": "...", "history": true or false, "tables": {"visits": "read"}}.`))
		return
	}
	value, err := h.service.setPublishing(r.Context(), repo, space, in.IfInState, publicConfig{History: in.History, Tables: in.Tables})
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, value)
}

// historyRefused is the answer to an outsider asking for History when the
// space keeps it to its members.
func historyRefused() *Error {
	return problem(403, "history_hidden", "This space shares its current files on the web, not their history.")
}
