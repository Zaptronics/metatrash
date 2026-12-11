package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestDataLockHelperProcess is not a test: TestDataLockTakeover runs this
// test binary as a live "other metatrash process" that holds a lock.
func TestDataLockHelperProcess(t *testing.T) {
	if os.Getenv("METATRASH_LOCK_HELPER") != "1" {
		t.Skip("helper process only")
	}
	time.Sleep(20 * time.Second)
}

func TestDataLockTakeover(t *testing.T) {
	plant := func(t *testing.T, pid string, boot string, age time.Duration) string {
		t.Helper()
		data := t.TempDir()
		lock := filepath.Join(data, ".service-lock")
		if err := os.Mkdir(lock, 0700); err != nil {
			t.Fatal(err)
		}
		if pid != "" {
			if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(pid), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if boot != "" {
			if err := os.WriteFile(filepath.Join(lock, "boot"), []byte(boot), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if age > 0 {
			old := time.Now().Add(-age)
			os.Chtimes(lock, old, old)
		}
		return data
	}
	take := func(t *testing.T, data string) error {
		t.Helper()
		lock, err := acquireDataLock(data, "data directory locked by another metatrash process")
		if err == nil {
			raw, _ := os.ReadFile(filepath.Join(lock, "pid"))
			if strings.TrimSpace(string(raw)) != strconv.Itoa(os.Getpid()) {
				t.Errorf("lock pid is %q, want ours", raw)
			}
			os.RemoveAll(lock)
		}
		return err
	}

	// A dead process's pid: run something that exits and keep its pid.
	dead := exec.Command(os.Args[0], "-test.run=^$")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	deadPID := strconv.Itoa(dead.ProcessState.Pid())

	t.Run("free", func(t *testing.T) {
		if err := take(t, t.TempDir()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("dead pid", func(t *testing.T) {
		if err := take(t, plant(t, deadPID, "", 0)); err != nil {
			t.Fatalf("lock of a dead process not taken over: %v", err)
		}
	})
	t.Run("our own pid", func(t *testing.T) {
		if err := take(t, plant(t, strconv.Itoa(os.Getpid()), "", 0)); err != nil {
			t.Fatalf("lock naming this process not taken over: %v", err)
		}
	})
	t.Run("garbage pid", func(t *testing.T) {
		if err := take(t, plant(t, "not a pid", "", 0)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no pid, old", func(t *testing.T) {
		if err := take(t, plant(t, "", "", time.Hour)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no pid, just made", func(t *testing.T) {
		if err := take(t, plant(t, "", "", 0)); err == nil {
			t.Fatal("a lock being made right now was taken over")
		}
	})
	if runtime.GOOS == "linux" {
		t.Run("earlier boot", func(t *testing.T) {
			// Even a live pid of this program loses to a boot mismatch.
			if err := take(t, plant(t, strconv.Itoa(os.Getppid()), "00000000-0000-0000-0000-000000000000", 0)); err != nil {
				t.Fatalf("lock from an earlier boot not taken over: %v", err)
			}
		})
		t.Run("live pid of another program", func(t *testing.T) {
			other := exec.Command("sleep", "20")
			if err := other.Start(); err != nil {
				t.Skip("no sleep:", err)
			}
			defer func() { other.Process.Kill(); other.Wait() }()
			if err := take(t, plant(t, strconv.Itoa(other.Process.Pid), bootID(), 0)); err != nil {
				t.Fatalf("lock naming a pid reused by another program not taken over: %v", err)
			}
		})
	}
	t.Run("live process of this program", func(t *testing.T) {
		holder := exec.Command(os.Args[0], "-test.run=^TestDataLockHelperProcess$")
		holder.Env = append(os.Environ(), "METATRASH_LOCK_HELPER=1")
		if err := holder.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { holder.Process.Kill(); holder.Wait() }()
		data := plant(t, strconv.Itoa(holder.Process.Pid), bootID(), 0)
		err := take(t, data)
		if err == nil || !strings.Contains(err.Error(), "held by running pid") {
			t.Fatalf("a live holder's lock: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(data, ".service-lock", "pid")); statErr != nil {
			t.Fatal("a live holder's lock was removed")
		}
	})
}
