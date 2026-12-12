package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"time"
)

// Account settings (0.139.0): small choices a person makes about how the
// website looks and works, kept with their account so every browser they
// sign in from has them. The first is where their tools sit (left, right or
// bottom, their order, which icons are hidden: Slate Viewer 0.96.0). Before,
// the browser kept them, and a new browser started from the defaults.
//
// One row per person and setting: a name and a small JSON value the website
// alone reads. The service only checks the size and that it is JSON.
//
// Rows need deploy/account-settings.sql; until it is applied the routes
// answer 404 settings_unavailable and the website keeps them in the browser
// as before.
//
//	GET /api/v1/site/settings                  {"settings": {name: value, ...}}
//	PUT /api/v1/site/settings                  {"name": "toolLayout", "value": {...}}; value null forgets it

const (
	// settingsMaxValue caps one setting's JSON.
	settingsMaxValue = 16 << 10
	// settingsMaxNames is how many settings one person may keep.
	settingsMaxNames = 32
)

var settingNamePattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,39}$`)

// settingsReady reports whether the account database has the table. Asked
// once; a failed look counts as no.
func (db *accountDatabase) settingsReady(ctx context.Context) bool {
	if db == nil {
		return false
	}
	db.settingsOnce.Do(func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var n int
		err := db.db.QueryRowContext(lookup, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'metatrash_account_settings'").Scan(&n)
		db.settings = err == nil && n == 1
		if !db.settings {
			log.Printf("account settings: kept in each browser until deploy/account-settings.sql is applied")
		}
	})
	return db.settings
}

// accountSettings returns a person's settings by name.
func (db *accountDatabase) accountSettings(ctx context.Context, userID string) (map[string]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := map[string]json.RawMessage{}
	err := eachRow(ctx, db.db, func(scan func(...any) error) error {
		var name, value string
		if err := scan(&name, &value); err != nil {
			return err
		}
		if json.Valid([]byte(value)) {
			out[name] = json.RawMessage(value)
		}
		return nil
	}, "SELECT name, data FROM metatrash_account_settings WHERE user_id = ? ORDER BY name LIMIT 100", userID)
	if err != nil {
		return nil, fmt.Errorf("cannot read account settings")
	}
	return out, nil
}

// setAccountSetting keeps (or, with a nil value, forgets) one setting.
func (db *accountDatabase) setAccountSetting(ctx context.Context, userID, name string, value []byte, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if value == nil {
		if _, err := db.db.ExecContext(ctx, "DELETE FROM metatrash_account_settings WHERE user_id = ? AND name = ?", userID, name); err != nil {
			return fmt.Errorf("cannot forget account setting")
		}
		return nil
	}
	var existing string
	err := db.db.QueryRowContext(ctx, "SELECT name FROM metatrash_account_settings WHERE user_id = ? AND name = ?", userID, name).Scan(&existing)
	switch {
	case err == nil:
		if _, err := db.db.ExecContext(ctx, "UPDATE metatrash_account_settings SET data = ?, updated_at = ? WHERE user_id = ? AND name = ?", string(value), now.UnixMilli(), userID, name); err != nil {
			return fmt.Errorf("cannot keep account setting")
		}
		return nil
	case err != sql.ErrNoRows:
		return fmt.Errorf("cannot read account settings")
	}
	var count int
	if err := db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM metatrash_account_settings WHERE user_id = ?", userID).Scan(&count); err != nil {
		return fmt.Errorf("cannot read account settings")
	}
	if count >= settingsMaxNames {
		return problem(409, "too_many_settings", fmt.Sprintf("An account keeps at most %d settings.", settingsMaxNames))
	}
	if _, err := db.db.ExecContext(ctx, "INSERT INTO metatrash_account_settings (user_id, name, data, updated_at) VALUES (?, ?, ?, ?)",
		userID, name, string(value), now.UnixMilli()); err != nil {
		return fmt.Errorf("cannot keep account setting")
	}
	return nil
}

// serveAccountSettings answers /api/v1/site/settings.
func (h *httpAdapter) serveAccountSettings(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool) {
	s := h.service
	if !signedIn {
		sendError(w, problem(401, "unauthorized", "Sign in to keep settings with your account."))
		return
	}
	if !s.ownedDB.settingsReady(r.Context()) {
		sendError(w, problem(404, "settings_unavailable", "Settings are not kept with accounts on this server yet."))
		return
	}
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := s.ownedDB.accountSettings(r.Context(), user.ID)
		if err != nil {
			sendError(w, err)
			return
		}
		sendJSON(w, 200, map[string]any{"settings": settings})
	case http.MethodPut:
		var in struct {
			Name  string          `json:"name"`
			Value json.RawMessage `json:"value"`
		}
		if err := readJSONBody(w, r, settingsMaxValue+512, &in); err != nil {
			if err == errBadBody {
				err = invalid(`Send {"name": "...", "value": ...}.`)
			}
			sendError(w, err)
			return
		}
		if !settingNamePattern.MatchString(in.Name) || len(in.Value) == 0 {
			sendError(w, invalid(`Send {"name": "...", "value": ...}: a name of letters and digits, starting with a small letter.`))
			return
		}
		var value []byte
		if trimmed := bytes.TrimSpace(in.Value); !bytes.Equal(trimmed, []byte("null")) {
			var compact bytes.Buffer
			if err := json.Compact(&compact, trimmed); err != nil {
				sendError(w, invalid("The value is not JSON."))
				return
			}
			if compact.Len() > settingsMaxValue {
				sendError(w, problem(413, "too_large", fmt.Sprintf("A setting is at most %d bytes.", settingsMaxValue)))
				return
			}
			value = compact.Bytes()
		}
		if err := s.ownedDB.setAccountSetting(r.Context(), user.ID, in.Name, value, time.Now()); err != nil {
			sendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, PUT")
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
	}
}
