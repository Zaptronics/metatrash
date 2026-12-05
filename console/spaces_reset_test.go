package console

import (
	"os"
	"path/filepath"
	"testing"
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
