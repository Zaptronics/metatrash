package service

import (
	"context"
	"log"
	"net/url"
	"time"
)

// An email to a space's owner when its own storage limit refuses someone
// else's change (0.155.0, Dave 2026-12-23). A member, contributor, agent or
// synced folder that hits the limit is told why, but only the owner can raise
// it, and the owner may never see that message: mtsync only logged it. Now
// the owner gets one email a day per space, naming the limit and where to
// change it. The owner's own refusals show where they made the change.

func spaceFullRules(ownerID, spaceID string) []allowance {
	return []allowance{
		{"space-full:" + spaceID, 1, 86400},
		{"action-notice:user:" + ownerID, actionNoticesPerAccount, 86400},
		actionNoticeBudget,
	}
}

// spaceFullMail is the email's text: limit and used are sizes for people;
// the link opens the space's settings in the site app.
func spaceFullMail(origin, spaceID, space, limit, used string) string {
	link := origin + "/spaces/#settings/spaces/" + url.PathEscape(spaceID)
	return "Your space " + mailText(space) + " is limited to " + limit + " and holds " + used + ", so a change someone made to it was refused: " +
		"a synced folder, a member, a form or an agent could not add a file.\n\n" +
		"To make room, raise or remove the limit in the space's settings (General): " + link + "\n" +
		"Deleting files frees nothing, as every version is kept.\n\n" +
		"You get this email at most once a day for each space, while changes keep being refused.\n"
}

// mailSpaceFull emails r's owner that its limit refused a change by actor
// (see the top). It returns at once: checkWrite holds the quota lock.
func (s *Service) mailSpaceFull(ctx context.Context, r *repository, actor string) {
	owner := s.repositoryOwner(r)
	accounts := s.accounts
	if owner == "" || actor == owner || accounts == nil || accounts.sendNotice == nil || s.ownedDB == nil {
		return
	}
	if s.rates.reserve(spaceFullRules(owner, r.id)...) != nil {
		return
	}
	limit, used := sizeText(r.storageLimit.Load()), sizeText(r.usage.snapshot().Total())
	ctx = context.WithoutCancel(ctx)
	go func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var email, username, slug string
		if err := s.ownedDB.db.QueryRowContext(lookup, "SELECT u.email, COALESCE(u.username, ''), s.slug FROM metatrash_spaces s JOIN metatrash_users u ON u.user_id = s.owner_user_id WHERE s.space_id = ?", r.id).Scan(&email, &username, &slug); err != nil || email == "" {
			return
		}
		body := spaceFullMail(accounts.config.Origin, r.id, username+"/"+slug, limit, used)
		if err := accounts.sendNotice(ctx, email, "A Collumii space is at its storage limit", body); err != nil {
			// SMTP responses may contain addresses; never log them.
			log.Print("space limit: owner email not sent")
		}
	}()
}
