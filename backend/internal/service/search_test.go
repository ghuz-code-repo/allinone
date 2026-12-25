package service

import (
	"reflect"
	"testing"
)

func TestSearchTokens(t *testing.T) {
	cases := map[string][]string{
		"кв 12":                {"12"},
		"кв. 12":               {"12"},
		"№12":                  {"12"},
		"Allinone, 1-uy, кв 5": {"allinone", "1-uy", "5"},
		"Karimov Aziz":         {"karimov", "aziz"},
		"  ":                   nil,
		"кв":                   nil,
		"+998 90 111-22-33":    {"998901112233"},
		"(90) 111 22 33":       {"901112233"},
		"12 5":                 {"12", "5"},
		"100001":               {"100001"},
	}
	for in, want := range cases {
		if got := searchTokens(in); !reflect.DeepEqual(got, want) {
			t.Errorf("searchTokens(%q) = %q, want %q", in, got, want)
		}
	}
}
