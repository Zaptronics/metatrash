package service

import (
	"context"
	"crypto/cipher"
	"fmt"
	"log"
	"time"
)

// Changing the server's authenticator-app key (totpKeyFile) without breaking
// everyone's app (glossed-over review item 14). Before, a new key file made
// every stored secret unreadable, so every authenticator app stopped working.
//
// To change it: write the new key to a new file, point totpKeyFile at it and
// list the old file under totpOldKeyFiles, then restart. At start the
// service re-seals every secret it can open with an old key under the new
// one and writes `totp-keys resealed=N unreadable=M` to the journal. Once a
// start shows resealed=0 unreadable=0, remove totpOldKeyFiles and delete the
// old file.

// resealTOTPSecrets re-seals, under a.totpKey, each stored secret that opens
// only with one of old. It returns how many were re-sealed and how many open
// with no key at all.
func (a *accounts) resealTOTPSecrets(ctx context.Context, db *accountDatabase, old []cipher.AEAD) (resealed, unreadable int, err error) {
	if a.totpKey == nil {
		return 0, 0, nil
	}
	rows, err := db.allTOTP(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range rows {
		if _, err := openTOTP(a.totpKey, r.UserID, r.Sealed); err == nil {
			continue
		}
		var secret []byte
		for _, key := range old {
			if s, err := openTOTP(key, r.UserID, r.Sealed); err == nil {
				secret = s
				break
			}
		}
		if secret == nil {
			unreadable++
			continue
		}
		sealed, err := sealTOTP(a.totpKey, r.UserID, secret)
		if err != nil {
			return resealed, unreadable, err
		}
		if err := db.resealTOTP(ctx, r, sealed); err != nil {
			return resealed, unreadable, err
		}
		resealed++
	}
	return resealed, unreadable, nil
}

func (db *accountDatabase) allTOTP(ctx context.Context) ([]totpRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rows, err := db.db.QueryContext(ctx, "SELECT user_id, secret_sealed, created_at, enabled_at, last_used_step FROM metatrash_totp")
	if err != nil {
		return nil, fmt.Errorf("account database unavailable")
	}
	defer rows.Close()
	var out []totpRecord
	for rows.Next() {
		var r totpRecord
		if err := rows.Scan(&r.UserID, &r.Sealed, &r.CreatedAt, &r.EnabledAt, &r.LastUsedStep); err != nil {
			return nil, fmt.Errorf("account database unavailable")
		}
		out = append(out, r)
	}
	if rows.Err() != nil {
		return nil, fmt.Errorf("account database unavailable")
	}
	return out, nil
}

// resealTOTP replaces one row's sealed secret, keeping its dates and last
// step, while the row is still as read (the service's grants allow no
// update of the secret itself, so the row is replaced in one transaction).
func (db *accountDatabase) resealTOTP(ctx context.Context, r totpRecord, sealed []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unavailable := fmt.Errorf("account database unavailable")
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		return unavailable
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM metatrash_users WHERE user_id = ? FOR UPDATE", r.UserID).Scan(&one); err != nil {
		return unavailable
	}
	var step int64
	if err := tx.QueryRowContext(ctx, "SELECT last_used_step FROM metatrash_totp WHERE user_id = ? AND secret_sealed = ?", r.UserID, r.Sealed).Scan(&step); err != nil {
		return nil // changed since it was read: nothing to do
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM metatrash_totp WHERE user_id = ? AND secret_sealed = ?", r.UserID, r.Sealed); err != nil {
		return unavailable
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO metatrash_totp (user_id, secret_sealed, created_at, enabled_at, last_used_step) VALUES (?, ?, ?, ?, ?)", r.UserID, sealed, r.CreatedAt, r.EnabledAt, step); err != nil {
		return unavailable
	}
	if err := tx.Commit(); err != nil {
		return unavailable
	}
	return nil
}

// loadOldTOTPKeys reads totpOldKeyFiles.
func loadOldTOTPKeys(paths []string) ([]cipher.AEAD, error) {
	if len(paths) > 4 {
		return nil, fmt.Errorf("totpOldKeyFiles lists at most 4 files")
	}
	var keys []cipher.AEAD
	for _, p := range paths {
		k, err := loadTOTPKey(p)
		if err != nil {
			return nil, fmt.Errorf("totpOldKeyFiles %s: %w", p, err)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// resealAtStart runs resealTOTPSecrets when old keys are configured.
func (a *accounts) resealAtStart(ctx context.Context, db *accountDatabase) error {
	if len(a.config.TOTPOldKeyFiles) == 0 {
		return nil
	}
	if a.totpKey == nil {
		return fmt.Errorf("totpOldKeyFiles needs totpKeyFile (the new key)")
	}
	old, err := loadOldTOTPKeys(a.config.TOTPOldKeyFiles)
	if err != nil {
		return err
	}
	resealed, unreadable, err := a.resealTOTPSecrets(ctx, db, old)
	if err != nil {
		return err
	}
	log.Printf("totp-keys resealed=%d unreadable=%d", resealed, unreadable)
	return nil
}
