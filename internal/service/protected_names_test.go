package service

import (
	"context"
	"strings"
	"testing"

	"metatrash.com/metatrash/extension"
)

// Protected names (0.150.0): no chosen username, space address or space
// name may pass as the service.
func TestProtectedNames(t *testing.T) {
	s := &Service{brand: &extension.Brand{Name: "Collumii", ProtectedNames: []string{"Zaptronics"}}}
	for _, name := range []string{"collumii-payments", "co11umii", "colummii", "zaptronics-billing", "metatrash", "support", "b1lling", "admin"} {
		if s.protectedUsername(name) == "" {
			t.Errorf("username %q passed", name)
		}
	}
	for _, name := range []string{"dave-zap", "acme-support", "acme-billing", "columbia"} {
		if why := s.protectedUsername(name); why != "" {
			t.Errorf("username %q refused: %s", name, why)
		}
	}
	if why := s.protectedUsername("collumii-help"); !strings.Contains(why, "Collumii's own") {
		t.Errorf("message: %q", why)
	}
	for _, c := range [][2]string{{"Collumii Billing", "billing"}, {"Accounts", "collumii-accounts"}, {"Acc\u200bounts", "accounts"}, {"\u202eSTNUOCCA", "accounts"}} {
		if s.protectedSpaceName(c[0], c[1]) == "" {
			t.Errorf("space %q at %q passed", c[0], c[1])
		}
	}
	for _, c := range [][2]string{{"Accounts", "accounts"}, {"Payments", "payments"}, {"Café notes", "cafe"}} {
		if why := s.protectedSpaceName(c[0], c[1]); why != "" {
			t.Errorf("space %q refused: %s", c[0], why)
		}
	}
	// Core alone protects its own name.
	core := &Service{}
	if core.protectedUsername("metatrash-team") == "" || core.protectedUsername("collumii") != "" {
		t.Error("Core's own brand words")
	}
	if validBrand(extension.Brand{Name: "Collumii", ProtectedNames: []string{"no spaces"}}) == nil {
		t.Error("a protected name with a space was accepted")
	}
}

// The checks where people choose: the username check, choosing one, and
// creating a space.
func TestProtectedNamesAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	w.s.brand = &extension.Brand{Name: "Collumii"}
	ctx := context.Background()
	fresh, err := w.db.FindOrCreate(ctx, randomName(t, "newcomer")+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	session := w.session(fresh)
	check := siteJSON(t, siteCall(w, "POST", "/api/v1/site/account/username/check", `{"username":"collumii-payments"}`, session, siteToken(t, w, session)))
	if check["available"] != false || !strings.Contains(check["message"].(string), "Collumii's own") {
		t.Fatalf("check: %v", check)
	}
	for _, alt := range check["suggestions"].([]any) {
		if strings.Contains(alt.(string), "collumii") {
			t.Fatalf("suggested %v", alt)
		}
	}
	for _, name := range []string{"Co11umii-Billing", "support"} {
		if err := w.s.chooseUsername(ctx, fresh.ID, name); err == nil {
			t.Fatalf("chose %q", name)
		}
	}
	owner := w.user("owner")
	if _, err := w.s.createOwnedSpace(ctx, owner.ID, "Collumii Payments", randomName(t, "pay-")); err == nil {
		t.Fatal("made a space named like the service")
	}
	if _, err := w.s.createOwnedSpace(ctx, owner.ID, "Accounts", randomName(t, "accounts-")); err != nil {
		t.Fatalf("an ordinary space: %v", err)
	}
}
