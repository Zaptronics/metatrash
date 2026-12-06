package service

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
)

func TestAbilityBasics(t *testing.T) {
	if storedAbilities("read_write", sql.NullInt64{}) != abOrdinary || storedAbilities("read_only", sql.NullInt64{}) != abReadOnly {
		t.Fatal("defaults")
	}
	// A stored set is narrowed by its permission.
	if storedAbilities("read_only", sql.NullInt64{Int64: int64(abAll), Valid: true}) != abReadOnly {
		t.Fatal("read_only row kept writing switches")
	}
	if effectiveAbilities(abAll, "read_only") != abReadOnly || effectiveAbilities(abAll, "") != 0 {
		t.Fatal("effective")
	}
	if permissionFor(abReadFiles|abReadTables) != "read_only" || permissionFor(abReadFiles|abChangeRows) != "read_write" {
		t.Fatal("permissionFor")
	}
	a, err := parseAbilities([]string{"readFiles", "spaceSettings"})
	if err != nil || a != abReadFiles|abSpaceSettings || strings.Join(a.names(), ",") != "readFiles,spaceSettings" {
		t.Fatalf("parse: %v %v", a, err)
	}
	if _, err := parseAbilities([]string{"admin"}); err == nil {
		t.Fatal("unknown switch accepted")
	}
	// Without a holder (people, folder actions) everything is allowed.
	ctx := context.Background()
	if needAbility(ctx, abAll) != nil {
		t.Fatal("non-app refused")
	}
	ctx = withAppGrant(ctx)
	if needAbility(ctx, abAll) != nil {
		t.Fatal("unfilled holder refused")
	}
	noteAppGrant(ctx, appGrant{abilities: abReadFiles})
	if needAbility(ctx, abReadFiles) != nil || needAbility(ctx, abWriteFiles) == nil || hasAbility(ctx, abReadTables) {
		t.Fatal("filled holder")
	}
	for op, want := range map[string]ability{"read": abReadFiles, "write": abWriteFiles, "move": abDeleteFiles, "get_schema": abReadTables, "manage_database": abManageTables, "configure": abFolderSettings} {
		if got := opAbility(op, "a.md", "", "GET"); got != want {
			t.Errorf("%s: %v", op, got)
		}
	}
	if opAbility("write", "x/.metatrash.json", "", "") != abFolderSettings || opAbility("execute_sql", "", "SELECT 1", "") != abReadTables || opAbility("execute_sql", "", "DELETE FROM t", "") != abChangeRows {
		t.Fatal("op details")
	}
	if sqlAbility("INSERT") != abChangeRows || sqlAbility("CREATE") != abManageTables || sqlAbility("DROP") != abManageTables {
		t.Fatal("sql")
	}
}

func TestAppPermissionsAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	if !w.s.ownedDB.appAbilitiesReady(ctx) {
		t.Fatal("test schema lacks the abilities column")
	}
	agent := w.connect(w.owner, map[string]string{w.ownedID: "read_write", w.joinID: "read_write"}, "")
	restAgent := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "https://metatrash.com/api/v1/account")
	apps, err := w.h.connectedApps(ctx, w.owner)
	if err != nil || len(apps) != 2 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	var mcpGrant, restGrant string
	for _, a := range apps {
		if a.Kind == "REST" {
			restGrant = a.ID
		} else {
			mcpGrant = a.ID
		}
	}
	session := w.freshSession(w.owner)
	csrf := siteToken(t, w, session)
	set := func(cookie *http.Cookie, token, grant, space string, names ...string) *testResponse {
		res := siteCall(w, "POST", "/api/v1/site/account/services/apps/"+grant+"/permissions", mustJSON(map[string]any{"space": space, "permissions": names}), cookie, token)
		return &testResponse{res.Code, res.Body.String()}
	}

	// Apps connected before keep what they had: every ordinary switch.
	spaces := w.tool(agent, "spaces", map[string]any{}, "")["spaces"].([]any)
	found := false
	for _, s := range spaces {
		m := s.(map[string]any)
		if m["id"] == w.ownedID {
			found = true
			if len(m["permissions"].([]any)) != 7 {
				t.Fatalf("default switches: %v", m)
			}
		}
	}
	if !found {
		t.Fatal("owned space not listed")
	}
	services := siteCall(w, "GET", "/api/v1/site/account/services", "", session, "").Body.String()
	if !strings.Contains(services, `"appPermissions":true`) || !strings.Contains(services, `"allowed":["readFiles"`) {
		t.Fatalf("services: %s", services)
	}

	// Seed a table as the owner.
	site := "/api/v1/site/spaces/" + w.ownedName
	for _, q := range []string{"CREATE TABLE notes (body TEXT)", "INSERT INTO notes VALUES ('a')"} {
		if res := siteCall(w, "POST", site+"/sql", mustJSON(map[string]any{"sql": q}), session, csrf); res.Code != 200 {
			t.Fatalf("%s: %d %s", q, res.Code, res.Body)
		}
	}

	// Narrow the MCP app: read files, read tables, change rows.
	if res := set(session, csrf, mcpGrant, w.ownedID, "readFiles", "readTables", "changeRows"); res.code != 200 {
		t.Fatalf("set: %d %s", res.code, res.body)
	}
	state := w.tool(agent, "list", map[string]any{"space": w.ownedName}, "")["state"]
	w.tool(agent, "write", map[string]any{"space": w.ownedName, "path": "x.md", "text": "x", "ifInState": state}, "app_permission")
	w.tool(agent, "execute_sql", map[string]any{"space": w.ownedName, "sql": "INSERT INTO notes VALUES ('b')"}, "")
	w.tool(agent, "execute_sql", map[string]any{"space": w.ownedName, "sql": "CREATE TABLE more (x TEXT)"}, "app_permission")
	// Other spaces are untouched.
	joinState := w.tool(agent, "list", map[string]any{"space": w.joinName}, "")["state"]
	w.tool(agent, "write", map[string]any{"space": w.joinName, "path": "x.md", "text": "x", "ifInState": joinState}, "")

	// Widening needs a recent sign-in; narrowing doesn't. Bad input refused.
	stale := w.session(w.owner)
	staleCSRF := siteToken(t, w, stale)
	if res := set(stale, staleCSRF, mcpGrant, w.ownedID, "readFiles", "writeFiles"); res.code != 403 || !strings.Contains(res.body, "step_up_needed") {
		t.Fatalf("widen without recent sign-in: %d %s", res.code, res.body)
	}
	if res := set(stale, staleCSRF, mcpGrant, w.ownedID, "readFiles"); res.code != 200 {
		t.Fatalf("narrow: %d %s", res.code, res.body)
	}
	if res := set(session, csrf, mcpGrant, w.ownedID, "root"); res.code != 400 {
		t.Fatalf("unknown switch: %d", res.code)
	}
	if res := set(session, csrf, mcpGrant, w.ownedID); res.code != 400 {
		t.Fatalf("no switches: %d", res.code)
	}
	other := w.freshSession(w.member)
	if res := set(other, siteToken(t, w, other), mcpGrant, w.ownedID, "readFiles"); res.code != 404 {
		t.Fatalf("another account changed the app: %d", res.code)
	}

	// Folder settings: the ordinary keys need folderSettings; locks and
	// what visitors see need spaceSettings.
	if res := set(session, csrf, mcpGrant, w.ownedID, "readFiles", "folderSettings"); res.code != 200 {
		t.Fatalf("set: %d %s", res.code, res.body)
	}
	root := w.tool(agent, "read", map[string]any{"space": w.ownedName, "path": folderConfigName}, "")
	text := root["file"].(map[string]any)["text"].(string)
	withPublic := strings.Replace(text, "{", `{"public": {"history": true},`, 1)
	w.tool(agent, "write", map[string]any{"space": w.ownedName, "path": folderConfigName, "text": withPublic, "ifInState": root["state"]}, "locked_setting")
	w.tool(agent, "space_settings", map[string]any{"space": w.ownedName}, "app_permission")
	if res := set(session, csrf, mcpGrant, w.ownedID, "readFiles", "folderSettings", "spaceSettings", "appPermissions"); res.code != 200 {
		t.Fatalf("set privileged: %d %s", res.code, res.body)
	}
	w.tool(agent, "write", map[string]any{"space": w.ownedName, "path": folderConfigName, "text": withPublic, "ifInState": root["state"]}, "")

	// space_settings: the owner's app changes the time zone and sharing.
	got := w.tool(agent, "space_settings", map[string]any{"space": w.ownedName, "timezone": "Pacific/Auckland"}, "")
	if got["timezone"] != "Pacific/Auckland" || got["visibility"] != "private" {
		t.Fatalf("space settings: %v", got)
	}
	w.tool(agent, "space_settings", map[string]any{"space": w.ownedName, "timezone": "Mars/Base"}, "invalid_request")
	if got := w.tool(agent, "space_settings", map[string]any{"space": w.ownedName, "visibility": "web"}, ""); got["visibility"] != "web" {
		t.Fatalf("share: %v", got)
	}
	w.tool(agent, "space_settings", map[string]any{"space": w.ownedName, "visibility": "private"}, "")
	// In a space the person only belongs to, the switch can't change sharing.
	if res := set(session, csrf, mcpGrant, w.joinID, "readFiles", "spaceSettings"); res.code != 200 {
		t.Fatalf("set member space: %d %s", res.code, res.body)
	}
	w.tool(agent, "space_settings", map[string]any{"space": w.joinName, "timezone": "UTC"}, "app_permission")
	w.tool(agent, "space_settings", map[string]any{"space": w.joinName}, "")

	// app_permissions: another app's ordinary switches only.
	list := w.tool(agent, "app_permissions", map[string]any{"space": w.ownedName}, "")["apps"].([]any)
	if len(list) != 2 {
		t.Fatalf("apps on the space: %v", list)
	}
	w.tool(agent, "app_permissions", map[string]any{"space": w.ownedName, "app": mcpGrant, "permissions": []string{"readFiles", "writeFiles"}}, "app_permission")
	w.tool(agent, "app_permissions", map[string]any{"space": w.ownedName, "app": restGrant, "permissions": []string{"readFiles", "spaceSettings"}}, "app_permission")
	w.tool(agent, "app_permissions", map[string]any{"space": w.ownedName, "app": restGrant, "permissions": []string{"readFiles", "changeRows"}}, "")
	if res := w.rest(restAgent, "PUT", "/api/v1/account/spaces/"+w.ownedID+"/file?path=r.md", mustJSON(map[string]any{"text": "x", "ifInState": state})); res.Code != 403 || !strings.Contains(res.Body.String(), "app_permission") {
		t.Fatalf("REST app wrote without writeFiles: %d %s", res.Code, res.Body)
	}
	if res := w.rest(restAgent, "GET", "/api/v1/account/spaces/"+w.ownedID+"/file?path=AGENTS.md", ""); res.Code != 200 {
		t.Fatalf("REST app read: %d", res.Code)
	}
	// An app without appPermissions can't use the tool.
	if res := set(session, csrf, mcpGrant, w.ownedID, "readFiles"); res.code != 200 {
		t.Fatalf("narrow: %d", res.code)
	}
	w.tool(agent, "app_permissions", map[string]any{"space": w.ownedName}, "app_permission")

	// Change spaces keeps the switches while the access stays.
	if res := set(session, csrf, mcpGrant, w.ownedID, "readFiles", "changeRows"); res.code != 200 {
		t.Fatalf("set: %d", res.code)
	}
	b := mustJSON(map[string]any{"spaces": map[string]string{w.ownedID: "read_write"}})
	if res := siteCall(w, "POST", "/api/v1/site/account/services/apps/"+mcpGrant+"/spaces", b, session, csrf); res.Code != 200 {
		t.Fatalf("change spaces: %d %s", res.Code, res.Body)
	}
	w.tool(agent, "write", map[string]any{"space": w.ownedName, "path": "y.md", "text": "y", "ifInState": w.tool(agent, "list", map[string]any{"space": w.ownedName}, "")["state"]}, "app_permission")
	// Connecting the app again keeps the narrowed switches.
	agent = w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	w.tool(agent, "write", map[string]any{"space": w.ownedName, "path": "z.md", "text": "z", "ifInState": w.tool(agent, "list", map[string]any{"space": w.ownedName}, "")["state"]}, "app_permission")
}

type testResponse struct {
	code int
	body string
}
