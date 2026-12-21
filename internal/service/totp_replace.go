package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// Replacing the authenticator app (glossed-over review item 14): someone who
// thinks their app's secret was seen, or who moves to a new phone, gets a new
// secret without a gap. Removing the app and setting it up again left the
// account without it in between, and needed the app removed first. Here the
// new secret waits in memory, sealed, while the old app keeps working; a code
// from the new app swaps it in, in one database update, and signs out the
// other sessions as removing a method does. A restart drops a replacement
// that was not finished: the old app still works and Replace starts again.

// totpReplaceLifetime is how long a new secret waits for its first code.
const totpReplaceLifetime = 15 * time.Minute

type totpReplacement struct {
	Sealed  []byte
	Expires time.Time
}

// replacementView fills view with the waiting new secret, if any.
func (h *httpAdapter) replacementView(view *totpView, user userAccount, now time.Time) error {
	a := h.service.accounts
	a.mu.Lock()
	r, ok := a.totpReplacements[user.ID]
	if ok && !now.Before(r.Expires) {
		delete(a.totpReplacements, user.ID)
		ok = false
	}
	a.mu.Unlock()
	if !ok {
		return nil
	}
	secret, err := openTOTP(a.totpKey, user.ID, r.Sealed)
	if err != nil {
		return err
	}
	q, err := encodeQR([]byte(totpURI(h.service.brandName(), user.Email, secret)))
	if err != nil {
		return err
	}
	view.Replacing, view.QR, view.Secret = true, template.HTML(q.svg()), groupedSecret(secret)
	return nil
}

// replaceTOTP handles /account/totp/replace (a new secret), .../enable (a code
// from the new app) and .../cancel.
func (h *httpAdapter) replaceTOTP(ctx context.Context, path string, fresh bool, user userAccount, code string, now time.Time) (string, error) {
	a, db := h.service.accounts, h.service.ownedDB
	if path == "/account/totp/replace/cancel" {
		a.mu.Lock()
		delete(a.totpReplacements, user.ID)
		a.mu.Unlock()
		return "totp-replace-cancelled", nil
	}
	if !fresh {
		return "", errConfirmFirst
	}
	current, ok, err := db.totp(ctx, user.ID)
	if err != nil {
		return "", err
	}
	if !ok || current.EnabledAt == 0 {
		return "", problem(409, "conflict", "There is no authenticator app to replace. Set one up instead.")
	}
	switch path {
	case "/account/totp/replace":
		secret := make([]byte, totpSecretBytes)
		if _, err := rand.Read(secret); err != nil {
			return "", err
		}
		sealed, err := sealTOTP(a.totpKey, user.ID, secret)
		if err != nil {
			return "", err
		}
		a.mu.Lock()
		if a.totpReplacements == nil {
			a.totpReplacements = map[string]totpReplacement{}
		}
		a.cleanup(now)
		if _, waiting := a.totpReplacements[user.ID]; !waiting && len(a.totpReplacements) >= 1024 {
			a.mu.Unlock()
			return "", problem(503, "busy", "Please try again shortly.")
		}
		a.totpReplacements[user.ID] = totpReplacement{Sealed: sealed, Expires: now.Add(totpReplaceLifetime)}
		a.mu.Unlock()
		return "", nil
	case "/account/totp/replace/enable":
		if err := h.service.rates.take(totpAttempts("user:" + user.ID)); err != nil {
			return "", err
		}
		a.mu.Lock()
		r, waiting := a.totpReplacements[user.ID]
		a.mu.Unlock()
		if !waiting || !now.Before(r.Expires) {
			return "", problem(409, "conflict", "The new app's setup ran out or changed in another window. Choose Replace again.")
		}
		secret, err := openTOTP(a.totpKey, user.ID, r.Sealed)
		if err != nil {
			return "", fmt.Errorf("account database unavailable")
		}
		step, match := totpMatch(secret, strings.TrimSpace(code), now, 0)
		if !match {
			return "", errTOTPCode
		}
		if err := db.replaceTOTPSecret(ctx, user.ID, current.Sealed, r.Sealed, step, now); err != nil {
			return "", err
		}
		a.mu.Lock()
		if cur, ok := a.totpReplacements[user.ID]; ok && string(cur.Sealed) == string(r.Sealed) {
			delete(a.totpReplacements, user.ID)
		}
		a.mu.Unlock()
		h.notifySignInChange(user, "replaced", "authenticator app")
		return "totp-replaced", nil
	}
	return "", missing()
}

// replaceTOTPSecret swaps an enabled app's secret for a new one, only while
// the stored secret is still old (so a second window can't swap twice), and
// counts the new app as added now. It replaces the row in one transaction
// (the service's grants allow no update of the secret itself).
func (db *accountDatabase) replaceTOTPSecret(ctx context.Context, userID string, old, sealed []byte, step int64, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unavailable := fmt.Errorf("account database unavailable")
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		return unavailable
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM metatrash_users WHERE user_id = ? FOR UPDATE", userID).Scan(&one); err != nil {
		return unavailable
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM metatrash_totp WHERE user_id = ? AND enabled_at > 0 AND secret_sealed = ?", userID, old)
	if err != nil {
		return unavailable
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return problem(409, "conflict", "The authenticator app changed in another window. Reload the page.")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO metatrash_totp (user_id, secret_sealed, created_at, enabled_at, last_used_step) VALUES (?, ?, ?, ?, ?)", userID, sealed, now.Unix(), now.Unix(), step); err != nil {
		return unavailable
	}
	if err := tx.Commit(); err != nil {
		return unavailable
	}
	return nil
}
