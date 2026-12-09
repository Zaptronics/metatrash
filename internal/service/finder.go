package service

// Finding files (0.129.0, Obsidian release B): one finder behind the
// website's [[ suggestions, Go to File and the palette (GET .../find), the
// Tags list (GET .../tags), and path:, file:, tag: and "phrases" in ranked
// search. All of it comes from the snapshot's file names, the links index
// (note_facts.go) and search; none of it needs the search index, which only
// makes the text part faster.

import (
	"context"
	"math"
	"path"
	"sort"
	"strings"
	"unicode"
)

const (
	findDefaultLimit = 20
	findMaxLimit     = 50
	findTextLimit    = 10
	findMaxQuery     = 200
	tagsMaxReturned  = 5000
)

// FoundFile is one finder answer: a file found by its name, by one of its
// aliases, or by a line of its text.
type FoundFile struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"` // name, alias or text
	Alias string `json:"alias,omitempty"`
	Line  int    `json:"line,omitempty"`
	Text  string `json:"text,omitempty"`
}

// FindResult answers GET .../find: names (and aliases) first, best first,
// then files whose text holds the query, with the first such line.
type FindResult struct {
	Space string      `json:"space"`
	State string      `json:"state"`
	Names []FoundFile `json:"names"`
	Text  []FoundFile `json:"text"`
}

// hiddenPath is a path the file list hides without Show Hidden Files: a
// name starting with a dot anywhere, or a folder's AGENTS.md.
func hiddenPath(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return isAgentsFile(p)
}

// fuzzyScore is the Viewer's fuzzy.ts scoreOf: every query character in
// order; more for runs, the file's name and word starts. ok is false for no
// match. q is lower case without spaces.
func fuzzyScore(item, q string) (float64, bool) {
	text := []rune(strings.ToLower(item))
	query := []rune(q)
	nameStart := 0
	for i, r := range text {
		if r == '/' {
			nameStart = i + 1
		}
	}
	score, pos, previous := 0.0, 0, -2
	for _, ch := range query {
		found := -1
		for i := pos; i < len(text); i++ {
			if text[i] == ch {
				found = i
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		if found == previous+1 {
			score += 3
		}
		if found >= nameStart {
			score += 2
		}
		if found == nameStart || found == 0 || strings.ContainsRune(" \t/_.-", text[found-1]) || unicode.IsSpace(text[found-1]) {
			score += 4
		}
		score -= float64(found-pos) * 0.05
		previous, pos = found, found+1
	}
	if strings.HasPrefix(string(text[nameStart:]), q) {
		score += 10
	}
	return score, true
}

// folderDistance is how far file is from folder ("" or "a/b/"): 0 in it,
// small under it, large elsewhere (as wiki.ts weighs nearness).
func folderDistance(file, folder string) int {
	dir := path.Dir(file)
	if dir == "." {
		dir = ""
	}
	folder = strings.TrimSuffix(folder, "/")
	switch {
	case dir == folder:
		return 0
	case folder == "":
		return 1 + strings.Count(dir, "/") + 1
	case strings.HasPrefix(dir, folder+"/"):
		return 1 + strings.Count(dir[len(folder):], "/")
	}
	return 100 + strings.Count(file, "/") + 1
}

// spaceFacts is the note facts of every Markdown file in files.
func (r *repository) spaceFacts(ctx context.Context, files map[string]record) (map[string]*noteFacts, error) {
	out := map[string]*noteFacts{}
	for p, f := range files {
		if !linkable(p, f) {
			continue
		}
		facts, _, err := r.noteFactsOf(ctx, f)
		if err != nil {
			return nil, err
		}
		out[p] = facts
	}
	return out, nil
}

// spaceResolver finds wiki links in a snapshot, by name, path and alias.
func spaceResolver(files map[string]record, facts map[string]*noteFacts) *wikiResolver {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	aliases := map[string][]string{}
	for p, f := range facts {
		for _, a := range f.Aliases {
			k := strings.ToLower(a)
			aliases[k] = append(aliases[k], p)
		}
	}
	return newWikiResolver(paths, aliases)
}

// find answers the file finder. in.Query is what was typed, in.Path the
// file it was typed in (for nearness; may be empty), in.Limit the most
// names, in.Hidden takes hidden files in too.
func (s *Service) find(ctx context.Context, r *repository, space string, in Input) (any, error) {
	query := strings.TrimSpace(in.Query)
	if query == "" || len(query) > findMaxQuery || strings.ContainsAny(query, "\n\x00") {
		return nil, invalid("query takes 1 to 200 characters on one line.")
	}
	if in.Limit == 0 {
		in.Limit = findDefaultLimit
	}
	if in.Limit < 1 || in.Limit > findMaxLimit {
		return nil, invalid("limit must be 1..50.")
	}
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return nil, err
	}
	near := ""
	if in.Path != "" {
		near = fileFolder(in.Path)
	}
	q := strings.ToLower(strings.Join(strings.Fields(query), ""))
	type hit struct {
		f     FoundFile
		score float64
		dist  int
	}
	var hits []hit
	shown := func(p string, f record) bool {
		return f.Record == nil && (in.Hidden || !hiddenPath(p))
	}
	for p, f := range files {
		if !shown(p, f) {
			continue
		}
		if score, ok := fuzzyScore(p, q); ok {
			hits = append(hits, hit{FoundFile{Path: p, Kind: "name"}, score, folderDistance(p, near)})
		}
	}
	facts, err := r.spaceFacts(ctx, files)
	if err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, h := range hits {
		named[h.f.Path] = true
	}
	for p, f := range facts {
		if !shown(p, files[p]) {
			continue
		}
		best, bestAlias, found := math.Inf(-1), "", false
		for _, a := range f.Aliases {
			if score, ok := fuzzyScore(a, q); ok && score > best {
				best, bestAlias, found = score, a, true
			}
		}
		if found && !named[p] {
			hits = append(hits, hit{FoundFile{Path: p, Kind: "alias", Alias: bestAlias}, best - 1, folderDistance(p, near)})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.dist != b.dist {
			return a.dist < b.dist
		}
		if len(a.f.Path) != len(b.f.Path) {
			return len(a.f.Path) < len(b.f.Path)
		}
		return a.f.Path < b.f.Path
	})
	result := FindResult{Space: space, State: state, Names: []FoundFile{}, Text: []FoundFile{}}
	for _, h := range hits {
		if len(result.Names) == in.Limit {
			break
		}
		result.Names = append(result.Names, h.f)
	}
	// Then files whose text holds what was typed (people remember what a
	// note says more often than its name), through search and so the
	// search index when it is on.
	listed := map[string]bool{}
	for _, f := range result.Names {
		listed[f.Path] = true
	}
	found, err := s.search(ctx, r, space, Input{Query: query, IgnoreCase: true, Limit: maxSearchLimit})
	if err != nil {
		return nil, err
	}
	for _, m := range found.(SearchResult).Matches {
		if len(result.Text) == findTextLimit {
			break
		}
		if listed[m.Path] || !shown(m.Path, files[m.Path]) {
			continue
		}
		listed[m.Path] = true
		result.Text = append(result.Text, FoundFile{Path: m.Path, Kind: "text", Line: m.Line, Text: m.Text})
	}
	return result, nil
}

// TagCount is one tag and how many files carry it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// TagsResult answers GET .../tags: every tag in the space's Markdown files
// (#tags in the text and tags: in front matter), sorted.
type TagsResult struct {
	Space     string     `json:"space"`
	State     string     `json:"state"`
	Tags      []TagCount `json:"tags"`
	Truncated bool       `json:"truncated,omitempty"`
}

func (s *Service) tags(ctx context.Context, r *repository, space string, in Input) (any, error) {
	state, files, err := r.snapshot(ctx, "")
	if err != nil {
		return nil, err
	}
	facts, err := r.spaceFacts(ctx, files)
	if err != nil {
		return nil, err
	}
	counts := map[string]*TagCount{}
	for p, f := range facts {
		if !in.Hidden && hiddenPath(p) {
			continue
		}
		for _, t := range f.Tags {
			k := strings.ToLower(t)
			if c, ok := counts[k]; ok {
				c.Count++
			} else {
				counts[k] = &TagCount{Tag: t, Count: 1}
			}
		}
	}
	result := TagsResult{Space: space, State: state, Tags: []TagCount{}}
	for _, c := range counts {
		result.Tags = append(result.Tags, *c)
	}
	sort.Slice(result.Tags, func(i, j int) bool {
		return strings.ToLower(result.Tags[i].Tag) < strings.ToLower(result.Tags[j].Tag)
	})
	if len(result.Tags) > tagsMaxReturned {
		result.Tags, result.Truncated = result.Tags[:tagsMaxReturned], true
	}
	return result, nil
}

// hasTag reports whether tags hold tag, or a tag nested under it
// (tag:area finds #area/home).
func hasTag(tags []string, tag string) bool {
	tag = strings.ToLower(strings.TrimPrefix(tag, "#"))
	for _, t := range tags {
		t = strings.ToLower(t)
		if t == tag || strings.HasPrefix(t, tag+"/") {
			return true
		}
	}
	return false
}

// searchOperators are the operators of a ranked search (0.129.0): path:
// (the file's path holds it), file: (its name holds it), tag: (it carries
// the tag, or one nested under it) and "quoted phrases" (its text holds the
// phrase). Values may be quoted: path:"my notes".
type searchOperators struct {
	paths, files, tags, phrases []string
	rest                        string // the words left to rank by
}

func (o searchOperators) any() bool {
	return len(o.paths)+len(o.files)+len(o.tags)+len(o.phrases) > 0
}

// parseSearchOperators takes the operators out of a query.
func parseSearchOperators(q string) searchOperators {
	var o searchOperators
	var rest []string
	for i := 0; i < len(q); {
		if q[i] == ' ' || q[i] == '\t' {
			i++
			continue
		}
		// One token: up to a space outside quotes.
		j, quoted := i, false
		for j < len(q) && (quoted || q[j] != ' ' && q[j] != '\t') {
			if q[j] == '"' {
				quoted = !quoted
			}
			j++
		}
		token := q[i:j]
		i = j
		key, value, hasKey := strings.Cut(token, ":")
		value = strings.Trim(value, `"`)
		switch {
		case hasKey && strings.EqualFold(key, "path") && value != "":
			o.paths = append(o.paths, strings.ToLower(value))
		case hasKey && strings.EqualFold(key, "file") && value != "":
			o.files = append(o.files, strings.ToLower(value))
		case hasKey && strings.EqualFold(key, "tag") && value != "":
			o.tags = append(o.tags, strings.TrimPrefix(value, "#"))
		case len(token) > 2 && strings.HasPrefix(token, `"`) && strings.HasSuffix(token, `"`):
			phrase := strings.TrimSpace(token[1 : len(token)-1])
			if phrase != "" {
				o.phrases = append(o.phrases, strings.ToLower(phrase))
				rest = append(rest, phrase)
			}
		default:
			rest = append(rest, strings.Trim(token, `"`))
		}
	}
	o.rest = strings.Join(rest, " ")
	return o
}

// keepPath reports whether p passes the path: and file: operators.
func (o searchOperators) keepPath(p string) bool {
	low := strings.ToLower(p)
	for _, v := range o.paths {
		if !strings.Contains(low, v) {
			return false
		}
	}
	for _, v := range o.files {
		if !strings.Contains(path.Base(low), v) {
			return false
		}
	}
	return true
}

// keepText reports whether a file's text holds every phrase.
func (o searchOperators) keepText(text string) bool {
	if len(o.phrases) == 0 {
		return true
	}
	low := strings.ToLower(text)
	for _, v := range o.phrases {
		if !strings.Contains(low, v) {
			return false
		}
	}
	return true
}

// phraseLines are up to rankLinesPerFile lines holding a phrase.
func phraseLines(text string, phrases []string) []RankedLine {
	out := []RankedLine{}
	for i, line := range splitLines(text) {
		low := strings.ToLower(line)
		for _, v := range phrases {
			if strings.Contains(low, v) {
				out = append(out, RankedLine{Line: i + 1, Text: clipLine(trimLineEnd(line))})
				break
			}
		}
		if len(out) == rankLinesPerFile {
			break
		}
	}
	return out
}
