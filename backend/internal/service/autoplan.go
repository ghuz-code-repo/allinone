package service

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ---------- automatic planning ----------
//
// A new request gets a worker and a visit time by itself:
//   - the worker: active, serving the residential complex of the request, of the needed specialization
//     (any worker of the complex if nobody has it), not one who declined it,
//     working that day (shift, work days, absences, holidays);
//   - the time: inside the window the resident chose, or the earliest free time (at least the lead time ahead;
//     emergencies — right away), with the travel time kept between visits; equal options go to the less busy worker.
// The dispatcher sees the plan on the calendar and changes it there; the worker and the resident are told.

var planMu sync.Mutex // one plan at a time: two plans must not take the same free time

// AutoPlan places one request if it waits for the planner. It returns whether the request was placed.
func (s *Service) AutoPlan(ctx context.Context, id int64) (bool, error) {
	planMu.Lock()
	defer planMu.Unlock()
	if !s.Settings(ctx).AutoPlan {
		return false, nil
	}
	var (
		status, priority string
		react            time.Time
		autoplan         bool
		assignee         *int64
		visit, pf, pt    *time.Time
		triedAt          *time.Time
		r                slotRequest
	)
	err := s.db.QueryRow(ctx, `SELECT r.status, r.priority, r.autoplan, r.assignee_id, r.visit_at, r.preferred_from, r.preferred_to,
			r.autoplan_tried_at, r.visit_duration_min, c.specialization, r.react_deadline
		FROM requests r LEFT JOIN catalog_nodes c ON c.id = r.catalog_node_id WHERE r.id = $1`, id).
		Scan(&status, &priority, &autoplan, &assignee, &visit, &pf, &pt, &triedAt, &r.duration, &r.spec, &react)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if !autoplan || status != string(domain.StatusNew) || assignee != nil || visit != nil {
		return false, nil
	}
	r.status = status

	rows, _ := s.db.Query(ctx, `SELECT DISTINCT actor_id FROM request_events WHERE request_id = $1 AND action = 'decline' AND actor_id IS NOT NULL`, id)
	declined, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}

	b, note, err := s.findVisit(ctx, id, r, priority, pf, pt, declined, time.Now())
	if err != nil {
		return false, err
	}
	if note != "" {
		if _, err := s.db.Exec(ctx, `UPDATE requests SET autoplan_tried_at = now(), autoplan_note = $2 WHERE id = $1`, id, note); err != nil {
			return false, err
		}
		if triedAt == nil { // tell the dispatcher once, not on every retry
			go s.notifyManagers(context.WithoutCancel(ctx), s.requestComplex(ctx, id),
				func(l string) string { return i18n.T(l, "staff_autoplan_failed", id, note) })
		}
		return false, nil
	}
	err = s.scheduleVisit(ctx, id, Actor{Role: domain.RoleSystem}, VisitInput{AssigneeID: b.WorkerID, VisitAt: b.From, DurationMin: r.duration}, true)
	if err == nil && priority == "emergency" && b.From.After(react) {
		// nobody on shift or everybody busy: a planned visit must not look like the emergency is being handled
		go s.notifyLateEmergency(context.WithoutCancel(ctx), id, b)
	}
	return err == nil, err
}

// notifyLateEmergency asks the managers to call a worker: the planner found time only after the reaction deadline.
func (s *Service) notifyLateEmergency(ctx context.Context, id int64, b busy) {
	_, _, name := s.staffChat(ctx, b.WorkerID)
	s.notifyManagers(ctx, s.requestComplex(ctx, id), func(l string) string {
		return i18n.T(l, "staff_emergency_late", id, s.fmtVisit(b.From, l), name)
	})
}

// findVisit picks a worker and a start; note explains why nothing fits.
func (s *Service) findVisit(ctx context.Context, id int64, r slotRequest, priority string, pf, pt *time.Time, exclude []int64, now time.Time) (busy, string, error) {
	loc := s.cfg.Location
	st := s.Settings(ctx)
	lead := time.Duration(st.VisitLeadMinutes) * time.Minute
	if priority == "emergency" {
		lead = 0
	}
	days := st.VisitDaysAhead
	day0 := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	p, err := s.loadPlan(ctx, id, r, day0, day0.AddDate(0, 0, days), exclude)
	if err != nil {
		return busy{}, "", err
	}
	if len(p.workers) == 0 {
		return busy{}, "нет активных исполнителей, обслуживающих ЖК этой заявки", nil
	}
	duration := time.Duration(r.duration) * time.Minute
	earliest := now.Add(lead)

	// the resident's window first
	if pf != nil && pt != nil && pt.After(now) {
		day := time.Date(pf.In(loc).Year(), pf.In(loc).Month(), pf.In(loc).Day(), 0, 0, 0, 0, loc)
		if b, ok := p.best(day, maxTime(*pf, now), *pt, duration); ok {
			return b, "", nil
		}
	}
	for d := 0; d < days; d++ {
		day := day0.AddDate(0, 0, d)
		if p.holidays[day.Format("2006-01-02")] && priority != "emergency" {
			continue
		}
		if b, ok := p.best(day, maxTime(day, earliest), day.AddDate(0, 0, 1), duration); ok {
			return b, "", nil
		}
	}
	return busy{}, "нет свободного времени у исполнителей на " + plural(days, "день", "дня", "дней"), nil
}

func plural(n int, one, few, many string) string {
	form := many
	switch {
	case n%10 == 1 && n%100 != 11:
		form = one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 10 || n%100 >= 20):
		form = few
	}
	return strconv.Itoa(n) + " " + form
}

// autoPlanTick places requests that are ready for the planner: created by the staff, emergencies,
// those where the resident chose a window or "as soon as possible", and the rest after the waiting time.
// Requests that did not fit are tried again every 30 minutes.
func (s *Service) autoPlanTick(ctx context.Context) {
	st := s.Settings(ctx)
	if !st.AutoPlan {
		return
	}
	rows, _ := s.db.Query(ctx, `SELECT id FROM requests
		WHERE autoplan AND status = 'new' AND assignee_id IS NULL AND visit_at IS NULL
		  AND (source <> 'telegram' OR priority = 'emergency' OR preferred_from IS NOT NULL OR visit_asap
		       OR created_at < now() - make_interval(mins => $1))
		  AND (autoplan_tried_at IS NULL OR autoplan_tried_at < now() - interval '30 minutes')
		ORDER BY CASE priority WHEN 'emergency' THEN 0 WHEN 'urgent' THEN 1 WHEN 'normal' THEN 2 ELSE 3 END, created_at
		LIMIT 20`, st.AutoPlanWaitMin)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		slog.Warn("autoplan query", "err", err)
		return
	}
	for _, id := range ids {
		if _, err := s.AutoPlan(ctx, id); err != nil {
			slog.Warn("autoplan", "id", id, "err", err)
		}
	}
}

// autoPlanSoon runs the planner for one request in the background (right after the trigger).
func (s *Service) autoPlanSoon(ctx context.Context, id int64) {
	go func() {
		if _, err := s.AutoPlan(context.WithoutCancel(ctx), id); err != nil {
			slog.Warn("autoplan", "id", id, "err", err)
		}
	}()
}

// PlanAgain hands a request back to the planner (the dispatcher's "plan automatically") and plans it now.
func (s *Service) PlanAgain(ctx context.Context, id int64) (bool, string, error) {
	if !s.Settings(ctx).AutoPlan {
		return false, "", invalid("Автопланирование выключено в «Настройках системы»")
	}
	tag, err := s.db.Exec(ctx, `UPDATE requests SET autoplan = true, autoplan_tried_at = NULL, autoplan_note = NULL
		WHERE id = $1 AND status = 'new' AND assignee_id IS NULL AND visit_at IS NULL`, id)
	if err != nil {
		return false, "", err
	}
	if tag.RowsAffected() == 0 {
		return false, "", invalid("Автоматически планируются только новые заявки без исполнителя и времени")
	}
	ok, err := s.AutoPlan(ctx, id)
	if err != nil || ok {
		return ok, "", err
	}
	var note *string
	_ = s.db.QueryRow(ctx, `SELECT autoplan_note FROM requests WHERE id = $1`, id).Scan(&note)
	if note == nil {
		return false, "", nil
	}
	return false, *note, nil
}
