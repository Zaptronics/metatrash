package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"metatrash.com/metatrash/extension"
)

// Solo spaces (0.108.0). A solo space belongs to its owner alone, for good:
// nobody can be invited to it, it can't be made readable on the web, offered
// or moved to another account, or deleted by its owner. The owner's own apps,
// agents, folder actions and Metatrash Sync work in it as in any space. It
// doesn't count against the owner's space allowance.
//
// Only extension code makes one (extension.SoloSpaces, the module's Host), at
// most one per account, at <username>/private (private-2 and so on when that
// address is taken). Collumii makes every account's Private space this way.
//
// The mark is the column metatrash_spaces.solo (0 or 1), added by
// deploy/account-solo-spaces.sql, an additive change any earlier executable
// ignores. Without it the server works as before and no solo space can be
// made.

const (
	soloSlug     = "private"
	maxSoloSlugs = 20
)

// soloAddress reports whether slug is one of the addresses solo spaces use:
// private, or private-N. Only reserveSoloSpace gives them out (0.116.0), so
// an ordinary space can never take the address someone's Private space
// would need; spaces made there before keep it.
func soloAddress(slug string) bool {
	if slug == soloSlug {
		return true
	}
	n, ok := strings.CutPrefix(slug, soloSlug+"-")
	if !ok || n == "" {
		return false
	}
	for _, c := range n {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// refuseSoloAddress is the answer when an ordinary create, rename or move
// would put a space at a solo address.
func refuseSoloAddress(slug string) error {
	if !soloAddress(slug) {
		return nil
	}
	return problem(409, "reserved", "The address “"+slug+"” is kept for each person's own Private space. Choose a different name.")
}

// soloSpacesReady reports whether the account database has the solo column.
// Asked once; a failed look counts as no.
func (db *accountDatabase) soloSpacesReady(ctx context.Context) bool {
	if db == nil {
		return false
	}
	db.soloOnce.Do(func() {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var n int
		err := db.db.QueryRowContext(lookup, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'metatrash_spaces' AND column_name = 'solo'").Scan(&n)
		db.solo = err == nil && n == 1
		if !db.solo {
			log.Printf("spaces: solo spaces are off until deploy/account-solo-spaces.sql is applied")
		}
	})
	return db.solo
}

// soloSpaceIDs lists the IDs of ownerID's solo spaces (live or not): at most
// one is live.
func (db *accountDatabase) soloSpaceIDs(ctx context.Context, ownerID string) (map[string]bool, error) {
	ids := map[string]bool{}
	if !db.soloSpacesReady(ctx) {
		return ids, nil
	}
	rows, err := db.db.QueryContext(ctx, "SELECT space_id FROM metatrash_spaces WHERE owner_user_id = ? AND solo = 1 LIMIT 100", ownerID)
	if err != nil {
		return nil, fmt.Errorf("cannot list solo spaces")
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("cannot list solo spaces")
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// isSoloSpace reports whether spaceID is a solo space.
func (db *accountDatabase) isSoloSpace(ctx context.Context, spaceID string) (bool, error) {
	if db == nil || !db.soloSpacesReady(ctx) {
		return false, nil
	}
	var solo int
	err := db.db.QueryRowContext(ctx, "SELECT solo FROM metatrash_spaces WHERE space_id = ?", spaceID).Scan(&solo)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot read the space")
	}
	return solo == 1, nil
}

// refuseSolo answers what may not be done to a solo space. An unreadable
// mark refuses too.
func (db *accountDatabase) refuseSolo(ctx context.Context, spaceID, what string) error {
	solo, err := db.isSoloSpace(ctx, spaceID)
	if err != nil {
		return problem(503, "unavailable", "The space is temporarily unavailable.")
	}
	if solo {
		return problem(409, "solo_space", "This space is only ever yours, so it can't be "+what+". To share something from it, copy it into another space.")
	}
	return nil
}

// EnsureSoloSpace is extension.SoloSpaces: userID's solo space, made now
// (named name) if it has none. It needs the account's username, which is
// part of the address.
func (s *Service) EnsureSoloSpace(ctx context.Context, userID, name string) (extension.SoloSpace, error) {
	db := s.ownedDB
	if db == nil || !idPattern.MatchString(userID) {
		return extension.SoloSpace{}, fmt.Errorf("owned spaces unavailable")
	}
	if !db.soloSpacesReady(ctx) {
		return extension.SoloSpace{}, extension.ErrSoloUnavailable
	}
	name, _, err := normalizeSpaceName(name, soloSlug)
	if err != nil {
		return extension.SoloSpace{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	space, username, err := db.reserveSoloSpace(ctx, userID, name)
	if err != nil {
		return extension.SoloSpace{}, err
	}
	if space.State != "ready" || s.ownedRepository(space.ID) == nil {
		if err := s.prepareOwnedSpace(ctx, space); err != nil {
			return extension.SoloSpace{}, fmt.Errorf("solo space preparation incomplete: %w", err)
		}
	}
	return extension.SoloSpace{ID: space.ID, Space: username + "/" + space.Slug, Name: space.Name}, nil
}

// reserveSoloSpace finds userID's live solo space, or reserves a new one, with
// the owner's row locked so two callers can't both make one.
func (db *accountDatabase) reserveSoloSpace(ctx context.Context, userID, name string) (ownedSpace, string, error) {
	tx, err := db.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return ownedSpace{}, "", fmt.Errorf("space database unavailable")
	}
	defer tx.Rollback()
	owner, err := scanAccount(tx.QueryRowContext(ctx, "SELECT user_id, email, created_at, max_private_spaces, username FROM metatrash_users WHERE user_id = ? FOR UPDATE", userID), true)
	if err == sql.ErrNoRows {
		return ownedSpace{}, "", missing()
	}
	if err != nil {
		return ownedSpace{}, "", fmt.Errorf("space owner unavailable")
	}
	if owner.Username == "" {
		return ownedSpace{}, "", extension.ErrSoloNeedsUsername
	}
	existing, err := scanOwnedSpace(tx.QueryRowContext(ctx, "SELECT "+ownedSpaceColumns+" FROM metatrash_spaces WHERE owner_user_id = ? AND solo = 1 AND provisioning_state IN ('provisioning', 'ready') ORDER BY created_at LIMIT 1", userID))
	if err == nil {
		return existing, owner.Username, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return ownedSpace{}, "", fmt.Errorf("cannot read solo space")
	}
	// The first free address: private, private-2, ... Deleted spaces and
	// moved-away aliases keep theirs.
	slug := ""
	for n := 1; n <= maxSoloSlugs && slug == ""; n++ {
		candidate := soloSlug
		if n > 1 {
			candidate += "-" + strconv.Itoa(n)
		}
		var taken int
		if err := tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM metatrash_spaces WHERE owner_user_id = ? AND slug = ?) + (SELECT COUNT(*) FROM metatrash_space_aliases WHERE owner_user_id = ? AND slug = ?)", userID, candidate, userID, candidate).Scan(&taken); err != nil {
			return ownedSpace{}, "", fmt.Errorf("cannot check the solo space's address")
		}
		if taken == 0 {
			slug = candidate
		}
	}
	if slug == "" {
		return ownedSpace{}, "", problem(409, "conflict", "No free address for the space.")
	}
	id, err := randomHex(16)
	if err != nil {
		return ownedSpace{}, "", err
	}
	space := ownedSpace{ID: id, OwnerID: userID, Name: name, Slug: slug, State: "provisioning", Visibility: spacePrivate, CreatedAt: time.Now().UTC()}
	if _, err := tx.ExecContext(ctx, "INSERT INTO metatrash_spaces ("+ownedSpaceColumns+", solo) VALUES (?, ?, ?, ?, ?, ?, 'private', 1)", space.ID, space.OwnerID, space.Name, space.Slug, space.State, space.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		return ownedSpace{}, "", fmt.Errorf("cannot reserve solo space")
	}
	if err := tx.Commit(); err != nil {
		return ownedSpace{}, "", fmt.Errorf("cannot confirm solo space")
	}
	return space, owner.Username, nil
}

// soloRefusal says whether err is refuseSolo's answer, for tests and callers
// that want to tell it apart.
func soloRefusal(err error) bool {
	var p *Error
	return errors.As(err, &p) && p.Code == "solo_space"
}
