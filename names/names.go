// Package names stops people choosing names that pass them off as the
// service itself (Core 0.150.0): a username such as collumii-payments, or a
// space called "Collumii Billing", that could trick other people into
// trusting a page made by someone else.
//
// Names are compared by their skeleton: lowercase, accents and other marks
// dropped, wide and styled letters made plain, common lookalikes made the
// same (0 and o; 1, i, l and |; rn and m; vv and w; Cyrillic and Greek
// letters that look Latin), everything but letters and digits removed and
// runs of one letter made one. So "Co11umii", "colummii", "c-o-l-l-u-m-i-i"
// and "Сollumii" (Cyrillic С) all have the skeleton of "collumii".
//
// Two kinds of word are protected:
//
//   - brand words, which no name may contain anywhere (the service's own
//     names, such as collumii or metatrash);
//   - reserved words, which a username or organisation handle may not be on
//     its own (support, billing, security, ...). They are checked whole, so
//     acme-support or badminton stay free.
//
// Package names is public so an edition can apply the same check to its own
// names, such as organisation handles.
package names

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Reserved are the words a username or organisation handle may not be on its
// own, because a person could take one to pass as the people who run the
// service. Site addresses (api, login, ...) are reserved separately.
var Reserved = []string{
	"abuse", "account", "accounts", "admin", "administrator", "billing",
	"compliance", "help", "helpdesk", "hostmaster", "info", "invoice",
	"invoices", "legal", "moderator", "noreply", "no-reply", "official",
	"password", "payment", "payments", "postmaster", "privacy", "refund",
	"refunds", "root", "safety", "security", "service", "signin", "staff",
	"subscription", "support", "system", "team", "trust", "verification",
	"verified", "verify", "webmaster",
}

// lookalike maps a letter to the plain letter it is taken for. Digits and
// signs are mapped too; i and l (and 1 and |) all become l, since each is
// read as the other.
var lookalike = map[rune]rune{
	'0': 'o', '1': 'l', '|': 'l', '!': 'l', 'i': 'l', '3': 'e', '4': 'a',
	'@': 'a', '5': 's', '$': 's', '7': 't', '8': 'b', '9': 'g', '6': 'g',
	// Cyrillic letters drawn like Latin ones.
	'а': 'a', 'в': 'b', 'с': 'c', 'е': 'e', 'ё': 'e', 'һ': 'h', 'і': 'l',
	'ї': 'l', 'ј': 'j', 'к': 'k', 'ӏ': 'l', 'м': 'm', 'н': 'h', 'о': 'o',
	'р': 'p', 'ѕ': 's', 'т': 't', 'у': 'y', 'х': 'x', 'ԁ': 'd', 'ԛ': 'q',
	'ԝ': 'w', 'ү': 'y', 'п': 'n',
	// Greek letters drawn like Latin ones.
	'α': 'a', 'β': 'b', 'ε': 'e', 'η': 'n', 'ι': 'l', 'κ': 'k', 'ν': 'v',
	'ο': 'o', 'ρ': 'p', 'τ': 't', 'υ': 'u', 'χ': 'x', 'ω': 'w', 'μ': 'u',
	// Others.
	'ı': 'l', 'ł': 'l', 'ø': 'o', 'đ': 'd', 'ħ': 'h', 'ß': 's',
}

// Skeleton is name as compared: see the package comment.
func Skeleton(name string) string {
	// NFKD makes wide, circled and styled letters plain and splits accents
	// off their letters; the marks are dropped below.
	name = norm.NFKD.String(strings.ToLower(name))
	var b []rune
	for _, r := range name {
		r = unicode.ToLower(r)
		if m, ok := lookalike[r]; ok {
			r = m
		}
		if r >= 'a' && r <= 'z' {
			b = append(b, r)
		}
	}
	s := string(b)
	s = strings.ReplaceAll(s, "rn", "m")
	s = strings.ReplaceAll(s, "vv", "w")
	// One of each run: colummii and collumii read the same.
	var out []byte
	for i := 0; i < len(s); i++ {
		if i == 0 || s[i] != s[i-1] {
			out = append(out, s[i])
		}
	}
	return string(out)
}

// Contains reports the first brand word whose skeleton is inside name's, or
// "" when there is none. Words with a skeleton under three letters are
// ignored, so a short brand can't block half of all names.
func Contains(name string, brands []string) string {
	skel := Skeleton(name)
	for _, w := range brands {
		if ws := Skeleton(w); len(ws) >= 3 && strings.Contains(skel, ws) {
			return w
		}
	}
	return ""
}

// Is reports the word whose skeleton is name's, or "".
func Is(name string, words []string) string {
	skel := Skeleton(name)
	if skel == "" {
		return ""
	}
	for _, w := range words {
		if Skeleton(w) == skel {
			return w
		}
	}
	return ""
}

// Invisible reports whether s holds a character that shows nothing or turns
// text around: zero-width spaces and joiners, direction overrides, soft
// hyphens and the like (Unicode format characters), which can make one name
// look like another.
func Invisible(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Cf, r) || r == '\u115f' || r == '\u1160' || r == '\u3164' || r == '\uffa0'
	})
}

// CardNumber reports whether s holds what looks like a payment card number:
// 13 to 19 digits, with only spaces or hyphens between them, starting as a
// card network's numbers do and passing the card checksum (Luhn).
func CardNumber(s string) bool {
	var digits []byte
	flush := func() bool {
		ok := cardDigits(digits)
		digits = digits[:0]
		return ok
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case (c == ' ' || c == '-') && len(digits) > 0 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			// A separator inside a run of digits.
		default:
			if flush() {
				return true
			}
		}
	}
	return flush()
}

func cardDigits(d []byte) bool {
	if len(d) < 13 || len(d) > 19 || !cardStart(string(d)) {
		return false
	}
	sum := 0
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if (len(d)-1-i)%2 == 1 {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return sum%10 == 0
}

// cardStart reports whether a number of this length starts as Visa,
// Mastercard, American Express, Discover, JCB, Diners Club or UnionPay
// numbers do.
func cardStart(d string) bool {
	n := len(d)
	p := func(k int) int {
		v := 0
		for i := 0; i < k; i++ {
			v = v*10 + int(d[i]-'0')
		}
		return v
	}
	switch {
	case d[0] == '4' && (n == 13 || n == 16 || n == 19):
		return true // Visa
	case n == 16 && (p(2) >= 51 && p(2) <= 55 || p(4) >= 2221 && p(4) <= 2720):
		return true // Mastercard
	case n == 15 && (p(2) == 34 || p(2) == 37):
		return true // American Express
	case n >= 16 && (p(4) == 6011 || p(2) == 65 || p(3) >= 644 && p(3) <= 649):
		return true // Discover
	case n >= 16 && p(4) >= 3528 && p(4) <= 3589:
		return true // JCB
	case n >= 14 && (p(2) == 36 || p(2) == 38 || p(3) >= 300 && p(3) <= 305):
		return true // Diners Club
	case n >= 16 && p(2) == 62:
		return true // UnionPay
	}
	return false
}
