package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"metatrash.com/metatrash/extension"
)

// textPDF makes a small PDF with one line of text a page ("" for a page
// with no text, as a scanned page has none).
func textPDF(pages ...string) []byte {
	var objs []string
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 4+2*i)
	}
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, text := range pages {
		stream := ""
		if text != "" {
			stream = fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
		}
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return []byte(b.String())
}

func TestTextPages(t *testing.T) {
	if n, ok := textPages("Quarterly report for the plant hire team\f" + "Second page with plenty of words here\f"); n != 2 || !ok {
		t.Fatalf("two text pages: %d %v", n, ok)
	}
	if n, ok := textPages("Quarterly report for the plant hire team\f 2 \f"); n != 2 || ok {
		t.Fatalf("a page with only its number: %d %v", n, ok)
	}
	if _, ok := textPages(""); ok {
		t.Fatal("no text at all")
	}
}

// TestTextLayerPDF: with a converter extension, a PDF with text on every page
// and no pictures is read on this server; a scanned page sends it to the
// converter, and so does Convert again.
func TestTextLayerPDF(t *testing.T) {
	reader := newTextLayerReader(findPDFToText(), findPDFImages())
	if reader == nil {
		t.Skip("poppler-utils (pdftotext, pdfimages) not installed")
	}
	w, _, _, _ := webWorld(t)
	ctx := context.Background()
	var sent []string
	hook := &extension.Converter{Version: "test-compactor 1", Formats: []string{"pdf"},
		Convert: func(ctx context.Context, doc extension.ConvertDocument) (extension.Converted, error) {
			sent = append(sent, doc.SHA256)
			return extension.Converted{Markdown: "# From the converter\n"}, nil
		}}
	if err := w.s.validConverter(hook); err != nil {
		t.Fatal(err)
	}
	settings := converterSettings(hook)
	settings.textLayer = reader
	q := newDoclingQueue(w.s, settings)
	converted := make(chan error, 10)
	q.done = func(_ string, err error) { converted <- err }
	paired := make(chan int, 10)
	q.paired = func(n int, err error) {
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("pairing: %v", err)
		}
		paired <- n
	}
	w.runner.docling = q
	qctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); q.wait() }()
	q.start(qctx)
	wait := func(what string) {
		t.Helper()
		select {
		case err := <-converted:
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
		case <-time.After(time.Minute):
			t.Fatalf("%s did not finish", what)
		}
	}
	put := func(path string, body []byte) {
		t.Helper()
		head, _ := w.repo.head(ctx)
		if _, err := w.s.putVirtual(ctx, w.repo, w.repo.id, path, head, body, "application/pdf", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	readText := func(path string) string {
		t.Helper()
		select {
		case <-paired:
		case <-time.After(time.Minute):
			t.Fatal("not paired")
		}
		return w.do(ctx, "read", Input{Path: path}, "").(ReadResult).File.Text
	}

	put("notes/plain.pdf", textPDF("Plant hire terms and conditions apply here", "Payment is due within thirty days of invoice"))
	wait("plain")
	if len(sent) != 0 {
		t.Fatalf("a text PDF went to the converter: %d", len(sent))
	}
	if text := readText("notes/plain.md"); !strings.Contains(text, "Plant hire terms") || !strings.Contains(text, "thirty days") {
		t.Fatalf("plain page: %q", text)
	}

	put("notes/scanned.pdf", textPDF("Cover page with its own words on it", ""))
	wait("scanned")
	if len(sent) != 1 {
		t.Fatalf("a PDF with a page without text was not sent to the converter: %d", len(sent))
	}

	// Convert again wants the converter's reading.
	if _, err := w.s.convertAgain(ctx, w.repo, "notes/.mt.assets/plain.pdf", "u1", true); err != nil {
		t.Fatal(err)
	}
	wait("again")
	if len(sent) != 2 {
		t.Fatalf("Convert again didn't go to the converter: %d", len(sent))
	}
}
