package service

import (
	"bufio"
	"context"
	"log"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// PDFs with a text layer (0.152.0, Dave 2026-12-22). With a converter
// extension (the Runpod compactor) every PDF used to go to it, a plain text
// PDF too, waiting for a worker to start and paying for one. Now a PDF whose
// every page has text and that has no pictures is read on this server with
// poppler-utils' pdftotext, at once. Scanned pages (no text) and PDFs with
// pictures (figures to keep, text inside them) still go to the converter, and
// so does Convert again: someone asking again wants the converter's reading
// (headings and tables), not the same text.

// textLayerMinChars is the fewest letters or digits a page needs to count as
// having text; a scanned page has none, or a page number at most.
const textLayerMinChars = 20

// textLayerReader reads PDFs' own text.
type textLayerReader struct {
	text   pdfFileTextFunc
	images string // pdfimages
}

// newTextLayerReader is nil without either program.
func newTextLayerReader(pdftotext, pdfimages string) *textLayerReader {
	if pdftotext == "" || pdfimages == "" {
		return nil
	}
	return &textLayerReader{text: pdfFileToText(pdftotext), images: pdfimages}
}

// findPDFImages returns pdfimages' path, or "" when it is not installed.
func findPDFImages() string {
	path, err := exec.LookPath("pdfimages")
	if err != nil {
		return ""
	}
	return path
}

// pictures counts the pictures in the PDF in file name (pdfimages -list:
// two heading lines, then one line a picture).
func (t *textLayerReader) pictures(ctx context.Context, name string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfTextTimout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.images, "-list", "-l", "500", name)
	cmd.Env = []string{}
	var out limitedBuffer
	out.limit = 1 << 20
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil && !out.full {
		return 0, err
	}
	n := 0
	sc := bufio.NewScanner(strings.NewReader(out.String()))
	for i := 0; sc.Scan(); i++ {
		if i >= 2 && strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	if out.full {
		n++
	}
	return n, nil
}

// textPages splits pdftotext's output into pages and reports whether every
// page has text. Its output ends each page with a form feed.
func textPages(raw string) (pages int, everyPage bool) {
	parts := strings.Split(raw, "\f")
	if len(parts) > 1 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		parts = parts[:len(parts)-1]
	}
	for _, p := range parts {
		chars := 0
		for _, r := range p {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				chars++
			}
		}
		if chars < textLayerMinChars {
			return len(parts), false
		}
	}
	return len(parts), len(parts) > 0
}

// read returns the PDF's Markdown when it can be read here: text on every
// page, no pictures, not cut short. ok false sends it to the converter.
func (t *textLayerReader) read(ctx context.Context, name string) (text string, pages int, ok bool) {
	if n, err := t.pictures(ctx, name); err != nil || n > 0 {
		return "", 0, false
	}
	raw, err := t.text(ctx, name)
	if err != nil || strings.HasSuffix(raw, "(the rest of the document is left out)") {
		return "", 0, false
	}
	pages, every := textPages(raw)
	if !every || pages >= maxPDFPages {
		return "", pages, false
	}
	return pdfMarkdown(raw), pages, true
}

// convertTextLayer converts j on this server when it is a PDF with a text
// layer (see above); ok false hands it to the converter extension.
func (q *doclingQueue) convertTextLayer(ctx context.Context, j doclingJob, dir string) (string, bool) {
	t := q.settings.textLayer
	if t == nil || j.fresh || j.info.Type != "application/pdf" || j.info.Size > q.settings.maxBytes {
		return "", false
	}
	name := filepath.Join(dir, "document.pdf")
	if err := q.fetch(ctx, j, name); err != nil {
		return "", false
	}
	started := time.Now()
	text, pages, ok := t.read(ctx, name)
	if !ok {
		return "", false
	}
	log.Printf("docling: space %s, file %.12s: read on this server from its text layer (%d pages, %.1fs)", j.r.id, j.info.SHA256, pages, time.Since(started).Seconds())
	return text, true
}
