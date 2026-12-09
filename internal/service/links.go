package service

import (
	"context"
	"log"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Links between files (0.116.0, small bugs item 17 b and c).
//
// The links index knows, for every Markdown file of a space, the other files
// of the space its links reach: [text](other.md), ![picture](assets/a.png),
// [text](../folder/), and reference definitions ([id]: other.md). Links with
// a scheme (https:, mailto:), site addresses (/...) and links to a heading of
// the same page (#...) are not paths in the space and are left out, and so
// is anything inside code. Wiki links ([[name]]) find their page by name, so
// a move doesn't break them.
//
// The index is kept per file content: a file's links are read from its text
// once and remembered by its blob hash, so a lookup reads only the files that
// changed since the last one. Since 0.129.0 it also holds wiki links, tags and
// aliases (note_facts.go) and lives on disk (links_store.go).
//
// It answers "which files link here?" (GET .../links?path=) and lets a move
// rewrite the links that would break (updateLinks in the move's body): links
// in other files to what moved, and the moved files' own links to what
// stayed. Everything goes in the move's one commit. A file the writer may not
// change (readOnly, GitHub folders) keeps its links and is named in the
// answer as skipped.

// rawLink is one link as written in a file, before it is resolved against the
// file's folder.
type rawLink struct {
	start, end int    // byte range of the written path in the text (no <>, no #/?)
	path       string // the written path, %-decoded
	encoded    bool   // written with %-escapes
	angle      bool   // written as <...>
	dot        bool   // written starting with ./
}

var (
	linkSchemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	linkRefDefPattern = regexp.MustCompile(`^ {0,3}\[[^\]\n]+\]:[ \t]*`)
)

// parseLinks finds the links of a Markdown text that may be paths in the space.
func parseLinks(text string) []rawLink {
	var links []rawLink
	offset := 0
	fence := ""
	lines := strings.SplitAfter(text, "\n")
	// Front matter at the very top holds settings, not links.
	if len(lines) > 0 && strings.TrimRight(lines[0], "\r\n") == "---" {
		for i := 1; i < len(lines); i++ {
			if t := strings.TrimRight(lines[i], "\r\n"); t == "---" || t == "..." {
				for _, l := range lines[:i+1] {
					offset += len(l)
				}
				lines = lines[i+1:]
				break
			}
		}
	}
	for _, line := range lines {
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
		if m := linkRefDefPattern.FindStringIndex(line); m != nil {
			if l, ok := readLinkTarget(line, m[1], start, false); ok {
				links = append(links, l)
			}
			continue
		}
		code := codeSpans(line)
		for i := 0; i+1 < len(line); i++ {
			if line[i] != ']' || line[i+1] != '(' || inSpans(code, i) {
				continue
			}
			j := i + 2
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			if l, ok := readLinkTarget(line, j, start, true); ok {
				links = append(links, l)
			}
		}
	}
	return links
}

// readLinkTarget reads the target that starts at line[i]. inline is true for
// [text](target), where a target without <> may hold balanced parentheses.
func readLinkTarget(line string, i, lineStart int, inline bool) (rawLink, bool) {
	l := rawLink{}
	var written string
	if i < len(line) && line[i] == '<' {
		end := strings.IndexAny(line[i+1:], ">\n")
		if end < 0 || line[i+1+end] != '>' {
			return l, false
		}
		l.angle = true
		written = line[i+1 : i+1+end]
		l.start = lineStart + i + 1
	} else {
		j, depth := i, 0
		for j < len(line) {
			c := line[j]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			if inline && c == '(' {
				depth++
			}
			if inline && c == ')' {
				if depth == 0 {
					break
				}
				depth--
			}
			j++
		}
		written = line[i:j]
		l.start = lineStart + i
	}
	// The path ends at an anchor or query, which stay as written.
	if cut := strings.IndexAny(written, "#?"); cut >= 0 {
		written = written[:cut]
	}
	l.end = l.start + len(written)
	if written == "" || strings.HasPrefix(written, "/") || linkSchemePattern.MatchString(written) {
		return l, false
	}
	l.path = written
	if strings.Contains(written, "%") {
		decoded, err := url.PathUnescape(written)
		if err != nil {
			return l, false
		}
		l.path, l.encoded = decoded, true
	}
	l.dot = strings.HasPrefix(written, "./")
	return l, true
}

// codeSpans are the byte ranges of a line's `code` spans.
func codeSpans(line string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n := i
		for n < len(line) && line[n] == '`' {
			n++
		}
		run := line[i:n]
		close := strings.Index(line[n:], run)
		if close < 0 {
			i = n
			continue
		}
		end := n + close + len(run)
		spans = append(spans, [2]int{i, end})
		i = end
	}
	return spans
}

func inSpans(spans [][2]int, i int) bool {
	for _, s := range spans {
		if i >= s[0] && i < s[1] {
			return true
		}
	}
	return false
}

// resolveLink is the space path a written path reaches from folder ("" or
// "a/b/"), and whether it names a folder; ok is false when it leaves the
// space or names the folder itself.
func resolveLink(folder, written string) (target string, isFolder, ok bool) {
	isFolder = strings.HasSuffix(written, "/")
	p := path.Clean(path.Join(folder, written))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || p == "/" {
		return "", false, false
	}
	return p, isFolder, true
}

// linksWarming lets one space at a time read its links in the background, so
// spaces opened together don't all read the disk at once.
var linksWarming = make(chan struct{}, 1)

// warmLinks reads the links of files (the space at state) into the index in
// the background, once per state, so a later links lookup or move finds them
// there (0.119.2; it used to wait for the first lookup). Files read before
// cost nothing: the index keeps them by content.
func (r *repository) warmLinks(state string, files map[string]record) {
	if state == "" || r.linksWarm.Swap(state) == state {
		return
	}
	if !r.links.bg.start() {
		r.linksWarm.Store("")
		return
	}
	go func() {
		defer r.links.bg.done()
		linksWarming <- struct{}{}
		defer func() { <-linksWarming }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		keep := map[string]bool{}
		for p, f := range files {
			if r.closed.Load() || ctx.Err() != nil || r.links.bg.stopping() {
				r.linksWarm.Store("")
				return
			}
			if !linkable(p, f) {
				continue
			}
			keep[f.Blob] = true
			if _, _, err := r.noteFactsOf(ctx, f); err != nil {
				// Left for the lookup that needs it, which reports the error.
				r.linksWarm.Store("")
				return
			}
		}
		// The links index on disk (0.129.0) keeps what was read.
		if err := r.links.save(keep); err != nil {
			log.Printf("links index: %v", err)
		}
	}()
}

// linkable reports a file whose links the index reads: Markdown text, not a
// virtual file or record.
func linkable(p string, f record) bool {
	return isMarkdownPath(p) && f.Virtual == nil && f.Record == nil && f.Blob != ""
}

// LinkedFrom is one file that links to the path asked about: how many
// links, and (0.129.0) up to three of the lines they are on.
type LinkedFrom struct {
	Path  string       `json:"path"`
	Links int          `json:"links"`
	Lines []RankedLine `json:"lines,omitempty"`
}

// OutgoingLink is one place a file links to (0.129.0): a file of the space,
// or, for a wiki link that finds nothing yet, the name as written.
type OutgoingLink struct {
	Path    string `json:"path,omitempty"`
	Name    string `json:"name,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Embed   bool   `json:"embed,omitempty"`
	Links   int    `json:"links"`
}

// LinksResult answers GET .../links?path=: the files linking to path (a file,
// or a folder and everything in it); for a Markdown file also where it links
// to, and with unlinked=true the files that mention its name (or an alias)
// without linking to it (0.129.0).
type LinksResult struct {
	Space      string         `json:"space"`
	State      string         `json:"state"`
	Path       string         `json:"path"`
	Folder     bool           `json:"folder,omitempty"`
	LinkedFrom []LinkedFrom   `json:"linkedFrom"`
	Outgoing   []OutgoingLink `json:"outgoing,omitempty"`
	Unlinked   []LinkedFrom   `json:"unlinked,omitempty"`
}

const (
	linksMaxLines    = 3
	unlinkedMaxFiles = 50
	unlinkedMinName  = 3
)

// lineOf is the 0-based line holding byte offset at in text.
func lineOf(text string, at int) int {
	return strings.Count(text[:min(at, len(text))], "\n")
}

// linksTo lists the files linking to p, other than the files inside p when p
// is a folder (their links move with them). Wiki links count since 0.129.0.
func (s *Service) linksTo(ctx context.Context, r *repository, space string, in Input) (any, error) {
	p := strings.TrimSuffix(in.Path, "/")
	if !validPath(p) {
		return nil, invalid("Invalid path.")
	}
	state, files, err := r.snapshot(ctx, in.Revision)
	if err != nil {
		return nil, err
	}
	_, isFile := files[p]
	isFolder := folderUnder(files, p)
	if !isFile && !isFolder {
		return nil, missing()
	}
	facts, err := r.spaceFacts(ctx, files)
	if err != nil {
		return nil, err
	}
	resolver := spaceResolver(files, facts)
	reaches := func(target string) bool {
		return target == p || !isFile && strings.HasPrefix(target, p+"/")
	}
	result := LinksResult{Space: space, State: state, Path: p, Folder: !isFile, LinkedFrom: []LinkedFrom{}}
	paths := make([]string, 0, len(facts))
	for fp := range facts {
		paths = append(paths, fp)
	}
	sort.Strings(paths)
	linking := map[string]bool{}
	for _, fp := range paths {
		if fp == p || !isFile && strings.HasPrefix(fp, p+"/") {
			continue
		}
		f := facts[fp]
		var at []int
		for _, l := range f.Links {
			if target, _, ok := resolveLink(fileFolder(fp), l.path); ok && reaches(target) {
				at = append(at, l.start)
			}
		}
		for _, l := range f.Wiki {
			if target := resolver.resolve(l.Name, fileFolder(fp)); target != "" && reaches(target) {
				at = append(at, l.Start)
			}
		}
		if len(at) == 0 {
			continue
		}
		linking[fp] = true
		lf := LinkedFrom{Path: fp, Links: len(at)}
		if isFile {
			b, err := r.blob(ctx, files[fp].Blob)
			if err != nil {
				return nil, err
			}
			text := string(b)
			lines := splitLines(text)
			sort.Ints(at)
			seen := map[int]bool{}
			for _, off := range at {
				n := lineOf(text, off)
				if seen[n] || n >= len(lines) || len(lf.Lines) == linksMaxLines {
					continue
				}
				seen[n] = true
				lf.Lines = append(lf.Lines, RankedLine{Line: n + 1, Text: clipLine(trimLineEnd(lines[n]))})
			}
		}
		result.LinkedFrom = append(result.LinkedFrom, lf)
	}
	if !isFile {
		return result, nil
	}
	if own := facts[p]; own != nil {
		out := map[string]*OutgoingLink{}
		var order []string
		add := func(key string, l OutgoingLink) {
			if o, ok := out[key]; ok {
				o.Links++
				o.Embed = o.Embed || l.Embed
				return
			}
			l.Links = 1
			out[key] = &l
			order = append(order, key)
		}
		for _, l := range own.Links {
			if target, isFolder, ok := resolveLink(fileFolder(p), l.path); ok && !isFolder {
				_, exists := files[target]
				if exists || !folderUnder(files, target) {
					add(target, OutgoingLink{Path: target, Missing: !exists})
				}
			}
		}
		for _, l := range own.Wiki {
			if target := resolver.resolve(l.Name, fileFolder(p)); target != "" {
				add(target, OutgoingLink{Path: target, Embed: l.Embed})
			} else {
				add("\x00"+strings.ToLower(l.Name), OutgoingLink{Name: l.Name, Missing: true, Embed: l.Embed})
			}
		}
		result.Outgoing = []OutgoingLink{}
		for _, k := range order {
			result.Outgoing = append(result.Outgoing, *out[k])
		}
	}
	if in.Unlinked && isMarkdownPath(p) {
		unlinked, err := s.unlinkedMentions(ctx, r, space, p, facts[p], files, linking)
		if err != nil {
			return nil, err
		}
		result.Unlinked = unlinked
	}
	return result, nil
}

// unlinkedMentions are the Markdown files that mention p's name (without
// .md) or one of its aliases as whole words, outside a link, and don't link
// to it. Found through search, so the search index speeds it up when on.
func (s *Service) unlinkedMentions(ctx context.Context, r *repository, space, p string, own *noteFacts, files map[string]record, linking map[string]bool) ([]LinkedFrom, error) {
	names := []string{stripNoteExtension(path.Base(p))}
	if own != nil {
		names = append(names, own.Aliases...)
	}
	byPath := map[string]*LinkedFrom{}
	seen := map[string]map[int]bool{} // a line naming the note and an alias counts once
	var order []string
	for _, name := range names {
		if len([]rune(name)) < unlinkedMinName {
			continue
		}
		found, err := s.search(ctx, r, space, Input{Query: name, IgnoreCase: true, Limit: maxSearchLimit})
		if err != nil {
			return nil, err
		}
		low := strings.ToLower(name)
		for _, m := range found.(SearchResult).Matches {
			if m.Path == p || linking[m.Path] || !isMarkdownPath(m.Path) || hiddenPath(m.Path) || !mentions(m.Text, low) {
				continue
			}
			lf, ok := byPath[m.Path]
			if !ok {
				if len(order) == unlinkedMaxFiles {
					continue
				}
				lf = &LinkedFrom{Path: m.Path}
				byPath[m.Path] = lf
				seen[m.Path] = map[int]bool{}
				order = append(order, m.Path)
			}
			if seen[m.Path][m.Line] {
				continue
			}
			seen[m.Path][m.Line] = true
			lf.Links++
			if len(lf.Lines) < linksMaxLines {
				lf.Lines = append(lf.Lines, RankedLine{Line: m.Line, Text: m.Text})
			}
		}
	}
	sort.Strings(order)
	out := []LinkedFrom{}
	for _, fp := range order {
		out = append(out, *byPath[fp])
	}
	return out, nil
}

// mentions reports whether line holds name (lower case) as whole words,
// somewhere not inside [[...]], [...](...) or a #tag.
func mentions(line, name string) bool {
	low := strings.ToLower(line)
	for from := 0; ; {
		i := strings.Index(low[from:], name)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(name)
		from = i + 1
		if i > 0 && wordByte(low[i-1]) || end < len(low) && wordByte(low[end]) {
			continue
		}
		if i > 0 && low[i-1] == '#' {
			continue
		}
		open := strings.LastIndex(low[:i], "[[")
		if open >= 0 && !strings.Contains(low[open:i], "]]") {
			continue
		}
		bracket := strings.LastIndex(low[:i], "[")
		if bracket >= 0 && !strings.Contains(low[bracket:i], "]") && strings.Contains(low[end:], "](") {
			continue
		}
		return true
	}
}

func wordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 0x80
}

// LinkChange is what a move with updateLinks did to links: the files whose
// links it rewrote, and those it had to leave (read-only for the writer, or
// in a GitHub folder).
type LinkChange struct {
	Updated []string `json:"updated"`
	Skipped []string `json:"skipped,omitempty"`
}

// writeLinkPath writes a space path as a link target in the style of the
// link it replaces.
func writeLinkPath(p string, l rawLink) string {
	if l.dot && !strings.HasPrefix(p, "../") {
		p = "./" + p
	}
	if l.angle {
		return p
	}
	if l.encoded || strings.ContainsAny(p, " ()<>") {
		segments := strings.Split(p, "/")
		for i, s := range segments {
			segments[i] = url.PathEscape(s)
		}
		return strings.Join(segments, "/")
	}
	return p
}

// linkEdit replaces text[start:end] with text.
type linkEdit struct {
	start, end int
	text       string
}

// applyLinkEdits is text with edits made (they may come in any order; ones
// that overlap an earlier one are left out).
func applyLinkEdits(text string, edits []linkEdit) string {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		if e.start < last || e.end > len(text) {
			continue
		}
		b.WriteString(text[last:e.start])
		b.WriteString(e.text)
		last = e.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// rewriteLinks is text with the links that the move m breaks written again.
// oldPath is where the file was before the move, newPath where it is now.
func rewriteLinks(text string, links []rawLink, oldPath, newPath string, m pathMoves) (string, int) {
	edits := markdownLinkEdits(text, links, oldPath, newPath, m)
	if len(edits) == 0 {
		return text, 0
	}
	return applyLinkEdits(text, edits), len(edits)
}

// markdownLinkEdits are the edits that write again the Markdown links the
// move m breaks.
func markdownLinkEdits(text string, links []rawLink, oldPath, newPath string, m pathMoves) []linkEdit {
	oldFolder, newFolder := fileFolder(oldPath), fileFolder(newPath)
	var edits []linkEdit
	for _, l := range links {
		target, isFolder, ok := resolveLink(oldFolder, l.path)
		if !ok || l.end > len(text) {
			continue
		}
		dest, moves := m.dest(target)
		if !moves {
			dest = target
		}
		if now, _, ok := resolveLink(newFolder, l.path); ok && now == dest {
			continue // still reaches it
		}
		written := relativePath(newFolder, dest)
		if isFolder {
			written += "/"
		}
		edits = append(edits, linkEdit{l.start, l.end, writeLinkPath(written, l)})
	}
	return edits
}

// wikiLinkEdits are the edits that rename the wiki links the move breaks
// (small bug 41, 0.129.0): a link that found a file before the move and
// would find another, or none, after it gets the shortest name that finds
// the file where it is now. A heading, block or alias after the name stays.
func wikiLinkEdits(text string, wiki []wikiLink, oldPath, newPath string, m pathMoves, before, after *wikiResolver) []linkEdit {
	var edits []linkEdit
	for _, l := range wiki {
		if l.End > len(text) || text[l.Start:l.End] != l.Name {
			continue
		}
		target := before.resolve(l.Name, fileFolder(oldPath))
		if target == "" {
			continue
		}
		dest, moves := m.dest(target)
		if !moves {
			dest = target
		}
		if after.resolve(l.Name, fileFolder(newPath)) == dest {
			continue
		}
		name := after.wikiNameFor(dest, fileFolder(newPath))
		if strings.Contains(l.Name, "/") {
			// Written as a path: stays a path.
			name = dest
			if isMarkdownPath(dest) {
				name = stripNoteExtension(dest)
			}
		}
		if isMarkdownPath(l.Name) && !isMarkdownPath(name) {
			name += path.Ext(dest)
		}
		edits = append(edits, linkEdit{l.Start, l.End, name})
	}
	return edits
}

// wikiMoves reports whether any wiki link of a file in folder finds, before
// the move, something the move moves.
func wikiMoves(wiki []wikiLink, folder string, m pathMoves, before *wikiResolver) bool {
	for _, l := range wiki {
		if target := before.resolve(l.Name, folder); target != "" {
			if _, moves := m.dest(target); moves {
				return true
			}
		}
	}
	return false
}

// moveResolvers are the wiki link finders of the space before and after
// the move m (after: the space with the move made).
func (r *repository) moveResolvers(ctx context.Context, after map[string]record, m pathMoves, texts map[string]string) (*wikiResolver, *wikiResolver, error) {
	back := pathMoves{from: m.to, to: m.from, folder: m.folder}
	var beforeFiles, afterFiles []string
	beforeAliases, afterAliases := map[string][]string{}, map[string][]string{}
	for p, f := range after {
		was, moved := back.dest(p)
		if !moved {
			was = p
		}
		beforeFiles, afterFiles = append(beforeFiles, was), append(afterFiles, p)
		var aliases []string
		if pending, ok := texts[p]; ok && isMarkdownPath(p) {
			aliases = parseNote(pending).Aliases
		} else if linkable(p, f) {
			facts, _, err := r.noteFactsOf(ctx, f)
			if err != nil {
				return nil, nil, err
			}
			aliases = facts.Aliases
		}
		for _, a := range aliases {
			k := strings.ToLower(a)
			beforeAliases[k] = append(beforeAliases[k], was)
			afterAliases[k] = append(afterAliases[k], p)
		}
	}
	return newWikiResolver(beforeFiles, beforeAliases), newWikiResolver(afterFiles, afterAliases), nil
}

// moveLinks adds to a move about to be committed the Markdown files whose
// links it would break, rewritten. after is the space after the move; texts
// and the returned changes go to the same commit. moved names the files that
// moved (new path → old path).
func (r *repository) moveLinks(ctx context.Context, after map[string]record, m pathMoves, moved map[string]string, texts map[string]string, github map[string]bool) ([]commitChange, *LinkChange, error) {
	person := writerOf(ctx)
	// Lock rules are read from Git, so they leave out the files this commit
	// adds (not stored yet), as moveSettingsPaths does.
	stored := after
	if len(texts) > 0 {
		stored = make(map[string]record, len(after))
		for p, f := range after {
			if _, pending := texts[p]; !pending {
				stored[p] = f
			}
		}
	}
	readOnly, err := r.readOnlyRules(ctx, stored, nil)
	if err != nil {
		return nil, nil, err
	}
	paths := make([]string, 0, len(after))
	for p, f := range after {
		if _, pending := texts[p]; linkable(p, f) || pending && isMarkdownPath(p) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	before, afterWiki, err := r.moveResolvers(ctx, after, m, texts)
	if err != nil {
		return nil, nil, err
	}
	result := &LinkChange{Updated: []string{}}
	var changes []commitChange
	for _, p := range paths {
		f := after[p]
		oldPath := p
		if was, ok := moved[p]; ok {
			oldPath = was
		}
		var text string
		var facts noteFacts
		if pending, ok := texts[p]; ok {
			text, facts = pending, parseNote(pending)
		} else {
			cached, read, err := r.noteFactsOf(ctx, f)
			if err != nil {
				return nil, nil, err
			}
			facts, text = *cached, read
		}
		if len(facts.Links) == 0 && len(facts.Wiki) == 0 {
			continue
		}
		if _, ok := moved[p]; !ok && !linksInto(facts.Links, fileFolder(p), m) && !wikiMoves(facts.Wiki, fileFolder(p), m, before) {
			continue
		}
		if text == "" {
			b, err := r.blob(ctx, f.Blob)
			if err != nil {
				return nil, nil, err
			}
			text = string(b)
		}
		edits := append(markdownLinkEdits(text, facts.Links, oldPath, p, m), wikiLinkEdits(text, facts.Wiki, oldPath, p, m, before, afterWiki)...)
		if len(edits) == 0 {
			continue
		}
		out := applyLinkEdits(text, edits)
		if githubFolderAround(github, fileFolder(p)) != "" || blocks(fileLock(readOnly, p), person) || int64(len(out)) > r.limits.MaxFileBytes {
			result.Skipped = append(result.Skipped, p)
			continue
		}
		f.Bytes = int64(len(out))
		after[p] = f
		texts[p] = out
		result.Updated = append(result.Updated, p)
		if _, ok := moved[p]; !ok {
			changes = append(changes, commitChange{f.ID, "write", p})
		}
	}
	return changes, result, nil
}

// linksInto reports whether any of links, written in folder, reaches
// something the move m moves.
func linksInto(links []rawLink, folder string, m pathMoves) bool {
	for _, l := range links {
		if target, _, ok := resolveLink(folder, l.path); ok {
			if _, moves := m.dest(target); moves {
				return true
			}
		}
	}
	return false
}
