package service

// Vault report (0.131.0, Obsidian release D): GET .../vault-report?folder=
// checks a folder that holds an Obsidian vault, imported from a zip
// (obsidian_import.go) or synced in, and says what to look at: the links
// that don't reach a file, the Obsidian features Collumii doesn't show the
// way Obsidian does, and Obsidian's own folders found there. Slate Viewer
// writes the answer into a note (vaultReport.ts). The desktop answers the
// same from the files on disk (vault.rs); testdata/obsidian-vault.json holds
// the cases both must agree on.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// The most links and files of one kind a report lists.
const (
	maxReportLinks = 1000
	maxReportFiles = 200
)

// VaultLink is a link that reaches no file: in File, written as Link.
type VaultLink struct {
	File string `json:"file"`
	Link string `json:"link"`
}

// VaultFeature is one kind of thing Collumii doesn't show as Obsidian does,
// and the files that use it.
type VaultFeature struct {
	Kind  string   `json:"kind"`
	Files []string `json:"files"`
	Count int      `json:"count"`
}

// VaultReport answers GET .../vault-report.
type VaultReport struct {
	Space           string         `json:"space,omitempty"`
	Folder          string         `json:"folder"`
	Notes           int            `json:"notes"`
	OtherFiles      int            `json:"otherFiles"`
	ObsidianFolders []string       `json:"obsidianFolders"`
	Unresolved      []VaultLink    `json:"unresolved"`
	UnresolvedCount int            `json:"unresolvedCount"`
	Unsupported     []VaultFeature `json:"unsupported"`
}

// vaultFeatureKinds is the order kinds are reported in.
var vaultFeatureKinds = []string{"canvas", "base", "excalidraw", "kanban", "dataview", "tasks", "query", "templater", "templateWords"}

var templateWordPattern = regexp.MustCompile(`\{\{(date|time|title)(:[^}\n]*)?\}\}`)

// vaultReportName is the note Slate Viewer writes the report to; a check
// leaves it (and its numbered copies) out.
const vaultReportName = "Obsidian import report"

func isVaultReportFile(p string) bool {
	base := path.Base(p)
	return strings.HasPrefix(base, vaultReportName) && isMarkdownPath(base)
}

// noteFeatures are the kinds a note's text uses.
func noteFeatures(text string) []string {
	found := map[string]bool{}
	body, _, front := noteFrontMatter(text)
	for _, line := range strings.Split(front, "\n") {
		key := strings.TrimSpace(strings.SplitN(line, ":", 2)[0])
		switch {
		case !strings.Contains(line, ":"):
		case key == "excalidraw-plugin":
			found["excalidraw"] = true
		case key == "kanban-plugin":
			found["kanban"] = true
		}
	}
	fence := ""
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if fence != "" {
			if indent <= 3 && strings.HasPrefix(trimmed, fence) && strings.TrimSpace(strings.TrimLeft(trimmed, fence[:1])) == "" {
				fence = ""
			}
			continue
		}
		if indent <= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			n := 0
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			fence = trimmed[:n]
			info := strings.Fields(strings.ToLower(trimmed[n:]))
			if len(info) > 0 {
				switch info[0] {
				case "dataview", "dataviewjs":
					found["dataview"] = true
				case "tasks":
					found["tasks"] = true
				case "query":
					found["query"] = true
				}
			}
			continue
		}
		if strings.Contains(line, "<%") && strings.Contains(line, "%>") {
			found["templater"] = true
		}
		if templateWordPattern.MatchString(line) {
			found["templateWords"] = true
		}
	}
	var kinds []string
	for _, k := range vaultFeatureKinds {
		if found[k] {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

// fileFeature is the kind a file is by its name alone, or "".
func fileFeature(p string) string {
	lower := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lower, ".canvas"):
		return "canvas"
	case strings.HasSuffix(lower, ".base"):
		return "base"
	case strings.HasSuffix(lower, ".excalidraw") || strings.HasSuffix(lower, ".excalidraw.md"):
		return "excalidraw"
	}
	return ""
}

// buildVaultReport checks folder ("" or "a/b/") of a space whose files are
// paths (all of them) and texts (the Markdown files' text, by path; files
// missing from texts are not read, such as virtual ones).
func buildVaultReport(folder string, paths []string, texts map[string]string) VaultReport {
	rep := VaultReport{Folder: folder, ObsidianFolders: []string{}, Unresolved: []VaultLink{}, Unsupported: []VaultFeature{}}
	sort.Strings(paths)
	var shown []string
	obsidian := map[string]bool{}
	exists := map[string]bool{}
	folders := map[string]bool{}
	for _, p := range paths {
		if strings.HasPrefix(p, folder) {
			rel := p[len(folder):]
			segments := strings.Split(rel, "/")
			for i, segment := range segments[:len(segments)-1] {
				if lower := strings.ToLower(segment); lower == ".obsidian" || lower == ".trash" {
					obsidian[strings.Join(segments[:i+1], "/")+"/"] = true
					break
				}
			}
		}
		if hiddenPath(p) {
			continue
		}
		shown = append(shown, p)
		exists[p] = true
		for _, f := range folderChain(p) {
			folders[strings.TrimSuffix(f, "/")] = true
		}
	}
	for f := range obsidian {
		rep.ObsidianFolders = append(rep.ObsidianFolders, f)
	}
	sort.Strings(rep.ObsidianFolders)
	// Aliases come from the notes of the folder.
	facts := map[string]noteFacts{}
	aliases := map[string][]string{}
	var notes []string
	features := map[string][]string{}
	for _, p := range shown {
		if !strings.HasPrefix(p, folder) || isFolderFile(p) || isVaultReportFile(p) {
			continue
		}
		if kind := fileFeature(p); kind != "" {
			features[kind] = append(features[kind], p)
		}
		text, ok := texts[p]
		if !isMarkdownPath(p) || !ok {
			rep.OtherFiles++
			continue
		}
		rep.Notes++
		notes = append(notes, p)
		f := parseNote(text)
		facts[p] = f
		for _, a := range f.Aliases {
			key := strings.ToLower(a)
			aliases[key] = append(aliases[key], p)
		}
		for _, kind := range noteFeatures(text) {
			if kind == "excalidraw" && fileFeature(p) == "excalidraw" {
				continue
			}
			features[kind] = append(features[kind], p)
		}
	}
	resolver := newWikiResolver(shown, aliases)
	for _, p := range notes {
		dir := ""
		if i := strings.LastIndexByte(p, '/'); i >= 0 {
			dir = p[:i+1]
		}
		seen := map[string]bool{}
		add := func(link string) {
			if seen[link] {
				return
			}
			seen[link] = true
			rep.UnresolvedCount++
			if len(rep.Unresolved) < maxReportLinks {
				rep.Unresolved = append(rep.Unresolved, VaultLink{File: p, Link: link})
			}
		}
		f := facts[p]
		for _, w := range f.Wiki {
			if resolver.resolve(w.Name, dir) == "" {
				add(w.Name)
			}
		}
		for _, l := range f.Links {
			target, isFolder, ok := resolveLink(dir, l.path)
			switch {
			case !ok:
				add(l.path)
			case isFolder || folders[target]:
				if !folders[target] {
					add(l.path)
				}
			case !exists[target]:
				add(l.path)
			}
		}
	}
	for _, kind := range vaultFeatureKinds {
		files := uniqueSorted(features[kind])
		if len(files) == 0 {
			continue
		}
		f := VaultFeature{Kind: kind, Count: len(files), Files: files}
		if len(files) > maxReportFiles {
			f.Files = files[:maxReportFiles]
		}
		rep.Unsupported = append(rep.Unsupported, f)
	}
	return rep
}

func uniqueSorted(items []string) []string {
	sort.Strings(items)
	out := items[:0]
	for i, s := range items {
		if i == 0 || s != items[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// vaultReport checks folder of a space at its current state.
func (s *Service) vaultReport(ctx context.Context, r *repository, space, folder string) (VaultReport, error) {
	if folder != "" && (!strings.HasSuffix(folder, "/") || !validPath(strings.TrimSuffix(folder, "/"))) {
		return VaultReport{}, invalid("folder is a folder of this space ending in /, such as Notes/, or \"\" for the top of the space.")
	}
	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return VaultReport{}, err
	}
	paths := make([]string, 0, len(files))
	var hashes []string
	for p, f := range files {
		paths = append(paths, p)
		if strings.HasPrefix(p, folder) && isMarkdownPath(p) && f.Virtual == nil && f.Record == nil && !hiddenPath(p) {
			hashes = append(hashes, f.Blob)
		}
	}
	if folder != "" {
		inside := false
		for _, p := range paths {
			if strings.HasPrefix(p, folder) {
				inside = true
				break
			}
		}
		if !inside {
			return VaultReport{}, missing()
		}
	}
	blobs, err := r.blobs(ctx, hashes)
	if err != nil {
		return VaultReport{}, err
	}
	texts := map[string]string{}
	for p, f := range files {
		if b, ok := blobs[f.Blob]; ok && f.Virtual == nil && f.Record == nil && strings.HasPrefix(p, folder) && isMarkdownPath(p) {
			texts[p] = string(b)
		}
	}
	rep := buildVaultReport(folder, paths, texts)
	rep.Space = space
	return rep, nil
}

// serveVaultReport handles GET .../vault-report?folder=.
func (h *httpAdapter) serveVaultReport(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	for k, values := range q {
		if k != "folder" || len(values) != 1 {
			err = errors.New("unknown")
		}
	}
	if err != nil {
		sendError(w, invalid("Send folder (ending in /, or empty for the top of the space) once."))
		return
	}
	rep, err := h.service.vaultReport(r.Context(), repo, space, q.Get("folder"))
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, rep)
}
