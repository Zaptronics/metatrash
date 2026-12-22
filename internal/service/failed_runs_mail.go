package service

import (
	"context"
	"log"
	"net/url"
	"strings"
)

// An email when a folder action fails (0.154.0, Dave 2026-12-22). Failed
// runs only showed to someone who opened the site; an agent out of credit
// could fail for days unseen. Now whoever pays for the action, the space's
// owner unless a member or contributor paid, gets one email a day per
// action, with the error, what to do, and a link to the list of failed runs
// (#failed-runs). Skips a payer was already emailed about (mailNotice) are
// left out. Best effort, from the action notices' own budget.

func failedRunRules(userID string, j agentJob) []allowance {
	return []allowance{
		{"action-failed:" + userID + ":" + j.SpaceID + ":" + j.Folder + j.Action, 1, 86400},
		{"action-notice:user:" + userID, actionNoticesPerAccount, 86400},
		actionNoticeBudget,
	}
}

// failedRunMail is the email's text.
func failedRunMail(origin, space string, j agentJob) string {
	where := j.File
	if where == "" {
		where = j.Folder
	}
	link := origin + "/spaces/"
	if space != "" && !strings.ContainsAny(space, " \r\n") {
		link += (&url.URL{Path: space}).EscapedPath() + "/"
	}
	link += "#failed-runs"
	return "The folder action \"" + mailText(j.Action) + "\" in " + mailText(space) + " failed on " + mailText(where) + ":\n\n" +
		mailText(strings.TrimPrefix(j.Error, "skipped: ")) + "\n\n" +
		"What to do: " + failureHint(j) + "\n\n" +
		"See the failed runs, try them again or dismiss them: " + link + "\n\n" +
		"You get this email at most once a day for each action, while it keeps failing.\n"
}

// mailFailedRun emails the payer of a failed run (see the top). paidBy is
// the job outcome's: set when someone other than the owner paid.
func (a *agentRunner) mailFailedRun(ctx context.Context, r *repository, j agentJob, paidBy string) {
	if j.Status != jobFailed && !(j.Status == jobSkipped && skipNeedsAction(j.Error)) {
		return
	}
	accounts := a.s.accounts
	if accounts == nil || accounts.sendNotice == nil || r == nil {
		return
	}
	userID := a.s.repositoryOwner(r)
	if paidBy != "" {
		if j.Status == jobSkipped || j.Contributor == "" {
			return // mailNotice told them, or nobody clear paid
		}
		userID = j.Contributor
	}
	_, email := a.owner(ctx, userID)
	if email == "" || a.s.rates.reserve(failedRunRules(userID, j)...) != nil {
		return
	}
	body := failedRunMail(a.origin, a.spaceAddress(ctx, j.SpaceID), j)
	go func() {
		if err := accounts.sendNotice(context.WithoutCancel(ctx), email, "A Collumii folder action failed", body); err != nil {
			// SMTP responses may contain addresses; never log them.
			log.Print("agent runner: failed-run email not sent")
		}
	}()
}
