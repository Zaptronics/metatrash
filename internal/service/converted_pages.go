package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Converted pages (0.134.0, Obsidian parity release E). A paired page
// (docling_pair.go) starts with front matter that says where it came from:
//
//	---
//	original: .mt.assets/report.pdf
//	converter: collumii-compactor 1
//	converted: 2026-12-11
//	hash: sha256:…
//	---
//
// original is relative to the page; hash is of the text after the front
// matter as it was written, so converting again can tell whether someone
// has edited the page since. Pages paired before 0.134.0 start with a line
// "> [Open original PDF](assets/report.pdf)" instead; they are still read.
// When a page takes an upload's place, links to the upload now go to the
// page (redirectLinks). Slate Viewer shows a Converted / Original switch and
// Convert Again from this front matter.

// convertedHash is the hash a converted page records of its text.
func convertedHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// yamlScalar writes s as a YAML value, quoted when YAML would read it as
// something else.
func yamlScalar(s string) string {
	plain := s != "" && !strings.ContainsAny(s, ":#{}[],&*!|>'\"%@`\n\r\t") && strings.TrimSpace(s) == s &&
		!strings.ContainsAny(s[:1], "-?")
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no", "null", "~", "on", "off":
		plain = false
	}
	if plain {
		return s
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// convertedFrontMatter is a converted page's front matter.
func convertedFrontMatter(original, converter string, at time.Time, body string) string {
	return "---\noriginal: " + yamlScalar(original) + "\nconverter: " + yamlScalar(converter) +
		"\nconverted: " + at.UTC().Format("2006-01-02") + "\nhash: " + convertedHash(body) + "\n---\n"
}

// convertedPage is what a converted page says of itself.
type convertedPage struct {
	// Original is the original's space path.
	Original string
	// Hash is the recorded hash; "" for a page paired before 0.134.0.
	Hash string
	// Body is the text after the front matter (or the old link line).
	Body string
	// front is the front matter block as written, with its closing line.
	front string
}

// frontMatterBlock splits text into its front matter (with both --- lines
// and the line ending after the closing one) and the rest; ok false when
// it has none.
func frontMatterBlock(text string) (front, rest string, ok bool) {
	t := strings.TrimPrefix(text, "\ufeff")
	if !strings.HasPrefix(t, "---\n") && !strings.HasPrefix(t, "---\r\n") {
		return "", text, false
	}
	i := strings.Index(t, "\n") + 1
	for i < len(t) {
		j := strings.Index(t[i:], "\n")
		line := t[i:]
		next := len(t)
		if j >= 0 {
			line, next = t[i:i+j], i+j+1
		}
		if l := strings.TrimRight(line, "\r"); l == "---" || l == "..." {
			return t[:next], t[next:], true
		}
		i = next
	}
	return "", text, false
}

// frontMatterValue is a top-level key's value in a front matter block,
// unquoted.
func frontMatterValue(front, key string) (string, bool) {
	for _, line := range strings.Split(front, "\n") {
		line = strings.TrimRight(line, "\r")
		name, value, ok := strings.Cut(line, ":")
		if !ok || name != key {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			var s string
			if json.Unmarshal([]byte(value), &s) == nil {
				return s, true
			}
		}
		if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			return strings.ReplaceAll(value[1:len(value)-1], "''", "'"), true
		}
		return value, true
	}
	return "", false
}

// oldPairLink is the first line of a page paired before 0.134.0.
const oldPairLinkStart = "> [Open original "

// readConvertedPage reads a converted page at pagePath; ok false when the
// text isn't one.
func readConvertedPage(pagePath, text string) (convertedPage, bool) {
	if front, rest, ok := frontMatterBlock(text); ok {
		original, has := frontMatterValue(front, "original")
		if !has || original == "" {
			return convertedPage{}, false
		}
		target, _, ok := resolveLink(fileFolder(pagePath), original)
		if !ok {
			return convertedPage{}, false
		}
		hash, _ := frontMatterValue(front, "hash")
		return convertedPage{Original: target, Hash: hash, Body: rest, front: front}, true
	}
	t := strings.TrimPrefix(text, "\ufeff")
	if !strings.HasPrefix(t, oldPairLinkStart) {
		return convertedPage{}, false
	}
	line, rest, _ := strings.Cut(t, "\n")
	open := strings.LastIndex(line, "](")
	if open < 0 || !strings.HasSuffix(strings.TrimRight(line, "\r"), ")") {
		return convertedPage{}, false
	}
	link := strings.TrimSuffix(strings.TrimRight(line, "\r")[open+2:], ")")
	if unescaped, err := url.PathUnescape(link); err == nil {
		link = unescaped
	}
	target, _, ok := resolveLink(fileFolder(pagePath), link)
	if !ok {
		return convertedPage{}, false
	}
	return convertedPage{Original: target, Body: strings.TrimLeft(rest, "\r\n")}, true
}

// setFrontMatterKeys sets top-level keys in a front matter block (with its
// --- lines), keeping every other line; keys not there go before the
// closing line, in the order given.
func setFrontMatterKeys(front string, keys []string, values map[string]string) string {
	nl := "\n"
	if strings.Contains(front, "\r\n") {
		nl = "\r\n"
	}
	lines := strings.Split(strings.TrimRight(front, "\r\n"), "\n")
	done := map[string]bool{}
	for i, line := range lines[1 : len(lines)-1] {
		name, _, ok := strings.Cut(strings.TrimRight(line, "\r"), ":")
		if v, set := values[name]; ok && set {
			lines[i+1] = name + ": " + v
			done[name] = true
		}
	}
	closing := lines[len(lines)-1]
	lines = lines[:len(lines)-1]
	for _, k := range keys {
		if !done[k] {
			lines = append(lines, k+": "+values[k])
		}
	}
	lines = append(lines, closing)
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	return strings.Join(lines, nl) + nl
}

// converterName names the converter in a page's front matter.
func (q *doclingQueue) converterName() string {
	if q.settings.hook != nil {
		return q.settings.hook.Version
	}
	version, _ := q.identity()
	if version == "" {
		return "docling"
	}
	return version
}

// redirectLinks rewrites, in one commit after head, the links of the
// space's notes that reach from (an upload now kept in .mt.assets/) so
// they reach to (its page). It returns the new head, unchanged when no
// link needed it.
func (r *repository) redirectLinks(ctx context.Context, head, from, to string, github map[string]bool) (string, *LinkChange, error) {
	now, files, err := r.snapshot(ctx, "")
	if err != nil {
		return head, nil, err
	}
	if now != head {
		return head, nil, fmt.Errorf("the space changed meanwhile")
	}
	texts := map[string]string{}
	changes, result, err := r.moveLinks(ctx, files, pathMoves{from: from, to: to}, map[string]string{}, texts, github)
	if err != nil || len(changes) == 0 {
		return head, result, err
	}
	state, err := r.commitFiles(ctx, head, files, texts, nil, changes, "Links to "+path.Base(from)+" now go to "+path.Base(to))
	if err != nil {
		return head, result, err
	}
	return state, result, nil
}

// ReconvertResult is POST .../reconvert's answer.
type ReconvertResult struct {
	Path     string   `json:"path"`
	Original string   `json:"original"`
	Edited   bool     `json:"edited"`
	Figures  int      `json:"figures,omitempty"`
	OldState string   `json:"oldState"`
	NewState string   `json:"newState"`
	Skipped  []string `json:"skipped,omitempty"`
}

type reconvertRequest struct {
	Path      string `json:"path"`
	IfInState string `json:"ifInState"`
	// Replace confirms replacing a page that was edited since it was
	// converted (or whose edits can't be told: paired before 0.134.0).
	Replace bool `json:"replace,omitempty"`
}

// reconvert writes a converted page again from its original's newest
// conversion (POST .../convert?path=<original> makes one). A page edited
// since it was converted is refused with page_edited unless replace is
// set; History keeps the edited text.
func (s *Service) reconvert(ctx context.Context, r *repository, in reconvertRequest) (ReconvertResult, error) {
	q := s.docling()
	if q == nil {
		return ReconvertResult{}, problem(503, "docling_unavailable", "This server doesn't run a converter.")
	}
	if !validPath(in.Path) || !isMarkdownPath(in.Path) {
		return ReconvertResult{}, invalid("path must be a converted page (a .md file).")
	}
	if !hashPattern.MatchString(in.IfInState) {
		return ReconvertResult{}, invalid("ifInState must be a commit hash from read/list.")
	}
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return ReconvertResult{}, err
	}
	f, ok := files[in.Path]
	if ok && head != in.IfInState {
		// Only the page itself matters: other files may change meanwhile.
		_, then, err := r.snapshot(ctx, in.IfInState)
		if err != nil {
			return ReconvertResult{}, problem(409, "conflict", "Read the page again and try again.")
		}
		if was, had := then[in.Path]; !had || was.Blob != f.Blob {
			return ReconvertResult{}, problem(409, "conflict", path.Base(in.Path)+" changed since you read it. Read it again and try again.")
		}
	}
	if !ok || f.Virtual != nil {
		return ReconvertResult{}, problem(404, "not_found", "File or revision not found.")
	}
	b, err := r.blob(ctx, f.Blob)
	if err != nil {
		return ReconvertResult{}, err
	}
	page, ok := readConvertedPage(in.Path, string(b))
	if !ok {
		return ReconvertResult{}, problem(422, "not_converted_page", path.Base(in.Path)+" doesn't say which file it was converted from.")
	}
	of, ok := files[page.Original]
	if !ok || of.Virtual == nil {
		return ReconvertResult{}, problem(404, "original_missing", "Its original, "+page.Original+", isn't in the space any more.")
	}
	v := *of.Virtual
	if refused := q.convertible(r, page.Original, v); refused != nil {
		return ReconvertResult{}, refused
	}
	edited := page.Hash == "" || convertedHash(page.Body) != page.Hash
	if edited && !in.Replace {
		why := path.Base(in.Path) + " was changed after it was converted."
		if page.Hash == "" {
			why = path.Base(in.Path) + " was converted before Collumii kept track of edits, so it may have been changed since."
		}
		return ReconvertResult{}, problem(409, "page_edited", why+" Converting again replaces its text; History keeps the old one.")
	}
	text, ok, converting := q.text(ctx, r, v)
	if !ok {
		if converting {
			return ReconvertResult{}, problem(409, "converting", "The original is still being converted. Try again when it's done.")
		}
		return ReconvertResult{}, problem(409, "not_converted", "The original hasn't been converted yet: convert it first.")
	}
	github, err := r.githubFolders(ctx, files, nil)
	if err != nil {
		return ReconvertResult{}, err
	}
	if githubFolderAround(github, fileFolder(in.Path)) != "" {
		return ReconvertResult{}, problem(409, "github_folder", "This folder mirrors GitHub: convert it there.")
	}
	dir, name := path.Split(in.Path)
	stem := strings.TrimSuffix(name, path.Ext(name))
	result := ReconvertResult{Path: in.Path, Original: page.Original, Edited: edited, OldState: head}
	body := text
	if q.settings.hook != nil {
		if names := textFigures(text); len(names) > 0 {
			folder := figureFolder(dir, stem)
			var missing []string
			for _, n := range names {
				if _, have := files[folder+n]; !have {
					missing = append(missing, n)
				}
			}
			if len(missing) > 0 {
				if head, err = q.pairFigures(ctx, r, v, head, folder, in.Path, missing, github); err != nil {
					return ReconvertResult{}, err
				}
			}
			result.Figures = len(names)
			body = pageFigures(text, stem)
		}
	}
	var out string
	if page.front != "" {
		values := map[string]string{"converter": yamlScalar(q.converterName()), "converted": time.Now().UTC().Format("2006-01-02"), "hash": convertedHash(body)}
		out = setFrontMatterKeys(page.front, []string{"converter", "converted", "hash"}, values) + body
	} else {
		rel := relativePath(fileFolder(in.Path), page.Original)
		out = convertedFrontMatter(rel, q.converterName(), time.Now(), body) + body
	}
	if int64(len(out)) > r.limits.MaxFileBytes {
		return ReconvertResult{}, problem(413, "file_too_large", "Its Markdown is larger than a file in this space may be.")
	}
	written, err := s.dispatchRepository(ctx, r, r.id, "write", Input{Path: in.Path, Text: &out, IfInState: head})
	if err != nil {
		return ReconvertResult{}, err
	}
	result.NewState = written.(WriteResult).NewState
	return result, nil
}

// serveReconvert is POST .../reconvert.
func (h *httpAdapter) serveReconvert(w http.ResponseWriter, r *http.Request, repo *repository) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		sendError(w, problem(415, "invalid_request", "Use application/json."))
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		sendError(w, problem(413, "payload_too_large", "Request exceeds the byte limit."))
		return
	}
	var body reconvertRequest
	if !validUnicodeJSON(b) || noDuplicateKeys(b) != nil || strictJSON(b, &body) != nil {
		sendError(w, invalid(`Send {"path": "report.md", "ifInState": "..."}, and "replace": true to replace an edited page.`))
		return
	}
	identity, _ := r.Context().Value(mcpIdentityKey{}).(mcpIdentity)
	author, ok := authorOf(r.Context())
	if identity.oauth == nil || identity.oauth.UserID == "" || !ok || author.Kind != "person" {
		sendError(w, problem(403, "forbidden", "Only a person signed in can convert a page again."))
		return
	}
	value, err := h.service.reconvert(r.Context(), repo, body)
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, value)
}
