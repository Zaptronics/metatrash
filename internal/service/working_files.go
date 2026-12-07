package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"
)

// Working files (0.119.0, docs/collumii-autosave-live-editing.md in the
// Company repository, step 1): what a person is editing on the website, kept
// in the account database between their keystrokes and Git, so nothing is
// lost when the tab closes, the browser crashes or the service restarts.
//
// One row per person, space and path. The website sends the whole text a
// moment after each change (PUT .../working). A row is in one of two modes:
//
//   - autosave: the service commits it as that person 10 seconds after the
//     last change, or at most 60 seconds after the first uncommitted one
//     while they keep typing. The row stays, clean (pending 0), so the next
//     change carries on from that commit; clean rows go after an hour.
//   - draft: the person turned autosave off. Nothing commits it; only they
//     see it. Save on the website writes the file as before and drops the row.
//
// A row keeps the state and text its changes are based on. If the file
// changed since then (an agent, mtsync, another person), autosave does not
// write over it: the row stops with conflict set and waits for the person,
// who compares and saves as before.
//
// Rows need deploy/account-working-files.sql; until it is applied the routes
// answer 404 working_unavailable and the website keeps its usual Save.
//
//	GET    /api/v1/site/working                                 the person's unsaved files, all spaces
//	DELETE /api/v1/site/working?space=S&path=P                  discard one (also where the space is gone)
//	GET    /api/v1/site/spaces/{space}/working?path=P           one row, with its text
//	PUT    /api/v1/site/spaces/{space}/working?path=P           {text, mode, ifInState, fresh}
//	POST   /api/v1/site/spaces/{space}/working?path=P           {"commit": true}: commit it now (Ctrl+S)

const (
	// workingQuiet is how long after the last change an autosave row is
	// committed.
	workingQuiet = 10 * time.Second
	// workingCap is the longest an autosave row waits while changes keep
	// coming.
	workingCap = 60 * time.Second
	// workingRetry is the wait after a commit that could not run just now
	// (rate limits, a busy service).
	workingRetry = 30 * time.Second
	// workingMaxFiles is how many unsaved files one person may keep.
	workingMaxFiles = 50
	// workingMaxText caps each text a row keeps (the text and its base).
	workingMaxText = 4 << 20
	// workingCleanAfter is how long a clean autosave row is kept.
	workingCleanAfter = time.Hour
	// workingClient names the background commits for rate limits.
	workingClient = "autosave"
)

type workingKey struct{ User, Space, Path string }

type workingFile struct {
	workingKey
	Mode       string
	BaseState  string
	BaseText   string
	Text       string
	Pending    bool
	Conflict   bool
	Note       string
	DirtySince int64
	CreatedAt  int64
	UpdatedAt  int64
}

// workingView is a row as the website sees it.
type workingView struct {
	Space     string `json:"space"`
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	Pending   bool   `json:"pending"`
	Conflict  bool   `json:"conflict,omitempty"`
	Note      string `json:"note,omitempty"`
	UpdatedAt string `json:"updatedAt"`
	// Unavailable: the space can't be opened by this person now (deleted,
	// access removed). The row can still be discarded.
	Unavailable bool    `json:"unavailable,omitempty"`
	BaseState   string  `json:"baseState,omitempty"`
	BaseText    *string `json:"baseText,omitempty"`
	Text        *string `json:"text,omitempty"`
	// NewState is the state an autosave commit (or POST commit) made, when
	// this request made one.
	NewState string `json:"newState,omitempty"`
}

func (w workingFile) view(withText bool) workingView {
	v := workingView{Space: w.Space, Path: w.Path, Mode: w.Mode, Pending: w.Pending, Conflict: w.Conflict, Note: w.Note,
		UpdatedAt: time.UnixMilli(w.UpdatedAt).UTC().Format(time.RFC3339)}
	if withText {
		v.BaseState = w.BaseState
		base, text := w.BaseText, w.Text
		v.BaseText, v.Text = &base, &text
	}
	return v
}

// workingTimers holds the pending autosave commits.
type workingTimers struct {
	mu      sync.Mutex
	timers  map[workingKey]*time.Timer
	locks   map[workingKey]*sync.Mutex
	started bool
	wg      sync.WaitGroup
}

// ---- The table ------------------------------------------------------------

const workingColumns = "user_id, space, path, mode, base_state, base_text, text, pending, conflict, note, dirty_since, created_at, updated_at"

func scanWorking(scan func(...any) error) (workingFile, error) {
	var w workingFile
	var pending, conflict int
	err := scan(&w.User, &w.Space, &w.Path, &w.Mode, &w.BaseState, &w.BaseText, &w.Text, &pending, &conflict, &w.Note, &w.DirtySince, &w.CreatedAt, &w.UpdatedAt)
	w.Pending, w.Conflict = pending == 1, conflict == 1
	return w, err
}

// workingReady reports whether the account database has the table. Asked
// once; a failed look counts as no.
func (db *accountDatabase) workingReady(ctx context.Context) bool {
	if db == nil {
		return false
	}
	db.workingOnce.Do(func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var n int
		err := db.db.QueryRowContext(lookup, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'metatrash_working_files'").Scan(&n)
		db.working = err == nil && n == 1
		if !db.working {
			log.Printf("working files: autosave is off until deploy/account-working-files.sql is applied")
		}
	})
	return db.working
}

func (db *accountDatabase) workingFile(ctx context.Context, k workingKey) (workingFile, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	row := db.db.QueryRowContext(ctx, "SELECT "+workingColumns+" FROM metatrash_working_files WHERE user_id = ? AND space = ? AND path = ?", k.User, k.Space, k.Path)
	w, err := scanWorking(row.Scan)
	if err == sql.ErrNoRows {
		return workingFile{}, false, nil
	}
	if err != nil {
		return workingFile{}, false, fmt.Errorf("cannot read working file")
	}
	return w, true, nil
}

// workingFiles lists a person's unsaved rows without their texts, newest
// first.
func (db *accountDatabase) workingFiles(ctx context.Context, userID string) ([]workingFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out []workingFile
	err := eachRow(ctx, db.db, func(scan func(...any) error) error {
		var w workingFile
		var pending, conflict int
		if err := scan(&w.User, &w.Space, &w.Path, &w.Mode, &pending, &conflict, &w.Note, &w.DirtySince, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return err
		}
		w.Pending, w.Conflict = pending == 1, conflict == 1
		out = append(out, w)
		return nil
	}, "SELECT user_id, space, path, mode, pending, conflict, note, dirty_since, created_at, updated_at FROM metatrash_working_files WHERE user_id = ? AND pending = 1 ORDER BY updated_at DESC LIMIT 200", userID)
	if err != nil {
		return nil, fmt.Errorf("cannot list working files")
	}
	return out, nil
}

// dueWorkingFiles lists every autosave row waiting for its commit, for the
// service's start.
func (db *accountDatabase) dueWorkingFiles(ctx context.Context) ([]workingFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []workingFile
	err := eachRow(ctx, db.db, func(scan func(...any) error) error {
		var w workingFile
		if err := scan(&w.User, &w.Space, &w.Path, &w.DirtySince); err != nil {
			return err
		}
		out = append(out, w)
		return nil
	}, "SELECT user_id, space, path, dirty_since FROM metatrash_working_files WHERE pending = 1 AND conflict = 0 AND mode = 'autosave' LIMIT 100000")
	if err != nil {
		return nil, fmt.Errorf("cannot list working files")
	}
	return out, nil
}

func (db *accountDatabase) countWorkingFiles(ctx context.Context, userID string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var n int
	if err := db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM metatrash_working_files WHERE user_id = ? AND pending = 1", userID).Scan(&n); err != nil {
		return 0, fmt.Errorf("cannot count working files")
	}
	return n, nil
}

func (db *accountDatabase) insertWorking(ctx context.Context, w workingFile) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := db.db.ExecContext(ctx, "INSERT INTO metatrash_working_files ("+workingColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		w.User, w.Space, w.Path, w.Mode, w.BaseState, w.BaseText, w.Text, boolInt(w.Pending), boolInt(w.Conflict), w.Note, w.DirtySince, w.CreatedAt, w.UpdatedAt)
	if err != nil {
		return fmt.Errorf("cannot save working file")
	}
	return nil
}

// updateWorking writes the row's changeable columns. With ifUpdated set it
// changes the row only if nobody updated it since (updated_at), and reports
// whether it did.
func (db *accountDatabase) updateWorking(ctx context.Context, w workingFile, ifUpdated int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	query := "UPDATE metatrash_working_files SET mode = ?, base_state = ?, base_text = ?, text = ?, pending = ?, conflict = ?, note = ?, dirty_since = ?, updated_at = ? WHERE user_id = ? AND space = ? AND path = ?"
	args := []any{w.Mode, w.BaseState, w.BaseText, w.Text, boolInt(w.Pending), boolInt(w.Conflict), w.Note, w.DirtySince, w.UpdatedAt, w.User, w.Space, w.Path}
	if ifUpdated != 0 {
		query += " AND updated_at = ?"
		args = append(args, ifUpdated)
	}
	res, err := db.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("cannot save working file")
	}
	n, err := res.RowsAffected()
	return err == nil && n > 0, nil
}

func (db *accountDatabase) deleteWorking(ctx context.Context, k workingKey) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := db.db.ExecContext(ctx, "DELETE FROM metatrash_working_files WHERE user_id = ? AND space = ? AND path = ?", k.User, k.Space, k.Path); err != nil {
		return fmt.Errorf("cannot discard working file")
	}
	return nil
}

// sweepWorking drops clean autosave rows not touched for workingCleanAfter.
func (db *accountDatabase) sweepWorking(ctx context.Context, now time.Time) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := db.db.ExecContext(ctx, "DELETE FROM metatrash_working_files WHERE pending = 0 AND updated_at < ? LIMIT 10000", now.Add(-workingCleanAfter).UnixMilli()); err != nil {
		log.Printf("working files: sweep failed")
	}
}

// ---- The commit timers ----------------------------------------------------

// startWorking schedules the autosave rows left waiting when the service
// stopped, and the hourly sweep. Called once the owned spaces are loaded.
func (s *Service) startWorking(ctx context.Context) {
	if s.ownedDB == nil || !s.ownedDB.workingReady(ctx) {
		return
	}
	t := &s.working
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.mu.Unlock()
	due, err := s.ownedDB.dueWorkingFiles(ctx)
	if err != nil {
		log.Printf("working files: %v", err)
	}
	for i, w := range due {
		// Spread the restart's commits over the first quiet period.
		s.scheduleWorkingAfter(w.workingKey, workingQuiet+time.Duration(i%100)*100*time.Millisecond)
	}
	if len(due) > 0 {
		log.Printf("working files: %d autosave files waiting to commit after restart", len(due))
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		tick := time.NewTicker(10 * time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-tick.C:
				s.ownedDB.sweepWorking(context.Background(), s.now())
			}
		}
	}()
}

// stopWorking stops the timers and waits for commits under way.
func (s *Service) stopWorking() {
	t := &s.working
	t.mu.Lock()
	for k, timer := range t.timers {
		timer.Stop()
		delete(t.timers, k)
	}
	t.mu.Unlock()
	t.wg.Wait()
}

// scheduleWorking (re)starts a row's commit timer: workingQuiet from now, or
// sooner when the row has waited nearly workingCap.
func (s *Service) scheduleWorking(k workingKey, dirtySince int64) {
	delay := workingQuiet
	if left := time.UnixMilli(dirtySince).Add(workingCap).Sub(s.now()); left < delay {
		delay = max(left, 0)
	}
	s.scheduleWorkingAfter(k, delay)
}

func (s *Service) scheduleWorkingAfter(k workingKey, delay time.Duration) {
	s.scheduleTimer(k, delay, func() { s.fireWorking(k) })
}

// scheduleTimer (re)starts the timer under k, which runs fire unless the
// service is stopping; stopWorking waits for fires under way. Live documents
// (live_documents.go) keep their timers here too.
func (s *Service) scheduleTimer(k workingKey, delay time.Duration, fire func()) {
	t := &s.working
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-s.stop:
		return
	default:
	}
	if t.timers == nil {
		t.timers = map[workingKey]*time.Timer{}
	}
	if old := t.timers[k]; old != nil {
		old.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		t.mu.Lock()
		select {
		case <-s.stop:
			t.mu.Unlock()
			return
		default:
		}
		if t.timers[k] == timer {
			delete(t.timers, k)
		}
		t.wg.Add(1)
		t.mu.Unlock()
		defer t.wg.Done()
		fire()
	})
	t.timers[k] = timer
}

func (s *Service) cancelWorkingTimer(k workingKey) {
	t := &s.working
	t.mu.Lock()
	defer t.mu.Unlock()
	if timer := t.timers[k]; timer != nil {
		timer.Stop()
		delete(t.timers, k)
	}
}

// workingLock serialises the commits and changes of one row.
func (s *Service) workingLock(k workingKey) *sync.Mutex {
	t := &s.working
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.locks == nil {
		t.locks = map[workingKey]*sync.Mutex{}
	}
	m := t.locks[k]
	if m == nil {
		m = &sync.Mutex{}
		t.locks[k] = m
	}
	return m
}

func (s *Service) fireWorking(k workingKey) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err := s.commitWorking(ctx, k, false)
	var p *Error
	if err != nil && errors.As(err, &p) && (p.Status == 429 || p.Status == 503) || err != nil && !errors.As(err, &p) {
		// Not now: the row is kept, and tried again.
		s.scheduleWorkingAfter(k, workingRetry)
	}
}

// commitWorking writes a pending row into its space as its person. Only
// autosave rows, unless asked (POST commit, the person's Ctrl+S). Answers the
// row after it; an error leaves the row pending (with conflict and a note
// when it can't be written as it is).
func (s *Service) commitWorking(ctx context.Context, k workingKey, asked bool) (workingFile, error) {
	lock := s.workingLock(k)
	lock.Lock()
	defer lock.Unlock()
	w, ok, err := s.ownedDB.workingFile(ctx, k)
	if err != nil {
		return workingFile{}, err
	}
	if !ok || !w.Pending || !asked && (w.Mode != "autosave" || w.Conflict) {
		return w, nil
	}
	stop := func(note string) {
		w.Conflict, w.Note = true, note
		if _, err := s.ownedDB.updateWorking(ctx, w, w.UpdatedAt); err != nil {
			log.Printf("working files: %v", err)
		}
	}
	if s.accounts == nil {
		return w, problem(503, "unavailable", "Accounts are unavailable.")
	}
	user, found, err := s.accounts.store.ByID(ctx, k.User)
	if err != nil {
		return w, err
	}
	if !found {
		return w, missing()
	}
	repo, name, err := s.siteSpaceAccess(ctx, user, true, k.Space, workingClient, true)
	if err != nil {
		var p *Error
		if errors.As(err, &p) && p.Status != 429 && p.Status != 503 {
			stop("Not saved: " + p.Message)
		}
		return w, err
	}
	text := w.Text
	committed := w.UpdatedAt
	var newState string
	if text == w.BaseText {
		// Nothing to write: the person typed back to the file's text.
		newState = w.BaseState
	} else {
		out, err := s.dispatchRepository(s.siteUserContext(ctx, user, k.Space, workingClient), repo, name, "write", Input{Path: k.Path, Text: &text, IfInState: w.BaseState})
		if err != nil {
			var p *Error
			if errors.As(err, &p) && p.Status != 429 && p.Status != 503 {
				note := "Not saved: " + p.Message
				if p.Code == "state_mismatch" {
					note = "The file changed since you started editing. Compare and save it."
				}
				stop(note)
			}
			return w, err
		}
		switch m := out.(type) {
		case WriteResult:
			newState = m.NewState
		case Mutation:
			newState = m.NewState
		}
		if newState == "" {
			return w, fmt.Errorf("autosave: write answered no state")
		}
	}
	w.BaseState, w.BaseText, w.Pending, w.Conflict, w.Note = newState, text, false, false, ""
	w.UpdatedAt = max(s.now().UnixMilli(), committed+1)
	done, err := s.ownedDB.updateWorking(ctx, w, committed)
	if err != nil {
		return w, err
	}
	if !done {
		// More came while it was written: keep the newer text, now based
		// on this commit, and let its own timer run.
		cur, ok, err := s.ownedDB.workingFile(ctx, k)
		if err != nil || !ok {
			return w, err
		}
		cur.BaseState, cur.BaseText = newState, text
		if _, err := s.ownedDB.updateWorking(ctx, cur, 0); err != nil {
			return cur, err
		}
		w = cur
	}
	return w, nil
}

// ---- HTTP -----------------------------------------------------------------

// siteUserContext is the context the site API gives a signed-in person's
// requests: their identity, whether they count as a person for locks, and
// how their changes are named in history.
func (s *Service) siteUserContext(ctx context.Context, user userAccount, space, client string) context.Context {
	ctx = context.WithValue(ctx, siteRequestKey{}, true)
	// The handlers that keep records per person (acknowledgements,
	// submissions, reviews) read the user from the identity. There is
	// no grant: nothing on these routes looks one up.
	id := oauthIdentity{UserID: user.ID, ClientID: siteAppName, Scope: scopeReadWrite}
	ctx = context.WithValue(ctx, mcpIdentityKey{}, mcpIdentity{client: client, oauth: &id})
	// In a spaces.json space (the public space) anyone may sign in, so
	// only the usernames its people lists count as a person for locks.
	if sc, configured := s.config.Spaces[space]; !configured || sc.listsPerson(user.Username) {
		ctx = context.WithValue(ctx, personWriteKey{}, true)
	}
	author := changeAuthor{Name: accountName(user), App: siteAppName, Kind: "person"}
	return withAuthor(ctx, func() changeAuthor { return author })
}

// workingUnavailable answers the routes until the table exists.
func workingUnavailable() *Error {
	return problem(404, "working_unavailable", "Unsaved changes are not kept on this server yet.")
}

// serveWorkingList answers /api/v1/site/working: GET lists, DELETE discards.
func (h *httpAdapter) serveWorkingList(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool) {
	s := h.service
	if !signedIn {
		sendError(w, problem(401, "unauthorized", "Sign in to see your unsaved files."))
		return
	}
	if !s.ownedDB.workingReady(r.Context()) {
		sendError(w, workingUnavailable())
		return
	}
	switch r.Method {
	case http.MethodGet:
		if r.URL.RawQuery != "" {
			sendError(w, invalid("Unknown query parameter."))
			return
		}
		rows, err := s.ownedDB.workingFiles(r.Context(), user.ID)
		if err != nil {
			sendError(w, err)
			return
		}
		out := []workingView{}
		for _, row := range rows {
			v := row.view(false)
			var level string
			if _, _, err := s.siteSpaceLevel(r.Context(), user, true, row.Space, "", false, &level); err != nil || level != "read_write" {
				v.Unavailable = true
			}
			out = append(out, v)
		}
		sendJSON(w, 200, map[string]any{"files": out})
	case http.MethodDelete:
		q := r.URL.Query()
		space, path := q.Get("space"), q.Get("path")
		if len(q) != 2 || space == "" || !validPath(path) {
			sendError(w, invalid("Send space and path."))
			return
		}
		k := workingKey{user.ID, space, path}
		lock := s.workingLock(k)
		lock.Lock()
		defer lock.Unlock()
		s.cancelWorkingTimer(k)
		if err := s.ownedDB.deleteWorking(r.Context(), k); err != nil {
			sendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, DELETE")
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
	}
}

// serveSpaceWorking answers /api/v1/site/spaces/{space}/working. It checks
// access itself, without reserving one of the space's operations for each
// keystroke's save: the site's own rate limit covers those, and the commit
// counts as the space's write.
func (h *httpAdapter) serveSpaceWorking(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool, space string) {
	s := h.service
	if !signedIn {
		sendError(w, problem(401, "unauthorized", "Sign in to keep unsaved changes."))
		return
	}
	if !s.ownedDB.workingReady(r.Context()) {
		sendError(w, workingUnavailable())
		return
	}
	q := r.URL.Query()
	path := q.Get("path")
	if len(q) != 1 || !validPath(path) {
		sendError(w, invalid("Send path."))
		return
	}
	var level string
	repo, name, err := s.siteSpaceLevel(r.Context(), user, true, space, "", false, &level)
	if err != nil {
		sendError(w, err)
		return
	}
	k := workingKey{user.ID, space, path}
	switch r.Method {
	case http.MethodGet:
		row, ok, err := s.ownedDB.workingFile(r.Context(), k)
		if err != nil {
			sendError(w, err)
			return
		}
		if !ok || !row.Pending {
			sendJSON(w, 200, workingView{Space: space, Path: path, Pending: false})
			return
		}
		sendJSON(w, 200, row.view(true))
	case http.MethodPut:
		if level != "read_write" {
			sendError(w, problem(403, "forbidden", "You can read this space but not change it."))
			return
		}
		var in struct {
			Text      *string `json:"text"`
			Mode      string  `json:"mode"`
			IfInState string  `json:"ifInState"`
			// Fresh: the editor has just read the file, so the row starts
			// again from ifInState, not from its last commit.
			Fresh bool `json:"fresh"`
		}
		if err := readJSONBody(w, r, workingMaxText+4096, &in); err != nil {
			if err == errBadBody {
				err = invalid(`Send {"text": "...", "mode": "autosave" or "draft", "ifInState": "..."}.`)
			}
			sendError(w, err)
			return
		}
		if in.Text == nil || in.Mode != "autosave" && in.Mode != "draft" || in.IfInState == "" || len(in.IfInState) > 128 {
			sendError(w, invalid(`Send {"text": "...", "mode": "autosave" or "draft", "ifInState": "..."}.`))
			return
		}
		if !utf8.ValidString(*in.Text) {
			sendError(w, invalid("The text must be UTF-8."))
			return
		}
		if int64(len(*in.Text)) > min(int64(workingMaxText), repo.limits.MaxFileBytes) {
			sendError(w, problem(413, "payload_too_large", "This file is too large to keep unsaved changes for; save it instead."))
			return
		}
		row, err := s.putWorking(r.Context(), user, repo, name, k, *in.Text, in.Mode, in.IfInState, in.Fresh)
		if err != nil {
			sendError(w, err)
			return
		}
		sendJSON(w, 200, row.view(false))
	case http.MethodPost:
		if level != "read_write" {
			sendError(w, problem(403, "forbidden", "You can read this space but not change it."))
			return
		}
		var in struct {
			Commit bool `json:"commit"`
		}
		if err := readJSONBody(w, r, 1024, &in); err != nil || !in.Commit {
			sendError(w, invalid(`Send {"commit": true}.`))
			return
		}
		s.cancelWorkingTimer(k)
		row, err := s.commitWorking(r.Context(), k, true)
		if err != nil {
			sendError(w, err)
			return
		}
		v := row.view(false)
		v.NewState = row.BaseState
		sendJSON(w, 200, v)
	default:
		w.Header().Set("Allow", "GET, PUT, POST")
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
	}
}

// putWorking keeps the text a person is editing and (re)starts its timer.
func (s *Service) putWorking(ctx context.Context, user userAccount, repo *repository, name string, k workingKey, text, mode, ifInState string, fresh bool) (workingFile, error) {
	lock := s.workingLock(k)
	lock.Lock()
	defer lock.Unlock()
	now := s.now().UnixMilli()
	row, ok, err := s.ownedDB.workingFile(ctx, k)
	if err != nil {
		return workingFile{}, err
	}
	if !ok || fresh {
		// A new row starts from the file as the editor read it.
		read, err := s.dispatchRepository(s.siteUserContext(ctx, user, k.Space, workingClient), repo, name, "read", Input{Path: k.Path, Revision: ifInState})
		if err != nil {
			var p *Error
			if errors.As(err, &p) && p.Status == 404 {
				return workingFile{}, problem(409, "state_mismatch", "That state or file is not known here; read the file again.")
			}
			return workingFile{}, err
		}
		base := read.(ReadResult).File.Text
		if len(base) > workingMaxText {
			return workingFile{}, problem(413, "payload_too_large", "This file is too large to keep unsaved changes for; save it instead.")
		}
		if !ok {
			n, err := s.ownedDB.countWorkingFiles(ctx, k.User)
			if err != nil {
				return workingFile{}, err
			}
			if n >= workingMaxFiles {
				return workingFile{}, problem(409, "limit_reached", fmt.Sprintf("You have %d unsaved files. Save or discard some first.", n))
			}
			row = workingFile{workingKey: k, CreatedAt: now}
		}
		row.BaseState, row.BaseText, row.Conflict, row.Note = ifInState, base, false, ""
		row.Pending = false
	}
	if !row.Pending {
		row.DirtySince = now
	}
	row.Text, row.Mode, row.Pending = text, mode, text != row.BaseText || row.Pending
	row.UpdatedAt = max(now, row.UpdatedAt+1)
	if ok {
		if _, err := s.ownedDB.updateWorking(ctx, row, 0); err != nil {
			return workingFile{}, err
		}
	} else if err := s.ownedDB.insertWorking(ctx, row); err != nil {
		return workingFile{}, err
	}
	if row.Mode == "autosave" && row.Pending && !row.Conflict {
		s.scheduleWorking(k, row.DirtySince)
	} else {
		s.cancelWorkingTimer(k)
	}
	return row, nil
}
