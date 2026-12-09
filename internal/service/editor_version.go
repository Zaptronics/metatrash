package service

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
)

// Slate's slate.js and slate.css have fixed names, so a cache in front of the
// site (Cloudflare) could keep serving an old Slate after a release (0.106.0,
// small ideas item 15). The app page now links them with ?v= and a hash of
// what this server would send: a new Slate is a new address. An address
// with the current hash may be kept for a year; any other (no v=, or a hash
// from before a release) must be checked again each time, and its ETag lets
// that check answer 304.

type editorHash struct {
	first *byte
	size  int
	hash  string
}

var editorHashes struct {
	sync.Mutex
	known []editorHash
}

// editorVersion is the first 16 hex digits of the SHA-256 of an editor file,
// worked out once for each file the server holds (embedded or bundle).
func editorVersion(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	editorHashes.Lock()
	defer editorHashes.Unlock()
	for _, k := range editorHashes.known {
		if k.first == &data[0] && k.size == len(data) {
			return k.hash
		}
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:8])
	// slate.js, slate.css and the two maths files, embedded and bundle: 8.
	if len(editorHashes.known) >= 12 {
		editorHashes.known = editorHashes.known[1:]
	}
	editorHashes.known = append(editorHashes.known, editorHash{&data[0], len(data), hash})
	return hash
}

// editorUnchanged sets the caching headers for slate.js or slate.css (and,
// from 0.127.0, Slate's maths files) and answers 304 when the browser already
// has this version.
func (h *httpAdapter) editorUnchanged(w http.ResponseWriter, r *http.Request, data []byte) bool {
	hash := editorVersion(data)
	if hash == "" {
		return false
	}
	etag := `"` + hash + `"`
	w.Header().Set("ETag", etag)
	if r.URL.Query().Get("v") == hash {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}
