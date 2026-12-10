package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"bytes"

	"metatrash.com/metatrash"
)

func TestTemplateDatesFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/template-dates.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Formats []struct{ Day, Clock, Format, Want string }
		Fills   []struct{ Text, Want string }
		Values  struct{ Today, Now, Name, Email, Title string } `json:"fillValues"`
	}
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, c := range fixture.Formats {
		if got := formatTemplateDate(c.Day, c.Clock, c.Format); got != c.Want {
			t.Errorf("%s %s %q: got %q, want %q", c.Day, c.Clock, c.Format, got, c.Want)
		}
	}
	v := templateValues(fixture.Values)
	for _, c := range fixture.Fills {
		if got := v.fill(c.Text); got != c.Want {
			t.Errorf("fill %q: got %q, want %q", c.Text, got, c.Want)
		}
	}
}

func TestDailyFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/daily.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Todos []struct {
			Note string
			Want []string
		}
		Notes []struct {
			Name     string
			Template *string
			Todos    []string
			Want     string
			Carried  int
		}
		Previous []struct {
			Files               []string
			Folder, Today, Want string
		}
	}
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, c := range fixture.Todos {
		if got := unfinishedTodos(c.Note); strings.Join(got, "|") != strings.Join(c.Want, "|") {
			t.Errorf("todos of %q: got %q, want %q", c.Note, got, c.Want)
		}
	}
	values := templateValues{Today: "2026-12-10", Now: "09:05", Title: "2026-12-10"}
	for _, c := range fixture.Notes {
		base, own := "", false
		if c.Template != nil {
			base, own = values.fill(stripTemplateKeys(*c.Template)), true
		}
		got, carried := dailyText(base, values, own, c.Todos)
		if got != c.Want || carried != c.Carried {
			t.Errorf("%s: got %q (%d), want %q (%d)", c.Name, got, carried, c.Want, c.Carried)
		}
	}
	for _, c := range fixture.Previous {
		files := map[string]record{}
		for _, f := range c.Files {
			files[f] = record{}
		}
		if got := previousDailyNote(files, c.Folder, c.Today); got != c.Want {
			t.Errorf("previous in %q of %v: got %q, want %q", c.Folder, c.Files, got, c.Want)
		}
	}
}

func TestTodayOverREST(t *testing.T) {
	s := openPublicTestService(t)
	s.clock = func() time.Time { return time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC) }
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url string, body any) (int, map[string]any) {
		t.Helper()
		var payload []byte
		if body != nil {
			payload, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	read := func(p string) string {
		t.Helper()
		_, out := call("GET", "/api/v1/spaces/public/file?path="+p, nil)
		file, _ := out["file"].(map[string]any)
		text, _ := file["text"].(string)
		return text
	}
	_, list := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
	code, out := call("PUT", "/api/v1/spaces/public/file?path=Daily/2026-12-08.md", map[string]any{"text": "# Old\n\n- [ ] carry me\n- [x] done\n", "ifInState": list["state"]})
	if code != 201 {
		t.Fatalf("write: %d %v", code, out)
	}
	// The person's own date wins over the server's.
	code, out = call("POST", "/api/v1/spaces/public/today", map[string]any{"folder": "Daily/", "today": "2026-12-09", "now": "23:50"})
	if code != 201 || out["path"] != "Daily/2026-12-09.md" || out["created"] != true || out["carried"] != float64(1) || out["from"] != "Daily/2026-12-08.md" {
		t.Fatalf("today: %d %v", code, out)
	}
	if got := read("Daily/2026-12-09.md"); got != "# Wednesday 9 December 2026\n\n## To do\n\n- [ ] carry me\n\n## Notes\n\n" {
		t.Fatalf("text: %q", got)
	}
	// Asked again, the same note, untouched.
	code, out = call("POST", "/api/v1/spaces/public/today", map[string]any{"folder": "Daily/", "today": "2026-12-09"})
	if code != 200 || out["path"] != "Daily/2026-12-09.md" || out["created"] != false {
		t.Fatalf("again: %d %v", code, out)
	}
	// The folder's default template, with a date format.
	_, list = call("GET", "/api/v1/spaces/public/files?limit=1", nil)
	code, _ = call("PUT", "/api/v1/spaces/public/file?path=T/day.md", map[string]any{"text": "---\nnewName: x\n---\n# {{@today:D MMM}}\n{{@todos}}\n", "ifInState": list["state"]})
	// Settings are a person's to write.
	person := context.WithValue(withAuthor(context.Background(), func() changeAuthor { return changeAuthor{Name: "dave", Kind: "person"} }), personWriteKey{}, true)
	_, list = call("GET", "/api/v1/spaces/public/files?limit=1", nil)
	settings := `{"defaultTemplate": "/T/day.md"}`
	if _, err := s.Dispatch(person, "public", "write", Input{Path: "Daily/" + folderConfigName, Text: &settings, IfInState: list["state"].(string)}); err != nil {
		t.Fatalf("settings: %v", err)
	}
	code, out = call("POST", "/api/v1/spaces/public/today", map[string]any{"folder": "Daily/"})
	if code != 201 || out["path"] != "Daily/2026-12-10.md" || out["carried"] != float64(1) {
		t.Fatalf("template: %d %v", code, out)
	}
	if got := read("Daily/2026-12-10.md"); got != "# 10 Dec\n- [ ] carry me\n" {
		t.Fatalf("template text: %q", got)
	}
	// Bad requests.
	if code, _ = call("POST", "/api/v1/spaces/public/today", map[string]any{"folder": "Daily"}); code != 400 {
		t.Fatalf("folder without /: %d", code)
	}
	if code, _ = call("POST", "/api/v1/spaces/public/today", map[string]any{"folder": "Daily/", "extra": 1}); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
	if code, _ = call("GET", "/api/v1/spaces/public/today", nil); code != 405 {
		t.Fatalf("GET: %d", code)
	}
}
