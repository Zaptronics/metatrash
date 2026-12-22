package service

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"
)

// App permissions (0.122.0). Each connected app (an OAuth grant) has, on each
// space it may use, a set of switches saying what it may do there. They
// narrow the grant's read_only / read_write consent; they never widen it.
//
//   - readFiles: read, list, search, History, export, links, activity.
//   - writeFiles: write, edit, append, upload, templates, forms, conversion,
//     GitHub pull and push.
//   - deleteFiles: delete, delete folders, move and rename.
//   - readTables: reading databases and data sources (SELECT, schema, query).
//   - changeRows: INSERT, UPDATE, DELETE, REPLACE.
//   - manageTables: create, change or drop tables, add or remove databases,
//     lock tables.
//   - folderSettings: .mt.json keys other than the ones below, a
//     virtual file's source (configure), re-running folder actions.
//   - spaceSettings (privileged): locks (locked, deleteLock), what visitors
//     see (public), and, for an app of the space's owner, sharing on the web
//     and the time zone (space_settings tool).
//   - appPermissions (highest): change this person's OTHER apps' switches
//     on the space, up to the ordinary ones (never spaceSettings or
//     appPermissions, never its own).
//
// The column metatrash_oauth_grant_spaces.abilities holds the switches; NULL
// means the defaults of its permission, so apps connected before 0.122.0 keep
// exactly what they had: read_only = readFiles + readTables, read_write =
// every ordinary switch. Only a person, on the website after a fresh sign-in,
// turns on spaceSettings or appPermissions.
type ability uint16

const (
	abReadFiles ability = 1 << iota
	abWriteFiles
	abDeleteFiles
	abReadTables
	abChangeRows
	abManageTables
	abFolderSettings
	abSpaceSettings
	abAppPermissions
)

const (
	abReadOnly   = abReadFiles | abReadTables
	abOrdinary   = abReadFiles | abWriteFiles | abDeleteFiles | abReadTables | abChangeRows | abManageTables | abFolderSettings
	abPrivileged = abSpaceSettings | abAppPermissions
	abAll        = abOrdinary | abPrivileged
	abWriting    = abAll &^ abReadOnly
)

var abilityNames = []struct {
	a    ability
	name string
	what string // for refusals: "This app may not <what> in this space."
}{
	{abReadFiles, "readFiles", "read files"},
	{abWriteFiles, "writeFiles", "write or change files"},
	{abDeleteFiles, "deleteFiles", "delete, move or rename files"},
	{abReadTables, "readTables", "read database tables"},
	{abChangeRows, "changeRows", "add, change or delete table rows"},
	{abManageTables, "manageTables", "create, change or drop tables and databases"},
	{abFolderSettings, "folderSettings", "change folder settings"},
	{abSpaceSettings, "spaceSettings", "change the space's settings (locks, sharing, what visitors see, time zone)"},
	{abAppPermissions, "appPermissions", "change app permissions"},
}

// names lists the switches that are on, in their fixed order.
func (a ability) names() []string {
	out := []string{}
	for _, n := range abilityNames {
		if a&n.a != 0 {
			out = append(out, n.name)
		}
	}
	return out
}

// parseAbilities reads switch names; unknown names are refused.
func parseAbilities(names []string) (ability, error) {
	var a ability
	for _, name := range names {
		found := false
		for _, n := range abilityNames {
			if n.name == name {
				a |= n.a
				found = true
			}
		}
		if !found {
			return 0, invalid(fmt.Sprintf("Unknown app permission %q; use %s.", name, strings.Join(abAll.names(), ", ")))
		}
	}
	return a, nil
}

// storedAbilities is a grant space's switches: the column when set, else the
// defaults of its permission.
func storedAbilities(permission string, column sql.NullInt64) ability {
	if column.Valid {
		a := ability(column.Int64) & abAll
		if permission != "read_write" {
			a &= abReadOnly
		}
		return a
	}
	if permission == "read_write" {
		return abOrdinary
	}
	if permission == "read_only" {
		return abReadOnly
	}
	return 0
}

// permissionFor is the permission column kept beside explicit switches.
func permissionFor(a ability) string {
	if a&abWriting != 0 {
		return "read_write"
	}
	return "read_only"
}

// effectiveAbilities narrows the grant's switches by the access the person
// has now (effectiveAccess: membership, the owner's member permission, the
// token scope).
func effectiveAbilities(stored ability, access string) ability {
	switch access {
	case "read_write":
		return stored
	case "read_only":
		return stored & abReadOnly
	}
	return 0
}

// appGrant is what the access check learned about the app making a request;
// the request's context carries a pointer to it (abilityHolder) so that checks
// deep in an operation (SQL, settings) can ask.
type appGrant struct {
	set       bool
	abilities ability
	grantID   string
	userID    string
	spaceID   string
	owner     bool // the connecting person owns (or acts for the owner of) the space
	app       string
}

type abilityKey struct{}

// withAppGrant gives one app operation (a tool call, a REST request) a fresh
// holder for the access check to fill. Requests without one (people, folder
// actions, the website) are not apps.
func withAppGrant(ctx context.Context) context.Context {
	return context.WithValue(ctx, abilityKey{}, &appGrant{})
}

func appGrantOf(ctx context.Context) *appGrant {
	g, _ := ctx.Value(abilityKey{}).(*appGrant)
	if g == nil || !g.set {
		return nil
	}
	return g
}

// noteAppGrant records the access check's answer in the request's holder.
func noteAppGrant(ctx context.Context, g appGrant) {
	if h, ok := ctx.Value(abilityKey{}).(*appGrant); ok {
		g.set = true
		*h = g
	}
}

// hasAbility reports whether the request may do a: always for a request that
// is not an app's.
func hasAbility(ctx context.Context, a ability) bool {
	g := appGrantOf(ctx)
	return g == nil || g.abilities&a == a
}

// needAbility refuses an app's request that lacks any of a.
func needAbility(ctx context.Context, a ability) error {
	g := appGrantOf(ctx)
	if g == nil {
		return nil
	}
	missing := a &^ g.abilities
	if missing == 0 {
		return nil
	}
	what := []string{}
	for _, n := range abilityNames {
		if missing&n.a != 0 {
			what = append(what, n.what)
		}
	}
	return problem(403, "app_permission", fmt.Sprintf("This app may not %s in this space. The person who connected it can change that under Settings → Services on the website.", strings.Join(what, " or ")))
}

// opAbility is the switch an operation needs before it starts. SQL and
// settings are checked again, more finely, where the change is known
// (writeSQL, checkLocks).
func opAbility(op, path, sqlText, method string) ability {
	switch op {
	case "read", "list", "history", "links", "find", "tags", "graph", "vaultReport", "properties", "search", "export", "exportNote", "activity", "pending", "notices", "acknowledgements", "submissions", "submit", "email", "recent", "deleted", "usage", "times":
		return abReadFiles
	case "write", "edit", "append":
		if isFolderConfig(path) {
			return abFolderSettings
		}
		return abWriteFiles
	case "upload", "fromTemplate", "today", "import", "convert", "convertStatus", "reconvert", "restore", "pull", "push", "reviews":
		return abWriteFiles
	case "move", "delete", "deleteFolder":
		return abDeleteFiles
	case "list_data_sources", "get_schema", "query", "list_databases":
		return abReadTables
	case "execute_sql":
		if sqlNeedsWrite(sqlText) {
			return abChangeRows // DDL needs manageTables too (writeSQL)
		}
		return abReadTables
	case "table_lock", "manage_database":
		return abManageTables
	case "configure", "rerun", "failedRuns":
		return abFolderSettings
	case "wipeHistory":
		if method == "POST" {
			return abSpaceSettings
		}
		return abReadFiles
	case "publishing":
		if method == "POST" {
			return abSpaceSettings
		}
		return abReadTables
	}
	return 0
}

// sqlAbility is the switch a write statement needs.
func sqlAbility(verb string) ability {
	switch verb {
	case "INSERT", "UPDATE", "DELETE", "REPLACE":
		return abChangeRows
	}
	return abManageTables
}

// privilegedKeys are the .mt.json keys only spaceSettings changes
// (people always can, see locks.go).
var privilegedKeys = map[string]bool{"locked": true, "deleteLock": true, "public": true}

// appAbilitiesReady reports whether the account database has the abilities
// column (deploy/account-app-permissions.sql). Without it every app keeps
// the defaults of its read_only / read_write permission, as before 0.122.0,
// and the switches can't be changed. Asked once; a failed look counts as no.
func (db *accountDatabase) appAbilitiesReady(ctx context.Context) bool {
	if db == nil {
		return false
	}
	db.appAbilitiesOnce.Do(func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var n int
		err := db.db.QueryRowContext(lookup, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'metatrash_oauth_grant_spaces' AND column_name = 'abilities'").Scan(&n)
		db.appAbilities = err == nil && n == 1
		if !db.appAbilities {
			log.Printf("apps: app permission switches are off until deploy/account-app-permissions.sql is applied")
		}
	})
	return db.appAbilities
}

// abilitiesColumn is the column to select: NULL (the defaults) until the
// database has it.
func (db *accountDatabase) abilitiesColumn(ctx context.Context) string {
	if db.appAbilitiesReady(ctx) {
		return "gs.abilities"
	}
	return "NULL"
}

// grantSwitches is a grant space's row as stored, for keeping its switches
// across a change of its access (Change spaces, connecting again).
type grantSwitches struct {
	permission string
	stored     sql.NullInt64
}

// keptFor is what the switches become when the access changes to
// permission: kept while it stays, narrowed to reading when it drops to
// read_only, and back to the defaults (NULL) when it rises to read_write.
func (g grantSwitches) keptFor(permission string) sql.NullInt64 {
	if !g.stored.Valid {
		return sql.NullInt64{}
	}
	switch {
	case permission == g.permission:
		return g.stored
	case permission == "read_only":
		return sql.NullInt64{Int64: int64(ability(g.stored.Int64) & abReadOnly), Valid: true}
	}
	return sql.NullInt64{}
}

// grantSwitchesKept reads a grant's explicit switches before its spaces are
// written again. Nothing until the database has the column.
func (db *accountDatabase) grantSwitchesKept(ctx context.Context, tx *sql.Tx, grantID string) (map[string]grantSwitches, error) {
	if !db.appAbilitiesReady(ctx) {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT space_id, permission, abilities FROM metatrash_oauth_grant_spaces WHERE grant_id = ? AND abilities IS NOT NULL", grantID)
	if err != nil {
		return nil, fmt.Errorf("cannot read connection spaces")
	}
	defer rows.Close()
	out := map[string]grantSwitches{}
	for rows.Next() {
		var id string
		var g grantSwitches
		if err := rows.Scan(&id, &g.permission, &g.stored); err != nil {
			return nil, fmt.Errorf("cannot read connection spaces")
		}
		out[id] = g
	}
	return out, rows.Err()
}
