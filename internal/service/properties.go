package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
)

// Note properties (0.132.0, Obsidian parity release F). A note's properties
// are its front matter keys. A template may say what type each one is, in a
// properties: block of its front matter that new files leave out (it is a
// template-only key, templates.go):
//
//	properties:
//	  status: choice open | doing | done
//	  due: date
//	  done: tick
//	  owner: text read-only
//
// Types are text, number, date, time, tick, list and choice (with its
// options); read-only keeps a property out of Slate's editors. GET
// .../properties?folder= answers what the folder's templates declare (its
// default template first, then its templates list) and every property name
// the space's notes use, with how many notes use it and the type their
// values suggest, so Slate's property editor and grids can offer them.

const (
	maxPropertyNotes   = 5000
	maxPropertiesUsed  = 300
	maxPropertyOptions = 50
)

// PropertySpec is one declared property.
type PropertySpec struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Options  []string `json:"options,omitempty"`
	ReadOnly bool     `json:"readOnly,omitempty"`
}

// PropertyUse is one property name the space's notes use.
type PropertyUse struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Count int    `json:"count"`
}

// PropertiesResult answers GET .../properties.
type PropertiesResult struct {
	Space     string         `json:"space,omitempty"`
	Folder    string         `json:"folder"`
	Templates []string       `json:"templates"`
	Declared  []PropertySpec `json:"declared"`
	Used      []PropertyUse  `json:"used"`
	Truncated bool           `json:"truncated,omitempty"`
}

// propertyTypeNames maps the words a template may use to a type.
var propertyTypeNames = map[string]string{
	"text": "text", "number": "number", "date": "date", "time": "time",
	"tick": "tick", "checkbox": "tick", "boolean": "tick",
	"list": "list", "tags": "list", "multitext": "list",
	"choice": "choice", "select": "choice",
}

// parsePropertySpec reads one line of a properties: block; ok is false for a
// name or type it can't use, which is then left out.
func parsePropertySpec(name, spec string) (PropertySpec, bool) {
	name = unquoteFrontMatter(strings.TrimSpace(name))
	if name == "" || strings.ContainsAny(name, "\n\r") {
		return PropertySpec{}, false
	}
	spec = strings.TrimSpace(spec)
	word, rest, _ := strings.Cut(spec, " ")
	typ, ok := propertyTypeNames[strings.ToLower(strings.TrimSuffix(word, ","))]
	if !ok {
		return PropertySpec{}, false
	}
	out := PropertySpec{Name: name, Type: typ}
	rest = strings.TrimSpace(rest)
	lower := strings.ToLower(rest)
	for _, flag := range []string{"read-only", "readonly"} {
		if strings.HasSuffix(lower, flag) {
			out.ReadOnly = true
			rest = strings.TrimRight(strings.TrimSpace(rest[:len(rest)-len(flag)]), ", ")
			break
		}
	}
	if typ == "choice" {
		for _, option := range strings.Split(rest, "|") {
			if option = unquoteFrontMatter(strings.TrimSpace(option)); option != "" && len(out.Options) < maxPropertyOptions {
				out.Options = append(out.Options, option)
			}
		}
		if len(out.Options) == 0 {
			return PropertySpec{}, false
		}
	}
	return out, true
}

// templateProperties are the properties a template's front matter declares.
func templateProperties(text string) []PropertySpec {
	out := []PropertySpec{}
	lines := strings.Split(strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff"), "\n")
	if len(lines) < 2 || strings.TrimRight(lines[0], " \t") != "---" {
		return out
	}
	in := false
	for _, line := range lines[1:] {
		if t := strings.TrimRight(line, " \t"); t == "---" || t == "..." {
			break
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			key, value, _ := strings.Cut(line, ":")
			in = strings.TrimSpace(key) == "properties" && strings.TrimSpace(value) == ""
			continue
		}
		if !in {
			continue
		}
		name, spec, ok := cutPropertyName(strings.TrimSpace(line))
		if !ok {
			continue
		}
		if p, ok := parsePropertySpec(name, spec); ok {
			out = append(out, p)
		}
	}
	return out
}

// cutPropertyName splits "name: spec", where the name may be quoted and hold
// a colon.
func cutPropertyName(t string) (string, string, bool) {
	if t != "" && (t[0] == '"' || t[0] == '\'') {
		if end := strings.IndexByte(t[1:], t[0]); end >= 0 {
			rest := strings.TrimSpace(t[end+2:])
			if strings.HasPrefix(rest, ":") {
				return t[:end+2], rest[1:], true
			}
		}
		return "", "", false
	}
	return strings.Cut(t, ":")
}

// inferPropertyType is the type a property's values suggest (each note's
// values in turn), as the data sources describe a field.
func inferPropertyType(values [][]string) string {
	rows := make([]queryRow, 0, len(values))
	for _, v := range values {
		rows = append(rows, queryRow{values: map[string][]string{"p": v}})
	}
	switch t := describeField("p", rows).Type; t {
	case "boolean":
		return "tick"
	default:
		return t
	}
}

// buildProperties is the answer from the folder's template texts (default
// first) and the notes' texts by path.
func buildProperties(templates []string, notes map[string]string) ([]PropertySpec, []PropertyUse) {
	declared := []PropertySpec{}
	seen := map[string]bool{}
	for _, text := range templates {
		for _, p := range templateProperties(text) {
			if !seen[p.Name] {
				seen[p.Name] = true
				declared = append(declared, p)
			}
		}
	}
	values := map[string][][]string{}
	for _, text := range notes {
		for k, v := range markdownRowValues(text) {
			if k == "" || templateOnlyKeys[k] {
				continue
			}
			values[k] = append(values[k], v)
		}
	}
	used := make([]PropertyUse, 0, len(values))
	for k, v := range values {
		used = append(used, PropertyUse{Name: k, Type: inferPropertyType(v), Count: len(v)})
	}
	sort.Slice(used, func(i, j int) bool {
		if used[i].Count != used[j].Count {
			return used[i].Count > used[j].Count
		}
		return used[i].Name < used[j].Name
	})
	if len(used) > maxPropertiesUsed {
		used = used[:maxPropertiesUsed]
	}
	return declared, used
}

// propertiesCache keeps the last answers' used names by the notes' blobs.
type propertiesCache struct {
	mu      sync.Mutex
	entries map[string][]PropertyUse
}

var spacePropertiesCache propertiesCache

func (c *propertiesCache) get(key string) ([]PropertyUse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[key]
	return v, ok
}

func (c *propertiesCache) put(key string, v []PropertyUse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= 32 {
		c.entries = map[string][]PropertyUse{}
	}
	c.entries[key] = v
}

// propertyNote reports whether a file's front matter counts: a shown
// Markdown file kept in Git.
func propertyNote(p string, f record) bool {
	if f.Record != nil || f.Virtual != nil || hiddenPath(p) || isFolderFile(p) {
		return false
	}
	ext := strings.ToLower(path.Ext(p))
	return ext == ".md" || ext == ".markdown"
}

func (s *Service) properties(ctx context.Context, r *repository, space, folder string) (PropertiesResult, error) {
	if folder != "" && (!strings.HasSuffix(folder, "/") || strings.HasPrefix(folder, "/") || strings.Contains("/"+folder, "/../") || strings.Contains("/"+folder, "/./")) {
		return PropertiesResult{}, invalid("folder ends in / (or is empty for the top of the space) and stays inside it.")
	}
	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return PropertiesResult{}, err
	}
	tpl, err := r.templatesOf(ctx, files, folder)
	if err != nil {
		return PropertiesResult{}, err
	}
	order := []string{}
	if tpl.Default != "" {
		order = append(order, tpl.Default)
	}
	for _, p := range tpl.Templates {
		if p != tpl.Default {
			order = append(order, p)
		}
	}
	templateTexts := []string{}
	var templateBlobs []string
	for _, p := range order {
		if f, ok := files[p]; ok && f.Record == nil && f.Virtual == nil {
			templateBlobs = append(templateBlobs, f.Blob)
		}
	}
	if len(templateBlobs) > 0 {
		texts, err := r.blobs(ctx, templateBlobs)
		if err != nil {
			return PropertiesResult{}, err
		}
		for _, b := range templateBlobs {
			templateTexts = append(templateTexts, string(texts[b]))
		}
	}
	declared, _ := buildProperties(templateTexts, nil)

	var paths []string
	for p, f := range files {
		if propertyNote(p, f) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	truncated := len(paths) > maxPropertyNotes
	if truncated {
		paths = paths[:maxPropertyNotes]
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", r.path)
	for _, p := range paths {
		fmt.Fprintf(h, "%s\x00%s\x00", p, files[p].Blob)
	}
	key := hex.EncodeToString(h.Sum(nil))
	used, ok := spacePropertiesCache.get(key)
	if !ok {
		notes := map[string]string{}
		for start := 0; start < len(paths); start += 500 {
			end := min(start+500, len(paths))
			var blobs []string
			for _, p := range paths[start:end] {
				blobs = append(blobs, files[p].Blob)
			}
			texts, err := r.blobs(ctx, blobs)
			if err != nil {
				return PropertiesResult{}, err
			}
			for _, p := range paths[start:end] {
				notes[p] = string(texts[files[p].Blob])
			}
		}
		_, used = buildProperties(nil, notes)
		spacePropertiesCache.put(key, used)
	}
	return PropertiesResult{Space: space, Folder: folder, Templates: order, Declared: declared, Used: used, Truncated: truncated}, nil
}

// serveProperties handles GET .../properties?folder=.
func (h *httpAdapter) serveProperties(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	for k, values := range q {
		if k != "folder" || len(values) != 1 {
			err = fmt.Errorf("unknown")
		}
	}
	if err != nil {
		sendError(w, invalid("Send folder (ending in /, or empty for the top of the space) once."))
		return
	}
	out, err := h.service.properties(r.Context(), repo, space, q.Get("folder"))
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, out)
}
