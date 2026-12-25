package service

import (
	"slices"
	"testing"
)

func TestMatchRegrades(t *testing.T) {
	items := []CountDiff{
		{MaterialID: 1, group: 7, Diff: -3}, // sealant A: three missing
		{MaterialID: 2, group: 7, Diff: 2},  // sealant B: two extra
		{MaterialID: 3, group: 7, Diff: 2},  // sealant C: two extra
		{MaterialID: 4, group: 8, Diff: -1}, // another group: its shortage is real
		{MaterialID: 5, group: 0, Diff: 5},  // no analogues
		{MaterialID: 6, group: 0, Diff: -5}, //
	}
	got := matchRegrades(items)
	want := []Regrade{{1, 2, 2}, {1, 3, 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("regrades %+v, want %+v", got, want)
	}
	left := []float64{}
	for _, i := range items {
		left = append(left, i.Diff)
	}
	if !slices.Equal(left, []float64{0, 0, 1, -1, 5, -5}) {
		t.Fatalf("differences left: %v", left)
	}
}

func TestToolKey(t *testing.T) {
	// a numeric serial number may look like a valid EAN-13: it is still compared as text
	for in, want := range map[string]string{"4006381333931": "S:4006381333931", "sn 12-ab": "S:SN12AB", "(01)04006381333931(21)X-9": "S:X9"} {
		if got := toolKey(in); got != want {
			t.Errorf("toolKey(%q) = %q, want %q", in, got, want)
		}
	}
}
