package service

import (
	"crypto/rand"
	"log"
)

// Unexpected errors (0.154.0, Dave 2026-12-22 "help users resolve errors
// themselves"). An error that isn't a *Error is a fault on the server: the
// person used to see only "Service operation failed.", with nothing to quote
// and nothing to try. Now each gets a short reference, logged beside the real
// error, and the message says what to do:
//
//	request failed ref=K7QX2M: cannot read agent jobs
//
// so whoever runs the server finds it with journalctl ... | grep K7QX2M.

// refAlphabet leaves out 0/O and 1/I/L, which people misread.
const refAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

func errorRef() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = refAlphabet[int(b[i])%len(refAlphabet)]
	}
	return string(b)
}

// unexpected logs err under a new reference, with where it happened, and
// returns the error to show for it.
func unexpected(where string, err error) *Error {
	ref := errorRef()
	log.Printf("%s ref=%s: %v", where, ref, err)
	return &Error{Status: 500, Code: "internal_error", Ref: ref,
		Message: "Something went wrong on the server (reference " + ref + "). Try again; if it keeps happening, give this reference to whoever runs this server."}
}
