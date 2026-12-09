package service

// The links index on disk (0.129.0, Obsidian release B). Each space keeps its
// files' note facts (note_facts.go), by blob hash, in one file beside the
// search index: <data>/links/<c-name|o-id>.json.gz. It works whether or not
// the search index is on. Opening a space (listing it) reads the facts of the
// files that changed since and writes the file again, dropping contents the
// space no longer has; a restart starts from the file instead of reading
// every note again. Because facts are kept by content, a file the index has
// not caught up with is read on the spot, so the index is never wrong, only
// slower.

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
)

const (
	linksSchema = "1"
	// maxLinkCache bounds the contents a space keeps in memory; past it the
	// space starts again (as the shared cache did before 0.129.0).
	maxLinkCache = 50000
)

// linksBackground lets Close wait for the background reads that write a
// links file, so none is written after the service stopped.
type linksBackground struct {
	mu      sync.Mutex
	stopped bool
	wg      sync.WaitGroup
}

// start reports false once the service is stopping.
func (b *linksBackground) start() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return false
	}
	b.wg.Add(1)
	return true
}

func (b *linksBackground) done() {
	if b != nil {
		b.wg.Done()
	}
}

func (b *linksBackground) stopping() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stopped
}

func (b *linksBackground) stop() {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
	b.wg.Wait()
}

// linksStore is one space's note facts.
type linksStore struct {
	mu     sync.Mutex
	file   string // "" keeps them in memory only
	bg     *linksBackground
	loaded bool
	dirty  bool
	byBlob map[string]*noteFacts
}

type linksFile struct {
	Schema string                `json:"schema"`
	Files  map[string]*noteFacts `json:"files"`
}

// linksFileFor names a repository's links file in dir ("" for none).
func linksFileFor(dir string, r *repository) string {
	name := searchIndexName(r)
	if dir == "" || name == "" {
		return ""
	}
	return filepath.Join(dir, name+".json.gz")
}

// loadLocked reads the links file once.
func (st *linksStore) loadLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	st.byBlob = map[string]*noteFacts{}
	if st.file == "" {
		return
	}
	f, err := os.Open(st.file)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("links index: %v", err)
		}
		return
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		log.Printf("links index %s: %v (reading notes again)", filepath.Base(st.file), err)
		return
	}
	var lf linksFile
	if err := json.NewDecoder(z).Decode(&lf); err != nil || lf.Schema != linksSchema || lf.Files == nil {
		log.Printf("links index %s: unreadable or older schema (reading notes again)", filepath.Base(st.file))
		return
	}
	st.byBlob = lf.Files
}

func (st *linksStore) get(blob string) (*noteFacts, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	f, ok := st.byBlob[blob]
	return f, ok
}

func (st *linksStore) put(blob string, f *noteFacts) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	if len(st.byBlob) >= maxLinkCache {
		st.byBlob = map[string]*noteFacts{}
	}
	st.byBlob[blob] = f
	st.dirty = true
}

// forget drops one content (tests).
func (st *linksStore) forget(blob string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	delete(st.byBlob, blob)
}

// save writes the facts of the contents in keep (the space's notes now) to
// the links file, when something changed since it was read.
func (st *linksStore) save(keep map[string]bool) error {
	st.mu.Lock()
	st.loadLocked()
	if st.file == "" {
		st.mu.Unlock()
		return nil
	}
	pruned := false
	for blob := range st.byBlob {
		if !keep[blob] {
			delete(st.byBlob, blob)
			pruned = true
		}
	}
	if !st.dirty && !pruned {
		st.mu.Unlock()
		return nil
	}
	files := make(map[string]*noteFacts, len(st.byBlob))
	for k, v := range st.byBlob {
		files[k] = v
	}
	st.dirty = false
	file := st.file
	st.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	z := gzip.NewWriter(tmp)
	if err = json.NewEncoder(z).Encode(linksFile{Schema: linksSchema, Files: files}); err == nil {
		err = z.Close()
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		st.mu.Lock()
		st.dirty = true
		st.mu.Unlock()
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// noteFactsOf is a file's facts, from the index when its content was read
// before; text is its text when it had to be read now ("" otherwise).
func (r *repository) noteFactsOf(ctx context.Context, f record) (*noteFacts, string, error) {
	if facts, ok := r.links.get(f.Blob); ok {
		return facts, "", nil
	}
	b, err := r.blob(ctx, f.Blob)
	if err != nil {
		return nil, "", err
	}
	text := string(b)
	facts := parseNote(text)
	r.links.put(f.Blob, &facts)
	return &facts, text, nil
}

// fileLinks is the Markdown links of one file.
func (r *repository) fileLinks(ctx context.Context, f record) ([]rawLink, string, error) {
	facts, text, err := r.noteFactsOf(ctx, f)
	if err != nil {
		return nil, "", err
	}
	return facts.Links, text, nil
}

// removeLinksFile deletes a space's links file (the space was deleted).
func removeLinksFile(file string) {
	if file == "" {
		return
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("links index: %v", err)
	}
}
