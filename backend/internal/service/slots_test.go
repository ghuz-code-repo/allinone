package service

import (
	"testing"
	"time"
)

func TestFirstFree(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 2, h, m, 0, 0, loc) }
	visits := []busy{
		{WorkerID: 1, From: at(9, 0), To: at(10, 0)},
		{WorkerID: 2, From: at(9, 0), To: at(11, 0)},
	}
	if start, ok := firstFree(1, at(9, 0), at(11, 0), time.Hour, visits); !ok || !start.Equal(at(10, 0)) {
		t.Errorf("worker 1: got %v %v, want 10:00", start, ok)
	}
	if _, ok := firstFree(2, at(9, 0), at(11, 0), time.Hour, visits); ok {
		t.Error("worker 2 is busy for the whole window")
	}
	if _, ok := firstFree(1, at(9, 0), at(11, 0), 90*time.Minute, visits); ok {
		t.Error("90 minutes do not fit after the 9:00-10:00 visit")
	}
	if start, ok := firstFree(3, at(14, 0), at(16, 0), 2*time.Hour, visits); !ok || !start.Equal(at(14, 0)) {
		t.Errorf("free worker: got %v %v", start, ok)
	}
}

func TestShiftBounds(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, loc)
	from, to, ok := shiftBounds(day, "09:30", "18:00")
	if !ok || !from.Equal(day.Add(9*time.Hour+30*time.Minute)) || !to.Equal(day.Add(18*time.Hour)) {
		t.Errorf("got %v–%v %v", from, to, ok)
	}
}

// The planner takes the earliest start; equal starts go to the less busy worker; days off and absences are skipped;
// a one-hour visit takes one hour.
func TestBest(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, loc) // Wednesday
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	all := []int{1, 2, 3, 4, 5, 6}
	p := planData{
		workers: []slotWorker{
			{ID: 1, Week: week("09:00", "18:00", all...)},
			{ID: 2, Week: week("09:00", "18:00", all...)},
			{ID: 3, Week: week("08:00", "18:00", 1, 2)},   // not on Wednesdays
			{ID: 4, Week: week("08:00", "18:00", all...)}, // on vacation
		},
		absences: []busy{{WorkerID: 4, From: day.AddDate(0, 0, -1), To: day.AddDate(0, 0, 2)}},
		visits:   []busy{{WorkerID: 1, From: at(12, 45), To: at(14, 15)}}, // 13:00-14:00 with 15 min of travel around
		load:     map[int64]map[string]float64{1: {"2026-12-02": 60}},
	}
	b, ok := p.best(day, at(9, 0), day.AddDate(0, 0, 1), time.Hour)
	if !ok || b.WorkerID != 2 || !b.From.Equal(at(9, 0)) || !b.To.Equal(at(10, 0)) {
		t.Errorf("equal start goes to the free worker 2 for one hour: got %+v %v", b, ok)
	}
	b, ok = p.best(day, at(10, 10), day.AddDate(0, 0, 1), time.Hour) // rounded up to 10:30
	if !ok || !b.From.Equal(at(10, 30)) {
		t.Errorf("start on the half hour: got %+v", b)
	}
	only1 := planData{workers: p.workers[:1], visits: p.visits, load: p.load}
	if b, ok := only1.best(day, at(12, 0), at(16, 0), time.Hour); !ok || !b.From.Equal(at(14, 30)) {
		t.Errorf("12:00-13:00 would touch the travel time before 13:00; 14:30 is the first free: got %+v %v", b, ok)
	}
	if _, ok := p.best(day, at(17, 30), day.AddDate(0, 0, 1), time.Hour); ok {
		t.Error("a visit must end inside the shift")
	}
}

func week(from, to string, days ...int) Week {
	w := make(Week, 7)
	for _, d := range days {
		w[d-1] = &[2]string{from, to}
	}
	return w
}

// Each day has its own hours: Saturday ends at 14:00, Sunday is off.
func TestWorksPerDay(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	w := slotWorker{ID: 1, Week: week("09:00", "18:00", 1, 2, 3, 4, 5)}
	w.Week[5] = &[2]string{"09:00", "14:00"}
	sat := time.Date(2026, 12, 5, 0, 0, 0, 0, loc)
	if _, to, ok := (planData{}).works(w, sat); !ok || to.Hour() != 14 {
		t.Errorf("Saturday 09-14: got %v %v", to, ok)
	}
	if _, _, ok := (planData{}).works(w, sat.AddDate(0, 0, 1)); ok {
		t.Error("Sunday is off")
	}
	p := planData{workers: []slotWorker{w}}
	if _, ok := p.best(sat, sat.Add(13*time.Hour+30*time.Minute), sat.AddDate(0, 0, 1), time.Hour); ok {
		t.Error("a one-hour visit does not fit after 13:30 on Saturday")
	}
}
