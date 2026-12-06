package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Space resets (0.118.0). A spaces.json space such as the public space can be
// put back, on a schedule, to a copy of an owned space: a demo anyone may
// play in, whatever they change goes at the next reset. spaces.json:
//
//	"public": {"visibility": "public", "reset": {"from": "dave-zap/grandiose-bridges", "every": "day 03:00", "timezone": "Pacific/Auckland"}}
//
// every is a schedule in the same plain words as folder actions'
// (schedules.go); timezone is an IANA zone, UTC when left out.
//
// A reset copies the source as it is now: every file and folder setting,
// virtual files' content (into files/c-<name>/ in the bucket, once; later
// resets copy only what is new) and every database of the space. The space
// gets a new history of one commit, so nothing a visitor wrote stays in its
// History and its Git storage doesn't grow night after night; the daily
// virtual files sweep removes visitors' leftovers a day later. Folder
// actions and services are taken out of the copied .metatrash.json files,
// because a spaces.json space has no owner to run them for (and refuses
// settings that hold them). Record pointers, which an extension keeps for
// the source's owner, are left out.
//
// The running server checks every 30 seconds. `metatrash spaces reset <name>`
// leaves a file in <data>/resets/ that asks for a reset now. A reset missed
// while the server was down runs when it starts.

const (
	resetStatePath = serviceDir + "reset.json"
	resetTick      = 30 * time.Second
	resetRetry     = 15 * time.Minute
	resetTimeout   = 30 * time.Minute
	resetAskSuffix = ".now"
)

// SpaceReset is a spaces.json space's "reset" setting.
type SpaceReset struct {
	// From is the owned space copied, as owner/slug.
	From string `json:"from"`
	// Every is when, as a schedule in plain words (schedules.go).
	Every string `json:"every"`
	// Timezone is the IANA time zone of Every; UTC when empty.
	Timezone string `json:"timezone,omitempty"`
	// History copies the source's history too (0.120.0), so visitors see
	// how its files came to be and can compare versions. The reset's own
	// commit goes on top. Without it the space gets one commit.
	History bool `json:"history,omitempty"`
}

func (c *SpaceReset) check() error {
	owner, slug, ok := strings.Cut(c.From, "/")
	if !ok || !usernamePattern.MatchString(owner) || !spacePattern.MatchString(slug) {
		return fmt.Errorf("from must name an owned space as owner/slug")
	}
	if _, err := parseEvery(c.Every); err != nil {
		return err
	}
	if _, err := c.zone(); err != nil {
		return fmt.Errorf("timezone must be an IANA time zone such as Pacific/Auckland")
	}
	return nil
}

func (c *SpaceReset) zone() (*time.Location, error) {
	if c.Timezone == "" {
		return time.UTC, nil
	}
	return time.LoadLocation(c.Timezone)
}

// resetRecord is .metatrash/reset.json in a reset space: what it was last
// reset from, and when.
type resetRecord struct {
	From        string    `json:"from"`
	SourceState string    `json:"sourceState"`
	At          time.Time `json:"at"`
}

// resetResult describes one reset, for the log and tests.
type resetResult struct {
	SourceState string
	Files       int
	Virtual     int
	// Copied is how many bucket objects were copied (the others were
	// there from an earlier reset).
	Copied    int
	Databases int
	// Skipped is record pointers left out.
	Skipped int
}

// spaceResets runs the scheduled resets.
type spaceResets struct {
	wg sync.WaitGroup
	// dir is <data>/resets, where the console asks for a reset now.
	dir string
	// source finds the owned space a reset copies; tests replace it.
	source func(ctx context.Context, from string) (*repository, error)
}

// startResets starts a loop for each spaces.json space with a reset.
func (s *Service) startResets(dataDir string) {
	s.resets.dir = filepath.Join(dataDir, "resets")
	s.resets.wg.Add(1)
	go func() {
		defer s.resets.wg.Done()
		s.wipeLoop()
	}()
	for name, sc := range s.config.Spaces {
		if sc.Reset == nil || s.repos[name] == nil {
			continue
		}
		c := *sc.Reset
		s.resets.wg.Add(1)
		go func() {
			defer s.resets.wg.Done()
			s.resetLoop(name, c)
		}()
	}
}

// RequestSpaceReset leaves the file a running server acts on within a
// minute: name (a spaces.json space with a reset) is reset now.
func RequestSpaceReset(dataDir, name string) error {
	if !spacePattern.MatchString(name) {
		return fmt.Errorf("%q is not a spaces.json space name", name)
	}
	dir := filepath.Join(dataDir, "resets")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name+resetAskSuffix), nil, 0o600)
}

// nextReset is when a space whose last reset was at last (zero for never)
// is due: the schedule's next time after now, or a missed one straight away.
func nextReset(sched schedule, zone *time.Location, last, now time.Time) time.Time {
	next := sched.next(now, zone)
	if !last.IsZero() {
		if missed := sched.next(last, zone); missed.Before(next) {
			return missed
		}
	}
	return next
}

func (s *Service) resetLoop(name string, c SpaceReset) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	sched, _ := parseEvery(c.Every)
	zone, _ := c.zone()
	last := s.lastReset(ctx, s.repos[name])
	next := nextReset(sched, zone, last, s.now())
	log.Printf("space reset: %s from %s, next at %s", name, c.From, next.In(zone).Format(time.RFC3339))
	for {
		now := s.now()
		ask := filepath.Join(s.resets.dir, name+resetAskSuffix)
		_, err := os.Stat(ask)
		asked := err == nil
		if asked || !now.Before(next) {
			if asked {
				_ = os.Remove(ask)
			}
			result, err := s.resetSpace(ctx, name)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				log.Printf("space reset: %s from %s failed, trying again in %s: %v", name, c.From, resetRetry, err)
				next = now.Add(resetRetry)
			} else {
				next = sched.next(s.now(), zone)
				log.Printf("space reset: %s from %s at %s: %d files (%d virtual, %d objects copied), %d databases, %d record pointers left out; next at %s",
					name, c.From, short(result.SourceState), result.Files, result.Virtual, result.Copied, result.Databases, result.Skipped, next.In(zone).Format(time.RFC3339))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(resetTick):
		}
	}
}

// lastReset is when r was last reset, from its reset.json; zero for never.
func (s *Service) lastReset(ctx context.Context, r *repository) time.Time {
	head, err := r.head(ctx)
	if err != nil {
		return time.Time{}
	}
	b, err := r.serviceFile(ctx, head, resetStatePath)
	if err != nil || b == nil {
		return time.Time{}
	}
	var rec resetRecord
	if json.Unmarshal(b, &rec) != nil {
		return time.Time{}
	}
	return rec.At
}

// resetSpace resets the spaces.json space name from its configured source.
func (s *Service) resetSpace(ctx context.Context, name string) (resetResult, error) {
	sc, ok := s.config.Spaces[name]
	r := s.repos[name]
	if !ok || sc.Reset == nil || r == nil {
		return resetResult{}, fmt.Errorf("space %s has no reset", name)
	}
	ctx, cancel := context.WithTimeout(ctx, resetTimeout)
	defer cancel()
	src, err := s.resetSource(ctx, sc.Reset.From)
	if err != nil {
		return resetResult{}, err
	}
	return s.resetFrom(ctx, r, src, sc.Reset.From, sc.Reset.History)
}

// resetSource is the owned space named owner/slug.
func (s *Service) resetSource(ctx context.Context, from string) (*repository, error) {
	if s.resets.source != nil {
		return s.resets.source(ctx, from)
	}
	if s.ownedDB == nil {
		return nil, fmt.Errorf("accounts are not enabled, so there are no owned spaces to reset from")
	}
	owner, slug, _ := strings.Cut(from, "/")
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var id string
	err := s.ownedDB.db.QueryRowContext(lookup, `SELECT s.space_id FROM metatrash_spaces s JOIN metatrash_users u ON u.user_id = s.owner_user_id WHERE u.username = ? AND s.slug = ? AND s.provisioning_state = 'ready'`, owner, slug).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no space %s", from)
	}
	if err != nil {
		return nil, err
	}
	repo := s.ownedRepository(id)
	if repo == nil {
		return nil, fmt.Errorf("space %s is not loaded", from)
	}
	return repo, nil
}

// resetFrom makes r a copy of src as it is now (see the top of this file).
func (s *Service) resetFrom(ctx context.Context, r, src *repository, from string, history bool) (resetResult, error) {
	var result resetResult
	if r.owned || !src.owned || !idPattern.MatchString(src.id) {
		return result, fmt.Errorf("a reset copies an owned space into a spaces.json space")
	}
	state, files, err := src.snapshot(ctx, "")
	if err != nil {
		return result, err
	}
	result.SourceState = state
	hashes := make([]string, 0, len(files))
	for _, f := range files {
		hashes = append(hashes, f.Blob)
	}
	blobs, err := src.blobs(ctx, hashes)
	if err != nil {
		return result, err
	}
	copied := map[string]record{}
	texts := map[string]string{}
	var virtual []VirtualInfo
	for p, f := range files {
		if f.Record != nil {
			result.Skipped++
			continue
		}
		b, ok := blobs[f.Blob]
		if !ok {
			return result, fmt.Errorf("blob of %s not found", p)
		}
		text := string(b)
		if isFolderConfig(p) {
			if text, err = demoFolderConfig(text); err != nil {
				return result, fmt.Errorf("%s: %w", p, err)
			}
		}
		copied[p] = record{File: File{ID: f.ID, Path: f.Path, Bytes: int64(len(text)), Virtual: f.Virtual}}
		texts[p] = text
		if f.Virtual != nil {
			virtual = append(virtual, *f.Virtual)
		}
	}
	result.Files, result.Virtual = len(copied), len(virtual)

	// Virtual content goes in first, so the new pointers resolve.
	if len(virtual) > 0 {
		if result.Copied, err = s.copyVirtual(ctx, src.filesID(), r.filesID(), virtual); err != nil {
			return result, err
		}
	}

	// Databases: a consistent copy of each, swapped in with the files.
	dbDir, n, err := s.databases.snapshot(ctx, databaseKey(src))
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dbDir)
	result.Databases = n

	// The new history, built beside the space and swapped in.
	temp, err := os.MkdirTemp(filepath.Dir(r.path), ".reset-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)
	if _, err = git(ctx, "", "", nil, "init", "--bare", "--object-format=sha1", "--initial-branch=main", temp); err != nil {
		return result, err
	}
	locks, err := src.serviceFile(ctx, state, defaultLocksPath)
	if err != nil {
		return result, err
	}
	if locks == nil {
		locks = []byte(defaultLocksMarker)
	}
	rec, err := json.Marshal(resetRecord{From: from, SourceState: state, At: s.now().UTC()})
	if err != nil {
		return result, err
	}
	service := map[string][]byte{defaultLocksPath: locks, resetStatePath: append(rec, '\n')}
	staged := &repository{path: temp, limits: r.limits}
	commit, err := staged.commitFiles(ctx, "", copied, texts, service, nil, "Reset from "+from+" at "+short(state))
	if err != nil {
		return result, err
	}
	if history {
		if err := onSourceHistory(ctx, temp, src.path, state, commit); err != nil {
			return result, err
		}
	}
	_, err = s.queued(ctx, r, func() (any, error) {
		if err := swapRepository(r, temp); err != nil {
			return nil, err
		}
		return nil, s.databases.replace(databaseKey(r), dbDir)
	})
	if err != nil {
		return result, err
	}
	r.notify()
	return result, nil
}

// onSourceHistory puts the reset's commit (in the new repository at temp)
// on top of the source's history up to state: the same tree and message,
// with state as its parent.
func onSourceHistory(ctx context.Context, temp, source, state, commit string) error {
	const fetched = "refs/heads/reset-source"
	if _, err := git(ctx, temp, "", nil, "fetch", "--no-tags", "--quiet", source, "+"+branch+":"+fetched); err != nil {
		return err
	}
	defer git(ctx, temp, "", nil, "update-ref", "-d", fetched)
	if _, err := git(ctx, temp, "", nil, "cat-file", "-e", state+"^{commit}"); err != nil {
		return fmt.Errorf("the source's state %s is not in its history: %w", short(state), err)
	}
	tree, err := git(ctx, temp, "", nil, "rev-parse", commit+"^{tree}")
	if err != nil {
		return err
	}
	message, err := git(ctx, temp, "", nil, "log", "-1", "--format=%B", commit)
	if err != nil {
		return err
	}
	b, err := git(ctx, temp, "", message, "commit-tree", strings.TrimSpace(string(tree)), "-p", state)
	if err != nil {
		return err
	}
	_, err = git(ctx, temp, "", nil, "update-ref", branch, strings.TrimSpace(string(b)), commit)
	return err
}

// swapRepository puts the repository at temp in r's place. Called in r's
// write queue.
func swapRepository(r *repository, temp string) error {
	old := filepath.Join(filepath.Dir(r.path), ".reset-old-"+filepath.Base(r.path))
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := renameRetry(r.path, old); err != nil {
		return err
	}
	if err := renameRetry(temp, r.path); err != nil {
		if back := renameRetry(old, r.path); back != nil {
			log.Printf("space reset: %s could not be put back from %s: %v", r.path, old, back)
		}
		return err
	}
	r.quota.mu.Lock()
	r.quota.valid = false
	r.quota.mu.Unlock()
	if err := os.RemoveAll(old); err != nil {
		log.Printf("space reset: removing the old copy %s: %v", old, err)
	}
	return nil
}

// demoFolderConfig is a copied .metatrash.json without actions and
// services, which a spaces.json space can't keep. Settings without them are
// left exactly as they were.
func demoFolderConfig(text string) (string, error) {
	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return "", err
	}
	_, actions := settings["actions"]
	_, services := settings["services"]
	if !actions && !services {
		return text, nil
	}
	delete(settings, "actions")
	delete(settings, "services")
	b, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// copyVirtual copies the content (and text) of the virtual files from one
// space's place in the bucket to another's, skipping objects already there.
func (s *Service) copyVirtual(ctx context.Context, fromID, toID string, files []VirtualInfo) (int, error) {
	store, _ := s.spaceFiles()
	if store == nil {
		return 0, virtualUnavailable()
	}
	have := map[string]bool{}
	if lister, ok := store.(objectSweeper); ok {
		objects, err := lister.list(ctx, "files/"+toID+"/")
		if err != nil {
			return 0, err
		}
		for _, o := range objects {
			have[o.Key] = true
		}
	}
	type object struct{ hash, media string }
	var want []object
	seen := map[string]bool{}
	for _, v := range files {
		for _, o := range []object{{v.SHA256, v.Type}, {v.TextSHA256, "text/markdown; charset=utf-8"}} {
			if !objectHashPattern.MatchString(o.hash) || seen[o.hash] {
				continue
			}
			seen[o.hash] = true
			want = append(want, o)
		}
	}
	sort.Slice(want, func(i, j int) bool { return want[i].hash < want[j].hash })
	copied := 0
	for _, o := range want {
		to := "files/" + toID + "/" + o.hash
		if have[to] {
			continue
		}
		if err := copyObject(ctx, store, "files/"+fromID+"/"+o.hash, to, o.media); err != nil {
			return copied, fmt.Errorf("copying %s: %w", o.hash[:12], err)
		}
		copied++
	}
	return copied, nil
}

// copyObject copies one bucket object through a temporary file, so a large
// one is never held in memory where the store can send from a file.
func copyObject(ctx context.Context, store objectStore, from, to, media string) error {
	body, _, err := store.open(ctx, from)
	if err != nil {
		return err
	}
	defer body.Close()
	putter, ok := store.(objectFilePutter)
	if !ok {
		b, err := io.ReadAll(io.LimitReader(body, maxVirtualBytes+1))
		if err != nil {
			return err
		}
		return store.put(ctx, to, media, b)
	}
	tmp, err := os.CreateTemp("", "metatrash-reset-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), body)
	if err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return putter.putFile(ctx, to, media, tmp, size, hex.EncodeToString(h.Sum(nil)))
}
