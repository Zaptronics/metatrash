package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
)

// Getting started (0.149.0): a new account has no username, and without one
// it has no space of its own. The site app's getting-started wizard asks for
// one, starting from a suggestion made from the email address, and checks
// each name as it is typed:
//
//	GET  /api/v1/site/account/username        {"username"} or {"suggestion"}
//	POST /api/v1/site/account/username/check  {"username"} -> {"available", "message"?, "suggestions"?}
//
// A name that can't be chosen comes back with up to three free names close
// to it (the typed name tidied, then numbered), so the wizard can offer them.

// usernameBase is the part of an email address before the @ as a username:
// lowercase letters and numbers, single hyphens for anything else, at most
// 28 characters so a "-N" still fits.
func usernameBase(email string) string {
	local, _, _ := strings.Cut(strings.ToLower(email), "@")
	local, _, _ = strings.Cut(local, "+")
	var b strings.Builder
	hyphen := false
	for _, c := range local {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(c)
			continue
		}
		hyphen = true
	}
	base := b.String()
	if len(base) > 28 {
		base = strings.TrimRight(base[:28], "-")
	}
	return base
}

// usernameCheck says whether name may be chosen now: "" when it may, else
// why not, in words for the person.
func (s *Service) usernameCheck(ctx context.Context, name string) (string, error) {
	normal, err := normalizeUsername(name)
	if err != nil {
		var p *Error
		if errors.As(err, &p) {
			return p.Message, nil
		}
		return "", err
	}
	if a := s.publicAddressName(); a != "" && normal == a {
		return "That username is reserved. Please choose another.", nil
	}
	if why := s.protectedUsername(normal); why != "" {
		return why, nil
	}
	taken, err := s.accounts.store.UsernameTaken(ctx, normal)
	if err != nil {
		return "", err
	}
	if taken {
		return "That username is already taken. Please choose another.", nil
	}
	return "", nil
}

// maxUsernameAlternatives is how many free names a refused one comes back with.
const maxUsernameAlternatives = 3

// usernameAlternatives lists up to maxUsernameAlternatives free usernames
// close to typed: the typed name tidied into a valid one, then numbered with
// -2 to -9, then four random digits; when typed has nothing usable, names
// made from the account's email address.
func (s *Service) usernameAlternatives(ctx context.Context, typed, email string) ([]string, error) {
	base := usernameBase(typed)
	if len(base) < 3 || s.protectedUsername(base) != "" {
		// Numbering a protected name only makes more protected names.
		base = usernameBase(email)
	}
	if len(base) < 3 {
		base = strings.TrimSuffix("user-"+base, "-")
	}
	candidates, err := usernameCandidates(base)
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(typed)): true}
	for _, name := range candidates {
		if seen[name] {
			continue
		}
		seen[name] = true
		why, err := s.usernameCheck(ctx, name)
		if err != nil {
			return nil, err
		}
		if why == "" {
			out = append(out, name)
			if len(out) == maxUsernameAlternatives {
				break
			}
		}
	}
	return out, nil
}

// usernameCandidates is base, base-2 to base-9, then base with three
// different random four-digit numbers.
func usernameCandidates(base string) ([]string, error) {
	candidates := []string{base}
	for n := 2; n <= 9; n++ {
		candidates = append(candidates, fmt.Sprintf("%s-%d", base, n))
	}
	for range 3 {
		n, err := rand.Int(rand.Reader, big.NewInt(9000))
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, fmt.Sprintf("%s-%d", base, 1000+n.Int64()))
	}
	return candidates, nil
}

// suggestUsername is a free username made from email: its name part, then
// with -2 to -9, then with four random digits. "" when none is free.
func (s *Service) suggestUsername(ctx context.Context, email string) (string, error) {
	base := usernameBase(email)
	if len(base) < 3 {
		base = strings.TrimSuffix("user-"+base, "-")
	}
	candidates, err := usernameCandidates(base)
	if err != nil {
		return "", err
	}
	for _, name := range candidates {
		why, err := s.usernameCheck(ctx, name)
		if err != nil {
			return "", err
		}
		if why == "" {
			return name, nil
		}
	}
	return "", nil
}

// Username lookups are rate limited (0.149.0): each one asks the database
// about up to a dozen names, and the answers say which names are taken. An
// account may make usernameLookupsPerUser in usernameLookupWindow seconds
// (plenty for typing one name with a pause per keystroke), and one address
// usernameLookupsPerIP, so many new accounts can't share the work.
const (
	usernameLookupsPerUser = 30
	usernameLookupsPerIP   = 100
	usernameLookupWindow   = 600
)

// takeUsernameLookup counts one lookup for user and client; false, with the
// refusal sent, when either has used up its allowance.
func (h *httpAdapter) takeUsernameLookup(w http.ResponseWriter, user userAccount, client, route string) bool {
	err := h.service.rates.take(
		allowance{"username-check:user:" + user.ID, usernameLookupsPerUser, usernameLookupWindow},
		allowance{"username-check:ip:" + client, usernameLookupsPerIP, usernameLookupWindow},
	)
	if err != nil {
		sendSiteAccountError(w, err, route)
		return false
	}
	return true
}
