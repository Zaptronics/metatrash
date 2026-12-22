package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestFailedRuns: a failed run stays on the activity line with a hint until
// its action works again, and a person can try it again or dismiss it
// (0.153.0).
func TestFailedRuns(t *testing.T) {
	w := newRunnerWorld(t)
	ctx := context.Background()
	w.write("hr/.mt.json", tidyConfig)
	w.write("hr/inbound/a.md", "a\n")
	first := w.wait(1)[0].QueuedAt

	a := w.s.agents.Load()
	now := time.Now()
	fail := func(id, file string, after time.Duration) {
		t.Helper()
		if err := w.store.add(ctx, agentJob{ID: id, SpaceID: w.repo.id, Folder: "hr/", Action: "tidy-draft", File: file, Commit: strings.Repeat("1", 40),
			Status: jobFailed, QueuedAt: first.Add(after), StartedAt: first.Add(after), FinishedAt: first.Add(after), Error: "model provider answered 402: insufficient balance"}); err != nil {
			t.Fatal(err)
		}
	}
	fail(strings.Repeat("a", 32), "hr/inbound/a.md", time.Millisecond)
	fail(strings.Repeat("b", 32), "hr/inbound/gone.md", 2*time.Millisecond)

	// They show on the activity line with what to do.
	res, err := w.s.activity(ctx, w.repo, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(fmtItems(res.Items), "failed:"); n != 2 {
		t.Fatalf("activity: %+v", res.Items)
	}
	// Hours later they still show, as the account menu counts them (the
	// line used to drop them after 15 minutes).
	jobs, _ := w.store.recent(ctx, w.repo.id, now.Add(-time.Hour))
	var shown []ActivityItem
	for _, item := range jobActivity(jobs, now.Add(5*time.Hour)) {
		if item.Kind == "agent" && item.State == jobFailed {
			shown = append(shown, item)
		}
	}
	if len(shown) != 2 || shown[0].Job == "" || !strings.Contains(shown[0].Hint, "out of credit") {
		t.Fatalf("failed runs on the activity line: %+v", shown)
	}
	if n, _ := a.failingRuns(ctx, w.repo.id, time.Now()); n != 2 {
		t.Fatalf("failing: %d", n)
	}

	// Only whoever pays may try again.
	if out, err := w.s.actOnFailedRuns(ctx, w.repo, aliceID, failedRunsRequest{Jobs: []string{strings.Repeat("a", 32)}, Do: "retry"}); err != nil || out.Retried != 0 || len(out.Left) != 1 || !strings.Contains(out.Left[0], "only the owner") {
		t.Fatalf("alice retry: %+v %v", out, err)
	}
	// The owner tries both again: the moved file can't run and says so.
	out, err := w.s.actOnFailedRuns(ctx, w.repo, w.repo.owner, failedRunsRequest{Jobs: []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}, Do: "retry"})
	if err != nil || out.Retried != 1 || len(out.Left) != 1 || !strings.Contains(out.Left[0], "moved or deleted") {
		t.Fatalf("retry: %+v %v", out, err)
	}
	again := 0
	for _, j := range w.wait(4) {
		switch {
		case j.Commit == rerunCommit:
			again++
			if j.Status != jobDone || j.File != "hr/inbound/a.md" || j.Contributor != w.repo.owner {
				t.Errorf("tried again: %+v", j)
			}
		case j.ID == strings.Repeat("a", 32) && j.Status != jobRetried, j.ID == strings.Repeat("b", 32) && j.Status != jobFailed:
			t.Errorf("old run: %+v", j)
		}
	}
	if again != 1 {
		t.Fatalf("%d jobs tried again", again)
	}
	// The run worked, so the action is right again: nothing counts.
	if n, _ := a.failingRuns(ctx, w.repo.id, time.Now()); n != 0 {
		t.Fatalf("failing after retry: %d", n)
	}

	// A new failure, dismissed: it stops counting and doesn't show.
	fail(strings.Repeat("c", 32), "hr/inbound/a.md", time.Since(first)+time.Minute)
	if n, _ := a.failingRuns(ctx, w.repo.id, time.Now().Add(time.Hour)); n != 1 {
		t.Fatalf("failing before dismiss: %d", n)
	}
	if out, err := w.s.actOnFailedRuns(ctx, w.repo, aliceID, failedRunsRequest{Jobs: []string{strings.Repeat("c", 32)}, Do: "dismiss"}); err != nil || out.Dismissed != 1 {
		t.Fatalf("dismiss: %+v %v", out, err)
	}
	if n, _ := a.failingRuns(ctx, w.repo.id, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("failing after dismiss: %d", n)
	}
	// Twice: already dealt with.
	if out, _ := w.s.actOnFailedRuns(ctx, w.repo, aliceID, failedRunsRequest{Jobs: []string{strings.Repeat("c", 32)}, Do: "dismiss"}); out.Dismissed != 0 || len(out.Left) != 1 {
		t.Fatalf("dismiss again: %+v", out)
	}
}

// TestSkipsThatNeedAction: a run skipped for the agent's daily cap counts
// and shows with the failures; one skipped for a moved file doesn't (0.154.0).
func TestSkipsThatNeedAction(t *testing.T) {
	now := time.Now()
	jobs := []agentJob{
		{ID: "1", Folder: "a/", Action: "x", File: "a/f.md", Status: jobSkipped, FinishedAt: now.Add(-3 * time.Hour), Error: "skipped: the agent Main used 900 tokens today, its daily cap is 800 (Settings → Services → Agents)"},
		{ID: "2", Folder: "a/", Action: "x", File: "a/g.md", Status: jobSkipped, FinishedAt: now.Add(-3 * time.Hour), Error: "skipped: the file was moved or deleted before the job started"},
	}
	if f := stillFailing(jobs); !f["1"] || f["2"] {
		t.Fatalf("%v", f)
	}
	items := jobActivity(jobs, now)
	if len(items) != 1 || items[0].State != jobFailed || items[0].Job != "1" || !strings.Contains(items[0].Hint, "daily token cap") || strings.Contains(items[0].Message, "skipped:") {
		t.Fatalf("%+v", items)
	}
}

func TestFailureHint(t *testing.T) {
	for err, want := range map[string]string{
		"model provider answered 401: invalid x-api-key":      "new key",
		"model provider answered 529: overloaded":             "busy",
		"stopped: the job reached its limit of 40 tool calls": "too big",
		`the action "x" is no longer in hr/.mt.json`:          "removed or renamed",
		"something odd": "Automation page",
	} {
		if got := failureHint(agentJob{Folder: "hr/", Error: err}); !strings.Contains(got, want) {
			t.Errorf("%s: %s", err, got)
		}
	}
}

func fmtItems(items []ActivityItem) string {
	var b strings.Builder
	for _, i := range items {
		b.WriteString(i.Message + "\n")
	}
	return b.String()
}

// TestFailedRunEmail: a failed run emails whoever pays with the error, the
// hint and a link to the list (0.154.0).
func TestFailedRunEmail(t *testing.T) {
	w := newRunnerWorld(t)
	var mu sync.Mutex
	var sent []agentJob
	w.runner.failedMail = func(_ context.Context, _ *repository, j agentJob, paidBy string) {
		mu.Lock()
		defer mu.Unlock()
		if j.Status == jobFailed && paidBy == "" {
			sent = append(sent, j)
		}
	}
	w.model.mu.Lock()
	w.model.turns = append(w.model.turns, func(agentRequest) (agentResponse, error) {
		return agentResponse{}, &providerError{status: 402, message: "insufficient balance"}
	})
	w.model.mu.Unlock()
	w.write("hr/.mt.json", tidyConfig)
	w.write("hr/inbound/a.md", "a\n")
	w.wait(1)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("emails: %+v", sent)
	}
	body := failedRunMail("https://collumii.com", "dave/space", sent[0])
	for _, want := range []string{`"tidy-draft"`, "hr/inbound/a.md", "402", "out of credit", "https://collumii.com/spaces/dave/space/#failed-runs"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in:\n%s", want, body)
		}
	}
}
