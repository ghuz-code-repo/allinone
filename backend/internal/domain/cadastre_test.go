package domain

import (
	"errors"
	"testing"
)

func TestParseCadastre(t *testing.T) {
	const flat, flatKey = "10:01:01:01:01:00012:045", "100101010100012045"
	const old, oldKey = "10:01:01:01:01:0001:0002:045", "100101010100010002045"
	ok := []struct{ in, value, key string }{
		{flat, flat, flatKey},
		{" 10:1:1:1:1:12:45 ", flat, flatKey},         // leading zeros left out
		{"100101010100012045", flat, flatKey},         // digits only
		{"10 01 01 01 01 00012 045", flat, flatKey},   // spaces
		{"10-01-01-01-01-00012-045", flat, flatKey},   // dashes
		{"№ 10:01:01:01:01:00012:045", flat, flatKey}, // copied with the number sign
		{"10:01:01:01:01:00012/045", "10:01:01:01:01:00012/045", flatKey},
		{old, old, oldKey},
		{"10:01:01:01:01:1:2:45", old, oldKey},
		{"100101010100010002045", old, oldKey},
		{"03:01:01:01:01:00012:045", "03:01:01:01:01:00012:045", "030101010100012045"}, // the region keeps its zero
	}
	for _, c := range ok {
		value, key, err := ParseCadastre(c.in)
		if err != nil || value != c.value || key != c.key {
			t.Errorf("ParseCadastre(%q) = %q, %q, %v; want %q, %q", c.in, value, key, err, c.value, c.key)
		}
	}
	bad := []struct {
		in   string
		want error
	}{
		{"", ErrCadastreEmpty},
		{"кадастр", ErrCadastreEmpty},
		{"100001", ErrCadastreFormat}, // a personal account is not a cadastral number
		{"10:01:01:01:01:00012", ErrCadastreNoFlat},
		{"10:01:01:01:01:0001:0002", ErrCadastreNoFlat},
		{"10:01:01:01:01:00012:0456", ErrCadastreFormat},
		{"10:001:01:01:01:00012:045", ErrCadastreFormat},
		{"1001010101000120456", ErrCadastreFormat},
		{"+998 90 111 22 33", ErrCadastreFormat},
	}
	for _, c := range bad {
		if _, _, err := ParseCadastre(c.in); !errors.Is(err, c.want) {
			t.Errorf("ParseCadastre(%q): %v; want %v", c.in, err, c.want)
		}
	}
}
