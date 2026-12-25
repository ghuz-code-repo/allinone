package service

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/office"
)

// ---------- Timesheet ----------
//
// Hours of a day come from the working week of the staff member, minus the break; absences and public holidays give
// letters. A manual mark replaces the calculated value: overtime, work on a day off, an absence without leave.
// Days after today are empty: nobody has worked them yet.

const longShift = 6 * time.Hour // a shift longer than this has an unpaid break

var absenceCode = map[string]string{"vacation": "О", "sick": "Б", "training": "У", "other": "Н"}

var specRu = map[string]string{"plumber": "сантехник", "electrician": "электрик", "carpenter": "плотник", "intercom": "домофоны",
	"lift": "лифты", "cleaner": "уборка", "gas": "газ"}

const timesheetNote = "О — отпуск, Б — больничный, У — обучение, Н — другое отсутствие, П — праздник, В — выходной; * — исправлено вручную. " +
	"Часы — по графику работы за вычетом перерыва. Обозначения внутренние: форма табеля для кадрового учёта согласуется с бухгалтерией."

type tsStaff struct {
	ID    int64     `db:"id"`
	Name  string    `db:"full_name"`
	Role  string    `db:"role"`
	Spec  *string   `db:"specialization"`
	Week  Week      `db:"week_hours"`
	Since time.Time `db:"since"` // the day the account was created: earlier days are unknown
}

type tsMark struct {
	StaffID int64   `db:"staff_id"`
	Day     string  `db:"day"`
	Hours   float64 `db:"hours"`
	Comment *string `db:"comment"`
}

type tsCell struct {
	hours  float64
	code   string // О Б У Н П В, empty: working hours
	manual bool
	empty  bool // future, or before the staff member was added
}

// shiftHours is the paid length of a shift: long shifts have a break.
func shiftHours(h *[2]string, breakMin int) float64 {
	if h == nil {
		return 0
	}
	a, err1 := time.Parse("15:04", h[0])
	b, err2 := time.Parse("15:04", h[1])
	if err1 != nil || err2 != nil || !b.After(a) {
		return 0
	}
	d := b.Sub(a)
	if d > longShift {
		d -= time.Duration(breakMin) * time.Minute
	}
	return math.Round(d.Hours()*100) / 100
}

func (s *Service) timesheetTables(ctx context.Context, f TableFilter, houses, complexes []int64) ([]Table, error) {
	loc := s.cfg.Location
	from, to := s.period(f.ReportFilter)
	rows, _ := s.db.Query(ctx, `SELECT id, full_name, role, specialization, week_hours, (created_at AT TIME ZONE $4)::date::timestamp AS since FROM staff s
		WHERE (s.active OR EXISTS (SELECT 1 FROM timesheet_marks t WHERE t.staff_id = s.id AND t.day BETWEEN $5 AND $6))
		  AND ($1 = 0 OR s.id = $1) AND (s.role <> 'admin' OR $3) AND (s.role = 'admin' OR `+workerInScope("s.id", "$2")+`)
		ORDER BY s.role = 'admin', s.role = 'dispatcher', s.full_name`, f.StaffID, complexes, f.Scope.All() && complexes == nil, loc.String(), from, to)
	staff, err := pgx.CollectRows(rows, pgx.RowToStructByName[tsStaff])
	if err != nil {
		return nil, err
	}
	rows, _ = s.db.Query(ctx, `SELECT staff_id, to_char(day, 'YYYY-MM-DD') AS day, hours::float8 AS hours, comment FROM timesheet_marks WHERE day BETWEEN $1 AND $2`, from, to)
	marksList, err := pgx.CollectRows(rows, pgx.RowToStructByName[tsMark])
	if err != nil {
		return nil, err
	}
	type key struct {
		staff int64
		day   string
	}
	marks := map[key]tsMark{}
	for _, m := range marksList {
		marks[key{m.StaffID, m.Day}] = m
	}
	// one row per day of absence and per holiday
	absences, holidays := map[key]string{}, map[string]bool{}
	rows, _ = s.db.Query(ctx, `SELECT a.staff_id, to_char(d, 'YYYY-MM-DD'), a.kind FROM staff_absences a
		CROSS JOIN LATERAL generate_series(GREATEST(a.date_from, $1::date), LEAST(a.date_to, $2::date), interval '1 day') d WHERE a.date_to >= $1::date AND a.date_from <= $2::date ORDER BY a.id`, from, to)
	var id int64
	var day, kind string
	if _, err := pgx.ForEachRow(rows, []any{&id, &day, &kind}, func() error { absences[key{id, day}] = absenceCode[kind]; return nil }); err != nil {
		return nil, err
	}
	rows, _ = s.db.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD') FROM holidays WHERE day BETWEEN $1 AND $2`, from, to)
	if _, err := pgx.ForEachRow(rows, []any{&day}, func() error { holidays[day] = true; return nil }); err != nil {
		return nil, err
	}
	// hours on requests and finished requests, for comparison with the schedule
	type fact struct {
		hours float64
		done  int64
	}
	facts := map[int64]fact{}
	var hours float64
	var done int64
	rows, _ = s.db.Query(ctx, `SELECT s.id, COALESCE((SELECT round((extract(epoch FROM sum(w.until - w.since)) / 3600)::numeric, 1) FROM request_work w WHERE w.staff_id = s.id AND w.since >= $1 AND w.since < $2), 0)::float8,
		(SELECT count(*) FROM requests r WHERE r.assignee_id = s.id AND r.status = 'closed' AND r.closed_at >= $1 AND r.closed_at < $2) FROM staff s`, f.From, f.To)
	if _, err := pgx.ForEachRow(rows, []any{&id, &hours, &done}, func() error { facts[id] = fact{hours, done}; return nil }); err != nil {
		return nil, err
	}

	breakMin := s.Settings(ctx).BreakMin
	today := time.Now().In(loc).Format("2006-01-02")
	var days []time.Time
	for d := f.From.In(loc); d.Before(f.To); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	cell := func(st tsStaff, d time.Time) tsCell {
		iso := d.Format("2006-01-02")
		if m, ok := marks[key{st.ID, iso}]; ok {
			return tsCell{hours: m.Hours, manual: true}
		}
		if iso > today || iso < st.Since.Format("2006-01-02") {
			return tsCell{empty: true}
		}
		if a := absences[key{st.ID, iso}]; a != "" {
			return tsCell{code: a}
		}
		weekday := (int(d.Weekday()) + 6) % 7
		var shift *[2]string
		if weekday < len(st.Week) {
			shift = st.Week[weekday]
		}
		switch {
		case shift == nil:
			return tsCell{code: "В"}
		case holidays[iso]:
			return tsCell{code: "П"}
		}
		return tsCell{hours: shiftHours(shift, breakMin)}
	}

	byDay := len(days) <= 31
	t := Table{Title: "Табель", RowKind: "staff", Rows: [][]any{}, Note: timesheetNote}
	cols := []tcol{{"name", "ФИО", office.Text, false}, {"job", "Должность", office.Text, false}}
	weekdays := []string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}
	months := []string{}
	if byDay {
		for _, d := range days {
			cols = append(cols, tcol{"d" + d.Format("2006-01-02"), d.Format("02.01") + " " + weekdays[d.Weekday()], office.Text, false})
		}
	} else {
		for _, d := range days {
			if m := d.Format("2006-01"); len(months) == 0 || months[len(months)-1] != m {
				months = append(months, m)
				cols = append(cols, tcol{"m" + m, d.Format("01.2006") + ", ч", office.Qty, true})
			}
		}
	}
	cols = append(cols, tcol{"days", "Дней", office.Int, true}, tcol{"hours", "Часов", office.Qty, true}, tcol{"vacation", "Отпуск, дн.", office.Int, true},
		tcol{"sick", "Больничный, дн.", office.Int, true}, tcol{"other", "Другое, дн.", office.Int, true}, tcol{"onRequests", "Из них на заявках, ч", office.Qty, true}, tcol{"done", "Закрыто заявок", office.Int, true})
	var changes [][]any
	for _, st := range staff {
		job := specRu[deref(st.Spec)]
		switch st.Role {
		case "dispatcher":
			job = "диспетчер"
		case "admin":
			job = "администратор"
		case "worker":
			job = strings.TrimSpace("мастер " + job)
		}
		row := []any{st.Name, job}
		var worked, vacation, sick, other int64
		var total float64
		perMonth := map[string]float64{}
		for _, d := range days {
			c := cell(st, d)
			switch {
			case c.empty:
			case c.code == "О":
				vacation++
			case c.code == "Б":
				sick++
			case c.code == "У" || c.code == "Н":
				other++
			}
			if c.hours > 0 {
				worked++
				total += c.hours
				perMonth[d.Format("2006-01")] += c.hours
			}
			if c.manual {
				m := marks[key{st.ID, d.Format("2006-01-02")}]
				changes = append(changes, []any{st.Name, d, m.Hours, m.Comment})
			}
			if !byDay {
				continue
			}
			switch {
			case c.empty:
				row = append(row, nil)
			case c.manual:
				row = append(row, strings.Replace(fmtQty(c.hours), ".", ",", 1)+"*")
			case c.code != "":
				row = append(row, c.code)
			default:
				row = append(row, c.hours)
			}
		}
		for _, m := range months {
			row = append(row, math.Round(perMonth[m]*100)/100)
		}
		fct := facts[st.ID]
		t.Rows = append(t.Rows, append(row, worked, math.Round(total*100)/100, vacation, sick, other, fct.hours, fct.done))
		t.RowIDs = append(t.RowIDs, st.ID)
	}
	for _, c := range cols {
		t.Columns = append(t.Columns, office.Column{Key: c.key, Title: c.title, Type: c.typ})
	}
	t.sum(cols)
	out := []Table{t}
	if len(changes) > 0 {
		out = append(out, Table{Title: "Ручные исправления", Rows: changes, Columns: []office.Column{{Key: "name", Title: "ФИО", Type: office.Text},
			{Key: "day", Title: "День", Type: office.Date}, {Key: "hours", Title: "Часов", Type: office.Qty}, {Key: "comment", Title: "Причина", Type: office.Text}}})
	}
	return out, nil
}

type TimesheetMark struct {
	StaffID int64    `json:"staffId"`
	Day     string   `json:"day"`
	Hours   *float64 `json:"hours"` // null: back to the calculated value
	Comment string   `json:"comment"`
}

// SetTimesheetMark corrects one day of the timesheet by hand.
func (s *Service) SetTimesheetMark(ctx context.Context, actor Actor, in TimesheetMark, sc Scope) error {
	day, err := time.ParseInLocation("2006-01-02", in.Day, s.cfg.Location)
	if err != nil {
		return invalid("День: ГГГГ-ММ-ДД")
	}
	if day.After(time.Now()) {
		return invalid("Этот день ещё не наступил")
	}
	if ok, err := s.StaffInScope(ctx, sc, in.StaffID); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	if in.Hours == nil {
		_, err := s.db.Exec(ctx, `DELETE FROM timesheet_marks WHERE staff_id = $1 AND day = $2`, in.StaffID, in.Day)
		return err
	}
	if *in.Hours < 0 || *in.Hours > 24 {
		return invalid("Часов в дне — от 0 до 24")
	}
	if strings.TrimSpace(in.Comment) == "" {
		return invalid("Укажите причину исправления")
	}
	_, err = s.db.Exec(ctx, `INSERT INTO timesheet_marks (staff_id, day, hours, comment, updated_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (staff_id, day) DO UPDATE SET hours = EXCLUDED.hours, comment = EXCLUDED.comment, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		in.StaffID, in.Day, *in.Hours, strings.TrimSpace(in.Comment), actor.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrNotFound
	}
	return err
}
