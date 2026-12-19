package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Changing data without editing the page (0.148.0).
//
// A space member has one of three levels: read_only, read_data or
// read_write. Someone with read_data works with a space's data the way its
// bases, Kanban boards, calendars and task lists offer it, without Editing:
// they set and clear notes' properties and add notes that hold only
// properties. They cannot change a note's text, a form, a lens or base, a
// folder's settings, or any other file. Every other write route still needs
// read_write, so nothing they send there gets through.
//
// The website does not send the note's new text here, only what to change:
// the service reads the note as it is now, changes only those front matter
// keys and commits it as the person. So a data change never overwrites what
// an editor is typing: live documents are committed first and pick the
// change up as any outside change.
//
//	POST /api/v1/site/spaces/{space}/data
//	  {"action": "properties", "path": "Jobs/Fix tap.md", "set": {"status": "done"}, "remove": ["due"]}
//	  {"action": "create", "folder": "Jobs/", "name": "Fix tap", "properties": {"status": "open"}}
//
// Editors (read_write) may use it too, with only the checks on the request
// itself. For read_data the service also refuses:
//
//   - anything that isn't a Markdown note, AGENTS.md, and dot names;
//   - templates (a properties: block), forms and their filed copies (form or
//     submittedAt): filed copies move through reviews and workflows only;
//   - the keys Collumii itself reads (dataReservedKeys);
//   - keys a folder's template marks read-only.

const (
	maxDataBody       = 64 << 10
	maxDataKeys       = 50
	maxDataKeyLength  = 100
	maxDataValue      = 4000
	maxDataListItems  = 200
	maxDataNoteName   = 120
	dataChangeRetries = 2
)

// dataReservedKeys are front matter keys that change how Collumii treats a
// note (forms, filed copies, templates, how the page shows): only editors
// change them.
var dataReservedKeys = map[string]bool{
	"properties": true, "form": true, "template": true, "templateRevision": true, "templateBlob": true,
	"submission": true, "submittedBy": true, "submittedVia": true, "submittedAt": true,
	"resends": true, "resentAs": true, "quiz": true, "score": true, "passMark": true,
	"submitTo": true, "workflow": true, "show-properties": true, "cssclasses": true, "cssclass": true,
	"publish": true, "permalink": true,
}

// dataNoteName is a name a person may give a new note: no folders, no
// characters Windows or links trip on.
var dataNoteName = regexp.MustCompile(`^[^/\\:*?"<>|#^\[\]\x00-\x1f]+$`)

type dataRequest struct {
	Action     string                     `json:"action"`
	Path       string                     `json:"path"`
	Set        map[string]json.RawMessage `json:"set"`
	Remove     []string                   `json:"remove"`
	Folder     string                     `json:"folder"`
	Name       string                     `json:"name"`
	Properties map[string]json.RawMessage `json:"properties"`
}

// DataResult answers the data route.
type DataResult struct {
	Space    string `json:"space"`
	Path     string `json:"path"`
	NewState string `json:"newState"`
	Changed  bool   `json:"changed"`
	Created  bool   `json:"created,omitempty"`
}

// dataValue is one property value as the website sends it: text, a number,
// true/false, a list of text, or null for none.
type dataValue struct {
	text   string
	list   []string
	isList bool
	none   bool
	plain  bool // a number or true/false, written as it is
}

func parseDataValue(raw json.RawMessage) (dataValue, error) {
	bad := invalid("A property's value is text, a number, true or false, a list of text, or null.")
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return dataValue{}, bad
	}
	switch x := v.(type) {
	case nil:
		return dataValue{none: true}, nil
	case bool:
		return dataValue{text: strconv.FormatBool(x), plain: true}, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return dataValue{}, bad
		}
		return dataValue{text: strconv.FormatFloat(x, 'f', -1, 64), plain: true}, nil
	case string:
		if len(x) > maxDataValue {
			return dataValue{}, invalid("A property's value is too long.")
		}
		if x == "" {
			return dataValue{none: true}, nil
		}
		return dataValue{text: x}, nil
	case []any:
		if len(x) > maxDataListItems {
			return dataValue{}, invalid("A list property has too many items.")
		}
		out := dataValue{isList: true, list: []string{}}
		total := 0
		for _, item := range x {
			var s string
			switch y := item.(type) {
			case string:
				s = y
			case float64:
				s = strconv.FormatFloat(y, 'f', -1, 64)
			case bool:
				s = strconv.FormatBool(y)
			default:
				return dataValue{}, bad
			}
			total += len(s)
			if total > maxDataValue {
				return dataValue{}, invalid("A property's value is too long.")
			}
			out.list = append(out.list, s)
		}
		return out, nil
	}
	return dataValue{}, bad
}

func validDataKey(name string) bool {
	if name == "" || len(name) > maxDataKeyLength || strings.TrimSpace(name) != name {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ---- Front matter text (as Slate's properties.js writes it) --------------

var (
	dataPlainKey     = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_ .-]*$`)
	dataSpecialStart = regexp.MustCompile("^[\\s\\[\\]{},&*!|>'\"%@`#?:-]")
	dataReservedWord = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|null|~)$`)
	dataNeedsQuotes  = regexp.MustCompile(`: |\s#|:$|[\r\n]`)
)

func dataScalar(s string, inList bool) string {
	if s == "" {
		if inList {
			return `""`
		}
		return ""
	}
	if dataReservedWord.MatchString(s) || dataSpecialStart.MatchString(s) || strings.TrimRight(s, " \t\r\n") != s || dataNeedsQuotes.MatchString(s) || inList && strings.ContainsAny(s, ",[]") {
		b, _ := json.Marshal(s)
		return string(b)
	}
	return s
}

// dataPropertyLines is a property's front matter line, or lines for a list
// whose items hold a comma or a bracket.
func dataPropertyLines(name string, v dataValue) []string {
	key := name
	if !dataPlainKey.MatchString(name) {
		b, _ := json.Marshal(name)
		key = string(b)
	}
	switch {
	case v.none:
		return []string{key + ":"}
	case v.plain:
		return []string{key + ": " + v.text}
	case v.isList:
		oneEach := false
		for _, item := range v.list {
			if strings.ContainsAny(item, ",[]") {
				oneEach = true
			}
		}
		if oneEach {
			out := []string{key + ":"}
			for _, item := range v.list {
				s := dataScalar(item, false)
				if s == "" {
					s = `""`
				}
				out = append(out, "  - "+s)
			}
			return out
		}
		items := make([]string, len(v.list))
		for i, item := range v.list {
			items[i] = dataScalar(item, true)
		}
		return []string{key + ": [" + strings.Join(items, ", ") + "]"}
	}
	return []string{key + ": " + dataScalar(v.text, false)}
}

// frontMatterSpan is one top-level key of a front matter and its lines.
type frontMatterSpan struct {
	name     string // "" for a line that isn't a key
	from, to int
}

// splitNoteFrontMatter returns text's lines, the index of the line closing
// its front matter (-1 for none), the line ending and any byte order mark.
func splitNoteFrontMatter(text string) (lines []string, end int, nl, bom string) {
	nl = "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	if strings.HasPrefix(text, "\ufeff") {
		bom = "\ufeff"
	}
	lines = strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, bom), "\r\n", "\n"), "\n")
	if len(lines) < 2 || strings.TrimRight(lines[0], " \t") != "---" {
		return lines, -1, nl, bom
	}
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimRight(lines[i], " \t"); t == "---" || t == "..." {
			return lines, i, nl, bom
		}
	}
	return lines, -1, nl, bom
}

func frontMatterSpans(body []string) []frontMatterSpan {
	var spans []frontMatterSpan
	for i, line := range body {
		top := line != "" && line[0] != ' ' && line[0] != '\t' && line[0] != '#'
		if top {
			name := ""
			if key, _, ok := cutPropertyName(strings.TrimSpace(line)); ok {
				name = unquoteFrontMatter(strings.TrimSpace(key))
			}
			spans = append(spans, frontMatterSpan{name: name, from: i, to: i + 1})
		} else if len(spans) > 0 && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			spans[len(spans)-1].to = i + 1
		}
	}
	return spans
}

// noteFrontMatterKeys lists the top-level keys of text's front matter.
func noteFrontMatterKeys(text string) map[string]bool {
	keys := map[string]bool{}
	lines, end, _, _ := splitNoteFrontMatter(text)
	if end < 0 {
		return keys
	}
	for _, span := range frontMatterSpans(lines[1:end]) {
		if span.name != "" {
			keys[span.name] = true
		}
	}
	return keys
}

// setNoteProperties is text with its front matter changed, as Slate's
// setProperties does it: set replaces or adds keys (added at the end, in
// order), remove takes keys out with the lines under them. Other lines,
// comments and the body stay as they are; a front matter left empty goes,
// with one blank line after it. Line endings are kept.
func setNoteProperties(text string, order []string, set map[string]dataValue, remove []string) string {
	lines, end, nl, bom := splitNoteFrontMatter(text)
	if end < 0 {
		if len(order) == 0 {
			return text
		}
		block := []string{"---"}
		for _, name := range order {
			block = append(block, dataPropertyLines(name, set[name])...)
		}
		block = append(block, "---")
		return bom + strings.Join(block, nl) + nl + strings.Join(lines, nl)
	}
	body := lines[1:end]
	gone := map[string]bool{}
	for _, name := range remove {
		gone[name] = true
	}
	replaced := map[string]bool{}
	out := []string{}
	index := 0
	for _, span := range frontMatterSpans(body) {
		for index < span.from {
			out = append(out, body[index])
			index++
		}
		if span.name != "" && gone[span.name] {
			index = span.to
			continue
		}
		if v, ok := set[span.name]; ok && span.name != "" && !replaced[span.name] {
			out = append(out, dataPropertyLines(span.name, v)...)
			replaced[span.name] = true
			index = span.to
			continue
		}
		for index < span.to {
			out = append(out, body[index])
			index++
		}
	}
	out = append(out, body[index:]...)
	for _, name := range order {
		if !replaced[name] && !gone[name] {
			out = append(out, dataPropertyLines(name, set[name])...)
		}
	}
	rest := lines[end+1:]
	empty := true
	for _, line := range out {
		if strings.TrimSpace(line) != "" {
			empty = false
			break
		}
	}
	if empty {
		if len(rest) > 1 && strings.TrimSpace(rest[0]) == "" {
			rest = rest[1:]
		}
		return bom + strings.Join(rest, nl)
	}
	all := append([]string{"---"}, out...)
	all = append(all, lines[end])
	all = append(all, rest...)
	return bom + strings.Join(all, nl)
}

// ---- Checks ---------------------------------------------------------------

// dataNotePath reports whether p is a note a data change may touch.
func dataNotePath(p string) bool {
	if !validPath(p) || hasDotName(p) {
		return false
	}
	base := path.Base(p)
	lower := strings.ToLower(base)
	return strings.HasSuffix(lower, ".md") && lower != "agents.md"
}

// dataRefusal is why a read_data person may not change this note's
// properties, or "".
func dataRefusal(text string) string {
	keys := noteFrontMatterKeys(text)
	switch {
	case keys["submittedAt"]:
		return "This is a filed form: it changes through its review."
	case keys["form"]:
		return "This note is a form: only editors change it."
	case keys["properties"]:
		return "This note is a template: only editors change it."
	}
	return ""
}

func dataKeyRefused(name string) *Error {
	return problem(403, "forbidden", fmt.Sprintf("Only editors can change %q.", name))
}

// readOnlyProperties is the names the note's folder's templates mark
// read-only.
func (s *Service) readOnlyProperties(ctx context.Context, r *repository, space, notePath string) (map[string]bool, error) {
	folder := ""
	if i := strings.LastIndex(notePath, "/"); i >= 0 {
		folder = notePath[:i+1]
	}
	result, err := s.properties(ctx, r, space, folder)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range result.Declared {
		if p.ReadOnly {
			out[p.Name] = true
		}
	}
	return out, nil
}

// ---- HTTP -----------------------------------------------------------------

// serveSpaceData answers POST /api/v1/site/spaces/{space}/data. It checks
// access itself: read_data or read_write.
func (h *httpAdapter) serveSpaceData(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool, space, client string) {
	s := h.service
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
		return
	}
	if !signedIn {
		sendError(w, problem(401, "unauthorized", "Sign in to change notes."))
		return
	}
	var level string
	repo, name, err := s.siteSpaceLevel(r.Context(), user, true, space, client, false, &level)
	if err != nil {
		sendError(w, err)
		return
	}
	if levelRank[level] < levelRank[levelReadData] {
		sendError(w, problem(403, "forbidden", "You can read this space but not change it."))
		return
	}
	var in dataRequest
	if err := readJSONBody(w, r, maxDataBody, &in); err != nil {
		if err == errBadBody {
			err = invalid(`Send {"action": "properties", "path": "...", "set": {...}, "remove": [...]} or {"action": "create", "folder": "...", "name": "...", "properties": {...}}.`)
		}
		sendError(w, err)
		return
	}
	if repo.owned {
		if err := s.reserveOwnedOperation(repo.id, client, true); err != nil {
			sendError(w, err)
			return
		}
	} else if err := s.Access(name, "", client, true); err != nil {
		sendError(w, err)
		return
	}
	ctx := s.siteUserContext(r.Context(), user, name, client)
	var result DataResult
	switch in.Action {
	case "properties":
		result, err = s.changeNoteProperties(ctx, repo, name, level, in)
	case "create":
		result, err = s.createDataNote(ctx, repo, name, level, in)
	default:
		err = invalid(`action is "properties" or "create".`)
	}
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, result)
}

// dataChanges checks and orders a request's set and remove.
func dataChanges(set map[string]json.RawMessage, remove []string, allowRemove bool) ([]string, map[string]dataValue, []string, error) {
	if len(set)+len(remove) > maxDataKeys {
		return nil, nil, nil, invalid(fmt.Sprintf("Change at most %d properties at once.", maxDataKeys))
	}
	if !allowRemove && len(remove) > 0 {
		return nil, nil, nil, invalid("A new note has nothing to remove.")
	}
	order := make([]string, 0, len(set))
	values := make(map[string]dataValue, len(set))
	for key, raw := range set {
		if !validDataKey(key) {
			return nil, nil, nil, invalid("Invalid property name.")
		}
		v, err := parseDataValue(raw)
		if err != nil {
			return nil, nil, nil, err
		}
		order = append(order, key)
		values[key] = v
	}
	// JSON objects carry no order: added keys go in name order.
	sort.Strings(order)
	seen := map[string]bool{}
	for _, key := range remove {
		if !validDataKey(key) || seen[key] {
			return nil, nil, nil, invalid("Invalid property name.")
		}
		if _, both := values[key]; both {
			return nil, nil, nil, invalid(fmt.Sprintf("%q is both set and removed.", key))
		}
		seen[key] = true
	}
	return order, values, remove, nil
}

func (s *Service) changeNoteProperties(ctx context.Context, repo *repository, space, level string, in dataRequest) (DataResult, error) {
	if in.Folder != "" || in.Name != "" || in.Properties != nil {
		return DataResult{}, invalid("properties takes path, set and remove.")
	}
	if !dataNotePath(in.Path) {
		return DataResult{}, invalid("path must be a Markdown note of the space.")
	}
	order, values, remove, err := dataChanges(in.Set, in.Remove, true)
	if err != nil {
		return DataResult{}, err
	}
	if len(order)+len(remove) == 0 {
		return DataResult{}, invalid("Send the properties to set or remove.")
	}
	dataOnly := level == levelReadData
	if dataOnly {
		for _, key := range append(append([]string{}, order...), remove...) {
			if dataReservedKeys[key] {
				return DataResult{}, dataKeyRefused(key)
			}
		}
		readOnly, err := s.readOnlyProperties(ctx, repo, space, in.Path)
		if err != nil {
			return DataResult{}, err
		}
		for _, key := range append(append([]string{}, order...), remove...) {
			if readOnly[key] {
				return DataResult{}, dataKeyRefused(key)
			}
		}
	}
	// Uncommitted live typing goes first, so the change lands on it.
	s.liveFlush(ctx, repo, space, "write", Input{Path: in.Path})
	for attempt := 0; ; attempt++ {
		read, err := s.dispatchRepository(ctx, repo, space, "read", Input{Path: in.Path})
		if err != nil {
			return DataResult{}, err
		}
		current, ok := read.(ReadResult)
		if !ok || current.File.Virtual != nil {
			return DataResult{}, invalid("path must be a Markdown note of the space.")
		}
		if dataOnly {
			if why := dataRefusal(current.File.Text); why != "" {
				return DataResult{}, problem(403, "forbidden", why)
			}
		}
		text := setNoteProperties(current.File.Text, order, values, remove)
		if text == current.File.Text {
			return DataResult{Space: space, Path: in.Path, NewState: current.State}, nil
		}
		// The data route has checked this one change (clearance.go).
		clearSpace(ctx, repo.id, "read_write")
		out, err := s.dispatchRepository(ctx, repo, space, "write", Input{Path: in.Path, Text: &text, IfInState: current.State})
		var p *Error
		if errors.As(err, &p) && p.Code == "state_mismatch" && attempt < dataChangeRetries {
			continue // the note changed meanwhile: change it as it is now
		}
		if err != nil {
			return DataResult{}, err
		}
		return DataResult{Space: space, Path: in.Path, NewState: writeState(out), Changed: true}, nil
	}
}

func (s *Service) createDataNote(ctx context.Context, repo *repository, space, level string, in dataRequest) (DataResult, error) {
	if in.Path != "" || in.Set != nil || len(in.Remove) > 0 {
		return DataResult{}, invalid("create takes folder, name and properties.")
	}
	folder := strings.TrimPrefix(in.Folder, "/")
	if folder != "" && (!strings.HasSuffix(folder, "/") || !validPath(strings.TrimSuffix(folder, "/"))) {
		return DataResult{}, invalid("folder ends in / (or is empty for the top of the space).")
	}
	noteName := strings.TrimSpace(in.Name)
	if noteName == "" || len(noteName) > maxDataNoteName || !dataNoteName.MatchString(noteName) || strings.HasPrefix(noteName, ".") {
		return DataResult{}, invalid("Give the note a name without / \\ : * ? \" < > | # ^ [ ].")
	}
	if !strings.HasSuffix(strings.ToLower(noteName), ".md") {
		noteName += ".md"
	}
	notePath := folder + noteName
	if !dataNotePath(notePath) {
		return DataResult{}, invalid("That name can't be a note here.")
	}
	order, values, _, err := dataChanges(in.Properties, nil, false)
	if err != nil {
		return DataResult{}, err
	}
	if level == levelReadData {
		readOnly, err := s.readOnlyProperties(ctx, repo, space, notePath)
		if err != nil {
			return DataResult{}, err
		}
		for _, key := range order {
			if dataReservedKeys[key] || readOnly[key] {
				return DataResult{}, dataKeyRefused(key)
			}
		}
	}
	text := setNoteProperties("", order, values, nil)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	state, _, err := repo.snapshot(ctx, "")
	if err != nil {
		return DataResult{}, err
	}
	clearSpace(ctx, repo.id, "read_write")
	out, err := s.dispatchRepository(ctx, repo, space, "write", Input{Path: notePath, Text: &text, IfInState: state, CreateOnly: true})
	if err != nil {
		var p *Error
		if errors.As(err, &p) && (p.Code == "destination_exists") {
			return DataResult{}, problem(409, "already_exists", fmt.Sprintf("There is already a note called %s there.", strings.TrimSuffix(noteName, ".md")))
		}
		return DataResult{}, err
	}
	return DataResult{Space: space, Path: notePath, NewState: writeState(out), Changed: true, Created: true}, nil
}

func writeState(out any) string {
	switch m := out.(type) {
	case WriteResult:
		return m.NewState
	case Mutation:
		return m.NewState
	}
	return ""
}
