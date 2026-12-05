package service

import (
	"context"
	"errors"
	"testing"
)

// Item 24 (0.116.0): private and private-N are kept for solo spaces.
func TestSoloAddress(t *testing.T) {
	for slug, want := range map[string]bool{
		"private": true, "private-2": true, "private-20": true, "private-123": true,
		"private-": false, "private-two": false, "private-notes": false, "privates": false,
		"my-private": false, "private-2a": false, "work": false,
	} {
		if got := soloAddress(slug); got != want {
			t.Errorf("soloAddress(%q) = %v, want %v", slug, got, want)
		}
	}
}

func TestOrdinarySpaceRefusesSoloAddress(t *testing.T) {
	s := &Service{}
	for _, slug := range []string{"private", "private-3"} {
		_, err := s.createOwnedSpace(context.Background(), "0123456789abcdef0123456789abcdef", "Private", slug)
		var p *Error
		if !errors.As(err, &p) || p.Code != "reserved" {
			t.Fatalf("create at %s: %v", slug, err)
		}
	}
	if _, err := (&AdminDB{}).RenameSpace(context.Background(), AdminSpace{Slug: "work"}, "Work", "private"); !errors.Is(err, ErrSpaceAddressTaken) {
		t.Fatalf("rename to private: %v", err)
	}
}
