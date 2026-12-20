package service

import (
	"metatrash.com/metatrash/names"
)

// Protected names (0.150.0): nobody may choose a username, or create a space
// whose address or name, passes them off as the service (package names).
//
//   - Brand words: Core's own name, the brand's name and its ProtectedNames
//     (extension.Brand). No username, space address or space name may
//     contain one, lookalikes included: collumii-payments, co11umii and a
//     space called "Collumii Billing" are all refused.
//   - Reserved words (names.Reserved): no username may be one on its own,
//     so support, b1lling and s-e-c-u-r-i-t-y are refused, while
//     acme-support stays free.
//   - Space names may not hold invisible or direction-turning characters.
//
// Only what people choose is checked: names already taken stay as they are,
// and a server admin can still give any name with `mt users rename` and
// `mt spaces rename`, such as the service's own account and spaces.

// brandWords are the words no chosen name may contain.
func (s *Service) brandWords() []string {
	words := []string{coreBrandName}
	if s != nil && s.brand != nil {
		words = append(words, s.brand.Name)
		words = append(words, s.brand.ProtectedNames...)
	}
	return words
}

// protectedUsername says why name may not be chosen as a username, or "".
func (s *Service) protectedUsername(name string) string {
	if names.Contains(name, s.brandWords()) != "" {
		return "That username looks like " + s.brandName() + "'s own. Please choose another."
	}
	if names.Is(name, names.Reserved) != "" {
		return "That username is reserved. Please choose another."
	}
	return ""
}

// protectedSpaceName says why a new space may not have this name and
// address, or "".
func (s *Service) protectedSpaceName(name, slug string) string {
	if names.Invisible(name) {
		return "Space names can't contain invisible characters."
	}
	if names.Contains(name, s.brandWords()) != "" || names.Contains(slug, s.brandWords()) != "" {
		return "That space name looks like " + s.brandName() + "'s own. Please choose another."
	}
	return ""
}
