package service

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// sectionCTE maps every catalog node to its report section: "root › child" for deeper nodes, the root itself otherwise.
const sectionCTE = `
WITH RECURSIVE tree AS (
	SELECT id, id AS root_id, NULL::bigint AS sec_id, 1 AS depth FROM catalog_nodes WHERE parent_id IS NULL
	UNION ALL
	SELECT c.id, t.root_id, CASE WHEN t.depth = 1 THEN c.id ELSE t.sec_id END, t.depth + 1
	FROM catalog_nodes c JOIN tree t ON c.parent_id = t.id),
sections AS (
	SELECT t.id AS node_id,
	       CASE WHEN t.sec_id IS NULL THEN r.title_ru ELSE r.title_ru || ' › ' || s.title_ru END AS section
	FROM tree t JOIN catalog_nodes r ON r.id = t.root_id LEFT JOIN catalog_nodes s ON s.id = t.sec_id)`

// ---------- Dashboard ----------

type Dashboard struct {
	Emergency     int `json:"emergency"`     // open emergency requests
	Overdue       int `json:"overdue"`       // open and past the resolve deadline
	Unassigned    int `json:"unassigned"`    // waiting for a worker
	Paused        int `json:"paused"`        //
	Open          int `json:"open"`          //
	CreatedToday  int `json:"createdToday"`  //
	ClosedToday   int `json:"closedToday"`   //
	Verifications int `json:"verifications"` // residents waiting for manual verification
	Incidents     int `json:"incidents"`     // active incidents and announcements
	OnShift       int `json:"onShift"`       // workers on shift right now by the schedule
	Returned      int `json:"returned"`      // returned by residents (remarks or low rating)
	LowRatings    int `json:"lowRatings"`    // ratings 1–2 in the last 7 days
	Unchecked     int `json:"unchecked"`     // closed and not yet reviewed by the dispatcher

	Attention []Request    `json:"attention"`
	Days      []DayCount   `json:"days"`     // 14 days: created and closed
	Sections  []NamedCount `json:"sections"` // created in 30 days by section
	Houses    []HouseCount `json:"houses"`   // open requests by house
}

type DayCount struct {
	Day     string `json:"day" db:"day"` // YYYY-MM-DD
	Created int    `json:"created" db:"created"`
	Closed  int    `json:"closed" db:"closed"`
}

type NamedCount struct {
	Name  string `json:"name" db:"name"`
	Count int    `json:"count" db:"count"`
}

type HouseCount struct {
	HouseID int64  `json:"houseId" db:"house_id"`
	Name    string `json:"name" db:"name"`
	Count   int    `json:"count" db:"count"`
}

const openStatuses = `('new','assigned','in_progress','paused','returned')`

// Dashboard counts what needs attention in the complexes of the scope.
func (s *Service) Dashboard(ctx context.Context, sc Scope) (Dashboard, error) {
	var d Dashboard
	tz := s.cfg.Location.String()
	err := s.db.QueryRow(ctx, `
		SELECT
		  count(*) FILTER (WHERE status IN `+openStatuses+` AND priority = 'emergency'),
		  count(*) FILTER (WHERE status IN `+openStatuses+` AND resolve_deadline < now()),
		  count(*) FILTER (WHERE status IN ('new','returned') AND assignee_id IS NULL),
		  count(*) FILTER (WHERE status = 'paused'),
		  count(*) FILTER (WHERE status IN `+openStatuses+`),
		  count(*) FILTER (WHERE (created_at AT TIME ZONE $1)::date = (now() AT TIME ZONE $1)::date),
		  count(*) FILTER (WHERE status = 'closed' AND (closed_at AT TIME ZONE $1)::date = (now() AT TIME ZONE $1)::date),
		  count(*) FILTER (WHERE status = 'returned'),
		  count(*) FILTER (WHERE rating <= 2 AND rated_at > now() - interval '7 days'),
		  count(*) FILTER (WHERE status = 'closed' AND checked_at IS NULL)
		FROM requests WHERE `+premiseInScope("premise_id", "$2"), tz, sc.param()).Scan(&d.Emergency, &d.Overdue, &d.Unassigned, &d.Paused, &d.Open, &d.CreatedToday, &d.ClosedToday,
		&d.Returned, &d.LowRatings, &d.Unchecked)
	if err != nil {
		return d, err
	}
	if err := s.db.QueryRow(ctx, `SELECT
		  (SELECT count(*) FROM verification_requests WHERE status = 'pending'
		     AND (premise_id IS NULL OR `+premiseInScope("premise_id", "$2")+`)),
		  (SELECT count(*) FROM incidents i WHERE status = 'active' AND `+incidentInScope("$2")+`),
		  (SELECT count(*) FROM staff st WHERE st.role = 'worker' AND st.active AND `+workerInScope("st.id", "$2")+`
		     AND jsonb_typeof(st.week_hours -> (extract(isodow FROM now() AT TIME ZONE $1)::int - 1)) = 'array'
		     AND (now() AT TIME ZONE $1)::time BETWEEN (st.week_hours -> (extract(isodow FROM now() AT TIME ZONE $1)::int - 1) ->> 0)::time
		                                           AND (st.week_hours -> (extract(isodow FROM now() AT TIME ZONE $1)::int - 1) ->> 1)::time
		     AND NOT EXISTS (SELECT 1 FROM staff_absences a WHERE a.staff_id = st.id
		                     AND (now() AT TIME ZONE $1)::date BETWEEN a.date_from AND a.date_to))`, tz, sc.param()).
		Scan(&d.Verifications, &d.Incidents, &d.OnShift); err != nil {
		return d, err
	}

	// also work done on requests taken by phone: the resident cannot accept it in Telegram, the dispatcher calls
	rows, _ := s.db.Query(ctx, requestSelect+` WHERE ($1::bigint[] IS NULL OR h.complex_id = ANY($1)) AND ((r.status IN `+openStatuses+`
		AND (r.resolve_deadline < now() OR r.priority = 'emergency' OR r.status = 'returned'
		     OR (r.assignee_id IS NULL AND r.react_deadline < now() + interval '1 hour')))
		OR (r.status = 'resident_review' AND u.telegram_id IS NULL))
		ORDER BY (r.priority = 'emergency') DESC, r.resolve_deadline LIMIT 12`, sc.param())
	if d.Attention, err = pgx.CollectRows(rows, pgx.RowToStructByName[Request]); err != nil {
		return d, err
	}

	rows, _ = s.db.Query(ctx, `
		SELECT to_char(day, 'YYYY-MM-DD') AS day,
		  (SELECT count(*) FROM requests WHERE (created_at AT TIME ZONE $1)::date = day AND `+premiseInScope("premise_id", "$2")+`)::int AS created,
		  (SELECT count(*) FROM requests WHERE status = 'closed' AND (closed_at AT TIME ZONE $1)::date = day
		     AND `+premiseInScope("premise_id", "$2")+`)::int AS closed
		FROM generate_series((now() AT TIME ZONE $1)::date - 13, (now() AT TIME ZONE $1)::date, interval '1 day') AS day`, tz, sc.param())
	if d.Days, err = pgx.CollectRows(rows, pgx.RowToStructByName[DayCount]); err != nil {
		return d, err
	}

	rows, _ = s.db.Query(ctx, sectionCTE+`
		SELECT COALESCE(sc.section, 'Без категории') AS name, count(*)::int AS count
		FROM requests r LEFT JOIN sections sc ON sc.node_id = r.catalog_node_id
		WHERE r.created_at > now() - interval '30 days' AND `+premiseInScope("r.premise_id", "$1")+`
		GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 10`, sc.param())
	if d.Sections, err = pgx.CollectRows(rows, pgx.RowToStructByName[NamedCount]); err != nil {
		return d, err
	}

	rows, _ = s.db.Query(ctx, `
		SELECT h.id AS house_id, h.name, count(*)::int AS count
		FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id
		WHERE r.status IN `+openStatuses+` AND ($1::bigint[] IS NULL OR h.complex_id = ANY($1))
		GROUP BY h.id, h.name ORDER BY 3 DESC, 2 LIMIT 15`, sc.param())
	d.Houses, err = pgx.CollectRows(rows, pgx.RowToStructByName[HouseCount])
	return d, err
}

// ---------- Reports ----------

type ReportFilter struct {
	From      time.Time // inclusive
	To        time.Time // exclusive
	HouseID   int64
	ComplexID int64
	Scope     Scope // a dispatcher's report covers only the complexes they serve
}

// reportScope returns the houses and complexes a report covers (nil: everything).
func (s *Service) reportScope(ctx context.Context, f ReportFilter) (houses, complexes []int64, err error) {
	if f.HouseID == 0 && f.ComplexID == 0 && f.Scope.All() {
		return nil, nil, nil
	}
	rows, _ := s.db.Query(ctx, `SELECT id, complex_id FROM houses WHERE ($1 = 0 OR id = $1) AND ($2 = 0 OR complex_id = $2)
		AND ($3::bigint[] IS NULL OR complex_id = ANY($3)) ORDER BY id`, f.HouseID, f.ComplexID, f.Scope.param())
	type hc struct{ House, Complex int64 }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[hc])
	houses, complexes = []int64{}, []int64{}
	for _, x := range list {
		houses = append(houses, x.House)
		if !slices.Contains(complexes, x.Complex) {
			complexes = append(complexes, x.Complex)
		}
	}
	return houses, complexes, err
}

type Report struct {
	From string `json:"from"`
	To   string `json:"to"` // inclusive, for display

	Created         int      `json:"created"`
	Closed          int      `json:"closed"`
	Cancelled       int      `json:"cancelled"`
	ReactedInTime   *float64 `json:"reactedInTime"`   // share of reacted requests that reacted before the deadline, %
	ReactMedianMin  *float64 `json:"reactMedianMin"`  // created -> worker accepted / left
	DoneInTime      *float64 `json:"doneInTime"`      // share of closed requests closed before the resolve deadline, %
	DoneMedianMin   *float64 `json:"doneMedianMin"`   // created -> closed
	AvgRating       *float64 `json:"avgRating"`       //
	Ratings         int      `json:"ratings"`         // number of ratings
	Reopened        int      `json:"reopened"`        // requests returned by residents at least once
	Emergencies     int      `json:"emergencies"`     //
	EmergencyArrive *float64 `json:"emergencyArrive"` // median created -> worker on site for emergencies, minutes
	OverdueNow      int      `json:"overdueNow"`      // of the filtered house(s), now
	OpenNow         int      `json:"openNow"`

	Weeks    []WeekCount     `json:"weeks"`
	Stars    [5]int          `json:"stars"` // ratings 1..5
	Sources  []NamedCount    `json:"sources"`
	Statuses []NamedCount    `json:"statuses"`
	Sections []SectionReport `json:"sections"`
	Workers  []WorkerReport  `json:"workers"`
	Houses   []HouseReport   `json:"houses"`
}

type WeekCount struct {
	Week    string `json:"week" db:"week"` // Monday, YYYY-MM-DD
	Created int    `json:"created" db:"created"`
	Closed  int    `json:"closed" db:"closed"`
}

type SectionReport struct {
	Name          string   `json:"name" db:"name"`
	Created       int      `json:"created" db:"created"`
	Closed        int      `json:"closed" db:"closed"`
	DoneMedianMin *float64 `json:"doneMedianMin" db:"done_median_min"`
	DoneInTime    *float64 `json:"doneInTime" db:"done_in_time"`
	AvgRating     *float64 `json:"avgRating" db:"avg_rating"`
}

type WorkerReport struct {
	ID           int64    `json:"id" db:"id"`
	Name         string   `json:"name" db:"name"`
	Assigned     int      `json:"assigned" db:"assigned"`             // assignments received in the period
	Accepted     int      `json:"accepted" db:"accepted"`             // accepted by the worker
	Declined     int      `json:"declined" db:"declined"`             // refused
	Closed       int      `json:"closed" db:"closed"`                 // closed requests where the worker was the assignee
	ArriveMedian *float64 `json:"arriveMedianMin" db:"arrive_median"` // accepted -> on site, minutes
	DoneInTime   *float64 `json:"doneInTime" db:"done_in_time"`
	AvgRating    *float64 `json:"avgRating" db:"avg_rating"`
	Ratings      int      `json:"ratings" db:"ratings"`
	LowRatings   int      `json:"lowRatings" db:"low_ratings"`
	Reopened     int      `json:"reopened" db:"reopened"`
	OpenNow      int      `json:"openNow" db:"open_now"`
}

type HouseReport struct {
	ID         int64    `json:"id" db:"id"`
	Name       string   `json:"name" db:"name"`
	Created    int      `json:"created" db:"created"`
	Closed     int      `json:"closed" db:"closed"`
	OpenNow    int      `json:"openNow" db:"open_now"`
	OverdueNow int      `json:"overdueNow" db:"overdue_now"`
	DoneInTime *float64 `json:"doneInTime" db:"done_in_time"`
	AvgRating  *float64 `json:"avgRating" db:"avg_rating"`
}

// scope is the set of requests a report counts: created in [from, to) on the filtered house.
const scope = `
	scope AS (
		SELECT r.* FROM requests r JOIN premises p ON p.id = r.premise_id
		WHERE r.created_at >= $1 AND r.created_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)))`

func (s *Service) Report(ctx context.Context, f ReportFilter) (Report, error) {
	rep := Report{From: f.From.In(s.cfg.Location).Format("2006-01-02"), To: f.To.Add(-time.Second).In(s.cfg.Location).Format("2006-01-02")}
	houses, complexes, err := s.reportScope(ctx, f)
	if err != nil {
		return rep, err
	}
	args := []any{f.From, f.To, houses}
	err = s.db.QueryRow(ctx, `WITH`+scope+`,
		arrive AS (
			SELECT r.id, min(e.created_at) - r.created_at AS dt FROM scope r
			JOIN request_events e ON e.request_id = r.id AND e.action = 'on_site'
			WHERE r.priority = 'emergency' GROUP BY r.id, r.created_at)
		SELECT
		  count(*),
		  count(*) FILTER (WHERE status = 'closed'),
		  count(*) FILTER (WHERE status = 'cancelled'),
		  round(100.0 * count(*) FILTER (WHERE reacted_at <= react_deadline) / NULLIF(count(*) FILTER (WHERE reacted_at IS NOT NULL), 0), 1)::float8,
		  (percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM reacted_at - created_at) / 60))::float8,
		  round(100.0 * count(*) FILTER (WHERE status = 'closed' AND closed_at <= resolve_deadline) / NULLIF(count(*) FILTER (WHERE status = 'closed'), 0), 1)::float8,
		  (percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM closed_at - created_at) / 60) FILTER (WHERE status = 'closed'))::float8,
		  round(avg(rating), 2)::float8,
		  count(rating),
		  count(*) FILTER (WHERE reopen_count > 0),
		  count(*) FILTER (WHERE priority = 'emergency'),
		  (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM dt) / 60) FROM arrive)::float8
		FROM scope`, args...).Scan(&rep.Created, &rep.Closed, &rep.Cancelled, &rep.ReactedInTime, &rep.ReactMedianMin,
		&rep.DoneInTime, &rep.DoneMedianMin, &rep.AvgRating, &rep.Ratings, &rep.Reopened, &rep.Emergencies, &rep.EmergencyArrive)
	if err != nil {
		return rep, err
	}
	if err := s.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE r.resolve_deadline < now()), count(*)
		FROM requests r JOIN premises p ON p.id = r.premise_id
		WHERE r.status IN `+openStatuses+` AND ($1::bigint[] IS NULL OR p.house_id = ANY($1))`, houses).Scan(&rep.OverdueNow, &rep.OpenNow); err != nil {
		return rep, err
	}

	tz := s.cfg.Location.String()
	rows, _ := s.db.Query(ctx, `WITH`+scope+`
		SELECT to_char(w, 'YYYY-MM-DD') AS week,
		  (SELECT count(*) FROM scope WHERE date_trunc('week', created_at AT TIME ZONE $4) = w)::int AS created,
		  (SELECT count(*) FROM scope WHERE status = 'closed' AND date_trunc('week', closed_at AT TIME ZONE $4) = w)::int AS closed
		FROM generate_series(date_trunc('week', $1::timestamptz AT TIME ZONE $4), $2::timestamptz AT TIME ZONE $4 - interval '1 second', interval '1 week') AS w`,
		append(args, tz)...)
	if rep.Weeks, err = pgx.CollectRows(rows, pgx.RowToStructByName[WeekCount]); err != nil {
		return rep, err
	}

	rows, _ = s.db.Query(ctx, `WITH`+scope+` SELECT rating, count(*)::int FROM scope WHERE rating IS NOT NULL GROUP BY rating`, args...)
	type kv struct {
		K int
		V int
	}
	stars, err := pgx.CollectRows(rows, pgx.RowToStructByPos[kv])
	if err != nil {
		return rep, err
	}
	for _, x := range stars {
		if x.K >= 1 && x.K <= 5 {
			rep.Stars[x.K-1] = x.V
		}
	}

	rows, _ = s.db.Query(ctx, `WITH`+scope+` SELECT source AS name, count(*)::int AS count FROM scope GROUP BY 1 ORDER BY 2 DESC`, args...)
	if rep.Sources, err = pgx.CollectRows(rows, pgx.RowToStructByName[NamedCount]); err != nil {
		return rep, err
	}
	rows, _ = s.db.Query(ctx, `WITH`+scope+` SELECT status AS name, count(*)::int AS count FROM scope GROUP BY 1 ORDER BY 2 DESC`, args...)
	if rep.Statuses, err = pgx.CollectRows(rows, pgx.RowToStructByName[NamedCount]); err != nil {
		return rep, err
	}

	rows, _ = s.db.Query(ctx, sectionCTE+`,`+scope+`
		SELECT COALESCE(sc.section, 'Без категории') AS name, count(*)::int AS created,
		  count(*) FILTER (WHERE r.status = 'closed')::int AS closed,
		  (percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM r.closed_at - r.created_at) / 60) FILTER (WHERE r.status = 'closed'))::float8 AS done_median_min,
		  round(100.0 * count(*) FILTER (WHERE r.status = 'closed' AND r.closed_at <= r.resolve_deadline) / NULLIF(count(*) FILTER (WHERE r.status = 'closed'), 0), 1)::float8 AS done_in_time,
		  round(avg(r.rating), 2)::float8 AS avg_rating
		FROM scope r LEFT JOIN sections sc ON sc.node_id = r.catalog_node_id
		GROUP BY 1 ORDER BY 2 DESC, 1`, args...)
	if rep.Sections, err = pgx.CollectRows(rows, pgx.RowToStructByName[SectionReport]); err != nil {
		return rep, err
	}

	// Workers: assignment events in the period (requests of the filtered house), closings and ratings of their requests.
	rows, _ = s.db.Query(ctx, `WITH
		ev AS (
			SELECT e.*, r.assignee_id AS current_assignee FROM request_events e
			JOIN requests r ON r.id = e.request_id JOIN premises p ON p.id = r.premise_id
			WHERE e.created_at >= $1 AND e.created_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3))),
		assigned AS (SELECT target_staff_id AS staff_id FROM ev WHERE action = 'assign'),
		arrive AS (
			SELECT a.actor_id AS staff_id, min(o.created_at) - a.created_at AS dt
			FROM ev a JOIN request_events o ON o.request_id = a.request_id AND o.action = 'on_site'
			     AND o.actor_id = a.actor_id AND o.created_at >= a.created_at
			WHERE a.action = 'accept' GROUP BY a.actor_id, a.id, a.created_at),
		done AS (
			SELECT r.* FROM requests r JOIN premises p ON p.id = r.premise_id
			WHERE r.status = 'closed' AND r.closed_at >= $1 AND r.closed_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)))
		SELECT st.id, st.full_name AS name,
		  (SELECT count(*) FROM assigned WHERE staff_id = st.id)::int AS assigned,
		  (SELECT count(*) FROM ev WHERE action = 'accept' AND actor_id = st.id)::int AS accepted,
		  (SELECT count(*) FROM ev WHERE action = 'decline' AND actor_id = st.id)::int AS declined,
		  (SELECT count(*) FROM done WHERE assignee_id = st.id)::int AS closed,
		  (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM dt) / 60) FROM arrive WHERE staff_id = st.id)::float8 AS arrive_median,
		  (SELECT round(100.0 * count(*) FILTER (WHERE closed_at <= resolve_deadline) / NULLIF(count(*), 0), 1) FROM done WHERE assignee_id = st.id)::float8 AS done_in_time,
		  (SELECT round(avg(rating), 2) FROM done WHERE assignee_id = st.id)::float8 AS avg_rating,
		  (SELECT count(rating) FROM done WHERE assignee_id = st.id)::int AS ratings,
		  (SELECT count(*) FROM done WHERE assignee_id = st.id AND rating <= 2)::int AS low_ratings,
		  (SELECT count(*) FROM ev WHERE action = 'reopen' AND current_assignee = st.id)::int AS reopened,
		  (SELECT count(*) FROM requests r JOIN premises p ON p.id = r.premise_id
		     WHERE r.assignee_id = st.id AND r.status IN `+openStatuses+` AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)))::int AS open_now
		FROM staff st WHERE st.role = 'worker'
		  AND ((st.active AND `+workerInScope("st.id", "$4")+`) OR EXISTS (SELECT 1 FROM done WHERE assignee_id = st.id))
		ORDER BY closed DESC, st.full_name`, append(args, complexes)...)
	if rep.Workers, err = pgx.CollectRows(rows, pgx.RowToStructByName[WorkerReport]); err != nil {
		return rep, err
	}

	rows, _ = s.db.Query(ctx, `WITH`+scope+`
		SELECT h.id, h.name,
		  (SELECT count(*) FROM scope r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id)::int AS created,
		  (SELECT count(*) FROM scope r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id AND r.status = 'closed')::int AS closed,
		  (SELECT count(*) FROM requests r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id AND r.status IN `+openStatuses+`)::int AS open_now,
		  (SELECT count(*) FROM requests r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id AND r.status IN `+openStatuses+`
		     AND r.resolve_deadline < now())::int AS overdue_now,
		  (SELECT round(100.0 * count(*) FILTER (WHERE r.closed_at <= r.resolve_deadline) / NULLIF(count(*), 0), 1)
		     FROM scope r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id AND r.status = 'closed')::float8 AS done_in_time,
		  (SELECT round(avg(r.rating), 2) FROM scope r JOIN premises p ON p.id = r.premise_id WHERE p.house_id = h.id)::float8 AS avg_rating
		FROM houses h WHERE $3::bigint[] IS NULL OR h.id = ANY($3) ORDER BY h.name`, args...)
	rep.Houses, err = pgx.CollectRows(rows, pgx.RowToStructByName[HouseReport])
	return rep, err
}

// HouseWork is one completed job in the quarterly house report.
type HouseWork struct {
	ID          int64      `db:"id"`
	ClosedAt    time.Time  `db:"closed_at"`
	Premise     string     `db:"premise"`
	Work        string     `db:"work"`
	Description string     `db:"description"`
	Worker      *string    `db:"worker"`
	PhotosAfter int        `db:"photos_after"`
	Rating      *int32     `db:"rating"`
	Paid        bool       `db:"paid"`
	FinalPrice  *int64     `db:"final_price"`
	CreatedAt   time.Time  `db:"created_at"`
	Deadline    time.Time  `db:"resolve_deadline"`
	ReactedAt   *time.Time `db:"reacted_at"`
}

// HouseWorks lists requests of the house closed in [from, to): what was done, by whom, photos "after", rating.
func (s *Service) HouseWorks(ctx context.Context, houseID int64, from, to time.Time) (string, []HouseWork, error) {
	var house string
	if err := s.db.QueryRow(ctx, `SELECT name FROM houses WHERE id = $1`, houseID).Scan(&house); err != nil {
		if err == pgx.ErrNoRows {
			return "", nil, ErrNotFound
		}
		return "", nil, err
	}
	rows, _ := s.db.Query(ctx, `
		SELECT r.id, r.closed_at, p.number AS premise, COALESCE(r.category_ru, 'Без категории') AS work, r.description,
		       st.full_name AS worker,
		       (SELECT count(*) FROM attachments a WHERE a.request_id = r.id AND a.kind = 'after')::int AS photos_after,
		       r.rating, r.paid, r.final_price, r.created_at, r.resolve_deadline, r.reacted_at
		FROM requests r JOIN premises p ON p.id = r.premise_id LEFT JOIN staff st ON st.id = r.assignee_id
		WHERE p.house_id = $1 AND r.status = 'closed' AND r.closed_at >= $2 AND r.closed_at < $3
		ORDER BY r.closed_at`, houseID, from, to)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[HouseWork])
	return house, list, err
}
