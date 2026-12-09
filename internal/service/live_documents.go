package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Live editing (0.123.0, docs/collumii-autosave-live-editing.md in the
// Company repository, steps 3 to 5): people with autosave on edit one shared
// copy of a file on the website and see each other's changes and cursors as
// they type. The service is the one authority that puts every change in
// order (CodeMirror's collab protocol): an editor sends its changes with the
// version it has seen; changes on an old version are refused, and the editor
// fetches what came before, moves its own changes over them and sends again.
//
// One live document per space and path, shared by everyone editing it:
//
//   - Every change is stored in the account database before it is
//     acknowledged (metatrash_live_updates), and the text itself every
//     liveCheckpointEvery changes and at each commit (metatrash_live_documents).
//     After a restart the text is the last checkpoint with the changes after
//     it, so nothing acknowledged is lost.
//   - The same timer as autosave commits it: 10 seconds after the last
//     change, at most 60 seconds after the first uncommitted one. The commit
//     is by the first person who changed it since the last commit; the others
//     are named in Co-authored-by trailers.
//   - A change made outside (an agent, mtsync, a person saving with
//     autosave off) is merged into the live text when it is committed, and
//     every editor receives it as a change. When it clashes with live changes
//     the document stops committing (conflict) until someone chooses: keep
//     the live text over it, or take the file's.
//   - Agents and other writers see the live text: their read, write, edit,
//     append, move or delete of a file with uncommitted live changes commits
//     those first (liveFlush, called from dispatchRepository), as does a
//     GitHub push of the space.
//
// Routes (site API, the signed-in person with write access to the space):
//
//	GET    /api/v1/site/spaces/{space}/live?path=P               join: version, text, people
//	GET    /api/v1/site/spaces/{space}/live?path=P&version=N     changes after N (waits up to 25 s; &seen=S skips people's stamp S)
//	POST   /api/v1/site/spaces/{space}/live?path=P               {clientID, version, changes: [...], cursor}
//	                                                             {clientID, cursor: {version, anchor, head}}
//	                                                             {commit: true} | {resolve: "ours" | "theirs"}
//	DELETE /api/v1/site/spaces/{space}/live?path=P&client=C      leave
//
// Live documents need deploy/account-live-documents.sql; without it the
// routes answer 404 live_unavailable and the website keeps step 1's autosave.

const (
	// liveWait is how long a request for changes waits for one.
	liveWait = 25 * time.Second
	// liveKeep is how many recent changes each document keeps in memory for
	// editors that fall behind; one further back starts again (410 resync).
	liveKeep = 2000
	// liveCheckpointEvery is how many changes go between stored texts.
	liveCheckpointEvery = 100
	// liveMaxClients is how many editors one document takes at once.
	liveMaxClients = 20
	// liveMaxDocuments is how many live documents the service holds at once.
	liveMaxDocuments = 2000
	// liveMaxPush caps one request's changes.
	liveMaxPush = 1 << 20
	// liveClientGone is how long an editor that stopped asking still shows.
	liveClientGone = 60 * time.Second
	// liveIdle is how long a document with no editors and nothing to commit
	// stays in memory.
	liveIdle = 10 * time.Minute
	// liveServerClient names changes the service made (a change outside).
	liveServerClient = "metatrash"
)

var liveClientPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type liveKey struct{ Space, Path string }

type liveUpdate struct {
	Version  int64           `json:"version"`
	ClientID string          `json:"clientID"`
	Changes  json.RawMessage `json:"changes"`
	user     string
}

type liveClient struct {
	UserID  string `json:"-"`
	Name    string `json:"name"`
	Client  string `json:"clientID"`
	Version int64  `json:"version"`
	Anchor  int    `json:"anchor"`
	Head    int    `json:"head"`
	seen    time.Time
}

type liveDocument struct {
	key  liveKey
	repo *repository
	// spaceRef is the space as the website names it (owner/slug), for the
	// commit's access check.
	spaceRef string
	// commitMu orders commits and changes from outside; mu guards the rest.
	commitMu sync.Mutex
	mu       sync.Mutex
	fileID   string
	crlf     bool
	// baseState and baseText are the last commit the text is based on.
	baseState, baseText string
	doc                 liveDoc
	version             int64
	textVersion         int64
	updates             []liveUpdate // the last liveKeep changes, oldest first
	pending             bool
	conflict            bool
	note                string
	authors             []string
	dirtySince          int64
	clients             map[string]*liveClient
	// left holds editors that said they left (0.125.3): a long poll of
	// theirs still waiting on the server must not bring them back.
	left       map[string]time.Time
	stamp      int64 // changes when people come, go or move
	wake       chan struct{}
	closed     bool
	closedNote string
	lastUsed   time.Time
	done       chan struct{}
}

type liveStats struct {
	Joins, Pushes, Refused, Pulls, Commits, Outside, Conflicts, Resyncs int64
}

type liveDocuments struct {
	mu    sync.Mutex
	docs  map[liveKey]*liveDocument
	stats liveStats
	wg    sync.WaitGroup
	start sync.Once
}

type liveCommitKey struct{}

// liveSpaceID is the key a space's live documents go by: an owned space's
// ID, or a spaces.json space's name.
func liveSpaceID(r *repository, name string) string {
	if r != nil && r.id != "" {
		return r.id
	}
	return name
}

// ---- The tables -----------------------------------------------------------

func (db *accountDatabase) liveReady(ctx context.Context) bool {
	if db == nil {
		return false
	}
	db.liveOnce.Do(func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var n int
		err := db.db.QueryRowContext(lookup, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN ('metatrash_live_documents', 'metatrash_live_updates')").Scan(&n)
		db.live = err == nil && n == 2
		if !db.live {
			log.Printf("live editing: off until deploy/account-live-documents.sql is applied")
		}
	})
	return db.live
}

type liveRow struct {
	SpaceRef, FileID, BaseState, BaseText, Text string
	TextVersion, Version                        int64
	CRLF, Pending, Conflict                     bool
	Note                                        string
	Authors                                     []string
	DirtySince                                  int64
}

func (db *accountDatabase) liveRow(ctx context.Context, k liveKey) (liveRow, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var r liveRow
	var crlf, pending, conflict int
	var authors string
	err := db.db.QueryRowContext(ctx, "SELECT space_ref, file_id, base_state, base_text, text, text_version, version, crlf, pending, conflict, note, authors, dirty_since FROM metatrash_live_documents WHERE space = ? AND path = ?", k.Space, k.Path).
		Scan(&r.SpaceRef, &r.FileID, &r.BaseState, &r.BaseText, &r.Text, &r.TextVersion, &r.Version, &crlf, &pending, &conflict, &r.Note, &authors, &r.DirtySince)
	if err == sql.ErrNoRows {
		return r, false, nil
	}
	if err != nil {
		return r, false, fmt.Errorf("cannot read live document")
	}
	r.CRLF, r.Pending, r.Conflict = crlf == 1, pending == 1, conflict == 1
	if authors != "" {
		r.Authors = strings.Split(authors, ",")
	}
	return r, true, nil
}

func (db *accountDatabase) liveUpdatesAfter(ctx context.Context, k liveKey, version int64) ([]liveUpdate, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []liveUpdate
	err := eachRow(ctx, db.db, func(scan func(...any) error) error {
		var u liveUpdate
		var changes string
		if err := scan(&u.Version, &u.ClientID, &u.user, &changes); err != nil {
			return err
		}
		u.Changes = json.RawMessage(changes)
		out = append(out, u)
		return nil
	}, "SELECT version, client_id, user_id, changes FROM metatrash_live_updates WHERE space = ? AND path = ? AND version > ? ORDER BY version", k.Space, k.Path, version)
	if err != nil {
		return nil, fmt.Errorf("cannot read live changes")
	}
	return out, nil
}

func (db *accountDatabase) insertLive(ctx context.Context, k liveKey, r liveRow, now int64) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := db.db.ExecContext(ctx, "INSERT INTO metatrash_live_documents (space, path, space_ref, file_id, base_state, base_text, text, text_version, version, crlf, pending, conflict, note, authors, dirty_since, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?, 0, 0, '', '', 0, ?, ?)",
		k.Space, k.Path, r.SpaceRef, r.FileID, r.BaseState, r.BaseText, r.Text, boolInt(r.CRLF), now, now)
	if err != nil {
		return fmt.Errorf("cannot save live document")
	}
	return nil
}

// saveLivePush stores changes and the document's new version in one
// transaction, only if the stored version is still the one they follow.
func (db *accountDatabase) saveLivePush(ctx context.Context, k liveKey, from int64, ups []liveUpdate, authors []string, dirtySince, now int64) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot save live changes")
	}
	defer tx.Rollback()
	for _, u := range ups {
		if _, err := tx.ExecContext(ctx, "INSERT INTO metatrash_live_updates (space, path, version, client_id, user_id, changes, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			k.Space, k.Path, u.Version, u.ClientID, u.user, string(u.Changes), now); err != nil {
			return fmt.Errorf("cannot save live changes")
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE metatrash_live_documents SET version = ?, pending = 1, authors = ?, dirty_since = ?, updated_at = ? WHERE space = ? AND path = ? AND version = ?",
		ups[len(ups)-1].Version, strings.Join(authors, ","), dirtySince, now, k.Space, k.Path, from)
	if err != nil {
		return fmt.Errorf("cannot save live changes")
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("live document changed underneath")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot save live changes")
	}
	return nil
}

// saveLiveState stores the document as it is now: its text as a checkpoint,
// the commit it is based on and its status, and drops the changes the
// checkpoint holds.
func (db *accountDatabase) saveLiveState(ctx context.Context, d *liveDocument, now int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot save live document")
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE metatrash_live_documents SET space_ref = ?, crlf = ?, base_state = ?, base_text = ?, text = ?, text_version = ?, version = ?, pending = ?, conflict = ?, note = ?, authors = ?, dirty_since = ?, updated_at = ? WHERE space = ? AND path = ?",
		d.spaceRef, boolInt(d.crlf), d.baseState, d.baseText, d.doc.String(), d.version, d.version, boolInt(d.pending), boolInt(d.conflict), d.note, strings.Join(d.authors, ","), d.dirtySince, now, d.key.Space, d.key.Path); err != nil {
		return fmt.Errorf("cannot save live document")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM metatrash_live_updates WHERE space = ? AND path = ? AND version <= ?", d.key.Space, d.key.Path, d.version); err != nil {
		return fmt.Errorf("cannot save live document")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot save live document")
	}
	d.textVersion = d.version
	return nil
}

func (db *accountDatabase) deleteLive(ctx context.Context, k liveKey) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := db.db.ExecContext(ctx, "DELETE FROM metatrash_live_updates WHERE space = ? AND path = ?", k.Space, k.Path); err != nil {
		log.Printf("live editing: cannot drop changes")
		return
	}
	if _, err := db.db.ExecContext(ctx, "DELETE FROM metatrash_live_documents WHERE space = ? AND path = ?", k.Space, k.Path); err != nil {
		log.Printf("live editing: cannot drop document")
	}
}

// pendingLive lists the documents waiting for a commit, for the start.
func (db *accountDatabase) pendingLive(ctx context.Context) ([]liveKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []liveKey
	err := eachRow(ctx, db.db, func(scan func(...any) error) error {
		var k liveKey
		if err := scan(&k.Space, &k.Path); err != nil {
			return err
		}
		out = append(out, k)
		return nil
	}, "SELECT space, path FROM metatrash_live_documents WHERE pending = 1 AND conflict = 0 LIMIT 100000")
	if err != nil {
		return nil, fmt.Errorf("cannot list live documents")
	}
	return out, nil
}

// ---- Documents in memory ----------------------------------------------------

// liveOpen answers the document for a space's file, loading it from the
// database or, with create, starting it from the file as it is committed.
func (s *Service) liveOpen(ctx context.Context, repo *repository, spaceID, spaceRef, path string, create bool) (*liveDocument, error) {
	k := liveKey{spaceID, path}
	l := &s.live
	l.mu.Lock()
	if d := l.docs[k]; d != nil {
		l.mu.Unlock()
		return d, nil
	}
	if len(l.docs) >= liveMaxDocuments {
		l.mu.Unlock()
		return nil, problem(503, "unavailable", "Too many files are being edited live on this server just now; try again shortly.")
	}
	l.mu.Unlock()

	row, found, err := s.ownedDB.liveRow(ctx, k)
	if err != nil {
		return nil, err
	}
	d := &liveDocument{key: k, repo: repo, spaceRef: spaceRef, clients: map[string]*liveClient{}, left: map[string]time.Time{}, wake: make(chan struct{}), done: make(chan struct{}), lastUsed: s.now()}
	if found {
		if row.SpaceRef != "" && spaceRef == "" {
			d.spaceRef = row.SpaceRef
		}
		d.fileID, d.crlf, d.baseState, d.baseText = row.FileID, row.CRLF, row.BaseState, row.BaseText
		d.pending, d.conflict, d.note, d.authors, d.dirtySince = row.Pending, row.Conflict, row.Note, row.Authors, row.DirtySince
		d.doc, d.version, d.textVersion = newLiveDoc(row.Text), row.TextVersion, row.TextVersion
		ups, err := s.ownedDB.liveUpdatesAfter(ctx, k, row.TextVersion)
		if err != nil {
			return nil, err
		}
		for _, u := range ups {
			if u.Version != d.version+1 {
				break
			}
			next, err := applyChanges(d.doc, u.Changes)
			if err != nil {
				log.Printf("live editing: a stored change does not apply; the document starts from version %d", d.version)
				break
			}
			d.doc, d.version = next, u.Version
			d.updates = append(d.updates, u)
		}
	} else {
		if !create {
			return nil, nil
		}
		read, err := s.dispatchRepository(context.WithValue(ctx, liveCommitKey{}, true), repo, spaceID, "read", Input{Path: path})
		if err != nil {
			return nil, err
		}
		rr := read.(ReadResult)
		if rr.File.Virtual != nil || rr.File.Record != nil || isFolderConfig(path) {
			return nil, problem(409, "not_live", "This file can't be edited live; save it as before.")
		}
		text := rr.File.Text
		d.crlf = strings.Contains(text, "\r\n")
		text = strings.ReplaceAll(text, "\r\n", "\n")
		if strings.ContainsRune(text, '\r') {
			return nil, problem(409, "not_live", "This file's line endings can't be edited live; save it as before.")
		}
		if len(text) > workingMaxText {
			return nil, problem(413, "payload_too_large", "This file is too large to edit live; save it instead.")
		}
		d.fileID, d.baseState, d.baseText, d.doc = rr.File.ID, rr.State, text, newLiveDoc(text)
		if err := s.ownedDB.insertLive(ctx, k, liveRow{SpaceRef: spaceRef, FileID: d.fileID, BaseState: d.baseState, BaseText: text, Text: text, CRLF: d.crlf}, s.now().UnixMilli()); err != nil {
			// Someone else started it at the same moment: load theirs.
			if _, found, err2 := s.ownedDB.liveRow(ctx, k); err2 == nil && found {
				return s.liveOpen(ctx, repo, spaceID, spaceRef, path, false)
			}
			return nil, err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if other := l.docs[k]; other != nil {
		return other, nil
	}
	if l.docs == nil {
		l.docs = map[liveKey]*liveDocument{}
	}
	select {
	case <-s.stop:
		return nil, problem(503, "unavailable", "The service is stopping.")
	default:
	}
	l.docs[k] = d
	l.wg.Add(1)
	go s.liveWatch(d)
	if d.pending && !d.conflict {
		s.scheduleLive(d)
	}
	return d, nil
}

// broadcast wakes everyone waiting for changes. Call with d.mu held.
func (d *liveDocument) broadcast() {
	close(d.wake)
	d.wake = make(chan struct{})
}

// liveWatch follows the space's commits for a document in memory, merging
// changes made outside into it, and lets it go when nobody uses it.
func (s *Service) liveWatch(d *liveDocument) {
	defer s.live.wg.Done()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		changed := d.repo.watch()
		s.liveOutside(d)
		select {
		case <-s.stop:
			return
		case <-d.done:
			return
		case <-changed:
		case <-tick.C:
			if s.liveIdle(d) {
				return
			}
		}
	}
}

// liveIdle drops a document from memory when nobody edits it and it has
// nothing to commit.
func (s *Service) liveIdle(d *liveDocument) bool {
	d.commitMu.Lock()
	defer d.commitMu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	now := s.now()
	for id, c := range d.clients {
		if now.Sub(c.seen) > liveClientGone {
			delete(d.clients, id)
			d.stamp++
		}
	}
	for id, at := range d.left {
		if now.Sub(at) > liveClientGone {
			delete(d.left, id)
		}
	}
	if len(d.clients) > 0 || d.pending || now.Sub(d.lastUsed) < liveIdle {
		return false
	}
	if !d.conflict {
		// Nothing left to keep: the file holds it all.
		s.ownedDB.deleteLive(context.Background(), d.key)
	}
	s.live.mu.Lock()
	delete(s.live.docs, d.key)
	s.live.mu.Unlock()
	d.closed, d.closedNote = true, "idle"
	d.broadcast()
	close(d.done)
	return true
}

// closeLive ends a document for everyone (its file moved or was deleted).
// Call with commitMu and mu held.
func (s *Service) closeLive(d *liveDocument, note string) {
	if d.closed {
		return
	}
	s.live.mu.Lock()
	delete(s.live.docs, d.key)
	s.live.mu.Unlock()
	s.cancelLiveTimer(d.key)
	d.closed, d.closedNote = true, note
	d.broadcast()
	close(d.done)
	s.ownedDB.deleteLive(context.Background(), d.key)
}

// ---- Changes from outside -----------------------------------------------------

// liveOutside merges a commit someone else made to the file into the live
// text, as a change from the service every editor receives.
func (s *Service) liveOutside(d *liveDocument) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d.commitMu.Lock()
	defer d.commitMu.Unlock()
	head, files, err := d.repo.snapshot(ctx, "")
	if err != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || head == d.baseState {
		return
	}
	f, ok := files[d.key.Path]
	if !ok || f.ID != d.fileID && d.fileID != "" {
		note := "deleted"
		for p, g := range files {
			if g.ID == d.fileID {
				note = "moved:" + p
				break
			}
		}
		if d.pending {
			log.Printf("live editing: a file with uncommitted live changes was %s outside the editor", strings.SplitN(note, ":", 2)[0])
		}
		s.closeLive(d, note)
		return
	}
	if f.Virtual != nil || f.Record != nil {
		s.closeLive(d, "deleted")
		return
	}
	b, err := d.repo.blob(ctx, f.Blob)
	if err != nil {
		return
	}
	theirs := string(b)
	crlf := strings.Contains(theirs, "\r\n")
	theirs = strings.ReplaceAll(theirs, "\r\n", "\n")
	if theirs == d.baseText {
		// Another file changed: the document is now based on this commit.
		d.baseState = head
		if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
			log.Printf("live editing: %v", err)
		}
		return
	}
	s.live.mu.Lock()
	s.live.stats.Outside++
	s.live.mu.Unlock()
	mine := d.doc.String()
	merged, ok := merge3(d.baseText, mine, theirs)
	if !ok {
		s.live.mu.Lock()
		s.live.stats.Conflicts++
		s.live.mu.Unlock()
		d.conflict, d.note = true, "The file changed outside the editor where it was being changed here. Keep this text over it, or take the file's."
		s.cancelLiveTimer(d.key)
		if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
			log.Printf("live editing: %v", err)
		}
		d.stamp++
		d.broadcast()
		return
	}
	d.baseState, d.baseText, d.crlf = head, theirs, crlf
	if merged != mine {
		if err := s.liveServerChange(ctx, d, merged); err != nil {
			log.Printf("live editing: %v", err)
			return
		}
	}
	d.pending = merged != theirs
	if !d.pending {
		d.authors, d.dirtySince = nil, 0
		s.cancelLiveTimer(d.key)
	}
	if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
		log.Printf("live editing: %v", err)
	}
	d.broadcast()
}

// liveServerChange turns the live text into text by a change from the
// service. Call with mu held.
func (s *Service) liveServerChange(ctx context.Context, d *liveDocument, text string) error {
	changes := changesJSON(d.doc.String(), text)
	next, err := applyChanges(d.doc, changes)
	if err != nil || next.String() != text {
		return fmt.Errorf("live editing: the service's change does not apply")
	}
	u := liveUpdate{Version: d.version + 1, ClientID: liveServerClient, Changes: changes}
	if err := s.ownedDB.saveLivePush(ctx, d.key, d.version, []liveUpdate{u}, d.authors, d.dirtySince, s.now().UnixMilli()); err != nil {
		return err
	}
	d.doc, d.version = next, u.Version
	d.addUpdates(u)
	return nil
}

func (d *liveDocument) addUpdates(ups ...liveUpdate) {
	d.updates = append(d.updates, ups...)
	if over := len(d.updates) - liveKeep; over > 0 {
		d.updates = append([]liveUpdate(nil), d.updates[over:]...)
	}
}

// ---- Commits ------------------------------------------------------------------

func (s *Service) scheduleLive(d *liveDocument) {
	delay := workingQuiet
	if left := time.UnixMilli(d.dirtySince).Add(workingCap).Sub(s.now()); left < delay {
		delay = max(left, 0)
	}
	s.scheduleLiveAfter(d.key, delay)
}

func (s *Service) scheduleLiveAfter(k liveKey, delay time.Duration) {
	// The timers share autosave's table of timers, under their own key.
	s.scheduleTimer(workingKey{User: "live", Space: k.Space, Path: k.Path}, delay, func() { s.fireLive(k) })
}

func (s *Service) cancelLiveTimer(k liveKey) {
	s.cancelWorkingTimer(workingKey{User: "live", Space: k.Space, Path: k.Path})
}

func (s *Service) fireLive(k liveKey) {
	s.live.mu.Lock()
	d := s.live.docs[k]
	s.live.mu.Unlock()
	if d == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := s.commitLive(ctx, d, false); err != nil {
		var p *Error
		if !errors.As(err, &p) || p.Status == 429 || p.Status == 503 {
			s.scheduleLiveAfter(k, workingRetry)
		}
	}
}

// commitLive writes the live text into the space. Only when it has changes
// and no conflict, unless asked (Ctrl+S, which also commits through a
// conflict when resolve is "ours").
func (s *Service) commitLive(ctx context.Context, d *liveDocument, asked bool) error {
	d.commitMu.Lock()
	defer d.commitMu.Unlock()
	d.mu.Lock()
	if d.closed || !d.pending || d.conflict && !asked {
		d.mu.Unlock()
		return nil
	}
	text, version, base, authors, spaceRef, crlf := d.doc.String(), d.version, d.baseState, append([]string(nil), d.authors...), d.spaceRef, d.crlf
	d.mu.Unlock()
	if s.accounts == nil {
		return problem(503, "unavailable", "Accounts are unavailable.")
	}
	// The first person who changed it and can still change the space
	// commits it; the others are its co-authors.
	var author userAccount
	var with []string
	var lastErr error
	for _, id := range authors {
		user, found, err := s.accounts.store.ByID(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if author.ID == "" {
			if _, _, err := s.siteSpaceAccess(ctx, user, true, spaceRef, workingClient, true); err != nil {
				lastErr = err
				var p *Error
				if errors.As(err, &p) && (p.Status == 429 || p.Status == 503) {
					return err
				}
				continue
			}
			author = user
			continue
		}
		with = append(with, accountName(user))
	}
	stop := func(note string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.conflict, d.note = true, note
		d.stamp++
		if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
			log.Printf("live editing: %v", err)
		}
		d.broadcast()
	}
	if author.ID == "" {
		note := "Not saved: nobody who changed it can still change this space."
		var p *Error
		if errors.As(lastErr, &p) {
			note = "Not saved: " + p.Message
		}
		stop(note)
		return problem(403, "forbidden", note)
	}
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	wctx := context.WithValue(s.siteUserContext(ctx, author, spaceRef, workingClient), liveCommitKey{}, true)
	if len(with) > 0 {
		main := changeAuthor{Name: accountName(author), App: siteAppName, Kind: "person", With: with}
		wctx = withAuthor(wctx, func() changeAuthor { return main })
	}
	out, err := s.dispatchRepository(wctx, d.repo, d.key.Space, "write", Input{Path: d.key.Path, Text: &text, IfInState: base})
	if err != nil {
		var p *Error
		if errors.As(err, &p) && p.Code == "state_mismatch" {
			// Changed outside meanwhile: merge that first (liveOutside
			// runs on the commit's notice too), then commit again.
			d.commitMu.Unlock()
			s.liveOutside(d)
			d.commitMu.Lock()
			s.scheduleLiveAfter(d.key, time.Second)
			return nil
		}
		if errors.As(err, &p) && p.Status != 429 && p.Status != 503 {
			stop("Not saved: " + p.Message)
		}
		return err
	}
	newState := ""
	switch m := out.(type) {
	case WriteResult:
		newState = m.NewState
	case Mutation:
		newState = m.NewState
	}
	if crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	s.live.mu.Lock()
	s.live.stats.Commits++
	s.live.mu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.baseState, d.baseText, d.conflict, d.note = newState, text, false, ""
	if d.version == version {
		d.pending, d.authors, d.dirtySince = false, nil, 0
	}
	d.stamp++
	if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
		log.Printf("live editing: %v", err)
	}
	if d.pending {
		s.scheduleLive(d)
	}
	d.broadcast()
	return nil
}

// liveFlush commits uncommitted live changes before an operation that must
// see them: an agent's (or any non-website) read, and every change to the
// files it names. A GitHub push flushes the whole space (liveFlushSpace).
func (s *Service) liveFlush(ctx context.Context, r *repository, space, op string, in Input) {
	if r == nil || s.ownedDB == nil || ctx.Value(liveCommitKey{}) != nil {
		return
	}
	s.live.mu.Lock()
	empty := len(s.live.docs) == 0
	s.live.mu.Unlock()
	if empty {
		return
	}
	var paths []string
	switch op {
	case "read":
		if siteRequest(ctx) || in.Revision != "" {
			return
		}
		paths = []string{in.Path}
	case "write", "edit", "append", "delete":
		paths = []string{in.Path}
	case "move":
		paths = []string{in.From, in.To}
	case "deleteFolder":
		s.liveFlushSpace(ctx, r, space, in.Path+"/")
		return
	default:
		return
	}
	spaceID := liveSpaceID(r, space)
	for _, p := range paths {
		s.live.mu.Lock()
		d := s.live.docs[liveKey{spaceID, p}]
		s.live.mu.Unlock()
		if d != nil {
			s.flushLive(ctx, d)
		}
	}
}

// liveFlushSpace commits every live document in a space (under prefix).
func (s *Service) liveFlushSpace(ctx context.Context, r *repository, space, prefix string) {
	spaceID := liveSpaceID(r, space)
	s.live.mu.Lock()
	var docs []*liveDocument
	for k, d := range s.live.docs {
		if k.Space == spaceID && strings.HasPrefix(k.Path, prefix) {
			docs = append(docs, d)
		}
	}
	s.live.mu.Unlock()
	for _, d := range docs {
		s.flushLive(ctx, d)
	}
}

func (s *Service) flushLive(ctx context.Context, d *liveDocument) {
	d.mu.Lock()
	due := d.pending && !d.conflict && !d.closed
	d.mu.Unlock()
	if !due {
		return
	}
	s.cancelLiveTimer(d.key)
	if err := s.commitLive(context.WithValue(ctx, liveCommitKey{}, true), d, false); err != nil {
		log.Printf("live editing: commit before another change failed")
	}
}

// startLive schedules the live documents left waiting when the service
// stopped, and logs what live editing did every hour.
func (s *Service) startLive(ctx context.Context) {
	if s.ownedDB == nil || !s.ownedDB.liveReady(ctx) {
		return
	}
	s.live.start.Do(func() {
		keys, err := s.ownedDB.pendingLive(ctx)
		if err != nil {
			log.Printf("live editing: %v", err)
		}
		for i, k := range keys {
			row, found, err := s.ownedDB.liveRow(ctx, k)
			if err != nil || !found {
				continue
			}
			repo := s.liveRepository(k.Space)
			if repo == nil {
				continue
			}
			if _, err := s.liveOpen(ctx, repo, k.Space, row.SpaceRef, k.Path, false); err == nil {
				s.scheduleLiveAfter(k, workingQuiet+time.Duration(i%100)*100*time.Millisecond)
			}
		}
		if len(keys) > 0 {
			log.Printf("live editing: %d live documents waiting to commit after restart", len(keys))
		}
		s.live.wg.Add(1)
		go func() {
			defer s.live.wg.Done()
			tick := time.NewTicker(time.Hour)
			defer tick.Stop()
			var last liveStats
			for {
				select {
				case <-s.stop:
					return
				case <-tick.C:
					s.live.mu.Lock()
					now, open := s.live.stats, len(s.live.docs)
					s.live.mu.Unlock()
					if now != last {
						log.Printf("live editing: last hour %d joins, %d changes (%d on an old version), %d fetches, %d commits, %d changes from outside, %d clashes, %d editors started again; %d documents open",
							now.Joins-last.Joins, now.Pushes-last.Pushes, now.Refused-last.Refused, now.Pulls-last.Pulls, now.Commits-last.Commits, now.Outside-last.Outside, now.Conflicts-last.Conflicts, now.Resyncs-last.Resyncs, open)
						last = now
					}
				}
			}
		}()
	})
}

// liveRepository finds a space's repository by its live key.
func (s *Service) liveRepository(spaceID string) *repository {
	if r := s.repos[spaceID]; r != nil {
		return r
	}
	return s.ownedRepository(spaceID)
}

// stopLive wakes every waiting editor and waits for the watchers.
func (s *Service) stopLive() {
	s.live.mu.Lock()
	for _, d := range s.live.docs {
		d.mu.Lock()
		d.broadcast()
		d.mu.Unlock()
	}
	s.live.mu.Unlock()
	s.live.wg.Wait()
}

// ---- HTTP -----------------------------------------------------------------------

func liveUnavailable() *Error {
	return problem(404, "live_unavailable", "Live editing is not on for this server yet.")
}

type liveView struct {
	Version   int64         `json:"version"`
	Text      *string       `json:"text,omitempty"`
	Updates   []liveUpdate  `json:"updates,omitempty"`
	People    []*liveClient `json:"people"`
	Seen      string        `json:"seen"`
	BaseState string        `json:"baseState"`
	Pending   bool          `json:"pending"`
	Conflict  bool          `json:"conflict,omitempty"`
	Note      string        `json:"note,omitempty"`
	// Closed: the document ended ("moved:new/path", "deleted", "idle");
	// join again (idle) or follow the file.
	Closed string `json:"closed,omitempty"`
}

// view is the document for an editor. Call with mu held.
func (d *liveDocument) view(withText bool, now time.Time) liveView {
	v := liveView{Version: d.version, BaseState: d.baseState, Pending: d.pending, Conflict: d.conflict, Note: d.note, People: []*liveClient{}}
	if withText {
		text := d.doc.String()
		v.Text = &text
	}
	ids := make([]string, 0, len(d.clients))
	for id, c := range d.clients {
		if now.Sub(c.seen) <= liveClientGone {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := *d.clients[id]
		v.People = append(v.People, &c)
	}
	v.Seen = strconv.FormatInt(d.stamp, 10) + "." + strconv.FormatInt(d.version, 10) + "." + strconv.FormatBool(d.pending) + strconv.FormatBool(d.conflict)
	if d.closed {
		v.Closed = d.closedNote
	}
	return v
}

// touch notes an editor. Call with mu held.
func (d *liveDocument) touch(user userAccount, clientID string, now time.Time) error {
	c := d.clients[clientID]
	if _, gone := d.left[clientID]; gone && c == nil {
		// It left: a request of its own still on the way (a long poll the
		// browser gave up on) must not bring it back.
		return problem(410, "left", "This editor left the file; open it again.")
	}
	if c == nil {
		active := 0
		for _, other := range d.clients {
			if now.Sub(other.seen) <= liveClientGone {
				active++
			}
		}
		if active >= liveMaxClients {
			return problem(409, "limit_reached", fmt.Sprintf("%d people are editing this file already; try again later.", active))
		}
		c = &liveClient{UserID: user.ID, Name: accountName(user), Client: clientID, Version: d.version}
		d.clients[clientID] = c
		d.stamp++
		// The others see a newcomer at once, not at their next long poll's
		// end (0.125.3: it took up to 25 seconds).
		d.broadcast()
	} else if c.UserID != user.ID {
		return problem(403, "forbidden", "That editor belongs to someone else.")
	}
	c.seen = now
	d.lastUsed = now
	return nil
}

// serveSpaceLive answers /api/v1/site/spaces/{space}/live.
func (h *httpAdapter) serveSpaceLive(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool, space string) {
	s := h.service
	if !signedIn {
		sendError(w, problem(401, "unauthorized", "Sign in to edit live."))
		return
	}
	if !s.ownedDB.liveReady(r.Context()) {
		sendError(w, liveUnavailable())
		return
	}
	q := r.URL.Query()
	path := q.Get("path")
	if !validPath(path) {
		sendError(w, invalid("Send path."))
		return
	}
	for name := range q {
		if name != "path" && name != "version" && name != "seen" && name != "client" {
			sendError(w, invalid("Unknown query parameter."))
			return
		}
	}
	var level string
	repo, name, err := s.siteSpaceLevel(r.Context(), user, true, space, "", false, &level)
	if err != nil {
		sendError(w, err)
		return
	}
	if level != "read_write" {
		sendError(w, problem(403, "forbidden", "You can read this space but not change it."))
		return
	}
	spaceID := liveSpaceID(repo, name)
	switch r.Method {
	case http.MethodGet:
		if q.Has("version") {
			version, err := strconv.ParseInt(q.Get("version"), 10, 64)
			client := q.Get("client")
			if err != nil || version < 0 || !liveClientPattern.MatchString(client) {
				sendError(w, invalid("Send version and client."))
				return
			}
			d, err := s.liveOpen(r.Context(), repo, spaceID, space, path, false)
			if err != nil {
				sendError(w, err)
				return
			}
			if d == nil {
				sendJSON(w, 200, liveView{Closed: "idle", People: []*liveClient{}})
				return
			}
			s.livePull(w, r, user, d, client, version, q.Get("seen"))
			return
		}
		d, err := s.liveOpen(r.Context(), repo, spaceID, space, path, true)
		if err != nil {
			sendError(w, err)
			return
		}
		s.live.mu.Lock()
		s.live.stats.Joins++
		s.live.mu.Unlock()
		d.mu.Lock()
		d.spaceRef = space
		d.lastUsed = s.now()
		v := d.view(true, s.now())
		d.mu.Unlock()
		sendJSON(w, 200, v)
	case http.MethodPost:
		var in struct {
			ClientID string            `json:"clientID"`
			Version  *int64            `json:"version"`
			Changes  []json.RawMessage `json:"changes"`
			Cursor   *struct {
				Version int64 `json:"version"`
				Anchor  int   `json:"anchor"`
				Head    int   `json:"head"`
			} `json:"cursor"`
			Commit  bool   `json:"commit"`
			Resolve string `json:"resolve"`
		}
		if err := readJSONBody(w, r, liveMaxPush, &in); err != nil {
			if err == errBadBody {
				err = invalid(`Send {"clientID", "version", "changes"}, {"clientID", "cursor"}, {"commit": true} or {"resolve": "ours" or "theirs"}.`)
			}
			sendError(w, err)
			return
		}
		d, err := s.liveOpen(r.Context(), repo, spaceID, space, path, false)
		if err != nil {
			sendError(w, err)
			return
		}
		if d == nil {
			sendError(w, problem(410, "resync", "This file is no longer being edited live; open it again."))
			return
		}
		switch {
		case in.Commit:
			s.cancelLiveTimer(d.key)
			if err := s.commitLive(r.Context(), d, true); err != nil {
				sendError(w, err)
				return
			}
		case in.Resolve == "ours" || in.Resolve == "theirs":
			if err := s.resolveLive(r.Context(), d, in.Resolve); err != nil {
				sendError(w, err)
				return
			}
		case liveClientPattern.MatchString(in.ClientID) && in.Version != nil && len(in.Changes) > 0:
			if err := s.livePush(r.Context(), user, d, in.ClientID, *in.Version, in.Changes); err != nil {
				sendError(w, err)
				return
			}
			if in.Cursor != nil {
				d.mu.Lock()
				if c := d.clients[in.ClientID]; c != nil {
					c.Version, c.Anchor, c.Head = in.Cursor.Version, in.Cursor.Anchor, in.Cursor.Head
				}
				d.mu.Unlock()
			}
		case liveClientPattern.MatchString(in.ClientID) && in.Cursor != nil && in.Version == nil && len(in.Changes) == 0:
			d.mu.Lock()
			err := d.touch(user, in.ClientID, s.now())
			if err == nil {
				c := d.clients[in.ClientID]
				if c.Version != in.Cursor.Version || c.Anchor != in.Cursor.Anchor || c.Head != in.Cursor.Head {
					c.Version, c.Anchor, c.Head = in.Cursor.Version, in.Cursor.Anchor, in.Cursor.Head
					d.stamp++
					d.broadcast()
				}
			}
			d.mu.Unlock()
			if err != nil {
				sendError(w, err)
				return
			}
		default:
			sendError(w, invalid(`Send {"clientID", "version", "changes"}, {"clientID", "cursor"}, {"commit": true} or {"resolve": "ours" or "theirs"}.`))
			return
		}
		d.mu.Lock()
		v := d.view(false, s.now())
		d.mu.Unlock()
		sendJSON(w, 200, v)
	case http.MethodDelete:
		client := q.Get("client")
		if !liveClientPattern.MatchString(client) {
			sendError(w, invalid("Send client."))
			return
		}
		s.live.mu.Lock()
		d := s.live.docs[liveKey{spaceID, path}]
		s.live.mu.Unlock()
		if d != nil {
			d.mu.Lock()
			if c := d.clients[client]; c != nil && c.UserID == user.ID {
				delete(d.clients, client)
				d.left[client] = s.now()
				d.stamp++
				d.broadcast()
			}
			d.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
	}
}

// livePush takes an editor's changes when they follow the current version.
func (s *Service) livePush(ctx context.Context, user userAccount, d *liveDocument, clientID string, version int64, changes []json.RawMessage) error {
	if len(changes) > 1000 {
		return invalid("Send at most 1000 changes at once.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return problem(410, "resync", "This file is no longer being edited live; open it again.")
	}
	if err := d.touch(user, clientID, s.now()); err != nil {
		return err
	}
	if version != d.version {
		s.live.mu.Lock()
		s.live.stats.Refused++
		s.live.mu.Unlock()
		return &Error{Status: 409, Code: "version_mismatch", Message: "Other changes came first; fetch them and send yours again.", CurrentState: strconv.FormatInt(d.version, 10)}
	}
	doc := d.doc
	ups := make([]liveUpdate, 0, len(changes))
	for i, c := range changes {
		next, err := applyChanges(doc, c)
		if err != nil {
			return invalid(fmt.Sprintf("Change %d doesn't fit the text at its version.", i+1))
		}
		doc = next
		ups = append(ups, liveUpdate{Version: version + int64(i) + 1, ClientID: clientID, Changes: c, user: user.ID})
	}
	if limit := min(int64(workingMaxText), d.repo.limits.MaxFileBytes); int64(len(doc))*3 > limit && int64(len(doc.String())) > limit {
		return problem(413, "payload_too_large", "The file would be too large; take something out first.")
	}
	now := s.now().UnixMilli()
	authors, dirty := d.authors, d.dirtySince
	if !d.pending || dirty == 0 {
		dirty = now
	}
	found := false
	for _, a := range authors {
		found = found || a == user.ID
	}
	if !found && len(authors) < 50 {
		authors = append(append([]string(nil), authors...), user.ID)
	}
	if err := s.ownedDB.saveLivePush(ctx, d.key, d.version, ups, authors, dirty, now); err != nil {
		return err
	}
	d.doc, d.version, d.authors, d.dirtySince, d.pending = doc, ups[len(ups)-1].Version, authors, dirty, true
	d.clients[clientID].Version = d.version
	d.addUpdates(ups...)
	s.live.mu.Lock()
	s.live.stats.Pushes += int64(len(ups))
	s.live.mu.Unlock()
	if d.version-d.textVersion >= liveCheckpointEvery {
		if err := s.ownedDB.saveLiveState(ctx, d, now); err != nil {
			log.Printf("live editing: %v", err)
		}
	}
	if !d.conflict {
		s.scheduleLive(d)
	}
	d.broadcast()
	return nil
}

// livePull answers the changes after version, waiting for some.
func (s *Service) livePull(w http.ResponseWriter, r *http.Request, user userAccount, d *liveDocument, clientID string, version int64, seen string) {
	s.live.mu.Lock()
	s.live.stats.Pulls++
	s.live.mu.Unlock()
	deadline := time.NewTimer(liveWait)
	defer deadline.Stop()
	for {
		d.mu.Lock()
		if !d.closed {
			if err := d.touch(user, clientID, s.now()); err != nil {
				d.mu.Unlock()
				sendError(w, err)
				return
			}
		}
		if version > d.version || len(d.updates) > 0 && version < d.updates[0].Version-1 || len(d.updates) == 0 && version < d.version {
			d.mu.Unlock()
			s.live.mu.Lock()
			s.live.stats.Resyncs++
			s.live.mu.Unlock()
			sendError(w, problem(410, "resync", "This editor fell too far behind; open the file again."))
			return
		}
		v := d.view(false, s.now())
		if version < d.version {
			first := len(d.updates) - int(d.version-version)
			v.Updates = append([]liveUpdate(nil), d.updates[first:]...)
		}
		wake := d.wake
		d.mu.Unlock()
		if len(v.Updates) > 0 || v.Seen != seen || v.Closed != "" {
			sendJSON(w, 200, v)
			return
		}
		select {
		case <-wake:
		case <-deadline.C:
			sendJSON(w, 200, v)
			return
		case <-r.Context().Done():
			return
		case <-s.stop:
			sendJSON(w, 200, v)
			return
		}
	}
}

// resolveLive ends a conflict: "ours" commits the live text over the file,
// "theirs" makes the live text the file's.
func (s *Service) resolveLive(ctx context.Context, d *liveDocument, choice string) error {
	if choice == "ours" {
		d.commitMu.Lock()
		head, _, err := d.repo.snapshot(ctx, "")
		if err != nil {
			d.commitMu.Unlock()
			return err
		}
		d.mu.Lock()
		if !d.conflict {
			d.mu.Unlock()
			d.commitMu.Unlock()
			return nil
		}
		// Based on the file as it is now, the live text is a change to it.
		d.baseState, d.pending = head, true
		d.mu.Unlock()
		d.commitMu.Unlock()
		if err := s.commitLive(ctx, d, true); err != nil {
			return err
		}
		return nil
	}
	d.commitMu.Lock()
	defer d.commitMu.Unlock()
	head, files, err := d.repo.snapshot(ctx, "")
	if err != nil {
		return err
	}
	f, ok := files[d.key.Path]
	if !ok {
		return missing()
	}
	b, err := d.repo.blob(ctx, f.Blob)
	if err != nil {
		return err
	}
	theirs := strings.ReplaceAll(string(b), "\r\n", "\n")
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.doc.String() != theirs {
		if err := s.liveServerChange(ctx, d, theirs); err != nil {
			return err
		}
	}
	d.baseState, d.baseText, d.pending, d.conflict, d.note, d.authors, d.dirtySince = head, theirs, false, false, "", nil, 0
	d.stamp++
	if err := s.ownedDB.saveLiveState(ctx, d, s.now().UnixMilli()); err != nil {
		return err
	}
	s.cancelLiveTimer(d.key)
	d.broadcast()
	return nil
}
