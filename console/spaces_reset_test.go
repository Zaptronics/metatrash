package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"metatrash.com/metatrash/internal/service"
)

// mt passes -accounts-config to every spaces command (0.118.1: spaces reset
// refused it).
func TestSpacesResetTakesAccountsConfig(t *testing.T) {
	dir := t.TempDir()
	if err := spacesReset([]string{"-accounts-config", "/etc/metatrash/accounts.json", "public", "-data", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resets", "public.now")); err != nil {
		t.Fatal(err)
	}
	if err := spacesReset([]string{"-data", dir}); err == nil {
		t.Error("no name accepted")
	}
}

func TestSpacesWipeHistoryAsks(t *testing.T) {
	dir := t.TempDir()
	if err := spacesWipeHistory([]string{"-accounts-config", "/etc/metatrash/accounts.json", "dave-zap/grandiose-bridges", "-before", "2026-12-01", "-timezone", "Pacific/Auckland", "-files", "Board/*.md", "-data", dir}); err != nil {
		t.Fatal(err)
	}
	asks, _ := filepath.Glob(filepath.Join(dir, "resets", "*.wipe"))
	if len(asks) != 1 {
		t.Fatalf("requests %v", asks)
	}
	b, _ := os.ReadFile(asks[0])
	var q service.WipeRequest
	if err := json.Unmarshal(b, &q); err != nil || q.Space != "dave-zap/grandiose-bridges" || q.Files != "Board/*.md" || !q.Before.Equal(time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("request %s %v", b, err)
	}
	if err := spacesWipeHistory([]string{"-data", dir, "public"}); err != nil {
		t.Errorf("public: %v", err)
	}
	for _, bad := range [][]string{{"a/b/c"}, {"../x"}, {"-before", "yesterday", "public"}, {"-files", "[", "public"}} {
		if err := spacesWipeHistory(append([]string{"-data", dir}, bad...)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
