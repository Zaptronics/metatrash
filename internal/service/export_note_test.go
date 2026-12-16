package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"metatrash.com/metatrash"
)

// A one-pixel PNG.
var exportTestPicture, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC")

func TestExportPicturePath(t *testing.T) {
	cases := map[[2]string]string{
		{"Notes", "pic.png"}:                     "Notes/pic.png",
		{"Notes", "./sub/pic.JPG"}:               "Notes/sub/pic.JPG",
		{"Notes", "../pic.png"}:                  "pic.png",
		{"Notes", "/Pictures/pic.png"}:           "Pictures/pic.png",
		{".", "my%20pic.png"}:                    "my pic.png",
		{"Notes", "pic.png?x=1#y"}:               "Notes/pic.png",
		{"Notes", "../../pic.png"}:               "",
		{"Notes", "/../../etc/x.png"}:            "",
		{"Notes", "https://example.com/pic.png"}: "",
		{"Notes", "//example.com/pic.png"}:       "",
		{"Notes", "data:image/png;base64,AAAA"}:  "",
		{"Notes", "file:///etc/x.png"}:           "",
		{"Notes", "/etc/passwd"}:                 "",
		{"Notes", "note.md"}:                     "",
		{"Notes", "..\\pic.png"}:                 "",
		{"Notes", ""}:                            "",
	}
	for in, want := range cases {
		if got := exportPicturePath(in[0], in[1]); got != want {
			t.Errorf("exportPicturePath(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestStripFrontMatter(t *testing.T) {
	for in, want := range map[string]string{
		"---\ntitle: x\n---\n# Hi\n":   "# Hi\n",
		"---\r\na: 1\r\n...\r\nText": "Text",
		"# No front matter\n---\n":   "# No front matter\n---\n",
		"---\nnever closed\n":        "---\nnever closed\n",
	} {
		if got := string(stripFrontMatter([]byte(in))); got != want {
			t.Errorf("stripFrontMatter(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExportConfigCheck(t *testing.T) {
	c := exportConfig{Enabled: true, Pandoc: "/usr/bin/pandoc"}
	if err := c.check(); err != nil || c.MaxRunning != 1 || c.TimeoutSeconds != 60 || c.MemoryMB != 512 {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	for _, bad := range []exportConfig{
		{Enabled: true, Pandoc: "pandoc"},
		{Enabled: true, Pandoc: "/p", Typst: "typst"},
		{Enabled: true, Pandoc: "/p", MaxRunning: 9},
		{Enabled: true, Pandoc: "/p", TimeoutSeconds: 1},
		{Enabled: true, Pandoc: "/p", MemoryMB: 10},
		{Enabled: true, Pandoc: "/p", TempDir: "tmp"},
	} {
		if err := bad.check(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := (&exportConfig{}).check(); err != nil {
		t.Fatal(err)
	}
}

// The document walk keeps only pictures of the space, copied in, and drops
// anything raw, without Pandoc.
func TestSafeExportAST(t *testing.T) {
	ast := `{"pandoc-api-version":[1,23,1],"meta":{"title":{"t":"MetaInlines","c":[]}},"blocks":[
	 {"t":"RawBlock","c":["html","<img src=/etc/passwd>"]},
	 {"t":"Para","c":[{"t":"RawInline","c":["typst","#read(\"/etc/passwd\")"]},
	   {"t":"Image","c":[["",[],[]],[{"t":"Str","c":"inside"}],["pic.png",""]]},
	   {"t":"Image","c":[["",[],[]],[{"t":"Str","c":"again"}],["pic.png",""]]},
	   {"t":"Image","c":[["",[],[]],[{"t":"Str","c":"web"}],["https://example.com/a.png",""]]},
	   {"t":"Image","c":[["",[],[]],[{"t":"Str","c":"missing"}],["gone.png",""]]},
	   {"t":"Image","c":[["",[],[]],[{"t":"Str","c":"outside"}],["../../x.png",""]]}]}]}`
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/media", 0o700); err != nil {
		t.Fatal(err)
	}
	var asked []string
	pictures := func(_ context.Context, p string) ([]byte, error) {
		asked = append(asked, p)
		if p == "Notes/pic.png" {
			return exportTestPicture, nil
		}
		return nil, errExportNoPicture
	}
	out, err := safeExportAST(context.Background(), []byte(ast), "Notes", pictures, dir)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, gone := range []string{"passwd", "RawBlock", "RawInline", "example.com", "gone.png", "x.png", "MetaInlines"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q left in %s", gone, text)
		}
	}
	if strings.Count(text, `"media/picture-0001.png"`) != 2 || !strings.Contains(text, `"web"`) || !strings.Contains(text, `"missing"`) {
		t.Errorf("pictures: %s", text)
	}
	if strings.Join(asked, ",") != "Notes/pic.png,Notes/gone.png" {
		t.Errorf("asked for %v", asked)
	}
	if b, err := os.ReadFile(dir + "/media/picture-0001.png"); err != nil || !bytes.Equal(b, exportTestPicture) {
		t.Errorf("copied picture: %v", err)
	}
}

// exportTestEngine is Pandoc (and Typst, for PDF) from METATRASH_TEST_PANDOC
// and METATRASH_TEST_TYPST, or the PATH; the test is skipped without Pandoc.
func exportTestEngine(t *testing.T) *exportEngine {
	t.Helper()
	find := func(env, name string) string {
		if p := os.Getenv(env); p != "" {
			return p
		}
		p, _ := exec.LookPath(name)
		return p
	}
	cfg := exportConfig{Enabled: true, Pandoc: find("METATRASH_TEST_PANDOC", "pandoc"), Typst: find("METATRASH_TEST_TYPST", "typst")}
	if cfg.Pandoc == "" {
		t.Skip("no pandoc (set METATRASH_TEST_PANDOC)")
	}
	if err := cfg.check(); err != nil {
		t.Fatal(err)
	}
	e, err := newExportEngine(context.Background(), cfg)
	if err != nil {
		t.Skip(err)
	}
	return e
}

func TestExportNoteWithPandoc(t *testing.T) {
	e := exportTestEngine(t)
	s := openPublicTestService(t)
	s.export = e
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url string, body any) (int, []byte, string) {
		t.Helper()
		payload, _ := json.Marshal(body)
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes(), w.Header().Get("Content-Disposition")
	}
	var state struct {
		State    string `json:"state"`
		NewState string `json:"newState"`
	}
	_, body, _ := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
	_ = json.Unmarshal(body, &state)
	note := "---\nsecret: front matter\n---\n# Plan\n\nSome ==marked== text and $x^2$.\n\n![The picture](pic.svg)\n\n![web](https://example.com/a.png)\n\n<img src=\"/etc/passwd\">\n\n```{=html}\n<script>alert(1)</script>\n```\n"
	code, body, _ := call("PUT", "/api/v1/spaces/public/file?path=Notes/Plan.md", map[string]any{"text": note, "ifInState": state.State})
	if code != 201 {
		t.Fatalf("write note: %d %s", code, body)
	}
	_ = json.Unmarshal(body, &state)
	// A picture that is text: an SVG.
	code, body, _ = call("PUT", "/api/v1/spaces/public/file?path=Notes/pic.svg", map[string]any{"text": `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="red"/></svg>`, "ifInState": state.NewState})
	if code != 201 {
		t.Fatalf("write picture: %d %s", code, body)
	}

	code, body, disposition := call("POST", "/api/v1/spaces/public/export-note", map[string]any{"path": "Notes/Plan.md", "format": "html"})
	if code != 200 || !strings.Contains(disposition, "Plan.html") {
		t.Fatalf("html: %d %q %s", code, disposition, body)
	}
	html := string(body)
	// Raw HTML shows as the text it is; nothing of it is loaded or run.
	for _, gone := range []string{"secret", `src="/etc/passwd"`, "<script>alert", `src="https://example.com`} {
		if strings.Contains(html, gone) {
			t.Errorf("html holds %q", gone)
		}
	}
	if !strings.Contains(html, "<mark>marked</mark>") || !strings.Contains(html, "<math") || !strings.Contains(html, "data:image/svg+xml") {
		t.Errorf("html lacks highlight, maths or the picture:\n%s", html)
	}

	code, body, disposition = call("POST", "/api/v1/spaces/public/export-note", map[string]any{"path": "Notes/Plan.md", "format": "docx", "markdown": "# Other text\n\n![The picture](pic.svg)\n"})
	if code != 200 || !strings.Contains(disposition, "Plan.docx") {
		t.Fatalf("docx: %d %s", code, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var doc string
	media := 0
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "word/media/") {
			media++
		}
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			doc = string(b)
		}
	}
	if !strings.Contains(doc, "Other text") || media != 1 {
		t.Errorf("docx: text %v, %d pictures", strings.Contains(doc, "Other text"), media)
	}

	if e.cfg.Typst != "" {
		code, body, _ = call("POST", "/api/v1/spaces/public/export-note", map[string]any{"path": "Notes/Plan.md", "format": "pdf"})
		if code != 200 || !bytes.HasPrefix(body, []byte("%PDF-")) {
			t.Fatalf("pdf: %d %.300s", code, body)
		}
	}

	for _, bad := range []map[string]any{
		{"path": "Notes/Plan.md", "format": "odt"},
		{"path": "../x.md", "format": "html"},
		{"path": "Notes/Plan.md"},
		{"path": "Notes/Plan.md", "format": "html", "extra": true},
	} {
		if code, _, _ := call("POST", "/api/v1/spaces/public/export-note", bad); code != 400 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code, _, _ := call("POST", "/api/v1/spaces/public/export-note", map[string]any{"path": "Notes/None.md", "format": "html"}); code != 404 {
		t.Errorf("missing note: %d", code)
	}
	if code, _, _ := call("GET", "/api/v1/spaces/public/export-note", nil); code != 405 {
		t.Errorf("GET: %d", code)
	}
}

func TestExportNoteUnavailable(t *testing.T) {
	s := openPublicTestService(t)
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/v1/spaces/public/export-note", strings.NewReader(`{"path":"a.md","format":"html"}`))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 || !strings.Contains(w.Body.String(), "export_unavailable") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if siteResources["export-note"] != "POST" {
		t.Fatalf("site resources: %q", siteResources["export-note"])
	}
}
