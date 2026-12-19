package service

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Every test in the package runs with the clearance check watching
// (clearance.go): a request that touches an owned space no door let it
// into is a bug, even where the test itself passes. TestMain fails the run
// and names where it happened.
var (
	breachMu sync.Mutex
	breaches = map[string]int{}
	// breachAllowed lets a test that provokes a breach on purpose keep it
	// out of the report.
	breachAllowed sync.Map
)

func TestMain(m *testing.M) {
	clearanceBreach = func(spaceID, op string, write bool, cleared map[string]string) {
		if _, ok := breachAllowed.Load(spaceID); ok {
			return
		}
		pcs := make([]uintptr, 24)
		n := runtime.Callers(3, pcs)
		frames := runtime.CallersFrames(pcs[:n])
		var where []string
		for {
			f, more := frames.Next()
			if strings.Contains(f.File, "/internal/service/") && !strings.HasSuffix(f.File, "_test.go") && !strings.HasSuffix(f.File, "clearance.go") {
				where = append(where, fmt.Sprintf("%s:%d", f.File[strings.LastIndex(f.File, "/")+1:], f.Line))
			}
			if !more || len(where) == 12 {
				break
			}
		}
		key := fmt.Sprintf("op=%s write=%t cleared=%d at %s", op, write, len(cleared), strings.Join(where, " < "))
		breachMu.Lock()
		breaches[key]++
		breachMu.Unlock()
	}
	code := m.Run()
	breachMu.Lock()
	defer breachMu.Unlock()
	if len(breaches) > 0 {
		keys := make([]string, 0, len(breaches))
		for k := range breaches {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(os.Stderr, "\nSPACE CLEARANCE BREACHES (%d kinds):\n", len(keys))
		for _, k := range keys {
			fmt.Fprintf(os.Stderr, "  %4dx %s\n", breaches[k], k)
		}
		if path := os.Getenv("METATRASH_CLEARANCE_REPORT"); path != "" {
			f, err := os.Create(path)
			if err == nil {
				for _, k := range keys {
					fmt.Fprintf(f, "%4dx %s\n", breaches[k], k)
				}
				f.Close()
			}
		}
		if code == 0 && os.Getenv("METATRASH_CLEARANCE_REPORT_ONLY") == "" {
			code = 1
		}
	}
	os.Exit(code)
}
