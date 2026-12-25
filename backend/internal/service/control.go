package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/i18n"
)

// Control of closed requests: the resident accepts the work, the request closes, and afterwards the dispatcher
// reviews every closed request (photos, rating, how it was closed). The resident does not wait for this.

// ControlItem is a closed request with how it was closed.
type ControlItem struct {
	Request
	ClosedBy    string `json:"closedBy" db:"closed_by"` // resident_accept | auto_close | close | incident_resolved
	AfterPhotos int    `json:"afterPhotos" db:"after_photos"`
}

type ControlList struct {
	Day             string        `json:"day"`             // YYYY-MM-DD in the local time zone; empty for "all unchecked"
	Items           []ControlItem `json:"items"`           // unchecked first, then by closing time
	Unchecked       int           `json:"unchecked"`       // unchecked closed requests over all days
	UncheckedBefore int           `json:"uncheckedBefore"` // of them closed before Day
}

const controlLimit = 500

// Control lists the requests closed on day (YYYY-MM-DD, empty: today) or, with uncheckedOnly, every unchecked one.
func (s *Service) Control(ctx context.Context, day string, uncheckedOnly bool, sc Scope) (ControlList, error) {
	tz := s.cfg.Location.String()
	out := ControlList{Items: []ControlItem{}}
	if !uncheckedOnly {
		if day == "" {
			day = time.Now().In(s.cfg.Location).Format(time.DateOnly)
		} else if _, err := time.Parse(time.DateOnly, day); err != nil {
			return out, invalid("Дата в формате ГГГГ-ММ-ДД")
		}
		out.Day = day
	}

	where := `($1::bigint[] IS NULL OR h.complex_id = ANY($1)) AND r.status = 'closed' AND r.checked_at IS NULL`
	args := []any{sc.param()}
	if !uncheckedOnly {
		where = `($1::bigint[] IS NULL OR h.complex_id = ANY($1)) AND r.status = 'closed' AND (r.closed_at AT TIME ZONE $2)::date = $3::date`
		args = append(args, tz, day)
	}
	rows, _ := s.db.Query(ctx, `
		SELECT q.*,
		       COALESCE((SELECT e.action FROM request_events e WHERE e.request_id = q.id AND e.to_status = 'closed'
		                 ORDER BY e.id DESC LIMIT 1), '') AS closed_by,
		       (SELECT count(*) FROM attachments a WHERE a.request_id = q.id AND a.kind = 'after')::int AS after_photos
		FROM (`+requestSelect+` WHERE `+where+`) q
		ORDER BY (q.checked_at IS NOT NULL), q.closed_at
		LIMIT `+strconv.Itoa(controlLimit), args...)
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[ControlItem])
	if err != nil {
		return out, err
	}
	if items != nil {
		out.Items = items
	}

	err = s.db.QueryRow(ctx, `SELECT
		  count(*),
		  count(*) FILTER (WHERE $2::text <> '' AND (closed_at AT TIME ZONE $1)::date < NULLIF($2, '')::date)
		FROM requests WHERE status = 'closed' AND checked_at IS NULL AND `+premiseInScope("premise_id", "$3"), tz, out.Day, sc.param()).
		Scan(&out.Unchecked, &out.UncheckedBefore)
	return out, err
}

const maxRemark = 1000

// CheckRequest marks a closed request as reviewed by the dispatcher, with an optional remark for the worker.
// Checking again replaces the result (the history keeps every check).
func (s *Service) CheckRequest(ctx context.Context, actor Actor, id int64, remark string) error {
	remark = strings.TrimSpace(remark)
	if utf8.RuneCountInString(remark) > maxRemark {
		return invalid("Замечание длиннее %d символов", maxRemark)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var status string
	var assignee *int64
	err = tx.QueryRow(ctx, `SELECT status, assignee_id FROM requests WHERE id = $1 FOR UPDATE`, id).Scan(&status, &assignee)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "closed" {
		return ErrConflict // only closed requests are reviewed; open ones are handled in the queue
	}
	if _, err := tx.Exec(ctx, `UPDATE requests SET checked_at = now(), checked_by = $2, check_remark = NULLIF($3, '') WHERE id = $1`,
		id, actor.ID, remark); err != nil {
		return err
	}
	if err := s.addEvent(ctx, tx, id, actor, "check", "", "", remark); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if remark != "" && assignee != nil { // the remark goes to the worker who did the job
		go func(ctx context.Context) {
			chat, lang, _ := s.staffChat(ctx, *assignee)
			s.send(ctx, chat, i18n.T(lang, "staff_check_remark", id, remark), nil)
		}(context.WithoutCancel(ctx))
	}
	return nil
}
