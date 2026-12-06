package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Setting an app's switches (0.122.0, app_abilities.go): by its person in
// Settings → Services, and by another of the person's apps that holds
// appPermissions on the space (the app_permissions tool), which changes only
// the ordinary switches. space_settings is the tool of an app holding
// spaceSettings.

// grantSpaceSwitches reads one grant space's switches as stored.
func (db *accountDatabase) grantSpaceSwitches(ctx context.Context, userID, grantID, spaceID string) (ability, error) {
	var permission string
	var stored sql.NullInt64
	err := db.db.QueryRowContext(ctx, `SELECT gs.permission, `+db.abilitiesColumn(ctx)+` FROM metatrash_oauth_grant_spaces gs JOIN metatrash_oauth_grants g ON g.grant_id = gs.grant_id WHERE gs.grant_id = ? AND gs.space_id = ? AND g.user_id = ? AND g.expires_at > ?`, grantID, spaceID, userID, time.Now().Unix()).Scan(&permission, &stored)
	if err == sql.ErrNoRows {
		return 0, problem(404, "not_found", "That app is not connected to this space.")
	}
	if err != nil {
		return 0, fmt.Errorf("cannot read app permissions")
	}
	return storedAbilities(permission, stored), nil
}

// setGrantSwitches stores a grant space's switches. The grant must be the
// person's, live and on the space; switches that write need a connection
// approved with write scope and, in someone else's space, the owner's
// read_write member permission (checkGrantChoice), as Change spaces does.
func (db *accountDatabase) setGrantSwitches(ctx context.Context, userID, grantID, spaceID string, a ability) error {
	if !idPattern.MatchString(userID) || !idPattern.MatchString(grantID) || !idPattern.MatchString(spaceID) {
		return missing()
	}
	if !db.appAbilitiesReady(ctx) {
		return problem(503, "unavailable", "App permissions can't be changed on this server yet (deploy/account-app-permissions.sql).")
	}
	if a&abAll == 0 {
		return invalid("Leave at least one permission on, or take the space away from the app under Change spaces.")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := db.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("connection storage unavailable")
	}
	defer tx.Rollback()
	permission := permissionFor(a)
	if _, err := db.checkGrantChoice(ctx, tx, userID, oauthSpaceChoice{SpaceID: spaceID, Permission: permission}); err != nil {
		return err
	}
	var scope string
	err = tx.QueryRowContext(ctx, "SELECT scope FROM metatrash_oauth_grants WHERE grant_id = ? AND user_id = ? AND expires_at > ? FOR UPDATE", grantID, userID, time.Now().Unix()).Scan(&scope)
	if err == sql.ErrNoRows {
		return problem(404, "not_found", "This connection no longer exists. It may have been revoked or expired.")
	}
	if err != nil {
		return fmt.Errorf("cannot read connection")
	}
	if permission == "read_write" && scope != scopeReadWrite {
		return problem(409, "conflict", "This app was connected read-only. To let it change anything, connect it again from the app.")
	}
	result, err := tx.ExecContext(ctx, "UPDATE metatrash_oauth_grant_spaces SET permission = ?, abilities = ? WHERE grant_id = ? AND space_id = ?", permission, int64(a&abAll), grantID, spaceID)
	if err != nil {
		return fmt.Errorf("cannot change app permissions")
	}
	if n, _ := result.RowsAffected(); n == 0 {
		var count int
		if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM metatrash_oauth_grant_spaces WHERE grant_id = ? AND space_id = ?", grantID, spaceID).Scan(&count) != nil || count == 0 {
			return problem(404, "not_found", "That app is not connected to this space.")
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE metatrash_oauth_grants SET updated_at = ? WHERE grant_id = ?", time.Now().Unix(), grantID); err != nil {
		return fmt.Errorf("cannot update connection")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot confirm the change; try again")
	}
	return nil
}

// setAppPermissions is Settings → Services: the person sets one of their
// apps' switches on one space. Turning any switch on needs a sign-in within
// the last 10 minutes, like giving an app a space; turning spaceSettings or
// appPermissions on also sends a security email.
func (h *httpAdapter) setAppPermissions(ctx context.Context, user userAccount, session, grantID, spaceID string, names []string) error {
	db := h.service.ownedDB
	if h.oauth == nil || db == nil {
		return missing()
	}
	if err := h.service.rates.take(allowance{"apps:user:" + user.ID, 30, 600}); err != nil {
		return err
	}
	a, err := parseAbilities(names)
	if err != nil {
		return err
	}
	if !idPattern.MatchString(grantID) || !idPattern.MatchString(spaceID) {
		return missing()
	}
	current, err := db.grantSpaceSwitches(ctx, user.ID, grantID, spaceID)
	if err != nil {
		return err
	}
	if a&^current != 0 {
		if fresh, _ := h.service.accounts.sessionFresh(session, time.Now()); !fresh {
			return errConfirmFirst
		}
	}
	if err := db.setGrantSwitches(ctx, user.ID, grantID, spaceID, a); err != nil {
		return err
	}
	if added := a &^ current & abPrivileged; added != 0 {
		h.sendSecurityNotice(user, "An app can now change settings in one of your spaces", h.appPrivilegeMail(ctx, user, grantID, spaceID, added, ""))
	}
	return nil
}

// appPrivilegeMail tells the person which privileged switches an app got,
// and from whom.
func (h *httpAdapter) appPrivilegeMail(ctx context.Context, user userAccount, grantID, spaceID string, added ability, by string) string {
	app, space := "An app", "one of your spaces"
	var name string
	if h.service.ownedDB.db.QueryRowContext(ctx, "SELECT client_name FROM metatrash_oauth_grants WHERE grant_id = ?", grantID).Scan(&name) == nil && name != "" {
		app = mailText(name)
	}
	var spaceName string
	if h.service.ownedDB.db.QueryRowContext(ctx, "SELECT name FROM metatrash_spaces WHERE space_id = ?", spaceID).Scan(&spaceName) == nil && spaceName != "" {
		space = "the space \"" + mailText(spaceName) + "\""
	}
	what := []string{}
	for _, n := range abilityNames {
		if added&n.a != 0 {
			what = append(what, n.what)
		}
	}
	who := "You (or someone signed in as you) gave"
	if by != "" {
		who = "Your app " + mailText(by) + " gave"
	}
	return who + " " + app + " permission to " + strings.Join(what, " and ") + " in " + space + ".\n" +
		"When: " + time.Now().UTC().Format("2 January 2006 15:04 UTC") + "\n\n" +
		"If this was you, there is nothing to do. If it was not, turn it off or revoke the app in Settings → Services at " + h.service.accounts.config.Origin + "/spaces/#settings/services and end the other devices in Settings → Security at " + h.service.accounts.config.Origin + "/spaces/#settings/security.\n"
}

// ---- MCP tools -------------------------------------------------------------

type appPermissionsArgs struct {
	Space       string   `json:"space"`
	App         string   `json:"app"`
	Permissions []string `json:"permissions"`
}

type appPermissionsItem struct {
	App         string   `json:"app"`
	Name        string   `json:"name"`
	This        bool     `json:"this,omitempty"`
	Permissions []string `json:"permissions"`
}

type appPermissionsResult struct {
	Space string               `json:"space"`
	Apps  []appPermissionsItem `json:"apps"`
	Note  string               `json:"note,omitempty"`
}

// mcpAppPermissions is the app_permissions tool on /mcp/account: {space}
// lists the person's apps on the space with their switches; {space, app,
// permissions} sets another app's ordinary switches. Needs appPermissions.
func (h *httpAdapter) mcpAppPermissions(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ctx = withAppGrant(ctx)
	identity, ok := ctx.Value(mcpIdentityKey{}).(mcpIdentity)
	if !ok || identity.oauth == nil {
		return mcpFailure(problem(401, "unauthorized", "Missing transport credentials.")), nil
	}
	raw := req.Params.Arguments
	var args appPermissionsArgs
	if len(raw) > 4096 || !validUnicodeJSON(raw) || noDuplicateKeys(raw) != nil || strictJSON(raw, &args) != nil || args.Space == "" || (args.App == "") != (args.Permissions == nil) {
		return mcpFailure(invalid("app_permissions takes space, and to change an app also app and permissions.")), nil
	}
	if err := h.service.rates.reserve(allowance{"oauth:apppermissions:" + identity.oauth.GrantID, 30, 600}); err != nil {
		return mcpFailure(err), nil
	}
	write := args.App != ""
	_, space, err := h.service.agentSpaceAccess(ctx, *identity.oauth, args.Space, identity.client, write)
	if err == nil {
		err = needAbility(ctx, abAppPermissions)
	}
	g := appGrantOf(ctx)
	if err == nil && g == nil {
		err = problem(403, "app_permission", "The public space has no app permissions.")
	}
	if err != nil {
		return mcpFailure(err), nil
	}
	db := h.service.ownedDB
	if write {
		if args.App == g.grantID {
			return mcpFailure(problem(403, "app_permission", "An app can't change its own permissions; the person who connected it can, under Settings → Services.")), nil
		}
		want, err := parseAbilities(args.Permissions)
		if err == nil && want&abPrivileged != 0 {
			err = problem(403, "app_permission", "Only a person gives an app spaceSettings or appPermissions, under Settings → Services on the website.")
		}
		var current ability
		if err == nil {
			current, err = db.grantSpaceSwitches(ctx, g.userID, args.App, g.spaceID)
		}
		if err == nil {
			// The privileged switches stay as the person set them.
			err = db.setGrantSwitches(ctx, g.userID, args.App, g.spaceID, want&abOrdinary|current&abPrivileged)
		}
		if err != nil {
			return mcpFailure(err), nil
		}
		if user, found, uerr := db.ByID(ctx, g.userID); uerr == nil && found {
			h.sendSecurityNotice(user, "One of your apps changed another app's permissions", appChangedByAppMail(h.service.accounts.config.Origin, g.app, space, current, want&abOrdinary|current&abPrivileged))
		}
	}
	result := appPermissionsResult{Space: space, Apps: []appPermissionsItem{}}
	rows, err := db.db.QueryContext(ctx, `SELECT g.grant_id, g.client_name, gs.permission, `+db.abilitiesColumn(ctx)+` FROM metatrash_oauth_grants g JOIN metatrash_oauth_grant_spaces gs ON gs.grant_id = g.grant_id WHERE g.user_id = ? AND gs.space_id = ? AND g.expires_at > ? ORDER BY g.client_name, g.grant_id LIMIT 200`, g.userID, g.spaceID, time.Now().Unix())
	if err != nil {
		return mcpFailure(fmt.Errorf("cannot list apps")), nil
	}
	defer rows.Close()
	for rows.Next() {
		var item appPermissionsItem
		var permission string
		var stored sql.NullInt64
		if err := rows.Scan(&item.App, &item.Name, &permission, &stored); err != nil {
			return mcpFailure(fmt.Errorf("cannot list apps")), nil
		}
		item.This = item.App == g.grantID
		item.Permissions = storedAbilities(permission, stored).names()
		result.Apps = append(result.Apps, item)
	}
	if !db.appAbilitiesReady(ctx) {
		result.Note = "Every app has the defaults of its read-only or read-and-write access; this server can't change them yet."
	}
	return mcpValue(result, nil)
}

func appChangedByAppMail(origin, by, space string, before, after ability) string {
	return mailText(by) + " changed what another of your apps may do in " + mailText(space) + ".\n" +
		"Before: " + strings.Join(before.names(), ", ") + "\nNow: " + strings.Join(after.names(), ", ") + "\n" +
		"When: " + time.Now().UTC().Format("2 January 2006 15:04 UTC") + "\n\n" +
		"If you did not expect this, check Settings → Services at " + origin + "/spaces/#settings/services.\n"
}

type spaceSettingsArgs struct {
	Space      string  `json:"space"`
	Visibility *string `json:"visibility"`
	Timezone   *string `json:"timezone"`
}

type spaceSettingsResult struct {
	Space      string `json:"space"`
	Visibility string `json:"visibility"`
	Timezone   string `json:"timezone"`
	Note       string `json:"note,omitempty"`
}

// mcpSpaceSettings is the space_settings tool on /mcp/account: {space} reads
// the space's sharing and time zone; visibility ("private" or "web") and
// timezone change them. Needs spaceSettings, and an app of the space's owner:
// a member's app changes locks and what visitors see through .metatrash.json
// instead. Making a space readable on the web emails the owner.
func (h *httpAdapter) mcpSpaceSettings(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ctx = withAppGrant(ctx)
	identity, ok := ctx.Value(mcpIdentityKey{}).(mcpIdentity)
	if !ok || identity.oauth == nil {
		return mcpFailure(problem(401, "unauthorized", "Missing transport credentials.")), nil
	}
	raw := req.Params.Arguments
	var args spaceSettingsArgs
	if len(raw) > 4096 || !validUnicodeJSON(raw) || noDuplicateKeys(raw) != nil || strictJSON(raw, &args) != nil || args.Space == "" {
		return mcpFailure(invalid("space_settings takes space, and optionally visibility and timezone.")), nil
	}
	write := args.Visibility != nil || args.Timezone != nil
	_, space, err := h.service.agentSpaceAccess(ctx, *identity.oauth, args.Space, identity.client, write)
	if err == nil {
		err = needAbility(ctx, abSpaceSettings)
	}
	g := appGrantOf(ctx)
	if err == nil && g == nil {
		err = problem(403, "app_permission", "The public space's settings are the server's.")
	}
	if err == nil && write && !g.owner {
		err = problem(403, "app_permission", "Only the space owner's apps change its sharing and time zone; a member's app changes locks and what visitors see in the root .metatrash.json.")
	}
	if err != nil {
		return mcpFailure(err), nil
	}
	if err := h.service.rates.reserve(allowance{"oauth:spacesettings:" + identity.oauth.GrantID, 30, 600}); err != nil {
		return mcpFailure(err), nil
	}
	db := h.service.ownedDB
	var ownerID string
	if err := db.db.QueryRowContext(ctx, "SELECT owner_user_id FROM metatrash_spaces WHERE space_id = ?", g.spaceID).Scan(&ownerID); err != nil {
		return mcpFailure(fmt.Errorf("cannot read the space")), nil
	}
	if args.Timezone != nil {
		zone := strings.TrimSpace(*args.Timezone)
		if zone != "" && !validTimezone(zone) {
			return mcpFailure(invalid(zone + " is not a time zone. Use a name such as Pacific/Auckland, or an empty string for the server's.")), nil
		}
		if err := db.setSpaceTimezone(ctx, ownerID, g.spaceID, zone); err != nil {
			return mcpFailure(err), nil
		}
		h.service.spaceZoneChanged(g.spaceID)
	}
	if args.Visibility != nil {
		v := *args.Visibility
		if v != spaceWeb && v != "private" {
			return mcpFailure(invalid(`visibility is "private" or "web".`)), nil
		}
		if err := db.setSpaceVisibility(ctx, ownerID, g.spaceID, v); err != nil {
			return mcpFailure(err), nil
		}
		if v == spaceWeb {
			if owner, found, err := db.ByID(ctx, ownerID); err == nil && found {
				h.sendSecurityNotice(owner, "A Metatrash space is now readable on the web", spaceWebByAppMail(h.service.accounts.config.Origin, g.app, space))
			}
		}
	}
	result := spaceSettingsResult{Space: space}
	var zone sql.NullString
	if err := db.db.QueryRowContext(ctx, "SELECT visibility, timezone FROM metatrash_spaces WHERE space_id = ?", g.spaceID).Scan(&result.Visibility, &zone); err != nil {
		return mcpFailure(fmt.Errorf("cannot read the space")), nil
	}
	if result.Visibility != spaceWeb {
		result.Visibility = "private"
	}
	result.Timezone = zone.String
	if result.Visibility == spaceWeb {
		result.Note = "Visitors see current files only; which tables they see and whether History is open are the root .metatrash.json's public key."
	}
	return mcpValue(result, nil)
}

func spaceWebByAppMail(origin, app, space string) string {
	return "Your app " + mailText(app) + " made " + mailText(space) + " readable on the web: anyone with the link can read its current files.\n" +
		"When: " + time.Now().UTC().Format("2 January 2006 15:04 UTC") + "\n\n" +
		"If you did not expect this, make it private in the space's settings at " + origin + "/spaces/ and check the app in Settings → Services at " + origin + "/spaces/#settings/services.\n"
}
