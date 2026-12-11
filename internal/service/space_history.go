package service

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A space's history on the website (0.134.0, Obsidian release E):
//
//   - GET .../deleted?folder=F lists the files deleted from the space (or
//     from folder F) that are not back: newest delete first, with who and
//     when. History keeps every deleted file, so any of them can come back.
//   - POST .../restore {"path", "revision", "ifInState"} puts one back as it
//     was just before that delete. A virtual file comes back with the same
//     content (the sweep keeps what history names, virtual_sweep.go).
//   - GET .../usage splits what the space takes up into its files as they
//     are now, their older versions (history), and its databases.
//   - POST .../wipe-history {"before", "confirm": true} lets the space's
//     owner (or someone who acts for the owner, such as an organisation's
//     admin, acting_owners.go) wipe the history before a date, as the
//     console's `metatrash spaces wipe-history -before` does
//     (wipe_history.go). It runs in the background; GET says how it went.
//     The old repository is kept in <data>/history-backups/ for
//     ownerWipeBackupDays, then removed, so the space really shrinks.
//
// Wiping history also drops files deleted before the date: nothing names
// them any more, so the sweep removes their content.

// maxDeletedListed caps the deleted list; maxDeletedScanned caps the
// commits read to find it.
const (
	maxDeletedListed  = 200
	maxDeletedScanned = 5000
)

// ownerWipeBackupDays is how long an owner's wipe keeps the old repository.
const ownerWipeBackupDays = 7

// ownerWipeMark is in the names of the backups an owner's wipe leaves.
const ownerWipeMark = "-owner-"

// DeletedFile is one deleted file that can come back.
type DeletedFile struct {
	Path string `json:"path"`
	ID   string `json:"id"`
	// Revision is the commit that deleted it; restore takes it back from
	// the one before.
	Revision string        `json:"revision"`
	Deleted  string        `json:"deleted"`
	By       *changeAuthor `json:"by,omitempty"`
	Bytes    int64         `json:"bytes,omitempty"`
	Virtual  bool          `json:"virtual,omitempty"`
}

// DeletedResult is GET .../deleted.
type DeletedResult struct {
	Space string        `json:"space"`
	State string        `json:"state"`
	Files []DeletedFile `json:"files"`
	// Truncated: there may be older deleted files than these.
	Truncated bool `json:"truncated,omitempty"`
}

// deletedFiles lists the files deleted under folder ("" for the whole
// space) that are not back.
func (s *Service) deletedFiles(ctx context.Context, r *repository, space, folder string) (DeletedResult, error) {
	if folder != "" && (!strings.HasSuffix(folder, "/") || !validPath(strings.TrimSuffix(folder, "/"))) {
		return DeletedResult{}, invalid(`folder is "" for the whole space, or a folder path ending in /.`)
	}
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return DeletedResult{}, err
	}
	result := DeletedResult{Space: space, State: head, Files: []DeletedFile{}}
	if head == "" {
		return result, nil
	}
	ids := map[string]bool{}
	for _, f := range files {
		ids[f.ID] = true
	}
	b, err := git(ctx, r.path, "", nil, "log", "--first-parent", "--fixed-strings", "--grep= delete ", "--format=%x1e%H%x09%cI%n%B", "--max-count="+strconv.Itoa(maxDeletedScanned), head, "--")
	if err != nil {
		return DeletedResult{}, err
	}
	seen := map[string]bool{}
	for _, entry := range strings.Split(string(b), "\x1e") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		header, body, _ := strings.Cut(entry, "\n")
		commit, when, ok := strings.Cut(header, "\t")
		if !ok || !hashPattern.MatchString(commit) {
			continue
		}
		stamp, err := time.Parse(time.RFC3339, when)
		if err != nil {
			continue
		}
		var gone []DeletedFile
		for _, line := range strings.Split(body, "\n") {
			fields := strings.SplitN(line, " ", 3)
			if len(fields) != 3 || fields[1] != "delete" || !idPattern.MatchString(fields[0]) {
				continue
			}
			p := fields[2]
			if seen[p] || !strings.HasPrefix(p, folder) || !restorablePath(p) {
				continue
			}
			seen[p] = true
			if _, back := files[p]; back || ids[fields[0]] {
				continue
			}
			gone = append(gone, DeletedFile{Path: p, ID: fields[0], Revision: commit, Deleted: stamp.UTC().Format(time.RFC3339), By: parseAuthor(body)})
		}
		if len(gone) == 0 {
			continue
		}
		// Sizes come from the index before the delete.
		if before, err := r.indexAt(ctx, commit+"^"); err == nil {
			for i := range gone {
				if f, ok := before[gone[i].Path]; ok {
					gone[i].Bytes = f.Bytes
					if f.Virtual != nil {
						gone[i].Bytes, gone[i].Virtual = f.Virtual.Size, true
					}
				}
			}
		}
		sort.Slice(gone, func(i, j int) bool { return gone[i].Path < gone[j].Path })
		for _, f := range gone {
			if len(result.Files) == maxDeletedListed {
				result.Truncated = true
				return result, nil
			}
			result.Files = append(result.Files, f)
		}
	}
	if strings.Count(string(b), "\x1e") >= maxDeletedScanned {
		result.Truncated = true
	}
	return result, nil
}

// restorablePath leaves out the service's own files and folder settings,
// which come back with their folder or not at all.
func restorablePath(p string) bool {
	return !strings.HasPrefix(p, serviceDir) && !isFolderConfig(p) && validPath(p)
}

type restoreRequest struct {
	Path      string `json:"path"`
	Revision  string `json:"revision"`
	IfInState string `json:"ifInState"`
}

// restoreFile puts a deleted file back as it was before revision deleted it.
func (s *Service) restoreFile(ctx context.Context, r *repository, space string, in restoreRequest) (WriteResult, error) {
	if !validPath(in.Path) || !restorablePath(in.Path) {
		return WriteResult{}, invalid("path must be a deleted file from the deleted list.")
	}
	if !hashPattern.MatchString(in.Revision) {
		return WriteResult{}, invalid("revision must be the commit from the deleted list.")
	}
	if !hashPattern.MatchString(in.IfInState) {
		return WriteResult{}, invalid("ifInState must be a commit hash from read/list.")
	}
	after, err := r.indexAt(ctx, in.Revision)
	if err != nil {
		return WriteResult{}, problem(404, "not_found", "File or revision not found.")
	}
	before, err := r.indexAt(ctx, in.Revision+"^")
	if err != nil {
		return WriteResult{}, problem(404, "not_found", "File or revision not found.")
	}
	f, had := before[in.Path]
	if _, still := after[in.Path]; !had || still {
		return WriteResult{}, problem(404, "not_found", in.Path+" wasn't deleted by that change.")
	}
	// The revision must be in this space's history, not merely an object
	// that happens to be in the repository.
	if _, err := git(ctx, r.path, "", nil, "merge-base", "--is-ancestor", in.Revision, branch); err != nil {
		return WriteResult{}, problem(404, "not_found", "File or revision not found.")
	}
	text, err := r.blob(ctx, f.Blob)
	if err != nil {
		return WriteResult{}, err
	}
	body := string(text)
	write := Input{Path: in.Path, Text: &body, IfInState: in.IfInState, CreateOnly: true}
	if f.Virtual != nil {
		v := *f.Virtual
		write.Virtual = &v
	}
	value, err := s.dispatchRepository(ctx, r, space, "write", write)
	if err != nil {
		return WriteResult{}, err
	}
	return value.(WriteResult), nil
}

// SpaceUsageSplit is GET .../usage: bytes, as Settings shows them.
type SpaceUsageSplit struct {
	Space string `json:"space"`
	// Current is the files as they are now: their text in Git plus the
	// content of their virtual files.
	Current int64 `json:"current"`
	// History is older versions and deleted files: the rest of Git and of
	// the virtual files' content.
	History   int64 `json:"history"`
	Databases int64 `json:"databases"`
	// Total is all three; Git and Files are how the account's numbers
	// split it (siteUsage).
	Total int64 `json:"total"`
	Git   int64 `json:"git"`
	Files int64 `json:"files"`
	// Measured is when the stored numbers were measured (RFC 3339).
	Measured string `json:"measured,omitempty"`
}

// usageSplit splits the space's measured usage into now and history.
func (s *Service) usageSplit(ctx context.Context, r *repository, space string) (SpaceUsageSplit, error) {
	u := r.usage.snapshot()
	out := SpaceUsageSplit{Space: space, Git: u.GitBytes, Files: u.FileBytes, Databases: u.DatabaseBytes, Total: u.Total(), Measured: siteTime(u.oldest())}
	if u.GitAt.IsZero() {
		// Not measured yet (a configured space, or just started): measure
		// the repository now.
		size, err := func() (int64, error) {
			r.quota.mu.Lock()
			defer r.quota.mu.Unlock()
			return r.measureRepositoryBytes()
		}()
		if err != nil {
			return SpaceUsageSplit{}, err
		}
		out.Git = size
		out.Databases = s.databases.bytes(databaseKey(r))
		out.Total = out.Git + out.Files + out.Databases
		out.Measured = siteTime(s.now())
	}
	head, err := r.head(ctx)
	if err != nil {
		return SpaceUsageSplit{}, err
	}
	var gitNow, filesNow int64
	if head != "" {
		tree, err := git(ctx, r.path, "", nil, "ls-tree", "-r", "-t", head)
		if err != nil {
			return SpaceUsageSplit{}, err
		}
		var objects strings.Builder
		for _, line := range strings.Split(string(tree), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				objects.WriteString(fields[2] + "\n")
			}
		}
		objects.WriteString(head + "\n" + head + "^{tree}\n")
		sizes, err := git(ctx, r.path, "", []byte(objects.String()), "cat-file", "--batch-check=%(objectsize:disk)")
		if err != nil {
			return SpaceUsageSplit{}, err
		}
		for _, line := range strings.Split(string(sizes), "\n") {
			if n, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64); err == nil {
				gitNow += n
			}
		}
		index, err := r.currentIndex(ctx)
		if err != nil {
			return SpaceUsageSplit{}, err
		}
		counted := map[string]bool{}
		for _, f := range index {
			if f.Virtual == nil {
				continue
			}
			for _, hash := range []string{f.Virtual.SHA256, f.Virtual.TextSHA256} {
				if hash == "" || counted[hash] {
					continue
				}
				counted[hash] = true
				if size, ok := r.usage.objectSize(hash); ok {
					filesNow += size
				} else if hash == f.Virtual.SHA256 {
					filesNow += f.Virtual.Size
				}
			}
		}
	}
	// Git's number includes the databases kept in it before they were
	// loaded; measured numbers can lag the files by a little.
	gitNow = min(gitNow, out.Git)
	filesNow = min(filesNow, out.Files)
	if out.Files == 0 && filesNow > 0 && u.FilesAt.IsZero() {
		out.Files = filesNow
		out.Total += filesNow
	}
	out.Current = gitNow + filesNow
	out.History = max(0, out.Total-out.Databases-out.Current)
	return out, nil
}

// objectSize is a bucket object's size, when the space's listing knows it.
func (u *spaceUsage) objectSize(hash string) (int64, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if size, ok := u.recent[hash]; ok {
		return size, true
	}
	size, ok := u.known[hash]
	return size, ok
}

// ownerWipe is one space's wipe started from the website.
type ownerWipe struct {
	Running  bool   `json:"running"`
	Before   string `json:"before,omitempty"`
	Started  string `json:"started,omitempty"`
	Finished string `json:"finished,omitempty"`
	// CommitsBefore and CommitsAfter count the changes in History.
	CommitsBefore int    `json:"commitsBefore,omitempty"`
	CommitsAfter  int    `json:"commitsAfter,omitempty"`
	Error         string `json:"error,omitempty"`
}

type ownerWipes struct {
	mu     sync.Mutex
	spaces map[string]*ownerWipe
}

func (w *ownerWipes) get(id string) ownerWipe {
	w.mu.Lock()
	defer w.mu.Unlock()
	if v := w.spaces[id]; v != nil {
		return *v
	}
	return ownerWipe{}
}

type wipeHistoryRequest struct {
	// Before is a date (2006-01-02, the start of that day in UTC) or an
	// RFC 3339 time; empty wipes all history up to now.
	Before  string `json:"before"`
	Confirm bool   `json:"confirm"`
}

// startOwnerWipe checks the request and starts the wipe in the background.
func (s *Service) startOwnerWipe(r *repository, actorID string, in wipeHistoryRequest) (ownerWipe, error) {
	if r == nil || !r.owned || !idPattern.MatchString(r.id) {
		return ownerWipe{}, problem(404, "not_found", "Only spaces of an account have a history to wipe here.")
	}
	owner := s.repositoryOwner(r)
	if owner == "" || actorID != owner && (s.ownedDB == nil || !s.ownedDB.actsFor(context.Background(), actorID, owner)) {
		return ownerWipe{}, problem(403, "forbidden", "Only the space's owner can wipe its history.")
	}
	if !in.Confirm {
		return ownerWipe{}, invalid(`Wiping history can't be undone from the website: send "confirm": true.`)
	}
	var before time.Time
	if in.Before != "" {
		t, err := time.Parse("2006-01-02", in.Before)
		if err != nil {
			if t, err = time.Parse(time.RFC3339, in.Before); err != nil {
				return ownerWipe{}, invalid("before is a date such as 2026-12-01, or empty for all history up to now.")
			}
		}
		if t.After(s.now()) {
			return ownerWipe{}, invalid("before can't be in the future.")
		}
		before = t.UTC()
	}
	s.wipes.mu.Lock()
	if s.wipes.spaces == nil {
		s.wipes.spaces = map[string]*ownerWipe{}
	}
	if w := s.wipes.spaces[r.id]; w != nil && w.Running {
		s.wipes.mu.Unlock()
		return ownerWipe{}, problem(409, "conflict", "This space's history is being wiped already.")
	}
	state := &ownerWipe{Running: true, Started: s.now().UTC().Format(time.RFC3339)}
	if !before.IsZero() {
		state.Before = before.Format(time.RFC3339)
	}
	s.wipes.spaces[r.id] = state
	started := *state
	s.wipes.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), resetTimeout)
		defer cancel()
		result, err := s.wipeHistoryAs(ctx, r, before, "", ownerWipeMark)
		s.wipes.mu.Lock()
		defer s.wipes.mu.Unlock()
		state.Running = false
		state.Finished = s.now().UTC().Format(time.RFC3339)
		state.CommitsBefore, state.CommitsAfter = result.Before, result.After
		if err != nil {
			state.Error = "The history could not be wiped. Nothing was changed."
			log.Printf("wipe history: space %s (by its owner) failed: %v", r.id, err)
			return
		}
		if result.Rewritten == 0 {
			state.CommitsAfter = result.Before
			log.Printf("wipe history: space %s (by its owner): nothing to wipe (%d commits)", r.id, result.Before)
			return
		}
		log.Printf("wipe history: space %s (by its owner): %d commits now (was %d); the old repository is at %s for %d days", r.id, result.After, result.Before, result.Backup, ownerWipeBackupDays)
		// Settings shows the smaller space at once, not after the daily measure.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if err := s.measureSpace(ctx, r, nil); err != nil {
				log.Printf("storage: space %s: %v", r.id, err)
			}
		}()
	}()
	return started, nil
}

// pruneOwnerWipeBackups removes owners' wipe backups older than
// ownerWipeBackupDays. The console's backups stay until removed by hand.
func (s *Service) pruneOwnerWipeBackups() {
	dir := filepath.Join(filepath.Dir(s.resets.dir), "history-backups")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-ownerWipeBackupDays * 24 * time.Hour)
	for _, e := range entries {
		if !e.IsDir() || !strings.Contains(e.Name(), ownerWipeMark) || !strings.HasSuffix(e.Name(), ".git") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			log.Printf("wipe history: removing old backup %s: %v", e.Name(), err)
		}
	}
}

// serveDeleted is GET .../deleted.
func (h *httpAdapter) serveDeleted(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q := r.URL.Query()
	for k := range q {
		if k != "folder" {
			sendError(w, invalid("Unknown query parameter."))
			return
		}
	}
	value, err := h.service.deletedFiles(r.Context(), repo, space, q.Get("folder"))
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sendJSON(w, 200, value)
}

// serveRestore is POST .../restore.
func (h *httpAdapter) serveRestore(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	var in restoreRequest
	if err := readJSONBody(w, r, 4096, &in); err != nil {
		sendError(w, invalid(`Send {"path", "revision", "ifInState"}.`))
		return
	}
	value, err := h.service.restoreFile(r.Context(), repo, space, in)
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, value)
}

// serveUsage is GET .../usage.
func (h *httpAdapter) serveUsage(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	value, err := h.service.usageSplit(r.Context(), repo, space)
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sendJSON(w, 200, value)
}

// serveWipeHistory is GET and POST .../wipe-history, the website only.
func (h *httpAdapter) serveWipeHistory(w http.ResponseWriter, r *http.Request, repo *repository) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	identity, _ := r.Context().Value(mcpIdentityKey{}).(mcpIdentity)
	author, ok := authorOf(r.Context())
	if identity.oauth == nil || identity.oauth.UserID == "" || !ok || author.Kind != "person" {
		sendError(w, problem(403, "forbidden", "Only the space's owner, signed in on the website, can wipe its history."))
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Cache-Control", "no-store")
		sendJSON(w, 200, h.service.wipes.get(repo.id))
		return
	}
	var in wipeHistoryRequest
	if err := readJSONBody(w, r, 4096, &in); err != nil {
		sendError(w, invalid(`Send {"before": "2026-12-01", "confirm": true}.`))
		return
	}
	value, err := h.service.startOwnerWipe(repo, identity.oauth.UserID, in)
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 202, value)
}
