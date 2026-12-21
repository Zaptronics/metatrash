package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"testing"
	"time"
)

func testTOTPKeyFrom(t *testing.T, b byte) cipher.AEAD {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = b
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	return aead
}

// Changing the server's authenticator-app key re-seals every secret under
// the new key at start, keeping each app's dates and last step, so nobody's
// app stops working.
func TestRotateTOTPKey(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	a := w.s.accounts
	oldKey, newKey := testTOTPKeyFrom(t, 1), testTOTPKeyFrom(t, 2)
	secret := []byte("abcdefghijklmnopqrst")
	sealed, err := sealTOTP(oldKey, w.owner.ID, secret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := w.db.startTOTP(ctx, w.owner.ID, sealed, now); err != nil {
		t.Fatal(err)
	}
	if err := w.db.enableTOTP(ctx, w.owner.ID, 12345, now); err != nil {
		t.Fatal(err)
	}
	before, _, _ := w.db.totp(ctx, w.owner.ID)

	a.totpKey = newKey
	resealed, unreadable, err := a.resealTOTPSecrets(ctx, w.db, []cipher.AEAD{oldKey})
	if err != nil || resealed < 1 {
		t.Fatalf("resealed %d unreadable %d: %v", resealed, unreadable, err)
	}
	after, ok, err := w.db.totp(ctx, w.owner.ID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if got, err := openTOTP(newKey, w.owner.ID, after.Sealed); err != nil || string(got) != string(secret) {
		t.Fatal("not re-sealed under the new key", err)
	}
	if after.EnabledAt != before.EnabledAt || after.CreatedAt != before.CreatedAt || after.LastUsedStep != before.LastUsedStep {
		t.Fatalf("dates or step changed: %+v -> %+v", before, after)
	}
	// A second start has nothing left to do for this account.
	if _, _, err := a.resealTOTPSecrets(ctx, w.db, []cipher.AEAD{oldKey}); err != nil {
		t.Fatal(err)
	}
	again, _, _ := w.db.totp(ctx, w.owner.ID)
	if string(again.Sealed) != string(after.Sealed) {
		t.Fatal("re-sealed twice")
	}
	// Without the old key, an old secret counts as unreadable.
	sealed2, _ := sealTOTP(oldKey, w.member.ID, secret)
	if err := w.db.startTOTP(ctx, w.member.ID, sealed2, now); err != nil {
		t.Fatal(err)
	}
	if _, unreadable, err := a.resealTOTPSecrets(ctx, w.db, nil); err != nil || unreadable < 1 {
		t.Fatalf("unreadable %d: %v", unreadable, err)
	}
}
