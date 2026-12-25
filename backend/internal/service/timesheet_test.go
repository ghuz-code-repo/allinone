package service

import "testing"

func TestShiftHours(t *testing.T) {
	cases := []struct {
		from, to string
		brk      int
		want     float64
	}{
		{"09:00", "18:00", 60, 8}, {"09:00", "14:00", 60, 5}, {"08:00", "20:00", 60, 11}, {"09:00", "15:00", 60, 6}, // six hours: no break
		{"09:00", "17:30", 30, 8}, {"18:00", "09:00", 60, 0},
	}
	for _, c := range cases {
		if got := shiftHours(&[2]string{c.from, c.to}, c.brk); got != c.want {
			t.Errorf("%s–%s: %v, want %v", c.from, c.to, got, c.want)
		}
	}
	if shiftHours(nil, 60) != 0 {
		t.Error("a day off has no hours")
	}
}
