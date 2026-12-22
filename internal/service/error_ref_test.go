package service

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUnexpectedErrorHasRef: a fault on the server answers with a reference
// that is also in the log, and says what to do (0.154.0).
func TestUnexpectedErrorHasRef(t *testing.T) {
	w := httptest.NewRecorder()
	sendError(w, errors.New("cannot read agent jobs"))
	var body struct{ Error Error }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 500 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(body.Error.Ref) != 6 || strings.ContainsAny(body.Error.Ref, "01OIL") || !strings.Contains(body.Error.Message, body.Error.Ref) || !strings.Contains(body.Error.Message, "Try again") {
		t.Fatalf("%+v", body.Error)
	}
	if strings.Contains(w.Body.String(), "agent jobs") {
		t.Fatalf("the real error leaked: %s", w.Body)
	}
	if a, b := errorRef(), errorRef(); a == b {
		t.Fatal("same ref twice")
	}
	// A known problem keeps its own words and no ref.
	w = httptest.NewRecorder()
	sendError(w, invalid("Bad."))
	if strings.Contains(w.Body.String(), `"ref"`) {
		t.Fatal(w.Body)
	}
}
