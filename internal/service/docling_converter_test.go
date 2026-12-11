package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"metatrash.com/metatrash/extension"
)

// A converter extension converts uploads in place of agents.docling: its
// Markdown is read and paired as Docling's, its figures are kept beside the
// page, and pictures are converted only when someone asks (0.115.0).
func TestConverterExtension(t *testing.T) {
	w, _, objects, _ := webWorld(t)
	ctx := context.Background()
	var seen []extension.ConvertDocument
	hook := &extension.Converter{Version: "test-compactor 1", Formats: []string{"pdf", "docx", "png"},
		Convert: func(ctx context.Context, doc extension.ConvertDocument) (extension.Converted, error) {
			body, err := doc.Open(ctx)
			if err != nil {
				return extension.Converted{}, err
			}
			b, _ := io.ReadAll(body)
			body.Close()
			seen = append(seen, doc)
			switch {
			case strings.Contains(string(b), "busy"):
				return extension.Converted{}, fmt.Errorf("queue full: %w", extension.ErrConvertLater)
			case doc.Format == "png":
				return extension.Converted{Markdown: "Καλημέρα κόσμε\n"}, nil
			}
			return extension.Converted{Markdown: "# Flow\n\n![](assets/figure-0001.png)\n\n*AI description:* START to FINISH\n",
				Figures: []extension.ConvertedFigure{{Name: "figure-0001.png", PNG: testPNG}}}, nil
		}}
	if err := w.s.validConverter(hook); err != nil {
		t.Fatal(err)
	}
	q := newDoclingQueue(w.s, converterSettings(hook))
	converted := make(chan error, 10)
	q.done = func(_ string, err error) { converted <- err }
	paired := make(chan int, 10)
	q.paired = func(n int, err error) {
		if err != nil {
			t.Errorf("pairing: %v", err)
		}
		paired <- n
	}
	w.runner.docling = q
	qctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); q.wait() }()
	q.start(qctx)
	wait := func(what string) error {
		t.Helper()
		select {
		case err := <-converted:
			return err
		case <-time.After(time.Minute):
			t.Fatalf("%s did not finish", what)
		}
		return nil
	}
	put := func(path string, body []byte, media string) WriteResult {
		t.Helper()
		head, _ := w.repo.head(ctx)
		res, err := w.s.putVirtual(ctx, w.repo, w.repo.id, path, head, body, media, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	put("flows/Flow Chart.pdf", []byte("%PDF-1.4 flow"), "")
	if err := wait("pdf"); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-paired:
		if n != 1 {
			t.Fatalf("paired %d", n)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("not paired")
	}
	if len(seen) != 1 || seen[0].Format != "pdf" || seen[0].SpaceID != w.repo.id || seen[0].MediaType != "application/pdf" {
		t.Fatalf("documents: %+v", seen)
	}
	_, files, _ := w.repo.snapshot(ctx, "")
	fig, ok := files["flows/.mt.assets/Flow Chart/figure-0001.png"]
	if !ok || fig.Virtual == nil || fig.Virtual.Type != "image/png" {
		t.Fatalf("figure not kept beside the page: %+v", fig)
	}
	if _, ok := files["flows/.mt.assets/Flow Chart.pdf"]; !ok {
		t.Fatal("original not moved into .mt.assets/")
	}
	page := w.do(ctx, "read", Input{Path: "flows/Flow Chart.md"}, "").(ReadResult)
	if !strings.Contains(page.File.Text, "](.mt.assets/Flow%20Chart/figure-0001.png)") || !strings.HasPrefix(page.File.Text, "---\noriginal: .mt.assets/Flow Chart.pdf\nconverter: test-compactor 1\n") {
		t.Fatalf("page: %q", page.File.Text)
	}
	figureObjects := 0
	for key := range objects.objects {
		if strings.Contains(key, ".docling-") && strings.HasSuffix(key, "/figure-0001.png") {
			figureObjects++
			if sha, ok := isDoclingKey(key[strings.LastIndex(key[:strings.Index(key, ".docling-")], "/")+1:]); !ok || len(sha) != 64 {
				t.Errorf("figure object not swept with its content: %s", key)
			}
		}
	}
	if figureObjects != 1 {
		t.Fatalf("figure objects: %d", figureObjects)
	}

	// An original kept in assets/ isn't converted by itself, by reads or by
	// search: its page holds its text (0.115.1).
	before := len(seen)
	put("flows/assets/Old Report.pdf", []byte("%PDF-1.4 old report"), "")
	w.do(ctx, "read", Input{Path: "flows/assets/Old Report.pdf"}, "")
	w.do(ctx, "search", Input{Query: "anything"}, "")
	select {
	case err := <-converted:
		t.Fatalf("an original in assets/ was converted: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if len(seen) != before {
		t.Fatal("an original in assets/ went to the converter")
	}
	if !inAssetsFolder("assets/a.pdf") || !inAssetsFolder("x/assets/y/a.pdf") || inAssetsFolder("myassets/a.pdf") {
		t.Fatal("inAssetsFolder")
	}

	// A picture isn't converted by itself; asked (Convert to Markdown), it is,
	// and the Viewer pairs it: the server doesn't.
	before = len(seen)
	put("photos/greek.png", testPNG, "image/png")
	select {
	case err := <-converted:
		t.Fatalf("a picture was converted unasked: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if len(seen) != before {
		t.Fatal("a picture went to the converter unasked")
	}
	if pic := w.do(ctx, "read", Input{Path: "photos/greek.png"}, "").(ReadResult); strings.Contains(pic.File.Text, "Καλημέρα") {
		t.Fatalf("picture read before asking: %q", pic.File.Text)
	}
	if _, err := w.s.convertAgain(ctx, w.repo, "photos/greek.png", "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := wait("png"); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-paired:
		t.Fatalf("the server paired a picture (%d)", n)
	case <-time.After(300 * time.Millisecond):
	}
	pic := w.do(ctx, "read", Input{Path: "photos/greek.png"}, "").(ReadResult)
	if pic.File.Text != "Καλημέρα κόσμε\n" || !strings.Contains(pic.Note, "converted by the document converter") {
		t.Fatalf("picture read: %q %q", pic.File.Text, pic.Note)
	}

	// The converter's own trouble is tried again soon, not a day later.
	put("flows/busy.pdf", []byte("%PDF-1.4 busy"), "")
	var soon doclingRetrySoon
	if err := wait("busy"); !errors.As(err, &soon) {
		t.Fatalf("busy: %v", err)
	}

	// A format the converter doesn't list is left alone.
	before = len(seen)
	put("sheets/a.xlsx", []byte("PK\x03\x04 sheet"), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	select {
	case err := <-converted:
		t.Fatalf("xlsx converted: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if len(seen) != before {
		t.Fatal("xlsx sent to the converter")
	}
}

func TestConverterFigureRules(t *testing.T) {
	ok := extension.ConvertedFigure{Name: "figure-0001.png", PNG: testPNG}
	if err := checkFigures(extension.Converted{Figures: []extension.ConvertedFigure{ok}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]extension.ConvertedFigure{
		{{Name: "../x.png", PNG: testPNG}},
		{{Name: "figure-0001.png", PNG: []byte("GIF89a")}},
		{ok, ok},
	} {
		if checkFigures(extension.Converted{Figures: bad}) == nil {
			t.Errorf("accepted %v", bad[0].Name)
		}
	}
	if got := pageFigures("a ![](assets/figure-0002.png) b", "My Report"); got != "a ![](.mt.assets/My%20Report/figure-0002.png) b" {
		t.Errorf("page links: %q", got)
	}
	if sha, ok := isDoclingKey(strings.Repeat("a", 64) + ".docling-abcdef012345/figure-0003.png"); !ok || sha != strings.Repeat("a", 64) {
		t.Error("figure key not recognised")
	}
	if _, ok := isDoclingKey(strings.Repeat("a", 64) + ".docling-abcdef012345/other.png"); ok {
		t.Error("stray object recognised")
	}
	noConvert := func(context.Context, extension.ConvertDocument) (extension.Converted, error) {
		return extension.Converted{}, nil
	}
	s := &Service{}
	for _, c := range []extension.Converter{
		{Version: "x", Formats: []string{"pdf"}},
		{Version: "two\nlines", Formats: []string{"pdf"}, Convert: noConvert},
		{Version: "x", Formats: []string{"PDF"}, Convert: noConvert},
	} {
		if s.validConverter(&c) == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

// TestConverterSpaces: a converter that takes only some spaces leaves the
// others' files unconverted (plain text, as before a converter is known).
func TestConverterSpaces(t *testing.T) {
	w, _, _, _ := webWorld(t)
	allowed := ""
	hook := &extension.Converter{Version: "test-compactor 1", Formats: []string{"pdf"},
		Spaces: func(id string) bool { return id == allowed },
		Convert: func(context.Context, extension.ConvertDocument) (extension.Converted, error) {
			return extension.Converted{}, nil
		}}
	if err := w.s.validConverter(hook); err != nil {
		t.Fatal(err)
	}
	q := newDoclingQueue(w.s, converterSettings(hook))
	v := VirtualInfo{SHA256: strings.Repeat("a", 64), Size: 10, Type: "application/pdf"}
	if q.wants(w.repo, v) {
		t.Fatal("a space the converter doesn't take is converted")
	}
	allowed = w.repo.id
	if !q.wants(w.repo, v) {
		t.Fatal("a space the converter takes is not converted")
	}
	hook.Spaces = nil
	if !q.wants(w.repo, v) {
		t.Fatal("a converter without Spaces should take every space")
	}
}
