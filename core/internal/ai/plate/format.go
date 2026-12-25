// Package plate reads Vietnamese licence plates on vehicle tracks and
// searches them:
// normalising and fixing reads by position, voting across the frames of a
// track, fuzzy matching with an explanation, and the detector + OCR models.
//
// A plate is stored normalised: upper case, A–Z and 0–9 only, both rows of a
// two-row plate joined ("29B162315"). Display adds the dash and dot the
// plate shows ("29B1-623.15").
package plate

import (
	"strings"
	"unicode"
)

// Normalize upper-cases s and keeps A–Z and 0–9 only; Đ becomes D. Users
// typing "27h-2222", "27H 2222" or "27H2222" all get "27H2222".
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = unicode.ToUpper(r)
		switch {
		case r == 'Đ':
			r = 'D'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		default:
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// toDigit and toLetter undo the usual OCR confusions where the
// position says which kind of character it must be.
var (
	toDigit = map[byte]byte{'O': '0', 'D': '0', 'Q': '0', 'U': '0', 'I': '1', 'L': '1', 'T': '1', 'J': '1',
		'Z': '2', 'A': '4', 'S': '5', 'G': '6', 'B': '8'}
	toLetter = map[byte]byte{'0': 'D', '8': 'B', '2': 'Z', '5': 'S', '6': 'G', '4': 'A', '1': 'T', '7': 'T',
		// Letters that never appear in a series read as their look-alike.
		'O': 'D', 'Q': 'D', 'I': 'T', 'J': 'T', 'W': 'V', 'R': 'K'}
)

// Fix corrects a normalised civil-plate read by position: the first two
// characters (province) are digits, the third (series) a letter, the
// fourth a letter or a digit, the rest digits. Reads that cannot be a civil
// plate (too short or too long, special plates) are returned unchanged.
func Fix(s string) string {
	if len(s) < 7 || len(s) > 9 {
		return s
	}
	b := []byte(s)
	for i := range b {
		switch {
		case i < 2 || i >= 4:
			if d, ok := toDigit[b[i]]; ok {
				b[i] = d
			}
		case i == 2:
			if l, ok := toLetter[b[i]]; ok {
				b[i] = l
			}
		}
	}
	// Position 4 (index 3) of an 8-character plate is a digit: "30E23510"
	// and "29B12345" both have one there.
	if len(b) <= 8 && len(b) > 3 {
		if d, ok := toDigit[b[3]]; ok {
			b[3] = d
		}
	}
	return string(b)
}

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' }

// Valid reports whether s (normalised) has the shape of a Vietnamese civil
// plate: NN L [L|N] NNNN[N], 7 to 9 characters.
func Valid(s string) bool {
	if len(s) < 7 || len(s) > 9 {
		return false
	}
	if !isDigit(s[0]) || !isDigit(s[1]) || !isLetter(s[2]) {
		return false
	}
	rest := s[3:]
	if len(s) == 9 {
		if !isDigit(rest[0]) && !isLetter(rest[0]) {
			return false
		}
		rest = rest[1:]
	}
	for i := 0; i < len(rest); i++ {
		if !isDigit(rest[i]) {
			return false
		}
	}
	return true
}

// Display formats a normalised plate as it is printed: "30E-235.10",
// "27H-2222", "51LD-123.45", "59X1-234.56". An 8-character plate is a car's
// "30E-235.10" unless motorbike is set ("29B1-2345"). Anything that is not
// a civil plate is returned as read.
func Display(s string, motorbike bool) string {
	if !Valid(s) {
		return s
	}
	switch len(s) {
	case 9:
		return s[:4] + "-" + s[4:7] + "." + s[7:]
	case 8:
		if motorbike {
			return s[:4] + "-" + s[4:]
		}
		return s[:3] + "-" + s[3:6] + "." + s[6:]
	default:
		return s[:3] + "-" + s[3:]
	}
}
