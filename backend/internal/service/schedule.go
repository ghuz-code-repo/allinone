package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ScheduleWorker is a row of the dispatcher's board.
type ScheduleWorker struct {
	ID             int64   `json:"id" db:"id"`
	FullName       string  `json:"fullName" db:"full_name"`
	Specialization *string `json:"specialization" db:"specialization"`
	ShiftStart     string  `json:"shiftStart" db:"shift_start"` // hours of the board's day; "" on a day off
	ShiftEnd       string  `json:"shiftEnd" db:"shift_end"`
	Week           Week    `json:"week" db:"week_hours"`
	WorksToday     bool    `json:"worksToday" db:"works_today"`
	Absence        *string `json:"absence" db:"absence"`
	ComplexIDs     []int64 `json:"complexIds" db:"complex_ids"` // complexes the worker serves
}

// PlanItem is a request on the board: a scheduled visit or an open request waiting for a time slot.
type PlanItem struct {
	RequestID       int64      `json:"requestId" db:"id"`
	AssigneeID      *int64     `json:"assigneeId" db:"assignee_id"`
	AssigneeName    *string    `json:"assigneeName" db:"assignee_name"`
	VisitAt         *time.Time `json:"visitAt" db:"visit_at"`
	DurationMin     int        `json:"durationMin" db:"visit_duration_min"`
	Priority        string     `json:"priority" db:"priority"`
	Status          string     `json:"status" db:"status"`
	CategoryRu      *string    `json:"categoryRu" db:"category_ru"`
	Description     string     `json:"description" db:"description"`
	Address         string     `json:"address" db:"address"`
	Specialization  *string    `json:"specialization" db:"specialization"`
	ResolveDeadline time.Time  `json:"resolveDeadline" db:"resolve_deadline"`
	PreferredFrom   *time.Time `json:"preferredFrom" db:"preferred_from"`
	PreferredTo     *time.Time `json:"preferredTo" db:"preferred_to"`
	VisitAsap       bool       `json:"visitAsap" db:"visit_asap"`
	VisitAuto       bool       `json:"visitAuto" db:"visit_auto"` // placed by the planner, not touched by the dispatcher
	Autoplan        bool       `json:"autoplan" db:"autoplan"`
	AutoplanNote    *string    `json:"autoplanNote" db:"autoplan_note"`
	ComplexID       int64      `json:"complexId" db:"complex_id"`
	// Foreign: a visit of a shown worker in a complex the dispatcher does not serve — only the busy time is shown.
	Foreign bool `json:"foreign" db:"foreign"`
}

type Schedule struct {
	Date        string           `json:"date"`
	Holiday     *string          `json:"holiday"`
	Workers     []ScheduleWorker `json:"workers"`
	Visits      []PlanItem       `json:"visits"`
	Unscheduled []PlanItem       `json:"unscheduled"`
}

const planSelect = `
SELECT r.id, r.assignee_id, st.full_name AS assignee_name, r.visit_at, r.visit_duration_min, r.priority, r.status,
       COALESCE(r.category_ru, c.title_ru) AS category_ru, r.description,
       h.name || ', ' || CASE p.kind WHEN 'apartment' THEN 'кв. ' WHEN 'parking' THEN 'м/м ' ELSE '№' END || p.number AS address,
       c.specialization, r.resolve_deadline, r.preferred_from, r.preferred_to,
       r.visit_asap, r.visit_auto, r.autoplan, r.autoplan_note, h.complex_id,
       NOT ($1::bigint[] IS NULL OR h.complex_id = ANY($1)) AS foreign
FROM requests r
JOIN premises p ON p.id = r.premise_id
JOIN houses h ON h.id = p.house_id
LEFT JOIN catalog_nodes c ON c.id = r.catalog_node_id
LEFT JOIN staff st ON st.id = r.assignee_id`

// Schedule returns the board for one day (in the configured time zone): the workers of the complexes of the scope,
// their visits and the requests of those complexes waiting for a time.
func (s *Service) Schedule(ctx context.Context, day time.Time, scope Scope) (Schedule, error) {
	loc := s.cfg.Location
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	sc := Schedule{Date: start.Format("2006-01-02")}

	err := s.db.QueryRow(ctx, `SELECT title FROM holidays WHERE day = $1`, sc.Date).Scan(&sc.Holiday)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sc, err
	}
	rows, _ := s.db.Query(ctx, `
		SELECT s.id, s.full_name, s.specialization,
		       COALESCE(s.week_hours -> (EXTRACT(ISODOW FROM $1::date)::int - 1) ->> 0, '') AS shift_start,
		       COALESCE(s.week_hours -> (EXTRACT(ISODOW FROM $1::date)::int - 1) ->> 1, '') AS shift_end, s.week_hours,
		       (jsonb_typeof(s.week_hours -> (EXTRACT(ISODOW FROM $1::date)::int - 1)) = 'array'
		        AND NOT EXISTS(SELECT 1 FROM holidays WHERE day = $1::date)) AS works_today,
		       (SELECT a.kind FROM staff_absences a WHERE a.staff_id = s.id AND $1::date BETWEEN a.date_from AND a.date_to LIMIT 1) AS absence,
		       COALESCE((SELECT array_agg(x.complex_id ORDER BY x.complex_id) FROM staff_complexes x WHERE x.staff_id = s.id), '{}') AS complex_ids
		FROM staff s WHERE s.role = 'worker' AND s.active AND `+workerInScope("s.id", "$2")+` ORDER BY s.full_name`, sc.Date, scope.param())
	if sc.Workers, err = pgx.CollectRows(rows, pgx.RowToStructByName[ScheduleWorker]); err != nil {
		return sc, err
	}
	// visits of the shown workers in other complexes keep their time busy on the board, without the details
	rows, _ = s.db.Query(ctx, planSelect+`
		WHERE r.visit_at >= $2 AND r.visit_at < $3 AND r.assignee_id IS NOT NULL AND r.status <> 'cancelled'
		  AND (($1::bigint[] IS NULL OR h.complex_id = ANY($1)) OR `+workerInScope("r.assignee_id", "$1")+`)
		ORDER BY r.visit_at`, scope.param(), start, end)
	if sc.Visits, err = pgx.CollectRows(rows, pgx.RowToStructByName[PlanItem]); err != nil {
		return sc, err
	}
	for i := range sc.Visits {
		if v := &sc.Visits[i]; v.Foreign {
			v.CategoryRu, v.Description, v.Address, v.PreferredFrom, v.PreferredTo, v.AutoplanNote = nil, "", "Другой ЖК", nil, nil, nil
		}
	}
	rows, _ = s.db.Query(ctx, planSelect+`
		WHERE r.visit_at IS NULL AND r.status IN ('new','assigned','returned','in_progress','paused')
		  AND ($1::bigint[] IS NULL OR h.complex_id = ANY($1))
		ORDER BY CASE r.priority WHEN 'emergency' THEN 0 WHEN 'urgent' THEN 1 WHEN 'normal' THEN 2 ELSE 3 END, r.resolve_deadline`, scope.param())
	sc.Unscheduled, err = pgx.CollectRows(rows, pgx.RowToStructByName[PlanItem])
	return sc, err
}

type VisitInput struct {
	AssigneeID  int64     `json:"assigneeId"`
	VisitAt     time.Time `json:"visitAt"`
	DurationMin int       `json:"durationMin"`
}

// ScheduleVisit puts a request on a worker's timeline: assigns it if needed and sets the visit time.
// The worker and the resident are told; a worker who loses the request is told too.
func (s *Service) ScheduleVisit(ctx context.Context, id int64, actor Actor, in VisitInput) error {
	return s.scheduleVisit(ctx, id, actor, in, false)
}

func (s *Service) scheduleVisit(ctx context.Context, id int64, actor Actor, in VisitInput, auto bool) error {
	var status string
	var assignee *int64
	var oldVisit *time.Time
	var duration int
	err := s.db.QueryRow(ctx, `SELECT status, assignee_id, visit_at, visit_duration_min FROM requests WHERE id = $1`, id).
		Scan(&status, &assignee, &oldVisit, &duration)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if in.VisitAt.IsZero() {
		return invalid("Укажите время визита")
	}
	if in.DurationMin > 0 {
		duration = in.DurationMin
	}
	if assignee == nil || *assignee != in.AssigneeID {
		// one combined message below instead of "assigned" and then "visit"; Transition refuses finished requests
		if err := s.Transition(ctx, id, actor, TransitionInput{Action: domain.ActAssign, AssigneeID: in.AssigneeID, quiet: true}); err != nil {
			return err
		}
	} else if status != "new" && status != "assigned" && status != "returned" && status != "in_progress" && status != "paused" {
		return ErrConflict
	}
	if _, err := s.db.Exec(ctx, `UPDATE requests SET visit_at = $2, visit_duration_min = $3, visit_auto = $4,
		autoplan_tried_at = NULL, autoplan_note = NULL, updated_at = now() WHERE id = $1`,
		id, in.VisitAt, duration, auto); err != nil {
		return err
	}
	when := s.fmtVisit(in.VisitAt, i18n.RU)
	if auto {
		when += " (автоплан)"
	}
	if err := s.addEvent(ctx, s.db, id, actor, "schedule", "", "", when); err != nil {
		return err
	}
	moved := oldVisit == nil || !oldVisit.Equal(in.VisitAt)
	changed := assignee == nil || *assignee != in.AssigneeID
	if moved || changed {
		go s.notifyPlan(context.WithoutCancel(ctx), id, assignee, oldVisit)
	}
	return nil
}

// UnscheduleVisit returns the request to the list of requests without a time slot.
// The planner leaves it alone from now on: the dispatcher plans it by hand.
func (s *Service) UnscheduleVisit(ctx context.Context, id int64, actor Actor) error {
	var oldVisit time.Time
	var assignee *int64
	err := s.db.QueryRow(ctx, `UPDATE requests r SET visit_at = NULL, visit_auto = false, autoplan = false, updated_at = now()
		FROM requests o WHERE r.id = $1 AND o.id = r.id AND r.visit_at IS NOT NULL RETURNING o.visit_at, r.assignee_id`, id).Scan(&oldVisit, &assignee)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if err := s.addEvent(ctx, s.db, id, actor, "unschedule", "", "", ""); err != nil {
		return err
	}
	go func() {
		ctx := context.WithoutCancel(ctx)
		r, err := s.GetRequest(ctx, id)
		if err != nil {
			return
		}
		lang := residentLang(r)
		s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_visit_cancelled", r.ID, s.fmtVisit(oldVisit, lang)), nil)
		if assignee != nil {
			chat, l, _ := s.staffChat(ctx, *assignee)
			s.send(ctx, chat, i18n.T(l, "staff_visit_cancelled", r.ID, s.fmtVisit(oldVisit, l)), nil)
		}
	}()
	return nil
}

func (s *Service) fmtVisit(t time.Time, lang string) string {
	t = t.In(s.cfg.Location)
	if lang == i18n.UZ {
		return t.Format("02.01, 15:04")
	}
	return t.Format("02.01 в 15:04")
}

func (s *Service) notifyVisit(ctx context.Context, id int64) {
	r, err := s.GetRequest(ctx, id)
	if err != nil || r.VisitAt == nil {
		return
	}
	lang := residentLang(r)
	s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_visit", r.ID, s.fmtVisit(*r.VisitAt, lang)), nil)
	if r.AssigneeID != nil {
		chat, l, _ := s.staffChat(ctx, *r.AssigneeID)
		s.send(ctx, chat, i18n.T(l, "staff_visit", r.ID, s.fmtVisit(*r.VisitAt, l), address(r, l)),
			[][]Button{{{Text: i18n.T(l, "btn_open_app"), WebAppPath: fmt.Sprintf("/worker?r=%d", r.ID)}}})
	}
}

// notifyPlan tells the resident and the worker about a new or changed visit in one message each,
// and the previous worker that the request went to someone else.
func (s *Service) notifyPlan(ctx context.Context, id int64, oldAssignee *int64, oldVisit *time.Time) {
	r, err := s.GetRequest(ctx, id)
	if err != nil || r.VisitAt == nil || r.AssigneeID == nil {
		return
	}
	name := ""
	if r.AssigneeName != nil {
		name = *r.AssigneeName
	}
	lang := residentLang(r)
	open := [][]Button{{{Text: i18n.T(lang, "btn_open_app"), WebAppPath: fmt.Sprintf("/app?r=%d", r.ID)}}}
	if oldVisit == nil {
		s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_visit_planned", r.ID, name, s.fmtVisit(*r.VisitAt, lang)), open)
	} else {
		s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_visit_moved", r.ID, s.fmtVisit(*r.VisitAt, lang), name), open)
	}

	chat, l, _ := s.staffChat(ctx, *r.AssigneeID)
	work := [][]Button{{{Text: i18n.T(l, "btn_open_app"), WebAppPath: fmt.Sprintf("/worker?r=%d", r.ID)}}}
	if oldAssignee == nil || *oldAssignee != *r.AssigneeID {
		s.send(ctx, chat, i18n.T(l, "staff_assigned_visit", r.ID, s.fmtVisit(*r.VisitAt, l), category(r, l), address(r, l)), work)
		if oldAssignee != nil {
			prev, pl, _ := s.staffChat(ctx, *oldAssignee)
			s.send(ctx, prev, i18n.T(pl, "staff_unassigned", r.ID), nil)
		}
	} else {
		s.send(ctx, chat, i18n.T(l, "staff_visit_moved", r.ID, s.fmtVisit(*r.VisitAt, l), address(r, l)), work)
	}
}

// ---------- shifts, absences, holidays ----------

// Week holds the working hours for Monday … Sunday; nil = day off.
type Week []*[2]string

var weekdayRu = []string{"пн", "вт", "ср", "чт", "пт", "сб", "вс"}

// ShiftInput: the week (preferred), or the older form — one shift and the working days (1 = Monday … 7 = Sunday).
type ShiftInput struct {
	Week       Week    `json:"week"`
	ShiftStart string  `json:"shiftStart"`
	ShiftEnd   string  `json:"shiftEnd"`
	WorkDays   []int32 `json:"workDays"`
}

func (in ShiftInput) week() (Week, error) {
	if in.Week != nil {
		return in.Week, nil
	}
	w := make(Week, 7)
	for _, d := range in.WorkDays {
		if d < 1 || d > 7 {
			return nil, invalid("Рабочие дни: 1 (пн) … 7 (вс)")
		}
		w[d-1] = &[2]string{in.ShiftStart, in.ShiftEnd}
	}
	return w, nil
}

// SetShift saves the working hours of a worker for each day of the week.
func (s *Service) SetShift(ctx context.Context, staffID int64, in ShiftInput) error {
	week, err := in.week()
	if err != nil {
		return err
	}
	if len(week) != 7 {
		return invalid("График: нужно 7 дней, с понедельника по воскресенье")
	}
	// the older columns keep the earliest start, the latest end and the working days
	minFrom, maxTo, days := "", "", []int32{}
	for i, h := range week {
		if h == nil {
			continue
		}
		from, err1 := time.Parse("15:04", h[0])
		to, err2 := time.Parse("15:04", h[1])
		if err1 != nil || err2 != nil || !to.After(from) {
			return invalid("%s: время ЧЧ:ММ, конец позже начала", weekdayRu[i])
		}
		days = append(days, int32(i+1))
		if minFrom == "" || h[0] < minFrom {
			minFrom = h[0]
		}
		if h[1] > maxTo {
			maxTo = h[1]
		}
	}
	tag, err := s.db.Exec(ctx, `UPDATE staff SET week_hours = $2,
		shift_start = COALESCE(NULLIF($3, '')::time, shift_start), shift_end = COALESCE(NULLIF($4, '')::time, shift_end), work_days = $5
		WHERE id = $1`, staffID, week, minFrom, maxTo, days)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// Absence dates are calendar days ("2006-01-02"): as timestamps they would shift a day in a UTC container.
type Absence struct {
	ID       int64   `json:"id" db:"id"`
	StaffID  int64   `json:"staffId" db:"staff_id"`
	FullName string  `json:"fullName" db:"full_name"`
	DateFrom string  `json:"dateFrom" db:"date_from"`
	DateTo   string  `json:"dateTo" db:"date_to"`
	Kind     string  `json:"kind" db:"kind"`
	Comment  *string `json:"comment" db:"comment"`
}

// Absences lists current and future absences of the staff of the complexes of the scope.
func (s *Service) Absences(ctx context.Context, sc Scope) ([]Absence, error) {
	rows, _ := s.db.Query(ctx, `SELECT a.id, a.staff_id, st.full_name, to_char(a.date_from, 'YYYY-MM-DD') AS date_from, to_char(a.date_to, 'YYYY-MM-DD') AS date_to,
		a.kind, a.comment FROM staff_absences a JOIN staff st ON st.id = a.staff_id
		WHERE a.date_to >= current_date AND `+workerInScope("a.staff_id", "$1")+` ORDER BY a.date_from`, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Absence])
}

type AbsenceInput struct {
	StaffID  int64  `json:"staffId"`
	DateFrom string `json:"dateFrom"`
	DateTo   string `json:"dateTo"`
	Kind     string `json:"kind"`
	Comment  string `json:"comment"`
}

func (s *Service) AddAbsence(ctx context.Context, in AbsenceInput) (int64, error) {
	from, err1 := time.Parse("2006-01-02", in.DateFrom)
	to, err2 := time.Parse("2006-01-02", in.DateTo)
	if err1 != nil || err2 != nil || to.Before(from) {
		return 0, invalid("Даты: ГГГГ-ММ-ДД, окончание не раньше начала")
	}
	switch in.Kind {
	case "vacation", "sick", "training", "other":
	default:
		return 0, invalid("Укажите тип отсутствия")
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO staff_absences (staff_id, date_from, date_to, kind, comment) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		in.StaffID, from, to, in.Kind, nullStr(in.Comment)).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return 0, invalid("Сотрудник не найден")
	}
	return id, err
}

func (s *Service) DeleteAbsence(ctx context.Context, id int64, sc Scope) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM staff_absences WHERE id = $1 AND `+workerInScope("staff_id", "$2"), id, sc.param())
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

type Holiday struct {
	Day   string `json:"day" db:"day"` // "2006-01-02"
	Title string `json:"title" db:"title"`
}

func (s *Service) Holidays(ctx context.Context) ([]Holiday, error) {
	rows, _ := s.db.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD') AS day, title FROM holidays WHERE day >= current_date - 31 ORDER BY day`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Holiday])
}

func (s *Service) SetHoliday(ctx context.Context, day, title string) error {
	d, err := time.Parse("2006-01-02", day)
	if err != nil || strings.TrimSpace(title) == "" {
		return invalid("Укажите дату (ГГГГ-ММ-ДД) и название")
	}
	_, err = s.db.Exec(ctx, `INSERT INTO holidays (day, title) VALUES ($1, $2) ON CONFLICT (day) DO UPDATE SET title = EXCLUDED.title`,
		d, strings.TrimSpace(title))
	return err
}

func (s *Service) DeleteHoliday(ctx context.Context, day string) error {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return invalid("Дата: ГГГГ-ММ-ДД")
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM holidays WHERE day = $1`, d)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// extendForHolidays moves a non-emergency deadline by one day for every public holiday inside the period.
func (s *Service) extendForHolidays(ctx context.Context, start, deadline time.Time) time.Time {
	counted := 0
	for range 10 { // each added day may cover another holiday
		var n int
		err := s.db.QueryRow(ctx, `SELECT count(*) FROM holidays WHERE day BETWEEN ($1 AT TIME ZONE $3)::date AND ($2 AT TIME ZONE $3)::date`,
			start, deadline, s.cfg.Location.String()).Scan(&n)
		if err != nil || n <= counted {
			break
		}
		deadline = deadline.AddDate(0, 0, n-counted)
		counted = n
	}
	return deadline
}
