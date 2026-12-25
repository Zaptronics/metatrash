package service

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Packing busy spaces (0.157.0). The service writes with Git plumbing and
// runs Git with gc.auto=0, so every commit leaves its objects loose. Each
// commit also writes a fresh .metatrash/files.json, the record of every file
// in the space, so a space with thousands of files gains about a megabyte a
// commit. Packed, those versions differ by a line and take up almost
// nothing: in December 2026 a run of moves added 2.8 GB of loose objects to
// one space in a day, and its whole history packed into 50 MB. A space
// counts its repository on disk against its limit, so loose objects alone
// can fill it.
//
// So each owned space keeps an estimate of its loose objects' bytes: set
// when the space is measured in full (storage.go, on start and daily) and
// increased by what each commit adds. When it passes autoPackLooseBytes the
// space is flagged, and one background worker packs flagged spaces one at a
// time, oldest flag first, with a pause between them, so a burst of busy
// spaces never runs several packs at once. A pack runs in the space's write
// queue with its quota lock held, like a full measurement: writes to that
// space wait for it (seconds for a pack of autoPackLooseBytes), and the
// space is measured again straight after, so its limit and Settings show the
// smaller size at once. A nightly `git gc --auto` (Company deploy/repack.sh)
// may still run beside it; Git's own locking keeps the two apart.

// autoPackLooseBytes is how much loose objects may take up before a space is
// flagged for packing.
const autoPackLooseBytes = 64 << 20

// autoPackGap is the pause after each pack before the next flagged space.
const autoPackGap = 10 * time.Second

// autoPackMaxPacks is how many packs a space may collect before a pack
// combines them all into one.
const autoPackMaxPacks = 20

// autoPackTimeout bounds one pack.
const autoPackTimeout = 30 * time.Minute

// packer is the queue of flagged spaces and its worker.
type packer struct {
	mu      sync.Mutex
	flagged map[*repository]bool
	order   []*repository
	wake    chan struct{}
	wg      sync.WaitGroup
	started bool
	// threshold and gap replace autoPackLooseBytes and autoPackGap when set
	// (tests).
	threshold int64
	gap       time.Duration
	// packed, when set, hears of each pack finished (tests).
	packed func(r *repository, err error)
}

func (p *packer) limit() int64 {
	if p.threshold > 0 {
		return p.threshold
	}
	return autoPackLooseBytes
}

func (p *packer) pause() time.Duration {
	if p.gap > 0 {
		return p.gap
	}
	return autoPackGap
}

// notePack flags an owned space for packing once its loose objects pass the
// threshold. Cheap: called after every commit.
func (s *Service) notePack(r *repository) {
	if r == nil || !r.owned || r.closed.Load() {
		return
	}
	p := &s.packs
	if r.loose.Load() < p.limit() {
		return
	}
	p.mu.Lock()
	if p.flagged == nil {
		p.flagged = map[*repository]bool{}
	}
	if p.flagged[r] {
		p.mu.Unlock()
		return
	}
	p.flagged[r] = true
	p.order = append(p.order, r)
	wake := p.wake
	p.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// next takes the oldest flagged space off the queue, nil when none is.
func (p *packer) next() *repository {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.order) == 0 {
		return nil
	}
	r := p.order[0]
	p.order = p.order[1:]
	delete(p.flagged, r)
	return r
}

// startPacker starts the worker. Called once the owned spaces are loaded.
func (s *Service) startPacker() {
	p := &s.packs
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	p.wake = make(chan struct{}, 1)
	p.mu.Unlock()
	p.wg.Add(1)
	go s.packLoop()
}

// stopPacker waits for the worker, which ends when the service stops; a
// pack under way is cancelled, and Git leaves the space as it was.
func (s *Service) stopPacker() {
	s.packs.wg.Wait()
}

func (s *Service) packLoop() {
	p := &s.packs
	defer p.wg.Done()
	for {
		r := p.next()
		if r == nil {
			select {
			case <-s.stop:
				return
			case <-p.wake:
				continue
			}
		}
		ctx, cancel := s.backgroundContext(autoPackTimeout)
		err := s.packSpace(ctx, r)
		cancel()
		if err != nil {
			log.Printf("pack: space %s: %v", r.id, err)
		}
		if p.packed != nil {
			p.packed(r, err)
		}
		select {
		case <-s.stop:
			return
		case <-time.After(p.pause()):
		}
	}
}

// packSpace packs one space's loose objects and measures it again. Past
// autoPackMaxPacks packs it combines them all into one.
func (s *Service) packSpace(ctx context.Context, r *repository) error {
	if r.closed.Load() {
		return nil
	}
	_, err := s.queued(ctx, r, func() (any, error) {
		r.quota.mu.Lock()
		defer r.quota.mu.Unlock()
		before := r.loose.Load()
		args := []string{"-c", "pack.threads=1", "repack", "-d", "-q"}
		all := packFiles(r.path) >= autoPackMaxPacks
		if all {
			args = []string{"-c", "pack.threads=1", "repack", "-a", "-d", "-q"}
		}
		started := time.Now()
		runErr := runPack(ctx, r.path, args...)
		// Measure again whatever happened: a failed pack may have left
		// part of its work, and the counter is then unknown.
		size, err := r.measureRepositoryBytes()
		if err != nil {
			return nil, err
		}
		r.usage.setGit(size, s.now())
		if loose, err := looseObjectBytes(r.path); err == nil {
			r.loose.Store(loose)
		}
		if runErr != nil {
			return nil, runErr
		}
		log.Printf("pack: space %s: packed about %s of loose objects in %s (all packs: %v); repository now %s", r.id, sizeText(before), time.Since(started).Round(time.Millisecond), all, sizeText(size))
		return nil, nil
	})
	s.storageChanged(r)
	return err
}

// runPack runs git with the service's environment, at low CPU priority
// where the system has nice, and with a longer limit than git's 15 seconds.
func runPack(ctx context.Context, repo string, args ...string) error {
	cmd := gitCommand(ctx, repo, "", args...)
	if runtime.GOOS != "windows" {
		if nice, err := exec.LookPath("nice"); err == nil {
			env := cmd.Env
			cmd = exec.CommandContext(ctx, nice, append([]string{"-n", "10"}, cmd.Args...)...)
			cmd.Env = env
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git repack: %w (%s)", err, string(trimOutput(out)))
	}
	return nil
}

func trimOutput(b []byte) []byte {
	if len(b) > 500 {
		b = b[:500]
	}
	return b
}

// packFiles counts the repository's packs.
func packFiles(repo string) int {
	matches, _ := filepath.Glob(filepath.Join(repo, "objects", "pack", "*.pack"))
	return len(matches)
}

// looseObjectBytes is what the repository's loose objects take up: the
// files in objects/<two hex digits>/.
func looseObjectBytes(repo string) (int64, error) {
	dirs, err := os.ReadDir(filepath.Join(repo, "objects"))
	if err != nil {
		return 0, err
	}
	var total int64
	for _, d := range dirs {
		if !d.IsDir() || len(d.Name()) != 2 || !isHex(d.Name()) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(repo, "objects", d.Name()), func(_ string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type().IsRegular() {
				i, err := e.Info()
				if err != nil {
					return err
				}
				total, err = checkedBytes(total, i.Size())
				return err
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
