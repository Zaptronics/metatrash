package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestConversionFailuresSurviveRestart: failures, given-up ones too, are
// saved at a stop and read back at the next start (0.154.0).
func TestConversionFailuresSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	q := newDoclingQueue(nil, &doclingSettings{})
	q.failures["gone"] = doclingFailure{why: "no text", reason: "no_text", at: now, gaveUp: true, tries: 3}
	q.failures["later"] = doclingFailure{why: "odd", reason: "error", at: now, due: now.Add(time.Hour), tries: 1}
	q.failures["stale"] = doclingFailure{why: "odd", at: now.Add(-48 * time.Hour), due: now.Add(-24 * time.Hour)}
	q.saveFailures(dir)

	again := newDoclingQueue(nil, &doclingSettings{})
	again.restoreFailures(dir, now)
	if f := again.failures["gone"]; !f.gaveUp || f.why != "no text" || f.tries != 3 || !again.gaveUp["gone"] {
		t.Errorf("given up: %+v", f)
	}
	if f := again.failures["later"]; f.gaveUp || f.due.Sub(now.Add(time.Hour)).Abs() > time.Second || again.tries["later"] != 1 {
		t.Errorf("later: %+v", f)
	}
	if _, ok := again.failures["stale"]; ok {
		t.Error("a failure past its time came back")
	}
	// Waiting until its next try, not tried at once.
	if !again.resting("later") || !again.resting("gone") {
		t.Error("restored failures are tried at once")
	}
	if _, err := os.Stat(filepath.Join(dir, conversionFailuresFile)); !os.IsNotExist(err) {
		t.Error("file left after reading")
	}
}
