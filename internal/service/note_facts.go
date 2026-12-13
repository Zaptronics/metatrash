package service

// Note facts (0.129.0, Obsidian release B): what the links index knows about
// one Markdown file, read from its text once and kept by its blob hash. The
// Markdown links (links.go), the wiki links and embeds ([[name]], ![[name]]),
// the #tags (in the text and in front matter tags:) and the aliases (front
// matter aliases:). It feeds "which files link here?", outgoing links, the
// file finder (aliases), the Tags list and tag: in search, and lets a move
// rewrite the wiki links it would break.
//
// Wiki links are read the way Slate reads them (markdown-extras.js
// parseWikiTarget and tagAt), and found the way the Viewer finds them
// (wiki.ts resolveWikiLink): testdata/wikilinks.json holds the cases all
// three (Go, TypeScript and the desktop's Rust) must agree on.

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// wikiLink is one [[link]] or ![[embed]] as written.
type wikiLink struct {
	Start int    `json:"s"` // byte range of the name in the text
	End   int    `json:"e"`
	Name  string `json:"n"`           // the note's name or path, as written
	Embed bool   `json:"m,omitempty"` // ![[...]]
}

// noteFacts is what the index keeps for one file's content.
type noteFacts struct {
	Links   []rawLink  `json:"l,omitempty"`
	Wiki    []wikiLink `json:"w,omitempty"`
	Tags    []string   `json:"t,omitempty"`
	Aliases []string   `json:"a,omitempty"`
}

// rawLink is kept on disk as [start, end, path, flags].
func (l rawLink) MarshalJSON() ([]byte, error) {
	flags := 0
	if l.encoded {
		flags |= 1
	}
	if l.angle {
		flags |= 2
	}
	if l.dot {
		flags |= 4
	}
	return json.Marshal([]any{l.start, l.end, l.path, flags})
}

func (l *rawLink) UnmarshalJSON(b []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil || len(parts) != 4 {
		return invalid("bad link")
	}
	var flags int
	for i, target := range []any{&l.start, &l.end, &l.path, &flags} {
		if err := json.Unmarshal(parts[i], target); err != nil {
			return err
		}
	}
	l.encoded, l.angle, l.dot = flags&1 != 0, flags&2 != 0, flags&4 != 0
	return nil
}

// parseNote reads a Markdown file's facts.
func parseNote(text string) noteFacts {
	f := noteFacts{Links: parseLinks(text)}
	body, offset, front := noteFrontMatter(text)
	if front != "" {
		f.Tags = append(f.Tags, frontMatterValues(front, "tags", "tag")...)
		f.Aliases = frontMatterValues(front, "aliases", "alias")
	}
	fence := ""
	for _, line := range strings.SplitAfter(body, "\n") {
		start := offset
		offset += len(line)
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
			continue
		}
		code := codeSpans(line)
		for i := 0; i+1 < len(line); i++ {
			if inSpans(code, i) {
				continue
			}
			if line[i] == '[' && line[i+1] == '[' {
				close := strings.Index(line[i+2:], "]]")
				if close < 0 {
					break
				}
				inner := line[i+2 : i+2+close]
				if name, at := wikiName(inner); name != "" {
					f.Wiki = append(f.Wiki, wikiLink{Start: start + i + 2 + at, End: start + i + 2 + at + len(name), Name: name, Embed: i > 0 && line[i-1] == '!'})
				}
				i += 2 + close + 1
				continue
			}
			if tag := tagAt(line, i); tag != "" {
				f.Tags = append(f.Tags, tag)
				i += len(tag)
			}
		}
	}
	f.Tags = uniqueFold(f.Tags)
	return f
}

// wikiName is the note name inside [[...]] and where it starts: before the
// first | (an alias) and the first # (a heading or block), trimmed.
// [[#heading]] links into the same note and has no name.
func wikiName(inner string) (string, int) {
	target := inner
	if pipe := strings.IndexByte(target, '|'); pipe >= 0 {
		target = strings.TrimSuffix(target[:pipe], "\\")
	}
	if hash := strings.IndexByte(target, '#'); hash >= 0 {
		target = target[:hash]
	}
	name := strings.TrimSpace(target)
	if name == "" || strings.ContainsAny(name, "\n[]") {
		return "", 0
	}
	return name, strings.Index(target, name)
}

var tagBody = regexp.MustCompile(`^[\p{L}\p{N}_\-/]+`)

// tagAt is the #tag starting at line[i] (without #), or "". As Slate's
// tagAt: it starts the line or follows a space or "(", and is letters,
// digits, _, - and /, not all digits and not starting with /. A link's
// target is not a tag (0.140.0): "(" right after "]" ([text](#heading)), or
// a reference definition's ([name]: #heading).
func tagAt(line string, i int) string {
	if line[i] != '#' || i > 0 && !strings.ContainsRune(" \t(", rune(line[i-1])) {
		return ""
	}
	if i > 1 && line[i-1] == '(' && line[i-2] == ']' {
		return ""
	}
	if before := strings.TrimSpace(line[:i]); strings.HasPrefix(before, "[") && strings.HasSuffix(before, "]:") {
		return ""
	}
	end := min(len(line), i+256)
	m := tagBody.FindString(line[i+1 : end])
	if m == "" || strings.HasPrefix(m, "/") || strings.TrimFunc(m, unicode.IsDigit) == "" {
		return ""
	}
	return strings.TrimRight(m, "/")
}

// noteFrontMatter is the text after front matter, where it starts, and the
// front matter itself ("" when there is none).
func noteFrontMatter(text string) (string, int, string) {
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return text, 0, ""
	}
	lines := strings.SplitAfter(text, "\n")
	offset := len(lines[0])
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimRight(lines[i], "\r\n"); t == "---" || t == "..." {
			front := text[len(lines[0]):offset]
			offset += len(lines[i])
			return text[offset:], offset, front
		}
		offset += len(lines[i])
	}
	return text, 0, ""
}

// frontMatterList reads a list key of front matter, written inline
// (tags: [a, b] or tags: a, b) or as a block (- a lines). Tags lose a leading
// # and split on spaces too; aliases split on commas only.
func frontMatterValues(front string, keys ...string) []string {
	lines := strings.Split(strings.ReplaceAll(front, "\r\n", "\n"), "\n")
	isTags := keys[0] == "tags"
	var out []string
	add := func(v string) {
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if isTags {
			for _, t := range strings.Fields(strings.ReplaceAll(v, ",", " ")) {
				if t = strings.TrimRight(strings.TrimPrefix(t, "#"), "/"); t != "" && tagBody.FindString(t) == t {
					out = append(out, t)
				}
			}
			return
		}
		if v != "" {
			out = append(out, v)
		}
	}
	for i := 0; i < len(lines); i++ {
		key, value, ok := strings.Cut(lines[i], ":")
		if !ok || strings.HasPrefix(key, " ") || strings.HasPrefix(key, "\t") {
			continue
		}
		wanted := false
		for _, k := range keys {
			wanted = wanted || strings.EqualFold(strings.TrimSpace(key), k)
		}
		if !wanted {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
			for _, v := range strings.Split(value[1:len(value)-1], ",") {
				add(v)
			}
			continue
		}
		if value != "" {
			if isTags {
				add(value)
			} else {
				for _, v := range strings.Split(value, ",") {
					add(v)
				}
			}
			continue
		}
		for i+1 < len(lines) {
			item := strings.TrimSpace(lines[i+1])
			if !strings.HasPrefix(item, "- ") && item != "-" {
				break
			}
			add(strings.TrimPrefix(item, "-"))
			i++
		}
	}
	return out
}

// uniqueFold keeps the first spelling of each value, ignoring case.
func uniqueFold(values []string) []string {
	seen := map[string]bool{}
	out := values[:0]
	for _, v := range values {
		k := strings.ToLower(v)
		if !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ---- Finding the file a wiki link names (wiki.ts resolveWikiLink) ----

var markdownExtension = regexp.MustCompile(`(?i)\.(md|markdown|mdown|mkd)$`)

func stripNoteExtension(name string) string {
	return markdownExtension.ReplaceAllString(name, "")
}

// legacySlug is space.ts legacySpaceSlug: older notes were saved under a
// slug of their title, so [[My Note]] also finds my-note.md.
func legacySlug(name string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(name) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	slug := regexp.MustCompile(`[^a-z0-9._-]+`).ReplaceAllString(b.String(), "-")
	slug = regexp.MustCompile(`-{2,}`).ReplaceAllString(slug, "-")
	slug = strings.TrimRight(strings.TrimLeft(slug, "-."), "-")
	if slug == "" {
		return "note"
	}
	return slug
}

// wikiResolver finds the files wiki links name in one space snapshot.
type wikiResolver struct {
	files   []string            // every file path, sorted
	aliases map[string][]string // lower-case alias → notes that have it
}

func newWikiResolver(files []string, aliases map[string][]string) *wikiResolver {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	return &wikiResolver{files: sorted, aliases: aliases}
}

// resolve is the file name reaches from a file in folder ("" or "a/b/"), or
// "". A file's name or path wins; an alias is used only when no file has the
// name. Among several, the nearest to folder wins, then the shortest path.
func (w *wikiResolver) resolve(name, folder string) string {
	name = strings.TrimSpace(name)
	if hash := strings.IndexByte(name, '#'); hash >= 0 {
		name = strings.TrimSpace(name[:hash])
	}
	spelling := strings.TrimPrefix(strings.ReplaceAll(stripNoteExtension(name), "\\", "/"), "/")
	wanted := strings.ToLower(spelling)
	if wanted == "" {
		return ""
	}
	var candidates []string
	for _, f := range w.files {
		bare := stripNoteExtension(f)
		if bare == spelling || strings.HasSuffix(bare, "/"+spelling) {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		slug := legacySlug(path.Base(wanted))
		for _, f := range w.files {
			bare := strings.ToLower(stripNoteExtension(f))
			if bare == wanted || strings.HasSuffix(bare, "/"+wanted) || !strings.Contains(wanted, "/") && path.Base(bare) == slug {
				candidates = append(candidates, f)
			}
		}
	}
	if len(candidates) == 0 && w.aliases != nil {
		candidates = append(candidates, w.aliases[wanted]...)
	}
	if len(candidates) == 0 {
		return ""
	}
	folder = strings.ToLower(strings.TrimSuffix(folder, "/"))
	distance := func(f string) int {
		dir := strings.ToLower(path.Dir(f))
		if dir == "." {
			dir = ""
		}
		if dir == folder {
			return 0
		}
		if folder == "" {
			return 1 + strings.Count(dir, "/") + 1
		}
		if strings.HasPrefix(dir, folder+"/") {
			return 1 + strings.Count(dir[len(folder):], "/")
		}
		return 100 + strings.Count(f, "/") + 1
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		di, dj := distance(candidates[i]), distance(candidates[j])
		if di != dj {
			return di < dj
		}
		return len(candidates[i]) < len(candidates[j])
	})
	return candidates[0]
}

// wikiNameFor is the shortest name a wiki link written in folder can use to
// reach target: its bare name when that finds it, else its path (Markdown
// notes without their extension).
func (w *wikiResolver) wikiNameFor(target, folder string) string {
	full := target
	if isMarkdownPath(target) {
		full = stripNoteExtension(target)
	}
	if short := path.Base(full); w.resolve(short, folder) == target {
		return short
	}
	return full
}
