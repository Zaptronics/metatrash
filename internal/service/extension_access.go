package service

import (
	"context"

	"metatrash.com/metatrash/extension"
)

// SpaceAccessFor is extension.SpaceAccess (0.108.0): the site API's own
// access check, for an account by ID.
func (h extensionHost) SpaceAccessFor(ctx context.Context, userID, space string) (extension.SpaceGrant, error) {
	if h.s.ownedDB == nil || !idPattern.MatchString(userID) {
		return extension.SpaceGrant{}, problem(404, "not_found", "Space not found.")
	}
	user, found, err := h.s.accounts.store.ByID(ctx, userID)
	if err != nil {
		return extension.SpaceGrant{}, problem(503, "unavailable", "The account is temporarily unavailable.")
	}
	if !found {
		return extension.SpaceGrant{}, problem(404, "not_found", "Space not found.")
	}
	var access string
	repo, name, err := h.s.siteSpaceLevel(ctx, user, true, space, "extension", false, &access)
	if err != nil {
		return extension.SpaceGrant{}, err
	}
	if !repo.owned {
		// A configured space (the public one) belongs to no account.
		return extension.SpaceGrant{}, problem(404, "not_found", "Space not found.")
	}
	return extension.SpaceGrant{ID: repo.id, Space: name, OwnerID: h.s.repositoryOwner(repo), Access: access}, nil
}
