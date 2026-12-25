package main

import (
	"sort"
	"time"
)

// Refused uploads (mtsync 0.155.0). A local file the space won't take (the
// space at its storage limit, a file too large, a name it refuses) used to be
// named once in the log and then forgotten, while list and the desktop app
// still said the folder was in sync. It is now kept in state.json
// (notUploaded), shown by mtsync list, list -json and status, and tried again
// every retryRefused, at mtsync sync, or as soon as the file changes.

// notUploadedFile is a local file the space refused: the local version
// (blob, "" for a refused delete), the server's code and reason, when it was
// first refused and last tried.
type notUploadedFile struct {
	Blob   string    `json:"blob"`
	Code   string    `json:"code,omitempty"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
	Tried  time.Time `json:"tried"`
}

// retryRefused is how long a refused file waits before mtsync offers it to
// the space again (room may have been made, a limit raised).
const retryRefused = 15 * time.Minute

// keepLocal records that path stays local because the space refused it (or
// can't hold it): logged once per version, listed until it uploads, changes
// or goes.
func (p *pass) keepLocal(path, blob, code, reason string) {
	if p.st.NotUploaded == nil {
		p.st.NotUploaded = map[string]notUploadedFile{}
	}
	now := p.now().UTC()
	n, ok := p.st.NotUploaded[path]
	if !ok || n.Blob != blob || n.Code != code || n.Reason != reason {
		if !ok || n.Blob != blob {
			n = notUploadedFile{Since: now}
		}
		if p.moveFrom != "" {
			p.logf("moving %s to %s was refused by the space: %s. mtsync tries it again every %d minutes and at mtsync sync", p.moveFrom, path, reason, int(retryRefused/time.Minute))
		} else {
			p.logf("%s was not uploaded: %s. It stays on this computer; mtsync tries it again every %d minutes and at mtsync sync", path, reason, int(retryRefused/time.Minute))
		}
	}
	n.Blob, n.Code, n.Reason, n.Tried = blob, code, reason, now
	p.st.NotUploaded[path] = n
	p.warned[path] = blob
	p.changed = true
}

// clearNotUploaded forgets path once the space has agreed a version of it.
func (p *pass) clearNotUploaded(path string) {
	if _, ok := p.st.NotUploaded[path]; ok {
		delete(p.st.NotUploaded, path)
		p.changed = true
	}
}

// pruneNotUploaded forgets refused files whose local version is gone or has
// changed: a new version is offered (and maybe refused) on its own.
func (p *pass) pruneNotUploaded() {
	for path, n := range p.st.NotUploaded {
		if p.unstable[path] {
			continue
		}
		if p.local[path].blob != n.Blob {
			delete(p.st.NotUploaded, path)
			p.changed = true
		}
	}
}

// refusedDue reports whether a refused file is due another try: retryRefused
// since its last one, or asked for by mtsync sync. With apply it also lets
// the coming pass offer those files again.
func (s *syncer) refusedDue(apply bool) bool {
	if s.st == nil || len(s.st.NotUploaded) == 0 {
		s.retryRefused = false
		return false
	}
	due := false
	for path, n := range s.st.NotUploaded {
		if s.retryRefused || s.now().Sub(n.Tried) >= retryRefused {
			due = true
			if apply {
				if s.warned[path] == n.Blob {
					delete(s.warned, path)
				}
				// Counted as tried now, so a pass that never reaches the
				// file (an error first) doesn't make the next one due at once.
				n.Tried = s.now().UTC()
				s.st.NotUploaded[path] = n
			}
		}
	}
	if apply {
		s.retryRefused = false
	}
	return due
}

// notUploaded lists the refused files by path, for mtsync list and status.
func (s *syncer) notUploaded() []notUploadedEntry {
	out := []notUploadedEntry{}
	if s.st == nil {
		return out
	}
	for path, n := range s.st.NotUploaded {
		out = append(out, notUploadedEntry{Path: path, Key: n.Blob, Code: n.Code, Reason: n.Reason, Since: n.Since})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// notUploadedEntry is a refused file as status shows it. Key tells local
// versions apart, so a dismissed notice comes back for a new one.
type notUploadedEntry struct {
	Path   string    `json:"path"`
	Key    string    `json:"key"`
	Code   string    `json:"code,omitempty"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}
