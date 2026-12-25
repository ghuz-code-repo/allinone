package domain

import (
	"strings"
	"unicode"
)

// NormalizeAccount turns user input of a personal account number into a comparable key:
// letters upper-cased, everything except letters and digits removed,
// leading zeros dropped for purely numeric numbers.
func NormalizeAccount(s string) string {
	var b strings.Builder
	allDigits := true
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !unicode.IsDigit(r) {
				allDigits = false
			}
			b.WriteRune(r)
		}
	}
	out := b.String()
	if allDigits && out != "" {
		out = strings.TrimLeft(out, "0")
		if out == "" {
			out = "0"
		}
	}
	return out
}

// NormalizePhone returns digits of an Uzbek phone number in the form 998XXXXXXXXX.
// Local 9-digit numbers get the 998 country code. Returns "" for obviously invalid input.
func NormalizePhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case len(d) == 9:
		return "998" + d
	case len(d) == 12 && strings.HasPrefix(d, "998"):
		return d
	case len(d) >= 10 && len(d) <= 15:
		return d // foreign number, keep as is
	}
	return ""
}
