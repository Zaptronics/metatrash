package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"metatrash.com/metatrash"
)

type vaultFixture struct {
	Skip []struct {
		Path string `json:"path"`
		Skip string `json:"skip"`
	} `json:"skip"`
	Reports []struct {
		Name   string             `json:"name"`
		Folder string             `json:"folder"`
		Files  map[string]*string `json:"files"`
		Expect struct {
			Notes           int            `json:"notes"`
			OtherFiles      int            `json:"otherFiles"`
			ObsidianFolders []string       `json:"obsidianFolders"`
			Unresolved      []VaultLink    `json:"unresolved"`
			Unsupported     []VaultFeature `json:"unsupported"`
		} `json:"expect"`
	} `json:"reports"`
}

func loadVaultFixture(t *testing.T) vaultFixture {
	t.Helper()
	b, err := os.ReadFile("testdata/obsidian-vault.json")
	if err != nil {
		t.Fatal(err)
	}
	var f vaultFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestVaultSkipFixture(t *testing.T) {
	for _, c := range loadVaultFixture(t).Skip {
		if got := vaultSkip(c.Path); got != c.Skip {
			t.Errorf("vaultSkip(%q) = %q, want %q", c.Path, got, c.Skip)
		}
	}
}

func TestVaultReportFixture(t *testing.T) {
	for _, c := range loadVaultFixture(t).Reports {
		var paths []string
		texts := map[string]string{}
		for p, text := range c.Files {
			paths = append(paths, p)
			if text != nil {
				texts[p] = *text
			}
		}
		got := buildVaultReport(c.Folder, paths, texts)
		for i := range got.Unsupported {
			got.Unsupported[i].Count = 0
		}
		if got.Notes != c.Expect.Notes || got.OtherFiles != c.Expect.OtherFiles {
			t.Errorf("%s: notes %d other %d, want %d %d", c.Name, got.Notes, got.OtherFiles, c.Expect.Notes, c.Expect.OtherFiles)
		}
		if !reflect.DeepEqual(got.ObsidianFolders, c.Expect.ObsidianFolders) {
			t.Errorf("%s: obsidianFolders %v, want %v", c.Name, got.ObsidianFolders, c.Expect.ObsidianFolders)
		}
		want := c.Expect.Unresolved
		if want == nil {
			want = []VaultLink{}
		}
		if !reflect.DeepEqual(got.Unresolved, want) {
			t.Errorf("%s: unresolved\n got %v\nwant %v", c.Name, got.Unresolved, want)
		}
		wantU := c.Expect.Unsupported
		if wantU == nil {
			wantU = []VaultFeature{}
		}
		if !reflect.DeepEqual(got.Unsupported, wantU) {
			t.Errorf("%s: unsupported\n got %+v\nwant %+v", c.Name, got.Unsupported, wantU)
		}
	}
}

func TestVaultEntryName(t *testing.T) {
	for raw, want := range map[string]string{
		"a/b.md":        "a/b.md",
		"./a/b.md":      "a/b.md",
		"a\\b.md":       "a/b.md",
		"/etc/passwd":   "",
		"../x.md":       "",
		"a/../../x.md":  "",
		"C:/x.md":       "",
		"Cafe\u0301.md": "Caf\u00e9.md",
		"a//b.md":       "",
		"\xff.md":       "",
	} {
		if got := vaultEntryName(raw); got != want {
			t.Errorf("vaultEntryName(%q) = %q, want %q", raw, got, want)
		}
	}
}

func vaultZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportVaultOverREST(t *testing.T) {
	s := openPublicTestService(t)
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url, kind string, payload []byte) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", kind)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	read := func(p string) string {
		t.Helper()
		_, out := call("GET", "/api/v1/spaces/public/file?path="+p, "application/json", nil)
		file, _ := out["file"].(map[string]any)
		text, _ := file["text"].(string)
		return text
	}
	_, list := call("GET", "/api/v1/spaces/public/files?limit=1", "application/json", nil)
	body, _ := json.Marshal(map[string]any{"text": "mine\n", "ifInState": list["state"]})
	if code, out := call("PUT", "/api/v1/spaces/public/file?path=Vault/Taken.md", "application/json", body); code != 201 {
		t.Fatalf("write: %d %v", code, out)
	}
	zipped := vaultZipBytes(t, map[string]string{
		"Home.md":               "# Home\n\n[[Projects/Alpha]] [[Nowhere]]\n",
		"Projects/Alpha.md":     "# Alpha\n\n```dataview\nLIST\n```\n",
		"taken.md":              "theirs\n",
		".obsidian/app.json":    "{}",
		".trash/Old.md":         "old\n",
		"__MACOSX/._Home.md":    "x",
		".DS_Store":             "x",
		"Notes/.metatrash.json": "{}",
		"Notes/x.mt.json/a.md":  "a\n",
		"home.md":               "twice\n",
		"pic.png":               "\x89PNG\r\n\x1a\n\x00\x00",
		"../evil.md":            "x",
	})
	code, out := call("POST", "/api/v1/spaces/public/import?folder=Vault/", "application/zip", zipped)
	if code != 201 || out["imported"] != float64(3) || out["notes"] != float64(3) {
		t.Fatalf("import: %d %v", code, out)
	}
	whys := map[string]string{}
	for _, item := range out["skipped"].([]any) {
		m := item.(map[string]any)
		whys[m["path"].(string)] = m["why"].(string)
	}
	want := map[string]string{".obsidian/app.json": "obsidian", ".trash/Old.md": "trash", "taken.md": "exists", "Notes/.metatrash.json": "hidden", "home.md": "name", "pic.png": "type", "../evil.md": "name"}
	if !reflect.DeepEqual(whys, want) {
		t.Fatalf("skipped %v, want %v", whys, want)
	}
	if got := read("Vault/Notes/x.mt.json/a.md"); got != "a\n" {
		t.Fatalf("a.md = %q", got)
	}
	if got := read("Vault/Projects/AGENTS.md"); !strings.HasPrefix(got, "# Agent instructions") {
		t.Fatalf("new folder lacks AGENTS.md: %q", got)
	}
	if got := read("Vault/Taken.md"); got != "mine\n" {
		t.Fatalf("Taken.md replaced: %q", got)
	}
	// Again: everything is already there.
	code, out = call("POST", "/api/v1/spaces/public/import?folder=Vault/", "application/zip", vaultZipBytes(t, map[string]string{"Projects/Alpha.md": "changed\n"}))
	if code != 200 || out["imported"] != float64(0) || len(out["skipped"].([]any)) != 1 {
		t.Fatalf("again: %d %v", code, out)
	}
	// The report.
	code, out = call("GET", "/api/v1/spaces/public/vault-report?folder=Vault/", "", nil)
	if code != 200 || out["notes"] != float64(4) {
		t.Fatalf("report: %d %v", code, out)
	}
	unresolved, _ := json.Marshal(out["unresolved"])
	if string(unresolved) != `[{"file":"Vault/Home.md","link":"Nowhere"}]` {
		t.Fatalf("unresolved %s", unresolved)
	}
	unsupported, _ := json.Marshal(out["unsupported"])
	if string(unsupported) != `[{"count":1,"files":["Vault/Projects/Alpha.md"],"kind":"dataview"}]` {
		t.Fatalf("unsupported %s", unsupported)
	}
	// Refusals.
	if code, _ = call("POST", "/api/v1/spaces/public/import?folder=Vault", "application/zip", zipped); code != 400 {
		t.Fatalf("folder without /: %d", code)
	}
	if code, _ = call("POST", "/api/v1/spaces/public/import?folder=Vault/", "application/json", zipped); code != 415 {
		t.Fatalf("not a zip type: %d", code)
	}
	if code, _ = call("POST", "/api/v1/spaces/public/import?folder=Vault/", "application/zip", []byte("not a zip")); code != 400 {
		t.Fatalf("not a zip: %d", code)
	}
	if code, _ = call("GET", "/api/v1/spaces/public/vault-report?folder=Nope/", "", nil); code != 404 {
		t.Fatalf("missing folder: %d", code)
	}
}
