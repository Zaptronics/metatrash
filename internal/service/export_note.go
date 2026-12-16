package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Export a note as Word, PDF or HTML (0.143.0, Obsidian release I), with
// Pandoc (https://pandoc.org) on the server's own CPU; PDF through Typst
// (https://typst.app). Both are single programs the server's administrator
// installs (deploy/pandoc/install.sh) and names in global.export; without
// them the route answers 404 export_unavailable.
//
//	POST .../export-note  {"path": "Notes/Plan.md", "format": "docx" | "pdf" | "html", "markdown"?: "..."}
//
// The answer is the file, as an attachment. markdown, when sent, is the text
// to export (the client's own Markdown with Obsidian syntax already turned
// into plain Markdown: Slate Viewer's lib/pandoc.ts); without it the file's
// text as saved. path names the note: its folder is where its pictures are
// found and its name names the download.
//
// Nothing the note says reaches outside the space. Pandoc first only parses
// the Markdown (raw HTML, raw TeX and raw blocks off, so none of it is
// passed through); the server then walks the document, drops anything raw
// that is left, and swaps every picture for a copy of a file of this space
// (read from Git or its bucket, never the disk or the web) or, when it isn't
// one, its words. Only then does Pandoc write the file, in a fresh folder of
// its own with the pictures beside it, and Typst draws a PDF with that folder
// as its root. One run at a time by default, each stopped after
// timeoutSeconds.

// exportConfig is global.export in the spaces configuration.
type exportConfig struct {
	Enabled bool `json:"enabled"`
	// Pandoc is the absolute path of the pandoc program (3.1 or later).
	Pandoc string `json:"pandoc"`
	// Typst is the absolute path of the typst program, for PDF; without it
	// PDF is refused and Word and HTML still work.
	Typst string `json:"typst,omitempty"`
	// MaxRunning is how many exports run at once (default 1, 1 to 8).
	MaxRunning int `json:"maxRunning,omitempty"`
	// TimeoutSeconds stops one export (default 60, 5 to 300).
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// MemoryMB caps Pandoc's heap (default 512, 64 to 4096).
	MemoryMB int `json:"memoryMB,omitempty"`
	// TempDir holds each export's folder; the system's by default.
	TempDir string `json:"tempDir,omitempty"`
}

func (c *exportConfig) check() error {
	if c == nil || !c.Enabled {
		return nil
	}
	if c.Pandoc == "" || !filepath.IsAbs(c.Pandoc) {
		return fmt.Errorf("export.pandoc must be the absolute path of the pandoc program")
	}
	if c.Typst != "" && !filepath.IsAbs(c.Typst) {
		return fmt.Errorf("export.typst must be the absolute path of the typst program")
	}
	if c.MaxRunning == 0 {
		c.MaxRunning = 1
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 60
	}
	if c.MemoryMB == 0 {
		c.MemoryMB = 512
	}
	if c.MaxRunning < 1 || c.MaxRunning > 8 {
		return fmt.Errorf("export.maxRunning must be 1 to 8")
	}
	if c.TimeoutSeconds < 5 || c.TimeoutSeconds > 300 {
		return fmt.Errorf("export.timeoutSeconds must be 5 to 300")
	}
	if c.MemoryMB < 64 || c.MemoryMB > 4096 {
		return fmt.Errorf("export.memoryMB must be 64 to 4096")
	}
	if c.TempDir != "" && !filepath.IsAbs(c.TempDir) {
		return fmt.Errorf("export.tempDir must be an absolute path")
	}
	return nil
}

// exportEngine runs Pandoc and Typst.
type exportEngine struct {
	cfg     exportConfig
	running chan struct{}
}

var pandocVersionPattern = regexp.MustCompile(`(?m)^pandoc(?:\.exe)? (\d+)\.(\d+)`)
var typstVersionPattern = regexp.MustCompile(`^typst (\d+)\.(\d+)\.`)

// newExportEngine checks the programs answer as Pandoc 3.1+ and Typst 0.12+.
func newExportEngine(ctx context.Context, cfg exportConfig) (*exportEngine, error) {
	version := func(program string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, "--version")
		cmd.Env = []string{}
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	out, err := version(cfg.Pandoc)
	if err != nil {
		return nil, fmt.Errorf("export: %s --version: %w", cfg.Pandoc, err)
	}
	m := pandocVersionPattern.FindStringSubmatch(out)
	if m == nil || !atLeast(m[1], m[2], 3, 1) {
		return nil, fmt.Errorf("export: Pandoc 3.1 or later is needed, %s answered %q", cfg.Pandoc, firstLine(out))
	}
	if cfg.Typst != "" {
		out, err := version(cfg.Typst)
		if err != nil {
			return nil, fmt.Errorf("export: %s --version: %w", cfg.Typst, err)
		}
		m := typstVersionPattern.FindStringSubmatch(out)
		if m == nil || !atLeast(m[1], m[2], 0, 12) {
			return nil, fmt.Errorf("export: Typst 0.12 or later is needed, %s answered %q", cfg.Typst, firstLine(out))
		}
	}
	return &exportEngine{cfg: cfg, running: make(chan struct{}, cfg.MaxRunning)}, nil
}

func atLeast(major, minor string, wantMajor, wantMinor int) bool {
	a, _ := strconv.Atoi(major)
	b, _ := strconv.Atoi(minor)
	return a > wantMajor || a == wantMajor && b >= wantMinor
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

const (
	// exportMaxMarkdown caps the text sent or read for one export.
	exportMaxMarkdown = 2 << 20
	// exportMaxPictures, exportMaxPicture and exportMaxPictureBytes cap the
	// pictures copied in: how many, each, and all together.
	exportMaxPictures     = 200
	exportMaxPicture      = 20 << 20
	exportMaxPictureBytes = 80 << 20
	// exportMaxOutput caps the file sent back.
	exportMaxOutput = 100 << 20
	// Exports per client, and per space, in each ten minutes.
	exportNotesPerClient, exportNotesPerSpace, exportNotesWindow = 30, 120, 600
)

// exportFormats are the formats offered: content type and file extension.
var exportFormats = map[string]struct{ kind, ext string }{
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".docx"},
	"pdf":  {"application/pdf", ".pdf"},
	"html": {"text/html; charset=utf-8", ".html"},
}

// exportPictureTypes are the pictures copied into an export, by extension.
var exportPictureTypes = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".webp": true}

// pandocReader is Pandoc's Markdown with everything that passes text
// through untouched turned off (raw HTML, raw TeX, ```{=format} blocks),
// with no front matter or title block (the client strips front matter), and
// ==highlights== on.
const pandocReader = "markdown-raw_html-raw_tex-raw_attribute-yaml_metadata_block-pandoc_title_block+mark"

type exportNoteRequest struct {
	Path     string  `json:"path"`
	Format   string  `json:"format"`
	Markdown *string `json:"markdown"`
}

// serveExportNote handles POST .../export-note.
func (h *httpAdapter) serveExportNote(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	engine := h.service.export
	if engine == nil {
		sendError(w, problem(404, "export_unavailable", "Exporting to Word, PDF and HTML isn't set up on this server."))
		return
	}
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	var in exportNoteRequest
	if err := readJSONBody(w, r, exportMaxMarkdown*2+4096, &in); err != nil {
		if err == errBadBody {
			err = invalid(`Send {"path": "<the note>", "format": "docx", "pdf" or "html"}, and "markdown" to export that text instead of the saved file.`)
		}
		sendError(w, err)
		return
	}
	format, ok := exportFormats[in.Format]
	if !ok {
		sendError(w, invalid(`format is "docx", "pdf" or "html".`))
		return
	}
	if in.Format == "pdf" && engine.cfg.Typst == "" {
		sendError(w, problem(404, "export_unavailable", "Exporting to PDF isn't set up on this server (it needs Typst). Word and HTML work, or print the note and save it as a PDF."))
		return
	}
	if !validPath(in.Path) {
		sendError(w, invalid("Invalid path."))
		return
	}
	if in.Markdown != nil && len(*in.Markdown) > exportMaxMarkdown {
		sendError(w, problem(413, "payload_too_large", "A note of at most 2 MB can be exported."))
		return
	}
	if err := h.service.rates.reserve(allowance{"export-note:" + h.client(r), exportNotesPerClient, exportNotesWindow}, allowance{"export-note:" + space, exportNotesPerSpace, exportNotesWindow}); err != nil {
		sendError(w, err)
		return
	}
	timeout := time.Duration(engine.cfg.TimeoutSeconds) * time.Second
	allowLong(w, timeout+2*time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), timeout+time.Minute)
	defer cancel()
	state, files, err := repo.snapshot(ctx, "")
	if err != nil {
		sendError(w, err)
		return
	}
	note, ok := files[in.Path]
	if !ok {
		sendError(w, missing())
		return
	}
	// A record shows each reader only what it lets them see, and a virtual
	// file is not a note: neither is exported.
	if note.Record != nil || note.Virtual != nil {
		sendError(w, invalid("Only a Markdown note can be exported."))
		return
	}
	var text string
	if in.Markdown != nil {
		text = *in.Markdown
	} else {
		if note.Bytes > exportMaxMarkdown {
			sendError(w, invalid("Only a Markdown note can be exported."))
			return
		}
		body, err := repo.blob(ctx, note.Blob)
		if err != nil {
			sendError(w, err)
			return
		}
		text = string(stripFrontMatter(body))
	}
	pictures := func(ctx context.Context, path string) ([]byte, error) {
		f, ok := files[path]
		if !ok || f.Record != nil {
			return nil, errExportNoPicture
		}
		if f.Virtual != nil {
			if f.Virtual.Size > exportMaxPicture {
				return nil, errExportNoPicture
			}
			if store, _ := h.service.spaceFiles(); store == nil {
				return nil, errExportNoPicture
			}
			body, _, err := h.service.openVirtual(ctx, repo, *f.Virtual)
			if err != nil {
				return nil, err
			}
			defer body.Close()
			return readCapped(body, exportMaxPicture)
		}
		if f.Bytes > exportMaxPicture {
			return nil, errExportNoPicture
		}
		return repo.blob(ctx, f.Blob)
	}
	title := strings.TrimSuffix(pathpkg.Base(in.Path), pathpkg.Ext(in.Path))
	out, err := engine.export(ctx, text, in.Format, title, pathpkg.Dir(in.Path), pictures)
	if err != nil {
		sendError(w, err)
		return
	}
	name := title + format.ext
	w.Header().Set("Content-Type", format.kind)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(out)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Never shown from this site: it is a download.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("X-Metatrash-State", state)
	w.WriteHeader(200)
	_, _ = w.Write(out)
}

var errExportNoPicture = errors.New("not a picture of the space")

// readCapped reads at most limit bytes, refusing more.
func readCapped(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errExportNoPicture
	}
	return b, nil
}

// stripFrontMatter takes a leading YAML front matter block off.
func stripFrontMatter(b []byte) []byte {
	text := bytes.TrimPrefix(b, []byte("\ufeff"))
	if !bytes.HasPrefix(text, []byte("---\n")) && !bytes.HasPrefix(text, []byte("---\r\n")) {
		return b
	}
	lines := bytes.SplitAfter(text, []byte("\n"))
	for i := 1; i < len(lines); i++ {
		line := bytes.TrimRight(lines[i], "\r\n")
		if bytes.Equal(line, []byte("---")) || bytes.Equal(line, []byte("...")) {
			return bytes.Join(lines[i+1:], nil)
		}
	}
	return b
}

// pictureSource reads one picture of the space by its path.
type pictureSource func(ctx context.Context, path string) ([]byte, error)

// export turns Markdown into the format: parse, make safe, write.
func (e *exportEngine) export(ctx context.Context, markdown, format, title, folder string, pictures pictureSource) ([]byte, error) {
	select {
	case e.running <- struct{}{}:
	case <-ctx.Done():
		return nil, problem(503, "busy", "Exports are busy. Try again in a minute.")
	}
	defer func() { <-e.running }()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(e.cfg.TimeoutSeconds)*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp(e.cfg.TempDir, "metatrash-export-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.Mkdir(filepath.Join(dir, "media"), 0o700); err != nil {
		return nil, err
	}
	ast, err := e.run(ctx, dir, strings.NewReader(markdown), e.cfg.Pandoc, e.pandocArgs("--sandbox", "-f", pandocReader, "-t", "json")...)
	if err != nil {
		return nil, err
	}
	safe, err := safeExportAST(ctx, ast, folder, pictures, dir)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "note.json"), safe, 0o600); err != nil {
		return nil, err
	}
	var outName string
	switch format {
	case "docx":
		outName = "note.docx"
		_, err = e.run(ctx, dir, nil, e.cfg.Pandoc, e.pandocArgs("-f", "json", "-t", "docx", "--resource-path=.", "-o", outName, "note.json")...)
	case "html":
		// MathML, not MathJax: nothing is fetched from the web, and the page
		// needs no script.
		outName = "note.html"
		_, err = e.run(ctx, dir, nil, e.cfg.Pandoc, e.pandocArgs("-f", "json", "-t", "html5", "--standalone", "--embed-resources", "--mathml", "--resource-path=.", "--metadata=pagetitle:"+title, "-o", outName, "note.json")...)
	case "pdf":
		if _, err = e.run(ctx, dir, nil, e.cfg.Pandoc, e.pandocArgs("--sandbox", "-f", "json", "-t", "typst", "--standalone", "-o", "note.typ", "note.json")...); err != nil {
			break
		}
		// The folder is Typst's root: a picture or file outside it can't be
		// read, and no packages are looked up but the folder's own (none).
		outName = "note.pdf"
		_, err = e.run(ctx, dir, nil, e.cfg.Typst, "compile", "--root", dir, "--package-path", filepath.Join(dir, "packages"), "--package-cache-path", filepath.Join(dir, "packages"), "note.typ", outName)
	default:
		return nil, invalid("Unknown format.")
	}
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(filepath.Join(dir, outName))
	if err != nil {
		return nil, err
	}
	if info.Size() > exportMaxOutput {
		return nil, problem(413, "payload_too_large", "The exported file would be over 100 MB.")
	}
	return os.ReadFile(filepath.Join(dir, outName))
}

func (e *exportEngine) pandocArgs(args ...string) []string {
	// Pandoc's heap is capped, so a note can't take the server's memory.
	return append([]string{"+RTS", "-M" + strconv.Itoa(e.cfg.MemoryMB) + "m", "-RTS"}, args...)
}

// run runs a program in dir with nothing of the server's environment, and
// returns its output; its error output becomes the message of a failure.
func (e *exportEngine) run(ctx context.Context, dir string, stdin io.Reader, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "LANG=C.UTF-8", "XDG_CACHE_HOME=" + dir}
	cmd.Stdin = stdin
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = exportMaxOutput, 64<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, problem(504, "timeout", "The export took too long and was stopped. A shorter note, or fewer pictures, may work.")
	}
	if stdout.full {
		return nil, problem(413, "payload_too_large", "The exported file would be too large.")
	}
	if err != nil {
		log.Printf("export: %s failed: %v: %s", filepath.Base(program), err, firstLine(strings.TrimSpace(stderr.String())))
		return nil, problem(422, "export_failed", "The note could not be exported: "+exportProblem(stderr.String()))
	}
	return stdout.Bytes(), nil
}

var exportFolderPattern = regexp.MustCompile(`\S*metatrash-export-\S*`)

// exportProblem is the first useful line of a program's error output, with
// the export folder's path taken out.
func exportProblem(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "[WARNING]") {
			continue
		}
		line = exportFolderPattern.ReplaceAllString(line, "…")
		if len(line) > 200 {
			line = line[:200] + "…"
		}
		return line
	}
	return "the converter gave no reason."
}

// safeExportAST walks Pandoc's JSON document: raw blocks and raw text are
// dropped, and every picture becomes a copy of a file of the space in
// dir/media (named media/picture-0001.png and so on) or, when it is not one
// (a web address, outside the space, not a picture, too big), its words.
func safeExportAST(ctx context.Context, ast []byte, folder string, pictures pictureSource, dir string) ([]byte, error) {
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(ast))
	d.UseNumber()
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("export: Pandoc's document: %w", err)
	}
	// Nothing comes in from metadata: the reader reads none, and the server
	// sets the HTML title itself.
	doc["meta"] = map[string]any{}
	copied := map[string]string{}
	total := 0
	var walkErr error
	var walk func(v any) any
	walk = func(v any) any {
		switch n := v.(type) {
		case []any:
			for i := range n {
				n[i] = walk(n[i])
			}
			return n
		case map[string]any:
			switch n["t"] {
			case "RawBlock":
				return map[string]any{"t": "Plain", "c": []any{}}
			case "RawInline":
				return map[string]any{"t": "Str", "c": ""}
			case "Image":
				c, _ := n["c"].([]any)
				if len(c) != 3 {
					return map[string]any{"t": "Str", "c": ""}
				}
				target, _ := c[2].([]any)
				src := ""
				if len(target) == 2 {
					src, _ = target[0].(string)
				}
				words := walk(c[1])
				local, ok := copied[src]
				if !ok && walkErr == nil {
					local = ""
					if p := exportPicturePath(folder, src); p != "" && len(copied) < exportMaxPictures {
						body, err := pictures(ctx, p)
						switch {
						case err == nil && total+len(body) <= exportMaxPictureBytes:
							total += len(body)
							local = fmt.Sprintf("media/picture-%04d%s", len(copied)+1, strings.ToLower(pathpkg.Ext(p)))
							if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(local)), body, 0o600); err != nil {
								walkErr = err
							}
						case err != nil && !errors.Is(err, errExportNoPicture) && ctx.Err() != nil:
							walkErr = ctx.Err()
						}
					}
					copied[src] = local
				}
				if local == "" {
					// Its words stand in for it.
					return map[string]any{"t": "Span", "c": []any{[]any{"", []any{}, []any{}}, words}}
				}
				title := ""
				if len(target) == 2 {
					title, _ = target[1].(string)
				}
				return map[string]any{"t": "Image", "c": []any{c[0], words, []any{local, title}}}
			}
			for k, child := range n {
				if k != "t" {
					n[k] = walk(child)
				}
			}
			return n
		}
		return v
	}
	doc["blocks"] = walk(doc["blocks"])
	if walkErr != nil {
		return nil, walkErr
	}
	return json.Marshal(doc)
}

// exportPicturePath is the space path a picture's address names, from the
// note's folder, or "" when it names no picture of the space: a web or other
// address, a path leaving the space, a file that isn't a picture.
func exportPicturePath(folder, src string) string {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(src, "//") || strings.Contains(src, "\\") {
		return ""
	}
	if i := strings.IndexAny(src, ":/?#"); i >= 0 && src[i] == ':' {
		return "" // a scheme: https:, data:, file: ...
	}
	if i := strings.IndexAny(src, "?#"); i >= 0 {
		src = src[:i]
	}
	if unescaped, err := url.PathUnescape(src); err == nil {
		src = unescaped
	}
	var p string
	if strings.HasPrefix(src, "/") {
		p = pathpkg.Clean(strings.TrimLeft(src, "/"))
	} else {
		if folder == "." {
			folder = ""
		}
		p = pathpkg.Clean(pathpkg.Join(folder, src))
	}
	if p == "." || strings.HasPrefix(p, "../") || p == ".." || !validPath(p) {
		return ""
	}
	if !exportPictureTypes[strings.ToLower(pathpkg.Ext(p))] {
		return ""
	}
	return p
}
