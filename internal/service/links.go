package service

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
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
// changed since the last one. It lives in memory and fills again after a
// restart, as files are asked about.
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

// maxLinkCache bounds the parsed files kept in memory; past it the cache
// starts again.
const maxLinkCache = 50000

var linkCache = struct {
	sync.Mutex
	byBlob map[string][]rawLink
}{byBlob: map[string][]rawLink{}}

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

// fileLinks is the parsed links of one file, from the cache when its content
// was read before.
func (r *repository) fileLinks(ctx context.Context, f record) ([]rawLink, string, error) {
	linkCache.Lock()
	links, cached := linkCache.byBlob[f.Blob]
	linkCache.Unlock()
	if cached {
		return links, "", nil
	}
	b, err := r.blob(ctx, f.Blob)
	if err != nil {
		return nil, "", err
	}
	text := string(b)
	links = parseLinks(text)
	linkCache.Lock()
	if len(linkCache.byBlob) >= maxLinkCache {
		linkCache.byBlob = map[string][]rawLink{}
	}
	linkCache.byBlob[f.Blob] = links
	linkCache.Unlock()
	return links, text, nil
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
	go func() {
		linksWarming <- struct{}{}
		defer func() { <-linksWarming }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		for p, f := range files {
			if r.closed.Load() || ctx.Err() != nil {
				return
			}
			if !linkable(p, f) {
				continue
			}
			if _, _, err := r.fileLinks(ctx, f); err != nil {
				// Left for the lookup that needs it, which reports the error.
				r.linksWarm.Store("")
				return
			}
		}
	}()
}

// linkable reports a file whose links the index reads: Markdown text, not a
// virtual file or record.
func linkable(p string, f record) bool {
	return isMarkdownPath(p) && f.Virtual == nil && f.Record == nil && f.Blob != ""
}

// LinkedFrom is one file that links to the path asked about.
type LinkedFrom struct {
	Path  string `json:"path"`
	Links int    `json:"links"`
}

// LinksResult answers GET .../links?path=: the files linking to path (a file,
// or a folder and everything in it).
type LinksResult struct {
	Space      string       `json:"space"`
	State      string       `json:"state"`
	Path       string       `json:"path"`
	Folder     bool         `json:"folder,omitempty"`
	LinkedFrom []LinkedFrom `json:"linkedFrom"`
}

// linksTo lists the files linking to p, other than the files inside p when p
// is a folder (their links move with them).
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
	result := LinksResult{Space: space, State: state, Path: p, Folder: !isFile, LinkedFrom: []LinkedFrom{}}
	paths := make([]string, 0, len(files))
	for fp, f := range files {
		if linkable(fp, f) {
			paths = append(paths, fp)
		}
	}
	sort.Strings(paths)
	for _, fp := range paths {
		if !isFile && strings.HasPrefix(fp, p+"/") {
			continue
		}
		links, _, err := r.fileLinks(ctx, files[fp])
		if err != nil {
			return nil, err
		}
		n := 0
		for _, l := range links {
			target, _, ok := resolveLink(fileFolder(fp), l.path)
			if !ok {
				continue
			}
			if target == p || !isFile && strings.HasPrefix(target, p+"/") {
				n++
			}
		}
		if n > 0 && fp != p {
			result.LinkedFrom = append(result.LinkedFrom, LinkedFrom{Path: fp, Links: n})
		}
	}
	return result, nil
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

// rewriteLinks is text with the links that the move m breaks written again.
// oldPath is where the file was before the move, newPath where it is now.
func rewriteLinks(text string, links []rawLink, oldPath, newPath string, m pathMoves) (string, int) {
	oldFolder, newFolder := fileFolder(oldPath), fileFolder(newPath)
	var b strings.Builder
	last, n := 0, 0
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
		b.WriteString(text[last:l.start])
		b.WriteString(writeLinkPath(written, l))
		last = l.end
		n++
	}
	if n == 0 {
		return text, 0
	}
	b.WriteString(text[last:])
	return b.String(), n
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
	result := &LinkChange{Updated: []string{}}
	var changes []commitChange
	for _, p := range paths {
		f := after[p]
		oldPath := p
		if was, ok := moved[p]; ok {
			oldPath = was
		}
		var text string
		var links []rawLink
		if pending, ok := texts[p]; ok {
			text, links = pending, parseLinks(pending)
		} else {
			cached, read, err := r.fileLinks(ctx, f)
			if err != nil {
				return nil, nil, err
			}
			links, text = cached, read
		}
		if len(links) == 0 {
			continue
		}
		if _, ok := moved[p]; !ok && !linksInto(links, fileFolder(p), m) {
			continue
		}
		if text == "" {
			b, err := r.blob(ctx, f.Blob)
			if err != nil {
				return nil, nil, err
			}
			text = string(b)
		}
		out, n := rewriteLinks(text, links, oldPath, p, m)
		if n == 0 {
			continue
		}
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
