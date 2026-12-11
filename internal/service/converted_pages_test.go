package service

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Converted pages (0.134.0): front matter written and read back, pages
// paired before it, and keys set without touching the rest.
func TestConvertedPageFrontMatter(t *testing.T) {
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	body := "# Report\n\nText.\n"
	text := convertedFrontMatter(".mt.assets/Q3: plan.pdf", "collumii-compactor 1", at, body) + body
	if !strings.HasPrefix(text, "---\noriginal: \".mt.assets/Q3: plan.pdf\"\nconverter: collumii-compactor 1\nconverted: 2026-12-11\nhash: sha256:") {
		t.Fatalf("front matter: %q", text)
	}
	p, ok := readConvertedPage("docs/Q3: plan.md", text)
	if !ok || p.Original != "docs/.mt.assets/Q3: plan.pdf" || p.Body != body || p.Hash != convertedHash(body) {
		t.Fatalf("read back: %+v %v", p, ok)
	}
	// Paired before 0.134.0: the link line, escaped.
	old := "> [Open original PDF](assets/Leave%20Request.pdf)\n\n# Leave\n"
	p, ok = readConvertedPage("hr/Leave Request.md", old)
	if !ok || p.Original != "hr/assets/Leave Request.pdf" || p.Hash != "" || p.Body != "# Leave\n" {
		t.Fatalf("old page: %+v %v", p, ok)
	}
	for _, not := range []string{"# Just a note\n", "---\ntitle: x\n---\nText\n", "---\noriginal: ../../x.pdf\n---\n"} {
		if _, ok := readConvertedPage("a.md", not); ok {
			t.Errorf("read as converted: %q", not)
		}
	}
	front := "---\r\noriginal: a.pdf\r\nowner: pat\r\nhash: old\r\n---\r\n"
	got := setFrontMatterKeys(front, []string{"converter", "hash"}, map[string]string{"converter": "x 2", "hash": "new"})
	if got != "---\r\noriginal: a.pdf\r\nowner: pat\r\nhash: new\r\nconverter: x 2\r\n---\r\n" {
		t.Fatalf("set keys: %q", got)
	}
	for in, want := range map[string]string{"plain text": "plain text", "yes": `"yes"`, "a: b": `"a: b"`, "-x": `"-x"`, "": `""`} {
		if got := yamlScalar(in); got != want {
			t.Errorf("yamlScalar(%q) = %s", in, got)
		}
	}
}

// The fixture shared with Slate Viewer (src/lib/converted.ts).
func TestConvertedPagesFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/converted-pages.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		FrontMatter []struct{ Original, Converter, Date, Body, Want string }
		Read        []struct {
			Page, Text, Hash, Body string
			Original               *string
		}
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	for _, c := range fx.FrontMatter {
		at, err := time.Parse("2006-01-02", c.Date)
		if err != nil {
			t.Fatal(err)
		}
		if got := convertedFrontMatter(c.Original, c.Converter, at, c.Body); got != c.Want {
			t.Errorf("front matter for %q:\n got %q\nwant %q", c.Original, got, c.Want)
		}
	}
	for _, c := range fx.Read {
		p, ok := readConvertedPage(c.Page, c.Text)
		if c.Original == nil {
			if ok {
				t.Errorf("%q read as converted: %+v", c.Text, p)
			}
			continue
		}
		if !ok || p.Original != *c.Original || p.Hash != c.Hash || p.Body != c.Body {
			t.Errorf("%q: got %+v %v", c.Text, p, ok)
		}
	}
}
