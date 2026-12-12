package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	metatrash "metatrash.com/metatrash"
)

// TestFileTimesOverREST: GET .../times?folder= answers when each file and
// folder directly in the folder last changed (0.138.0).
func TestFileTimesOverREST(t *testing.T) {
	s := openPublicTestService(t)
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url string, payload []byte) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	write := func(p, text string) {
		t.Helper()
		_, list := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
		body, _ := json.Marshal(map[string]any{"text": text, "ifInState": list["state"]})
		if code, out := call("PUT", "/api/v1/spaces/public/file?path="+p, body); code != 201 && code != 200 {
			t.Fatalf("write %s: %d %v", p, code, out)
		}
	}
	// Commit times are in whole seconds: a pause between the writes keeps them apart.
	write("Jobs/A.md", "# A\n")
	time.Sleep(1100 * time.Millisecond)
	write("Jobs/Sub/C.md", "# C\n")
	time.Sleep(1100 * time.Millisecond)
	write("Jobs/B.md", "# B\n")
	code, out := call("GET", "/api/v1/spaces/public/times?folder=Jobs/", nil)
	if code != 200 {
		t.Fatalf("times: %d %v", code, out)
	}
	times, _ := out["times"].(map[string]any)
	a, _ := times["Jobs/A.md"].(string)
	b, _ := times["Jobs/B.md"].(string)
	sub, _ := times["Jobs/Sub/"].(string)
	if a == "" || b == "" || sub == "" || !(a < sub && sub < b) {
		t.Fatalf("times in order A < Sub/ < B: %v", times)
	}
	if _, deeper := times["Jobs/Sub/C.md"]; deeper {
		t.Fatalf("only what is directly in the folder: %v", times)
	}
	// The top of the space lists Jobs/ with its newest change.
	_, top := call("GET", "/api/v1/spaces/public/times?folder=", nil)
	if jobs, _ := top["times"].(map[string]any)["Jobs/"].(string); jobs != b {
		t.Fatalf("Jobs/ is as new as B: %v (B %s)", top["times"], b)
	}
	if code, out := call("GET", "/api/v1/spaces/public/times?folder=../", nil); code != 400 {
		t.Fatalf("a folder outside: %d %v", code, out)
	}
	if code, out := call("GET", "/api/v1/spaces/public/times?folder=Jobs/&x=1", nil); code != 400 {
		t.Fatalf("an unknown parameter: %d %v", code, out)
	}
}
