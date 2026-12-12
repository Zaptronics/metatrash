package service

import (
	"fmt"
	"testing"
)

// TestNoticesNeverSpendCodeBudget: folder-action notices and transfer offers
// have budgets of their own, so a signed-in person can't use up the day's
// sign-in codes with them (security sweep 2026-12-10, SW-04).
func TestNoticesNeverSpendCodeBudget(t *testing.T) {
	l := limiter{buckets: map[string]bucket{}}
	for i := 0; i < 50; i++ {
		j := agentJob{SpaceID: "s1", Folder: fmt.Sprintf("folder-%d/", i), Action: "summarise"}
		err := l.reserve(actionNoticeRules("u1", j)...)
		if i < actionNoticesPerAccount && err != nil {
			t.Fatalf("notice %d refused: %v", i, err)
		}
		if i >= actionNoticesPerAccount && err == nil {
			t.Fatalf("notice %d sent: one account gets at most %d a day", i, actionNoticesPerAccount)
		}
	}
	for _, rule := range append(actionNoticeRules("u1", agentJob{}), transferMailBudget) {
		if rule.key == codeMailBudget.key {
			t.Fatalf("%q spends the sign-in codes' budget", rule.key)
		}
	}
	if l.full(codeMailBudget) {
		t.Fatal("notices used up the sign-in codes' budget")
	}
	// Another account still gets its notices.
	if err := l.reserve(actionNoticeRules("u2", agentJob{SpaceID: "s2", Folder: "a/", Action: "x"})...); err != nil {
		t.Fatalf("another account's notice refused: %v", err)
	}
}
