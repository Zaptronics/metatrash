// Command manifest-sign signs mtsync.json so Slate Viewer can tell a release made by the
// release workflow from one anybody with write access to the repository uploaded (security
// audit 2026-12-03 F-03: macOS and Linux have no Authenticode to fall back on).
//
//	go run ./scripts/manifest-sign new [PUBLICFILE]
//	    makes a key pair: the private key (base64 Ed25519 seed) on stdout, for
//	    `gh secret set MTSYNC_MANIFEST_KEY --env release`, and the public key on stderr
//	    (and in PUBLICFILE when given), for Slate Viewer's MANIFEST_KEYS. The private key is
//	    never written to disk.
//	go run ./scripts/manifest-sign sign FILE
//	    writes FILE.sig (base64 Ed25519 signature of FILE's exact bytes) with the private key
//	    in $MTSYNC_MANIFEST_KEY. Fails when the key is missing, so a release is never
//	    published unsigned.
//	go run ./scripts/manifest-sign verify FILE PUBLICKEY
//	    checks FILE.sig.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "manifest-sign:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case (len(args) == 1 || len(args) == 2) && args[0] == "new":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		public := base64.StdEncoding.EncodeToString(pub)
		if len(args) == 2 {
			if err := os.WriteFile(args[1], []byte(public+"\n"), 0o644); err != nil {
				return err
			}
		}
		fmt.Println(base64.StdEncoding.EncodeToString(priv.Seed()))
		fmt.Fprintln(os.Stderr, "public key (for Slate Viewer's MANIFEST_KEYS):", public)
		return nil
	case len(args) == 2 && args[0] == "sign":
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("MTSYNC_MANIFEST_KEY")))
		if err != nil || len(seed) != ed25519.SeedSize {
			return errors.New("MTSYNC_MANIFEST_KEY is missing or not a base64 Ed25519 seed")
		}
		body, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		key := ed25519.NewKeyFromSeed(seed)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, body))
		fmt.Fprintln(os.Stderr, "signed", args[1], "with public key", base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
		return os.WriteFile(args[1]+".sig", []byte(sig+"\n"), 0o644)
	case len(args) == 3 && args[0] == "verify":
		return verify(args[1], args[2])
	}
	return errors.New("usage: manifest-sign new [PUBLICFILE] | sign FILE | verify FILE PUBLICKEY")
}

func verify(file, public string) error {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(public))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("not a base64 Ed25519 public key")
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(file + ".sig")
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || !ed25519.Verify(pub, body, sig) {
		return fmt.Errorf("%s.sig does not match %s", file, file)
	}
	fmt.Println("ok")
	return nil
}
