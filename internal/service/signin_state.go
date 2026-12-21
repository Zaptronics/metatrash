package service

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Sign-in state that outlives a restart (glossed-over review items 13 and
// 15). Before, the accounts secret was new at every start, so a deploy
// threw away everything signed with it: emailed codes waiting to be typed,
// the attempt counts keyed by it, and app connections half way through
// (Claude or ChatGPT asking to connect got "This request expired" and had to
// start again).
//
// Now the secret is kept in the data folder (account-secret, readable by the
// service alone), and a clean stop writes what is waiting in memory to
// signin-state.json: emailed codes and their attempt counts, spent
// proof-of-work and passkey challenges, and the app connections in progress
// (pending requests, their answers and unused authorization codes). The next
// start reads the file and deletes it, so nothing in it can be used twice.
// After a crash there is no file: everything waiting is lost as before, and
// challenges issued before the start are refused (replayFloor), since the
// record of which were spent is gone.

const (
	accountSecretFile = "account-secret"
	signInStateFile   = "signin-state.json"
	signInStateMax    = 16 << 20
)

// loadAccountSecret reads the accounts secret, creating it on first start.
func loadAccountSecret(dataDir string) ([]byte, error) {
	path := filepath.Join(dataDir, accountSecretFile)
	secret, err := os.ReadFile(path)
	if err == nil {
		if len(secret) != 32 {
			return nil, fmt.Errorf("%s is damaged: remove it and restart (everyone waiting for a code asks again)", path)
		}
		return secret, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	secret = make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(path, secret); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}
	return secret, nil
}

// writeFileAtomic replaces path with data, readable by the service alone.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0600)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return err
}

type waitingState struct {
	Version    int                       `json:"version"`
	Saved      int64                     `json:"saved"`
	Challenges map[string]loginChallenge `json:"challenges,omitempty"`
	Spent      map[string]time.Time      `json:"spent,omitempty"`
	Pending    map[string]*oauthPending  `json:"pending,omitempty"`
	Answered   map[string]oauthAnswered  `json:"answered,omitempty"`
	Codes      map[string]*oauthCode     `json:"codes,omitempty"`
}

// beforeReplayFloor reports whether a challenge issued at issued (Unix
// seconds) predates a start that lost the record of spent challenges.
func (a *accounts) beforeReplayFloor(issued int64) bool {
	return a.replayFloor != 0 && issued < a.replayFloor
}

// restoreSignInState reads signin-state.json into a (and keeps its app
// connections for the OAuth server, which starts later), then deletes it.
func (s *Service) restoreSignInState(a *accounts, now time.Time) {
	path := filepath.Join(s.dataDir, signInStateFile)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		a.replayFloor = now.Unix()
		return
	}
	// Whatever happens next, the file is used at most once.
	if rerr := os.Remove(path); rerr != nil && err == nil {
		log.Printf("signin-state not removed; starting without it: %v", rerr)
		a.replayFloor = now.Unix()
		return
	}
	var st waitingState
	if err == nil && len(data) > signInStateMax {
		err = os.ErrInvalid
	}
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil || st.Version != 1 {
		log.Printf("signin-state unreadable; starting without it")
		a.replayFloor = now.Unix()
		return
	}
	a.mu.Lock()
	for k, c := range st.Challenges {
		if now.Before(c.Expires) && len(a.challenges) < 2048 {
			a.challenges[k] = c
		}
	}
	if a.powUsed == nil {
		a.powUsed = map[string]time.Time{}
	}
	for k, until := range st.Spent {
		if now.Before(until) && len(a.powUsed) < 16384 {
			a.powUsed[k] = until
		}
	}
	a.mu.Unlock()
	s.restoredOAuth = &st
	log.Printf("signin-state restored codes=%d spent=%d connecting=%d", len(st.Challenges), len(st.Spent), len(st.Pending))
}

// restoreOAuth gives the OAuth server the app connections a clean stop left.
func (o *oauthServer) restore(st *waitingState) {
	if st == nil {
		return
	}
	now := o.now()
	o.mu.Lock()
	defer o.mu.Unlock()
	for k, p := range st.Pending {
		if p != nil && now.Before(p.Expires) && len(o.pending) < maxPendingAuthorizations {
			o.pending[k] = p
		}
	}
	for k, a := range st.Answered {
		if now.Before(a.Expires) {
			o.answered[k] = a
		}
	}
	for k, c := range st.Codes {
		if c != nil && now.Before(c.Expires) {
			o.codes[k] = c
		}
	}
}

// saveSignInState writes what is waiting in memory, at a clean stop, after
// the web server has finished its requests.
func (s *Service) saveSignInState(now time.Time) {
	a := s.accounts
	if a == nil || s.dataDir == "" {
		return
	}
	st := waitingState{Version: 1, Saved: now.Unix(), Challenges: map[string]loginChallenge{}, Spent: map[string]time.Time{}}
	a.mu.Lock()
	for k, c := range a.challenges {
		if now.Before(c.Expires) {
			st.Challenges[k] = c
		}
	}
	for k, until := range a.powUsed {
		if now.Before(until) {
			st.Spent[k] = until
		}
	}
	a.mu.Unlock()
	if o := s.oauthServer; o != nil {
		st.Pending, st.Answered, st.Codes = map[string]*oauthPending{}, map[string]oauthAnswered{}, map[string]*oauthCode{}
		o.mu.Lock()
		for k, p := range o.pending {
			if now.Before(p.Expires) {
				copied := *p
				st.Pending[k] = &copied
			}
		}
		for k, v := range o.answered {
			if now.Before(v.Expires) {
				st.Answered[k] = v
			}
		}
		for k, c := range o.codes {
			if now.Before(c.Expires) {
				copied := *c
				st.Codes[k] = &copied
			}
		}
		o.mu.Unlock()
	}
	data, err := json.Marshal(st)
	if err == nil {
		err = writeFileAtomic(filepath.Join(s.dataDir, signInStateFile), data)
	}
	if err != nil {
		log.Printf("signin-state not saved: %v", err)
	}
}
