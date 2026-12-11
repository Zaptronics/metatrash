package service

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The data directory lock (.service-lock) keeps two processes off the same
// data. It is a directory, made with one mkdir, holding the owner's pid and,
// on Linux, the boot it started in. A process that dies without removing it
// (a crash, kill -9, a power cut or a hard reboot) used to leave it behind,
// and every later start then refused with "data directory locked" until
// someone removed it by hand (Company 0.96.120: ip-172-31-16-53 looped 76
// times after a hard reboot). A lock is now taken over when its owner is
// gone: it names an earlier boot, or no running process of this program has
// its pid (0.131.0).

// lockGrace is how long a lock without a pid file counts as being made right
// now (between the mkdir and the pid write) rather than left behind.
const lockGrace = 30 * time.Second

// acquireDataLock takes dataDir's lock, taking over one its owner left
// behind. how names the caller in the error for a live lock.
func acquireDataLock(dataDir, how string) (string, error) {
	lock := filepath.Join(dataDir, ".service-lock")
	for attempt := 0; ; attempt++ {
		err := os.Mkdir(lock, 0700)
		if err == nil {
			break
		}
		if !os.IsExist(err) || attempt > 0 {
			return "", fmt.Errorf("%s: %w", how, err)
		}
		stale, why := staleDataLock(lock, time.Now())
		if !stale {
			return "", fmt.Errorf("%s (%s): %s", how, why, lock)
		}
		if err := os.RemoveAll(lock); err != nil {
			return "", fmt.Errorf("data directory lock left behind (%s) but it can't be removed: %w", why, err)
		}
		log.Printf("service lock-taken-over reason=%q", why)
	}
	if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		os.RemoveAll(lock)
		return "", err
	}
	if boot := bootID(); boot != "" {
		if err := os.WriteFile(filepath.Join(lock, "boot"), []byte(boot), 0600); err != nil {
			os.RemoveAll(lock)
			return "", err
		}
	}
	return lock, nil
}

// staleDataLock reports whether the lock's owner is gone, and why (or who
// holds it when it isn't).
func staleDataLock(lock string, now time.Time) (bool, string) {
	raw, err := os.ReadFile(filepath.Join(lock, "pid"))
	if err != nil {
		info, statErr := os.Stat(lock)
		if statErr == nil && now.Sub(info.ModTime()) < lockGrace {
			return false, "another process is starting"
		}
		return true, "no pid in the lock"
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return true, "unreadable pid in the lock"
	}
	if saved, err := os.ReadFile(filepath.Join(lock, "boot")); err == nil {
		if boot := bootID(); boot != "" && strings.TrimSpace(string(saved)) != boot {
			return true, fmt.Sprintf("pid %d belongs to an earlier boot", pid)
		}
	}
	if pid == os.Getpid() {
		return true, fmt.Sprintf("pid %d is this process", pid)
	}
	if !ownProgramRunning(pid) {
		return true, fmt.Sprintf("pid %d is not running this program", pid)
	}
	return false, fmt.Sprintf("held by running pid %d", pid)
}

// bootID is this boot's random id on Linux, "" elsewhere.
func bootID() string {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}
