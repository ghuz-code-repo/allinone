package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// Visit windows, days ahead and lead time come from the system settings.
const slotStep = 30 * time.Minute

type Slot struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type slotWorker struct {
	ID   int64
	Week Week // hours for Monday … Sunday; nil = day off
}

type busy struct {
	WorkerID int64
	From     time.Time
	To       time.Time
}

type slotRequest struct {
	status   string
	assignee *int64
	duration int
	spec     *string
}

func (s *Service) slotRequest(ctx context.Context, requestID int64) (slotRequest, error) {
	var r slotRequest
	err := s.db.QueryRow(ctx, `SELECT r.status, r.assignee_id, r.visit_duration_min, c.specialization
		FROM requests r LEFT JOIN catalog_nodes c ON c.id = r.catalog_node_id WHERE r.id = $1`, requestID).
		Scan(&r.status, &r.assignee, &r.duration, &r.spec)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// planData is what the planner needs about the candidate workers for a period.
type planData struct {
	workers  []slotWorker
	holidays map[string]bool
	absences []busy
	visits   []busy                       // widened by the travel time on both sides
	load     map[int64]map[string]float64 // booked minutes per worker per day, for an even spread
}

// loadPlan loads candidates for a request: the assigned worker, or active workers of the needed specialization
// (any worker if none has it), without those listed in exclude (e.g. workers who declined the request).
func (s *Service) loadPlan(ctx context.Context, requestID int64, r slotRequest, day0, end time.Time, exclude []int64) (planData, error) {
	p := planData{holidays: map[string]bool{}, load: map[int64]map[string]float64{}}
	if exclude == nil {
		exclude = []int64{}
	}
	// only workers serving the complex of the request
	query := `SELECT id, week_hours FROM staff
		WHERE role = 'worker' AND active AND ($1::bigint IS NULL OR id = $1) AND ($2::text IS NULL OR specialization = $2)
		  AND NOT (id = ANY($3))
		  AND id IN (SELECT sc.staff_id FROM staff_complexes sc JOIN houses h ON h.complex_id = sc.complex_id
		             JOIN premises p ON p.house_id = h.id JOIN requests r ON r.premise_id = p.id WHERE r.id = $4)
		ORDER BY id`
	rows, _ := s.db.Query(ctx, query, r.assignee, r.spec, exclude, requestID)
	workers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[slotWorker])
	if err != nil {
		return p, err
	}
	if len(workers) == 0 && r.assignee == nil && r.spec != nil {
		rows, _ = s.db.Query(ctx, query, nil, nil, exclude, requestID)
		if workers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[slotWorker]); err != nil {
			return p, err
		}
	}
	p.workers = workers
	ids := make([]int64, len(workers))
	for i, w := range workers {
		ids[i] = w.ID
	}

	rows, _ = s.db.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD') FROM holidays WHERE day >= $1::date AND day < $2::date`,
		day0.Format("2006-01-02"), end.Format("2006-01-02"))
	holidayList, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return p, err
	}
	for _, h := range holidayList {
		p.holidays[h] = true
	}

	rows, _ = s.db.Query(ctx, `SELECT staff_id, date_from::timestamptz, (date_to + 1)::timestamptz FROM staff_absences
		WHERE staff_id = ANY($1) AND date_to >= $2::date AND date_from < $3::date`, ids, day0.Format("2006-01-02"), end.Format("2006-01-02"))
	if p.absences, err = pgx.CollectRows(rows, pgx.RowToStructByPos[busy]); err != nil {
		return p, err
	}
	rows, _ = s.db.Query(ctx, `SELECT assignee_id, visit_at, visit_at + make_interval(mins => visit_duration_min) FROM requests
		WHERE assignee_id = ANY($1) AND visit_at >= $2 AND visit_at < $3 AND id <> $4 AND status NOT IN ('closed','cancelled')`,
		ids, day0.Add(-24*time.Hour), end, requestID)
	visits, err := pgx.CollectRows(rows, pgx.RowToStructByPos[busy])
	if err != nil {
		return p, err
	}
	gap := time.Duration(s.Settings(ctx).TravelMin) * time.Minute
	for _, v := range visits {
		day := v.From.In(s.cfg.Location).Format("2006-01-02")
		if p.load[v.WorkerID] == nil {
			p.load[v.WorkerID] = map[string]float64{}
		}
		p.load[v.WorkerID][day] += v.To.Sub(v.From).Minutes()
		p.visits = append(p.visits, busy{WorkerID: v.WorkerID, From: v.From.Add(-gap), To: v.To.Add(gap)})
	}
	return p, nil
}

// works tells whether the worker works on that day (hours set for the weekday, no absence) and returns the hours.
func (p planData) works(w slotWorker, day time.Time) (from, to time.Time, ok bool) {
	i := (int(day.Weekday()) + 6) % 7 // Monday = 0
	if i >= len(w.Week) || w.Week[i] == nil || overlapsAny(w.ID, day, day.AddDate(0, 0, 1), p.absences) {
		return from, to, false
	}
	return shiftBounds(day, w.Week[i][0], w.Week[i][1])
}

// best finds, on one day, the worker who can start the visit earliest inside [from, to);
// equal starts go to the worker with less work booked that day.
func (p planData) best(day, from, to time.Time, duration time.Duration) (busy, bool) {
	var out busy
	found := false
	key := day.Format("2006-01-02")
	for _, w := range p.workers {
		shiftFrom, shiftTo, ok := p.works(w, day)
		if !ok {
			continue
		}
		lo, hi := maxTime(from, shiftFrom), minTime(to, shiftTo)
		start, ok := firstFree(w.ID, ceilStep(lo, day), hi, duration, p.visits)
		if !ok {
			continue
		}
		if !found || start.Before(out.From) || (start.Equal(out.From) && p.load[w.ID][key] < p.load[out.WorkerID][key]) {
			out, found = busy{WorkerID: w.ID, From: start, To: start.Add(duration)}, true
		}
	}
	return out, found
}

// freeSlots computes windows where at least one candidate worker has room for the visit.
// It returns, for each window, the worker and the first free start inside it.
func (s *Service) freeSlots(ctx context.Context, requestID int64, r slotRequest, now time.Time) ([]Slot, map[time.Time]busy, error) {
	loc := s.cfg.Location
	st := s.Settings(ctx)
	slotDays, slotWindows, slotLeadTime := st.VisitDaysAhead, st.VisitWindows, time.Duration(st.VisitLeadMinutes)*time.Minute
	day0 := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	end := day0.AddDate(0, 0, slotDays)
	p, err := s.loadPlan(ctx, requestID, r, day0, end, nil)
	if err != nil {
		return nil, nil, err
	}

	duration := time.Duration(r.duration) * time.Minute
	slots := []Slot{}
	pick := map[time.Time]busy{} // window start -> worker and visit start
	for d := 0; d < slotDays; d++ {
		day := day0.AddDate(0, 0, d)
		if p.holidays[day.Format("2006-01-02")] {
			continue
		}
		for _, win := range slotWindows {
			from, to := day.Add(time.Duration(win[0])*time.Hour), day.Add(time.Duration(win[1])*time.Hour)
			if from.Before(now.Add(slotLeadTime)) {
				continue
			}
			// the whole window must lie inside the worker's shift: the resident is promised that window
			for _, w := range p.workers {
				shiftFrom, shiftTo, ok := p.works(w, day)
				if !ok || from.Before(shiftFrom) || to.After(shiftTo) {
					continue
				}
				if b, ok := (planData{workers: []slotWorker{w}, absences: p.absences, visits: p.visits, load: p.load}).best(day, from, to, duration); ok {
					if prev, seen := pick[from]; !seen || b.From.Before(prev.From) ||
						(b.From.Equal(prev.From) && p.load[b.WorkerID][day.Format("2006-01-02")] < p.load[prev.WorkerID][day.Format("2006-01-02")]) {
						pick[from] = b
					}
				}
			}
			if _, ok := pick[from]; ok {
				slots = append(slots, Slot{From: from, To: to})
			}
		}
	}
	return slots, pick, nil
}

func shiftBounds(day time.Time, from, to string) (time.Time, time.Time, bool) {
	start, err1 := time.ParseInLocation("15:04", from, day.Location())
	end, err2 := time.ParseInLocation("15:04", to, day.Location())
	if err1 != nil || err2 != nil {
		return time.Time{}, time.Time{}, false
	}
	return day.Add(time.Duration(start.Hour())*time.Hour + time.Duration(start.Minute())*time.Minute),
		day.Add(time.Duration(end.Hour())*time.Hour + time.Duration(end.Minute())*time.Minute), true
}

// ceilStep rounds t up to the planning step (30 minutes from midnight of the day).
func ceilStep(t, day time.Time) time.Time {
	d := t.Sub(day)
	if r := d % slotStep; r != 0 {
		d += slotStep - r
	}
	return day.Add(d)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func overlapsAny(worker int64, from, to time.Time, list []busy) bool {
	for _, b := range list {
		if b.WorkerID == worker && from.Before(b.To) && b.From.Before(to) {
			return true
		}
	}
	return false
}

func firstFree(worker int64, from, to time.Time, duration time.Duration, visits []busy) (time.Time, bool) {
	for start := from; !start.Add(duration).After(to); start = start.Add(slotStep) {
		if !overlapsAny(worker, start, start.Add(duration), visits) {
			return start, true
		}
	}
	return time.Time{}, false
}

var slotStatuses = map[string]bool{"new": true, "assigned": true, "returned": true}

// ResidentSlots lists free visit windows for the resident's own request.
func (s *Service) ResidentSlots(ctx context.Context, residentID, requestID int64) ([]Slot, error) {
	if ok, err := s.CanResidentAct(ctx, residentID, requestID); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return nil, err
	}
	r, err := s.slotRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if !slotStatuses[r.status] {
		return []Slot{}, nil
	}
	slots, _, err := s.freeSlots(ctx, requestID, r, time.Now())
	return slots, err
}

// ChooseSlot saves the resident's window. If a worker is already assigned and free, the visit is booked at once;
// otherwise the dispatcher sees the wish on the calendar.
func (s *Service) ChooseSlot(ctx context.Context, residentID, requestID int64, from time.Time) error {
	if ok, err := s.CanResidentAct(ctx, residentID, requestID); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	r, err := s.slotRequest(ctx, requestID)
	if err != nil {
		return err
	}
	if !slotStatuses[r.status] {
		return ErrConflict
	}
	slots, pick, err := s.freeSlots(ctx, requestID, r, time.Now())
	if err != nil {
		return err
	}
	i := slices.IndexFunc(slots, func(sl Slot) bool { return sl.From.Equal(from) })
	if i < 0 {
		return invalid("slot_taken") // the window is no longer free: the resident picks another one
	}
	slot := slots[i]
	actor := Actor{Role: domain.RoleResident, ID: residentID}
	if r.assignee != nil {
		b := pick[slot.From]
		if _, err := s.db.Exec(ctx, `UPDATE requests SET preferred_from = $2, preferred_to = $3, visit_at = $4, visit_asap = false, updated_at = now() WHERE id = $1`,
			requestID, slot.From, slot.To, b.From); err != nil {
			return err
		}
		if err := s.addEvent(ctx, s.db, requestID, actor, "schedule", "", "", s.fmtVisit(b.From, i18n.RU)); err != nil {
			return err
		}
		go s.notifyVisit(context.WithoutCancel(ctx), requestID)
		return nil
	}
	if _, err := s.db.Exec(ctx, `UPDATE requests SET preferred_from = $2, preferred_to = $3, visit_asap = false, updated_at = now() WHERE id = $1`,
		requestID, slot.From, slot.To); err != nil {
		return err
	}
	window := s.fmtWindow(slot, i18n.RU)
	if err := s.addEvent(ctx, s.db, requestID, actor, "resident_slot", "", "", window); err != nil {
		return err
	}
	if s.Settings(ctx).AutoPlan {
		s.autoPlanSoon(ctx, requestID) // the planner books the window; the dispatcher sees the result
		return nil
	}
	go s.notifyManagers(context.WithoutCancel(ctx), s.requestComplex(ctx, requestID), func(l string) string {
		return i18n.T(l, "staff_slot", requestID, s.fmtWindow(slot, l))
	})
	return nil
}

func (s *Service) fmtWindow(sl Slot, lang string) string {
	from, to := sl.From.In(s.cfg.Location), sl.To.In(s.cfg.Location)
	if lang == i18n.UZ {
		return from.Format("02.01, 15:04") + "–" + to.Format("15:04")
	}
	return from.Format("02.01 с 15:04") + " до " + to.Format("15:04")
}

// ChooseAsap: the resident wants the visit as soon as possible instead of a window.
// A visit already booked stays; the dispatcher sees the wish and may move it earlier.
func (s *Service) ChooseAsap(ctx context.Context, residentID, requestID int64) error {
	if ok, err := s.CanResidentAct(ctx, residentID, requestID); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE requests SET visit_asap = true, preferred_from = NULL, preferred_to = NULL, updated_at = now()
		WHERE id = $1 AND status = ANY($2) AND NOT visit_asap`, requestID, []string{"new", "assigned", "returned"})
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // already asked, or the request is past scheduling
	}
	if err := s.addEvent(ctx, s.db, requestID, Actor{Role: domain.RoleResident, ID: residentID}, "resident_asap", "", "", "как можно скорее"); err != nil {
		return err
	}
	if s.Settings(ctx).AutoPlan {
		s.autoPlanSoon(ctx, requestID)
		return nil
	}
	go s.notifyManagers(context.WithoutCancel(ctx), s.requestComplex(ctx, requestID), func(l string) string { return i18n.T(l, "staff_asap", requestID) })
	return nil
}
