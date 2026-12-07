package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"metatrash.com/metatrash/extension"
)

// A converter extension (extension.Converter) converts documents in place of
// agents.docling: Company sends them to a GPU service. The queue, the
// Markdown objects, reads, search, activity and pairing stay Core's; only
// the conversion itself is the extension's. Its figures are kept beside the
// Markdown, by content hash and converter:
//
//	files/<space ID>/<sha256>.docling-<converter>/figure-0001.png
//
// and when an upload is paired they become virtual files beside its page:
// assets/report/figure-0001.png for report.md.

const (
	defaultConverterMaxMB   = 50
	defaultConverterTimeout = 40 * time.Minute
)

var (
	converterFormatPattern = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
	figureNamePattern      = regexp.MustCompile(`^figure-[0-9]{4}\.png$`)
	figureLinkPattern      = regexp.MustCompile(`\]\(assets/(figure-[0-9]{4}\.png)\)`)
	pngSignature           = []byte("\x89PNG\r\n\x1a\n")
)

// validConverter checks a module's converter; only one module may set one.
func (s *Service) validConverter(c *extension.Converter) error {
	if s.converterHook() != nil {
		return fmt.Errorf("only one extension may convert documents")
	}
	if c.Convert == nil {
		return fmt.Errorf("Convert is required")
	}
	if c.Version == "" || len(c.Version) > 200 || strings.ContainsAny(c.Version, "\r\n") || !isPrintable(c.Version) {
		return fmt.Errorf("Version must be one printable line")
	}
	if len(c.Formats) == 0 {
		return fmt.Errorf("Formats are required")
	}
	for _, f := range c.Formats {
		if !converterFormatPattern.MatchString(f) {
			return fmt.Errorf("format %q is not a lower-case extension", f)
		}
	}
	if c.MaxBytes < 0 || c.MaxBytes > maxVirtualBytes {
		return fmt.Errorf("MaxBytes must be 0 to %d", int64(maxVirtualBytes))
	}
	if c.Workers < 0 || c.Workers > 8 {
		return fmt.Errorf("Workers must be 0 to 8")
	}
	if c.Timeout != 0 && (c.Timeout < time.Minute || c.Timeout > 2*time.Hour) {
		return fmt.Errorf("Timeout must be 1 minute to 2 hours")
	}
	return nil
}

func isPrintable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// converterHook is the extension converting documents, if any.
func (s *Service) converterHook() *extension.Converter {
	for i := range s.extensions {
		if s.extensions[i].Converter != nil {
			return s.extensions[i].Converter
		}
	}
	return nil
}

// converterSettings are the queue's settings for a converter extension.
func converterSettings(c *extension.Converter) *doclingSettings {
	d := &doclingSettings{hook: c, version: c.Version + " formats " + strings.Join(c.Formats, ","), pair: true,
		maxBytes: c.MaxBytes, workers: c.Workers, timeout: c.Timeout, ocr: "auto"}
	d.ident = doclingIdent(d.version)
	if d.maxBytes == 0 {
		d.maxBytes = defaultConverterMaxMB << 20
	}
	if d.workers == 0 {
		d.workers = 1
	}
	if d.timeout == 0 {
		d.timeout = defaultConverterTimeout
	}
	return d
}

// figureKey names a stored figure of v's conversion.
func (q *doclingQueue) figureKey(r *repository, v VirtualInfo, name string) string {
	return strings.TrimSuffix(q.key(r, v), ".md") + "/" + name
}

// convertHook converts j with the extension and stores its figures; the
// caller stores the Markdown it returns.
func (q *doclingQueue) convertHook(ctx context.Context, j doclingJob) (string, error) {
	c := q.settings.hook
	ctx, cancel := context.WithTimeout(ctx, q.settings.timeout)
	defer cancel()
	doc := extension.ConvertDocument{SpaceID: j.r.id, SHA256: j.info.SHA256, Size: j.info.Size,
		Format: doclingFormats[j.info.Type].ext, MediaType: j.info.Type,
		Open: func(ctx context.Context) (io.ReadCloser, error) {
			body, _, err := q.s.openVirtual(ctx, j.r, j.info)
			return body, err
		}}
	out, err := c.Convert(ctx, doc)
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", doclingRetrySoon{fmt.Errorf("took longer than %s", q.settings.timeout)}
		}
		if errors.Is(err, extension.ErrConvertLater) {
			return "", doclingRetrySoon{err}
		}
		return "", err
	}
	if err := checkFigures(out); err != nil {
		return "", err
	}
	store, _ := q.s.spaceFiles()
	for _, f := range out.Figures {
		if err := store.put(ctx, q.figureKey(j.r, j.info, f.Name), "image/png", f.PNG); err != nil {
			return "", doclingRetrySoon{fmt.Errorf("storing a figure failed")}
		}
	}
	return out.Markdown, nil
}

// checkFigures holds a converter to Converted's figure rules.
func checkFigures(out extension.Converted) error {
	if len(out.Figures) > extension.MaxConvertedFigures {
		return fmt.Errorf("the converter returned too many figures")
	}
	seen := map[string]bool{}
	var total int64
	for _, f := range out.Figures {
		if !figureNamePattern.MatchString(f.Name) || seen[f.Name] {
			return fmt.Errorf("the converter returned an invalid figure name")
		}
		if len(f.PNG) > extension.MaxConvertedFigureBytes || !bytes.HasPrefix(f.PNG, pngSignature) {
			return fmt.Errorf("the converter returned an invalid figure")
		}
		seen[f.Name] = true
		total += int64(len(f.PNG))
	}
	if total > extension.MaxConvertedFiguresSize {
		return fmt.Errorf("the converter's figures are too large together")
	}
	return nil
}

// textFigures are the figure names text links, in order, once each.
func textFigures(text string) []string {
	var names []string
	seen := map[string]bool{}
	for _, m := range figureLinkPattern.FindAllStringSubmatch(text, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			names = append(names, m[1])
		}
	}
	return names
}

// pageFigures points a paired page's figure links at the folder its figures
// are kept in: assets/<stem>/figure-0001.png beside <stem>.md.
func pageFigures(text, stem string) string {
	folder := url.PathEscape(assetsFolderName) + "/" + url.PathEscape(stem) + "/"
	return figureLinkPattern.ReplaceAllString(text, "]("+folder+"$1)")
}

// figureFolder is where a paired page's figures are kept.
func figureFolder(dir, stem string) string {
	return path.Join(dir, assetsFolderName, stem) + "/"
}

// pairFigures keeps a paired page's figures as virtual files in folder, in
// one commit after head, and returns the new head.
func (q *doclingQueue) pairFigures(ctx context.Context, r *repository, v VirtualInfo, head, folder, page string, names []string, github map[string]bool) (string, error) {
	store, _ := q.s.spaceFiles()
	if store == nil {
		return "", fmt.Errorf("no space-files bucket")
	}
	now, files, err := r.snapshot(ctx, "")
	if err != nil {
		return "", err
	}
	if now != head {
		return "", fmt.Errorf("the space changed meanwhile")
	}
	readOnly, err := r.readOnlyRules(ctx, files, nil)
	if err != nil {
		return "", err
	}
	who := writerOf(ctx)
	type kept struct {
		path string
		info VirtualInfo
	}
	var all []kept
	var size int64
	for _, name := range names {
		p := folder + name
		if _, taken := files[p]; taken {
			return "", fmt.Errorf("%s already exists", p)
		}
		if level := fileLock(readOnly, p); blocks(level, who) {
			return "", fmt.Errorf("%s is locked", p)
		}
		b, err := store.get(ctx, q.figureKey(r, v, name))
		if err != nil {
			return "", fmt.Errorf("a figure is missing")
		}
		info, err := q.s.storeVirtual(ctx, r, p, b, "image/png", "")
		if err != nil {
			return "", err
		}
		size += info.Size
		all = append(all, kept{p, info})
	}
	if virtualSpaceBytes(files, "")+size > maxVirtualPerSpace {
		return "", fmt.Errorf("its figures would take the space's virtual files over %d GB", maxVirtualPerSpace>>30)
	}
	texts := map[string]string{}
	var changes []commitChange
	var paths []string
	for _, k := range all {
		id, err := randomHex(16)
		if err != nil {
			return "", err
		}
		info := k.info
		pointer := info.pointer()
		files[k.path] = record{File: File{ID: id, Path: k.path, Bytes: int64(len(pointer)), Deletable: true, Virtual: &info}}
		texts[k.path] = pointer
		changes = append(changes, commitChange{id, "create", k.path})
		paths = append(paths, k.path)
	}
	added, err := addFolderFiles(files, texts, github, r.rootAgents, paths...)
	if err != nil {
		return "", err
	}
	changes = append(changes, added...)
	return r.commitFiles(ctx, head, files, texts, nil, changes, "Figures of "+path.Base(page))
}
