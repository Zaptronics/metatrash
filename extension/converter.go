package extension

import (
	"context"
	"errors"
	"io"
	"time"
)

// Converter turns uploaded documents into Markdown in place of Core's own
// Docling converter (agents.docling): a module that converts elsewhere, such
// as on a GPU service, sets Hooks.Converter. At most one module may set it.
// Core still decides what to convert, keeps the Markdown beside the content
// (files/<space ID>/<sha256>.docling-<id>.md, never in Git), serves it to
// reads and search, and pairs uploads (report.pdf moves to
// assets/report.pdf, report.md takes its place). It needs agents.downloads,
// where virtual files live; with a Converter, agents.docling is ignored.
type Converter struct {
	// Version names the converter in one printable line, such as
	// "collumii-compactor 1". A new Version makes new Markdown for every
	// file read or uploaded after the change.
	Version string
	// Formats are the file types it takes, by extension: pdf, docx, pptx,
	// xlsx, and the pictures jpg, png and tiff. Pictures are converted for
	// reads and search but never paired: a photo stays a picture.
	Formats []string
	// MaxBytes is the largest file sent (default 50 MB, at most the largest
	// virtual file).
	MaxBytes int64
	// Workers is how many files convert at once (default 1, 1 to 8).
	Workers int
	// Timeout bounds one conversion, including any wait for a machine
	// (default 40 minutes, 1 minute to 2 hours).
	Timeout time.Duration
	// Spaces, when set, limits conversion to the owned spaces it accepts (by
	// space ID), for a trial or a staged switch. Files in other spaces are not
	// converted at all: reads and search use their plain text, as before a
	// converter is known.
	Spaces func(spaceID string) bool
	// Convert converts one document. An error wrapping ErrConvertLater (the
	// service is down, busy or out of time) tries the file again in 15
	// minutes; any other error is the document's, tried again a day later,
	// three times at most. Error texts are shown to the space's members in
	// its activity, so never put a secret, a URL or document content in one.
	Convert func(ctx context.Context, doc ConvertDocument) (Converted, error)
}

// ConvertDocument is one file to convert.
type ConvertDocument struct {
	SpaceID string
	// SHA256 is the content's hex SHA-256; Size its length in bytes.
	SHA256 string
	Size   int64
	// Format is one of Converter.Formats; MediaType the file's type.
	Format, MediaType string
	// Open streams the content; close what it returns.
	Open func(ctx context.Context) (io.ReadCloser, error)
}

// Converted is a conversion's result.
type Converted struct {
	// Markdown is the document's text. A figure appears as an image link to
	// assets/<figure name>, such as ![](assets/figure-0001.png).
	Markdown string
	// Figures are the pictures the Markdown links, PNG only, named
	// figure-0001.png, figure-0002.png and so on: at most 200, 20 MB each,
	// 100 MB together. When an upload is paired they are kept beside its
	// page, as assets/<page name>/figure-0001.png.
	Figures []ConvertedFigure
}

// ConvertedFigure is one figure of a Converted document.
type ConvertedFigure struct {
	Name string
	PNG  []byte
}

// ErrConvertLater marks a failure of the converter, not of the document.
var ErrConvertLater = errors.New("the converter is unavailable just now")

// Figure limits (Converted.Figures).
const (
	MaxConvertedFigures     = 200
	MaxConvertedFigureBytes = 20 << 20
	MaxConvertedFiguresSize = 100 << 20
)
