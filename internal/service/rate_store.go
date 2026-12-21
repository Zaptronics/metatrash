package service

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Attempt budgets outlive a restart (security review 2026-10-31, F7). The
// limiter keeps them in memory; without this, every restart gave each
// address a fresh day of authenticator-app and recovery-code guesses and a
// fresh mail budget. They are written to rate-limits.json in the data folder
// every rateSaveEvery while something changed, and when the service closes,
// and read back when it opens. Keys name addresses by keyed digests or IPs,
// never email addresses; the file is readable by the service alone.

const (
	rateFileName  = "rate-limits.json"
	rateSaveEvery = 30 * time.Second
	// rateFileMax bounds what is read back: the limiter holds 16384 buckets
	// at most, and a key is short.
	rateFileMax = 8 << 20
)

type rateFile struct {
	Version int                  `json:"version"`
	Saved   int64                `json:"saved"`
	Buckets map[string]rateEntry `json:"buckets"`
}

type rateEntry struct {
	Count int   `json:"count"`
	Until int64 `json:"until"`
}

// rateStore saves one limiter to its file.
type rateStore struct {
	path string
	mu   sync.Mutex // one save at a time
	wg   sync.WaitGroup
}

// snapshot copies the buckets whose window has not ended, and clears the
// changed mark.
func (l *limiter) snapshot(now int64) (map[string]rateEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := l.changed
	l.changed = false
	out := make(map[string]rateEntry, len(l.buckets))
	for k, b := range l.buckets {
		if b.until > now {
			out[k] = rateEntry{Count: b.count, Until: b.until}
		}
	}
	return out, changed
}

// restore loads saved buckets, keeping the larger count where a bucket is
// already in use, and dropping windows that have ended.
func (l *limiter) restore(saved map[string]rateEntry, now int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for k, e := range saved {
		if e.Until <= now || e.Count <= 0 || len(k) > 512 || len(l.buckets) >= 16384 {
			continue
		}
		if b, ok := l.buckets[k]; ok && b.until > now && b.count >= e.Count {
			continue
		}
		l.buckets[k] = bucket{count: e.Count, until: e.Until}
		n++
	}
	return n
}

func newRateStore(dataDir string) *rateStore {
	return &rateStore{path: filepath.Join(dataDir, rateFileName)}
}

// load reads the saved budgets into l. A missing file is a first start; a
// damaged one is logged and set aside, never fatal.
func (r *rateStore) load(l *limiter, now time.Time) {
	f, err := os.Open(r.path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		log.Printf("rate-limits not loaded: %v", err)
		return
	}
	defer f.Close()
	var saved rateFile
	info, err := f.Stat()
	if err == nil && info.Size() > rateFileMax {
		err = os.ErrInvalid
	}
	if err == nil {
		err = json.NewDecoder(f).Decode(&saved)
	}
	if err != nil || saved.Version != 1 {
		log.Printf("rate-limits file unreadable; starting with fresh budgets")
		return
	}
	n := l.restore(saved.Buckets, now.Unix())
	log.Printf("rate-limits loaded count=%d", n)
}

// save writes l's live buckets, replacing the file in one step. With force
// false it writes only when something changed since the last save.
func (r *rateStore) save(l *limiter, now time.Time, force bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	buckets, changed := l.snapshot(now.Unix())
	if !changed && !force {
		return nil
	}
	data, err := json.Marshal(rateFile{Version: 1, Saved: now.Unix(), Buckets: buckets})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), ".rate-limits-*")
	if err != nil {
		l.markChanged()
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0600)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), r.path)
	}
	if err != nil {
		l.markChanged() // try again next time
	}
	return err
}

func (l *limiter) markChanged() {
	l.mu.Lock()
	l.changed = true
	l.mu.Unlock()
}

// run saves every rateSaveEvery until stop closes.
func (r *rateStore) run(l *limiter, stop <-chan struct{}) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		tick := time.NewTicker(rateSaveEvery)
		defer tick.Stop()
		failing := false
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				if err := r.save(l, now, false); err != nil {
					if !failing {
						log.Printf("rate-limits not saved: %v", err)
					}
					failing = true
				} else {
					failing = false
				}
			}
		}
	}()
}

// close stops the saver and writes the budgets one last time.
func (r *rateStore) close(l *limiter) {
	r.wg.Wait()
	if err := r.save(l, time.Now(), true); err != nil {
		log.Printf("rate-limits not saved at close: %v", err)
	}
}
