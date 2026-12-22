package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

// Failed folder action runs a person can deal with (0.153.0, Dave
// 2026-12-22). The account menu counts the runs that still fail
// (failingRuns); the activity line in Files lists each with its error, a
// hint on what to do (failureHint), and two buttons, through the site API:
//
//	POST /api/v1/site/spaces/{owner}/{slug}/failed-runs  {"jobs": ["<id>", ...], "do": "retry"|"dismiss"}
//
// Dismiss marks the runs dismissed: they stop counting, and nothing runs.
// Retry queues the same file for the same action again, as a re-run does
// (rerunCommit), and marks the old run retried so it isn't counted twice;
// the new job's outcome is what counts. Only a person signed in on the
// website, with the right to change folder settings; retry, like a re-run,
// only by whoever pays for the action (actionPayer).

const maxFailedRunsAtOnce = 50

type failedRunsRequest struct {
	Jobs []string `json:"jobs"`
	Do   string   `json:"do"`
}

// FailedRunsResult says how many runs were tried again or dismissed, and
// why any were left as they were.
type FailedRunsResult struct {
	Retried   int      `json:"retried"`
	Dismissed int      `json:"dismissed"`
	Left      []string `json:"left,omitempty"`
}

func (h *httpAdapter) serveFailedRuns(w http.ResponseWriter, r *http.Request, repo *repository) {
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		sendError(w, problem(415, "invalid_request", "Use application/json."))
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil {
		sendError(w, invalid("Could not read body."))
		return
	}
	var in failedRunsRequest
	if err := strictJSON(b, &in); err != nil || in.Do != "retry" && in.Do != "dismiss" || len(in.Jobs) == 0 || len(in.Jobs) > maxFailedRunsAtOnce {
		sendError(w, invalid(fmt.Sprintf(`Send {"jobs": [up to %d job IDs], "do": "retry" or "dismiss"}.`, maxFailedRunsAtOnce)))
		return
	}
	identity, _ := r.Context().Value(mcpIdentityKey{}).(mcpIdentity)
	author, ok := authorOf(r.Context())
	if !siteRequest(r.Context()) || identity.oauth == nil || identity.oauth.UserID == "" || !ok || author.Kind != "person" {
		sendError(w, problem(403, "forbidden", "Only a person signed in on the website can try a failed run again or dismiss it."))
		return
	}
	value, err := h.service.actOnFailedRuns(r.Context(), repo, identity.oauth.UserID, in)
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sendJSON(w, 200, value)
}

func (s *Service) actOnFailedRuns(ctx context.Context, r *repository, actorID string, in failedRunsRequest) (*FailedRunsResult, error) {
	a := s.agents.Load()
	if a == nil || a.store == nil || r == nil || r.id == "" || s.ownedRepository(r.id) != r {
		return nil, problem(503, "unavailable", "Folder actions aren't available here.")
	}
	now := a.clock()
	recent, err := a.store.recent(ctx, r.id, now.Add(-failingRunsWindow))
	if err != nil {
		return nil, err
	}
	failing := stillFailing(recent)
	byID := map[string]agentJob{}
	for _, j := range recent {
		byID[j.ID] = j
	}
	out := &FailedRunsResult{}
	var picked []agentJob
	seen := map[string]bool{}
	for _, id := range in.Jobs {
		if seen[id] {
			continue
		}
		seen[id] = true
		j, ok := byID[id]
		if !ok || !failing[id] {
			// Another space's, too old, already dealt with, or put right
			// by a later run: say so rather than guess.
			out.Left = append(out.Left, "A run was already dealt with, or worked since. The list is up to date now.")
			continue
		}
		picked = append(picked, j)
	}
	if in.Do == "dismiss" {
		for _, j := range picked {
			j.Status = jobDismissed
			if err := a.store.finish(ctx, j); err != nil {
				return out, err
			}
			out.Dismissed++
		}
		return out, nil
	}

	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return nil, err
	}
	// Files that already wait to run for the same action: no second job.
	waiting := map[string]bool{}
	for _, j := range recent {
		if j.Status == jobQueued || j.Status == jobRunning {
			waiting[j.Folder+"\x00"+j.Action+"\x00"+j.File] = true
		}
	}
	type payerKey struct{ folder, action string }
	payers := map[payerKey]string{}
	var queue, olds []agentJob
	for _, j := range picked {
		if j.File == "" {
			out.Left = append(out.Left, fmt.Sprintf("%q runs on a schedule: it tries again at its next time. Dismiss this once you've put it right.", j.Action))
			continue
		}
		if _, ok := files[j.File]; !ok {
			out.Left = append(out.Left, fmt.Sprintf("%s was moved or deleted, so there is nothing to run again. Dismiss this.", j.File))
			continue
		}
		key := payerKey{j.Folder, j.Action}
		contributor, ok := payers[key]
		if !ok {
			action, c, _, _, err := s.actionPayer(ctx, r, a, actorID, j.Folder, j.Action, "try it again")
			if err != nil {
				var p *Error
				if errors.As(err, &p) {
					out.Left = append(out.Left, p.Message)
					payers[key] = ""
					continue
				}
				return out, err
			}
			if !action.matches(j.File[len(j.Folder):]) {
				out.Left = append(out.Left, fmt.Sprintf("%q no longer covers %s, so it won't run on it. Dismiss this.", j.Action, j.File))
				continue
			}
			contributor, payers[key] = c, c
		}
		if contributor == "" {
			continue
		}
		if waiting[j.Folder+"\x00"+j.Action+"\x00"+j.File] {
			// Already on its way: the old run needn't count.
			j.Status = jobRetried
			if err := a.store.finish(ctx, j); err != nil {
				return out, err
			}
			out.Retried++
			continue
		}
		id, err := randomHex(16)
		if err != nil {
			return out, err
		}
		queue = append(queue, agentJob{ID: id, SpaceID: r.id, Folder: j.Folder, Action: j.Action, File: j.File, Commit: rerunCommit, Status: jobQueued, QueuedAt: now, Contributor: contributor})
		olds = append(olds, j)
		waiting[j.Folder+"\x00"+j.Action+"\x00"+j.File] = true
	}
	if len(queue) == 0 {
		return out, nil
	}
	if err := s.rates.take(allowance{"rerun:space:" + r.id, rerunsPerSpaceHour, 3600}); err != nil {
		return out, problem(429, "rate_limited", fmt.Sprintf("Actions in this space were run again %d times in the last hour, the most allowed. Try again later.", rerunsPerSpaceHour))
	}
	for i, q := range queue {
		old := olds[i]
		if err := a.store.add(ctx, q); err != nil {
			if out.Retried > 0 {
				a.poke()
			}
			return out, err
		}
		old.Status = jobRetried
		if err := a.store.finish(ctx, old); err != nil {
			a.poke()
			return out, err
		}
		out.Retried++
	}
	a.poke()
	return out, nil
}

// failureHint says what a person can do about a failed run, from its error
// (agent_runner.go, agent_provider.go). Plain words, a place to go, and
// whether Try Again is worth it.
func failureHint(j agentJob) string {
	e := strings.ToLower(j.Error)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(e, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("tokens today, its daily cap"):
		return "The agent used its daily token cap. Raise the cap in Settings → Services → Agents and Try Again, or Try Again tomorrow."
	case has("already ran"):
		return "The folder ran as many jobs as it may in an hour. Try Again in an hour."
	case has("has no agent for this action", "no longer runs"):
		return "There's no agent that can run this action. Add or choose one in Settings → Services → Agents, then Try Again."
	case has("credit", "balance", "insufficient", "quota", "billing", "payment") || has("answered 402"):
		return "The agent's account with its provider looks out of credit. Top it up with the provider (or pick another agent in Settings → Services → Agents), then Try Again."
	case has("answered 401", "answered 403", "api key", "api_key", "unauthorized", "authentication"):
		return "The provider refused the agent's key. Give the agent a new key in Settings → Services → Agents, then Try Again."
	case has("answered 404") && has("model"):
		return "The provider doesn't know the action's model. Pick another model on the folder's Automation page, then Try Again."
	case has("answered 429", "rate limit", "overloaded", "answered 5", "unreachable"):
		return "The provider was busy or unreachable. Try Again in a few minutes."
	case has("is no longer in", "space no longer exists"):
		return "The action was removed or renamed since. Dismiss this."
	case has("which is not in the folder"):
		return "The action's instructions name a file that isn't in the folder. Fix the action on the folder's Automation page, then Try Again."
	case has("refused the task"):
		return "The model declined the task. Reword the action's instructions on the folder's Automation page, then Try Again."
	case has("limit of", "input tokens", "ran longer than"):
		return "The job was too big for one run. Narrow the action's instructions or split the file, then Try Again."
	case has("shut down while"):
		return "The server restarted while it ran. Try Again."
	case has("account database is not available"):
		return "The server couldn't reach its database. Try Again later; if it keeps failing, the server's administrator needs to look."
	}
	return "Try Again. If it keeps failing, check the action on the folder's Automation page and its notes in " + j.Folder + runnerLogName + "."
}
