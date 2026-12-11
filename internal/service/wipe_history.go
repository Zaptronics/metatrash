package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Wiping history (0.120.0). `metatrash spaces wipe-history <space>
// [-before TIME] [-files PATTERN]` rewrites a space's history so earlier
// versions are gone while the files stay as they are now. Dave, 2026-12-06:
// grandiose-bridges is copied into the public space with its history, and
// the working history in it was never meant for visitors; later he adds
// made-up histories to some files to show comparing versions.
//
//   - No options: one commit holding the files as they are now.
//   - -before TIME: commits before TIME become one commit (the space as it
//     was then); later commits stay, with their authors, times and messages.
//   - -files PATTERN: only those files lose their history (before TIME, or
//     all of it): in earlier commits they hold the version they had at TIME
//     (or now), and commits left with nothing else to say go.
//
// The old repository is kept in <data>/history-backups/, so it can be put
// back by hand. The console leaves a request in <data>/resets/, which the
// running service acts on within 30 seconds. Clients that remember a state
// of the space (MT Sync, an open editor) see it changed and read it again.
// History is followed along first parents; merges become plain commits.

const wipeAskSuffix = ".wipe"

// WipeRequest is what the console asks for.
type WipeRequest struct {
	// Space is owner/slug or a spaces.json name.
	Space string `json:"space"`
	// Before keeps commits at or after it; zero wipes up to now.
	Before time.Time `json:"before,omitzero"`
	// Files limits the wipe to matching files (wipeMatcher); empty is all.
	Files string `json:"files,omitempty"`
}

func (q WipeRequest) check() error {
	owner, slug, owned := strings.Cut(q.Space, "/")
	if owned && (!usernamePattern.MatchString(owner) || !spacePattern.MatchString(slug)) || !owned && !spacePattern.MatchString(q.Space) {
		return fmt.Errorf("%q is not a space: use owner/slug or a spaces.json name such as public", q.Space)
	}
	for _, p := range splitPatterns(q.Files) {
		if _, err := pathpkg.Match(p, ""); err != nil {
			return fmt.Errorf("bad pattern %q", p)
		}
	}
	return nil
}

// RequestWipeHistory leaves the request a running server acts on within a
// minute.
func RequestWipeHistory(dataDir string, q WipeRequest) error {
	if err := q.check(); err != nil {
		return err
	}
	dir := filepath.Join(dataDir, "resets")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	name := strconv.FormatInt(time.Now().UnixNano(), 36) + wipeAskSuffix
	return os.WriteFile(filepath.Join(dir, name), b, 0o600)
}

func splitPatterns(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.Trim(strings.TrimSpace(p), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// wipeMatcher matches a file's path against comma-separated patterns: a
// glob on the whole path (Board/*.md), a folder (Board matches everything
// under it), or, with no slash, a glob on the name in any folder (*.md).
func wipeMatcher(files string) func(string) bool {
	patterns := splitPatterns(files)
	return func(p string) bool {
		if len(patterns) == 0 {
			return true
		}
		for _, pat := range patterns {
			if ok, _ := pathpkg.Match(pat, p); ok || strings.HasPrefix(p, pat+"/") {
				return true
			}
			if !strings.Contains(pat, "/") {
				if ok, _ := pathpkg.Match(pat, pathpkg.Base(p)); ok {
					return true
				}
			}
		}
		return false
	}
}

// wipeLoop acts on wipe requests until the service stops.
func (s *Service) wipeLoop() {
	for {
		s.pruneOwnerWipeBackups()
		entries, _ := os.ReadDir(s.resets.dir)
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), wipeAskSuffix) {
				continue
			}
			file := filepath.Join(s.resets.dir, e.Name())
			b, err := os.ReadFile(file)
			_ = os.Remove(file)
			var q WipeRequest
			if err == nil {
				err = json.Unmarshal(b, &q)
			}
			if err == nil {
				err = q.check()
			}
			if err != nil {
				log.Printf("wipe history: request %s: %v", e.Name(), err)
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), resetTimeout)
			result, err := s.wipeSpace(ctx, q)
			cancel()
			if err != nil {
				log.Printf("wipe history: %s failed: %v", q.Space, err)
				continue
			}
			if result.Rewritten == 0 {
				log.Printf("wipe history: %s: nothing to wipe (%d commits)", q.Space, result.Before)
				continue
			}
			log.Printf("wipe history: %s: %d commits now (was %d); the old repository is at %s", q.Space, result.After, result.Before, result.Backup)
		}
		select {
		case <-s.stop:
			return
		case <-time.After(resetTick):
		}
	}
}

func (s *Service) wipeSpace(ctx context.Context, q WipeRequest) (wipeResult, error) {
	var r *repository
	if strings.Contains(q.Space, "/") {
		var err error
		if r, err = s.resetSource(ctx, q.Space); err != nil {
			return wipeResult{}, err
		}
	} else if r = s.repos[q.Space]; r == nil {
		return wipeResult{}, fmt.Errorf("no spaces.json space %s", q.Space)
	}
	return s.wipeHistory(ctx, r, q.Before, q.Files)
}

type wipeResult struct {
	// Before and After count commits along first parents.
	Before, After int
	// Rewritten is how many commits were written; 0 means nothing changed.
	Rewritten int
	// Backup is where the old repository went.
	Backup string
}

type wipeCommit struct {
	hash string
	at   time.Time
}

// wipeHistory rewrites r's history (see the top of this file) and keeps the
// old repository in <data>/history-backups/.
func (s *Service) wipeHistory(ctx context.Context, r *repository, before time.Time, files string) (wipeResult, error) {
	return s.wipeHistoryAs(ctx, r, before, files, "-")
}

// wipeHistoryAs is wipeHistory with the backup named <space>-<mark>-<time>
// ("-" for the console's, ownerWipeMark for an owner's, space_history.go).
func (s *Service) wipeHistoryAs(ctx context.Context, r *repository, before time.Time, files, mark string) (wipeResult, error) {
	var result wipeResult
	name := r.id
	if !r.owned {
		name = searchIndexName(r)
	}
	backups := filepath.Join(filepath.Dir(s.resets.dir), "history-backups")
	_, err := s.queued(ctx, r, func() (any, error) {
		work, err := os.MkdirTemp(filepath.Dir(r.path), ".wipe-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
		rewritten := filepath.Join(work, "rewritten.git")
		final := filepath.Join(work, "final.git")
		for _, dir := range []string{rewritten, final} {
			if _, err := git(ctx, "", "", nil, "init", "--bare", "--quiet", "--object-format=sha1", "--initial-branch=main", dir); err != nil {
				return nil, err
			}
		}
		if _, err := git(ctx, rewritten, "", nil, "fetch", "--no-tags", "--quiet", r.path, "+"+branch+":"+branch); err != nil {
			return nil, err
		}
		w := &historyRewrite{ctx: ctx, repo: rewritten, matches: wipeMatcher(files), all: len(splitPatterns(files)) == 0}
		head, err := w.run(before, &result)
		if err != nil || head == "" {
			return nil, err
		}
		// Only what the new history reaches goes into the space.
		if _, err := git(ctx, rewritten, "", nil, "update-ref", branch, head); err != nil {
			return nil, err
		}
		if _, err := git(ctx, final, "", nil, "fetch", "--no-tags", "--quiet", rewritten, "+"+branch+":"+branch); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(backups, 0o700); err != nil {
			return nil, err
		}
		stamp := name + mark + s.now().UTC().Format("20060102T150405Z")
		result.Backup = filepath.Join(backups, stamp+".git")
		for n := 2; ; n++ {
			if _, err := os.Lstat(result.Backup); os.IsNotExist(err) {
				break
			}
			result.Backup = filepath.Join(backups, stamp+"-"+strconv.Itoa(n)+".git")
		}
		if err := renameRetry(r.path, result.Backup); err != nil {
			return nil, fmt.Errorf("keeping the old repository at %s: %w", result.Backup, err)
		}
		if err := renameRetry(final, r.path); err != nil {
			if back := renameRetry(result.Backup, r.path); back != nil {
				log.Printf("wipe history: %s could not be put back from %s: %v", r.path, result.Backup, back)
			}
			return nil, err
		}
		r.quota.mu.Lock()
		r.quota.valid = false
		r.quota.mu.Unlock()
		return nil, nil
	})
	if err != nil {
		return result, err
	}
	if result.Rewritten > 0 {
		r.notify()
	}
	return result, nil
}

// historyRewrite writes the new commits into repo, beside the old ones.
type historyRewrite struct {
	ctx     context.Context
	repo    string
	matches func(string) bool
	all     bool
}

func (w *historyRewrite) git(input []byte, args ...string) (string, error) {
	b, err := git(w.ctx, w.repo, "", input, args...)
	return strings.TrimSpace(string(b)), err
}

// run answers the new head, or "" when nothing changes.
func (w *historyRewrite) run(before time.Time, result *wipeResult) (string, error) {
	out, err := w.git(nil, "log", "--first-parent", "--reverse", "--format=%H %ct", branch)
	if err != nil {
		return "", err
	}
	var commits []wipeCommit
	for _, line := range strings.Split(out, "\n") {
		hash, at, _ := strings.Cut(line, " ")
		sec, err := strconv.ParseInt(at, 10, 64)
		if err != nil || !hashPattern.MatchString(hash) {
			return "", fmt.Errorf("unreadable history line %q", line)
		}
		commits = append(commits, wipeCommit{hash, time.Unix(sec, 0)})
	}
	result.Before, result.After = len(commits), len(commits)
	// anchor is the last commit wiped: its files are what earlier versions
	// become.
	anchor := len(commits) - 1
	if !before.IsZero() {
		anchor = -1
		for i, c := range commits {
			if c.at.Before(before) {
				anchor = i
			}
		}
	}
	if anchor < 0 || w.all && anchor == 0 {
		return "", nil
	}
	parent := ""
	kept := 0
	if w.all {
		label := "up to now"
		if !before.IsZero() {
			label = "before " + before.UTC().Format(time.RFC3339)
		}
		message := fmt.Sprintf("History %s wiped (%d commits)\n", label, anchor+1)
		tree, err := w.git(nil, "rev-parse", commits[anchor].hash+"^{tree}")
		if err != nil {
			return "", err
		}
		if parent, err = w.commit(commits[anchor].hash, tree, "", message); err != nil {
			return "", err
		}
		kept = 1
	} else {
		final, err := w.index(commits[anchor].hash)
		if err != nil {
			return "", err
		}
		byID := map[string]storedRecord{}
		for _, f := range final {
			byID[f.ID] = f
		}
		previous := ""
		changed := false
		for i := 0; i <= anchor; i++ {
			tree, err := w.wipedTree(commits[i].hash, byID)
			if err != nil {
				return "", err
			}
			original, err := w.git(nil, "rev-parse", commits[i].hash+"^{tree}")
			if err != nil {
				return "", err
			}
			changed = changed || tree != original
			if tree == previous {
				changed = true
				continue // nothing left to say
			}
			if parent, err = w.commit(commits[i].hash, tree, parent, ""); err != nil {
				return "", err
			}
			previous = tree
			kept++
		}
		if !changed {
			return "", nil
		}
	}
	for _, c := range commits[anchor+1:] {
		tree, err := w.git(nil, "rev-parse", c.hash+"^{tree}")
		if err != nil {
			return "", err
		}
		if parent, err = w.commit(c.hash, tree, parent, ""); err != nil {
			return "", err
		}
		kept++
	}
	result.After, result.Rewritten = kept, kept
	return parent, nil
}

func (w *historyRewrite) index(commit string) (map[string]storedRecord, error) {
	b, err := w.git(nil, "show", commit+":"+indexPath)
	if err != nil {
		return nil, err
	}
	files := map[string]storedRecord{}
	return files, json.Unmarshal([]byte(b), &files)
}

// wipedTree is commit's tree with each matching file at its final version
// (by file ID), or gone when it was deleted by then.
func (w *historyRewrite) wipedTree(commit string, final map[string]storedRecord) (string, error) {
	files, err := w.index(commit)
	if err != nil {
		return "", err
	}
	changed := false
	for p, f := range files {
		last, ok := final[f.ID]
		if !w.matches(p) && !(ok && w.matches(last.Path)) {
			continue
		}
		if !ok {
			delete(files, p)
			changed = true
			continue
		}
		if f.Blob != last.Blob {
			f.Blob, f.Bytes, f.Virtual, f.Record = last.Blob, last.Bytes, last.Virtual, last.Record
			files[p] = f
			changed = true
		}
	}
	if !changed {
		return w.git(nil, "rev-parse", commit+"^{tree}")
	}
	listing, err := w.git(nil, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return "", err
	}
	metadata, err := json.Marshal(files)
	if err != nil {
		return "", err
	}
	indexBlob, err := w.git(metadata, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	entries := []string{"100644 blob " + indexBlob + "\t" + indexPath}
	for _, entry := range strings.Split(listing, "\x00") {
		_, p, ok := strings.Cut(entry, "\t")
		if ok && strings.HasPrefix(p, serviceDir) && p != indexPath {
			entries = append(entries, entry)
		}
	}
	for p, f := range files {
		entries = append(entries, "100644 blob "+f.Blob+"\t"+p)
	}
	return w.tree(entries)
}

// tree writes nested trees for entries ("mode type hash\tpath", paths with
// slashes) and answers the root's hash.
func (w *historyRewrite) tree(entries []string) (string, error) {
	type node struct {
		files map[string]string
		dirs  map[string]*node
	}
	newNode := func() *node { return &node{files: map[string]string{}, dirs: map[string]*node{}} }
	root := newNode()
	for _, e := range entries {
		head, p, _ := strings.Cut(e, "\t")
		parts := strings.Split(p, "/")
		n := root
		for _, dir := range parts[:len(parts)-1] {
			if n.dirs[dir] == nil {
				n.dirs[dir] = newNode()
			}
			n = n.dirs[dir]
		}
		n.files[parts[len(parts)-1]] = head
	}
	var write func(n *node) (string, error)
	write = func(n *node) (string, error) {
		var lines []string
		for name, head := range n.files {
			lines = append(lines, head+"\t"+name)
		}
		for name, sub := range n.dirs {
			hash, err := write(sub)
			if err != nil {
				return "", err
			}
			lines = append(lines, "040000 tree "+hash+"\t"+name)
		}
		return w.git([]byte(strings.Join(lines, "\x00")+"\x00"), "mktree", "-z")
	}
	return write(root)
}

// commit copies the commit from (author, committer, times, message) with
// another tree and parent; message replaces its message when not empty.
func (w *historyRewrite) commit(from, tree, parent, message string) (string, error) {
	raw, err := w.git(nil, "cat-file", "commit", from)
	if err != nil {
		return "", err
	}
	header, body, _ := strings.Cut(raw, "\n\n")
	lines := []string{"tree " + tree}
	if parent != "" {
		lines = append(lines, "parent "+parent)
	}
	for _, line := range strings.Split(header, "\n") {
		if strings.HasPrefix(line, "author ") || strings.HasPrefix(line, "committer ") {
			lines = append(lines, line)
		}
	}
	if message == "" {
		message = body
	}
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}
	return w.git([]byte(strings.Join(lines, "\n")+"\n\n"+message), "hash-object", "-t", "commit", "-w", "--stdin")
}
