package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

func residentLang(r Request) string {
	if r.ResidentLanguage != nil {
		return i18n.Lang(*r.ResidentLanguage)
	}
	return i18n.Lang(r.Language)
}

func category(r Request, lang string) string {
	if lang == i18n.UZ && r.CategoryUz != nil {
		return *r.CategoryUz
	}
	if r.CategoryRu != nil {
		return *r.CategoryRu
	}
	d := []rune(r.Description)
	if len(d) > 60 {
		return string(d[:60]) + "…"
	}
	return string(d)
}

var premiseKinds = map[string]map[string]string{
	"apartment":  {i18n.UZ: "xonadon", i18n.RU: "кв."},
	"storage":    {i18n.UZ: "omborxona", i18n.RU: "кладовка"},
	"parking":    {i18n.UZ: "avtoturargoh", i18n.RU: "машиноместо"},
	"commercial": {i18n.UZ: "tijorat", i18n.RU: "помещение"},
}

// address formats the premise for a notification: "House, кв. 12, подъезд 2, этаж 5".
func address(r Request, lang string) string {
	kind := premiseKinds[r.PremiseKind][lang]
	if kind == "" {
		kind = "№"
	}
	s := fmt.Sprintf("%s, %s %s", r.HouseName, kind, r.PremiseNumber)
	if r.Entrance != nil && *r.Entrance != "" {
		if lang == i18n.UZ {
			s += fmt.Sprintf(", %s-podyezd", *r.Entrance)
		} else {
			s += fmt.Sprintf(", подъезд %s", *r.Entrance)
		}
	}
	if r.Floor != nil {
		if lang == i18n.UZ {
			s += fmt.Sprintf(", %d-qavat", *r.Floor)
		} else {
			s += fmt.Sprintf(", этаж %d", *r.Floor)
		}
	}
	return s
}

// FormatSum renders an amount in sum: "150 000 сум" / "150 000 so‘m".
func FormatSum(amount int64, lang string) string {
	digits := fmt.Sprint(amount)
	var out []byte
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, digits[i])
	}
	if lang == i18n.UZ {
		return string(out) + " so‘m"
	}
	return string(out) + " сум"
}

// sendPaymentDue tells the resident how much to pay and gives the checkout buttons, if online payment is set up.
func (s *Service) sendPaymentDue(ctx context.Context, r Request, lang string) {
	if r.PaymentStatus != "pending" || r.FinalPrice == nil {
		return
	}
	var buttons [][]Button
	for _, l := range s.PaymentLinks(r) {
		buttons = append(buttons, []Button{{Text: i18n.T(lang, "btn_pay_"+l.Provider), URL: l.URL}})
	}
	key := "payment_due_offline"
	if len(buttons) > 0 {
		key = "payment_due"
	}
	s.send(ctx, r.ResidentTelegramID, i18n.T(lang, key, r.ID, FormatSum(*r.FinalPrice, lang)), buttons)
}

func (s *Service) staffChat(ctx context.Context, staffID int64) (*int64, string, string) {
	var chat *int64
	var lang, name string
	if err := s.db.QueryRow(ctx, `SELECT telegram_id, language, full_name FROM staff WHERE id = $1`, staffID).Scan(&chat, &lang, &name); err != nil {
		return nil, i18n.RU, ""
	}
	return chat, lang, name
}

// notifyManagers sends a message to the administrators and to the dispatchers of the complex
// (every dispatcher when complexID is nil) who are linked to Telegram.
func (s *Service) notifyManagers(ctx context.Context, complexID *int64, text func(lang string) string) {
	rows, err := s.db.Query(ctx, `SELECT telegram_id, language FROM staff
		WHERE active AND telegram_id IS NOT NULL AND (role = 'admin' OR (role = 'dispatcher'
		  AND ($1::bigint IS NULL OR id IN (SELECT staff_id FROM staff_complexes WHERE complex_id = $1))))`, complexID)
	if err != nil {
		slog.Warn("load managers", "err", err)
		return
	}
	type chat struct {
		ID   int64
		Lang string
	}
	chats, err := pgx.CollectRows(rows, pgx.RowToStructByPos[chat])
	if err != nil {
		slog.Warn("load managers", "err", err)
		return
	}
	for _, c := range chats {
		s.send(ctx, &c.ID, text(c.Lang), nil)
	}
}

func (s *Service) notifyCreated(ctx context.Context, id int64) {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		slog.Warn("notify created", "id", id, "err", err)
		return
	}
	lang := residentLang(r)
	s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_created", r.ID, category(r, lang)),
		[][]Button{{{Text: i18n.T(lang, "btn_choose_time"), WebAppPath: fmt.Sprintf("/app?r=%d", r.ID)}}})
	if r.Priority == "emergency" {
		s.notifyManagers(ctx, &r.ComplexID, func(l string) string {
			return i18n.T(l, "staff_new_emergency", r.ID, category(r, l), address(r, l))
		})
	}
}

// notifyTransition tells the participants about an action; prev is the worker the request had before it.
func (s *Service) notifyTransition(ctx context.Context, id int64, actor Actor, action domain.Action, comment, reason string, prev *int64) {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		slog.Warn("notify transition", "id", id, "err", err)
		return
	}
	lang := residentLang(r)
	toResident := func(key string, args ...any) {
		s.send(ctx, r.ResidentTelegramID, i18n.T(lang, key, append([]any{r.ID}, args...)...), nil)
	}
	toAssignee := func(key string, args ...any) {
		if r.AssigneeID == nil {
			return
		}
		chat, l, _ := s.staffChat(ctx, *r.AssigneeID)
		s.send(ctx, chat, i18n.T(l, key, append([]any{r.ID}, args...)...), nil)
	}

	switch action {
	case domain.ActAssign:
		name := ""
		if r.AssigneeName != nil {
			name = *r.AssigneeName
		}
		s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "req_assigned", r.ID, name),
			[][]Button{{{Text: i18n.T(lang, "btn_choose_time"), WebAppPath: fmt.Sprintf("/app?r=%d", r.ID)}}})
		chat, l, _ := s.staffChat(ctx, *r.AssigneeID)
		s.send(ctx, chat, i18n.T(l, "staff_assigned", r.ID, category(r, l), address(r, l)),
			[][]Button{{{Text: i18n.T(l, "btn_open_app"), WebAppPath: fmt.Sprintf("/worker?r=%d", r.ID)}}})
		if prev != nil && *prev != *r.AssigneeID {
			old, pl, _ := s.staffChat(ctx, *prev)
			s.send(ctx, old, i18n.T(pl, "staff_unassigned", r.ID), nil)
		}
	case domain.ActEnRoute:
		toResident("req_en_route")
	case domain.ActPause:
		reason := ""
		if r.PauseReason != nil {
			reason = s.reasonTitle(ctx, "pause", *r.PauseReason, lang)
		}
		toResident("req_paused", reason)
		// most pauses need the dispatcher: material, another specialist, an approval, a new time
		s.notifyPaused(ctx, r, actor, comment)
	case domain.ActReport:
		// The resident accepts the work first; the dispatcher steps in only if the resident returns it.
		if r.ResidentTelegramID == nil {
			// taken by phone: nobody can press "accept", the dispatcher calls the resident and closes the request
			name := ""
			if r.AssigneeName != nil {
				name = *r.AssigneeName
			}
			s.notifyManagers(ctx, &r.ComplexID, func(l string) string { return i18n.T(l, "staff_report_phone", r.ID, name) })
			break
		}
		text := i18n.T(lang, "req_resident_review", r.ID)
		if r.Paid && r.FinalPrice != nil {
			text = i18n.T(lang, "req_resident_review_paid", r.ID, FormatSum(*r.FinalPrice, lang))
		}
		s.send(ctx, r.ResidentTelegramID, text, [][]Button{
			{{Text: i18n.T(lang, "btn_accept"), Data: fmt.Sprintf("acc:%d", r.ID)}},
			{{Text: i18n.T(lang, "btn_reject"), WebAppPath: fmt.Sprintf("/app?r=%d", r.ID)}},
		})
	case domain.ActRework:
		toAssignee("staff_rework", comment)
	case domain.ActResidentReject:
		s.notifyManagers(ctx, &r.ComplexID, func(l string) string { return i18n.T(l, "staff_returned", r.ID, comment) })
	case domain.ActDecline:
		_, _, name := s.staffChat(ctx, actor.ID)
		s.notifyManagers(ctx, &r.ComplexID, func(l string) string { return i18n.T(l, "staff_declined", r.ID, name, comment) })
	case domain.ActResidentAccept:
		s.sendPaymentDue(ctx, r, lang)
		s.notifyFollowers(ctx, r, "follow_done")
	case domain.ActAutoClose, domain.ActClose:
		toResident("req_closed")
		s.sendPaymentDue(ctx, r, lang)
		s.notifyFollowers(ctx, r, "follow_done")
	case domain.ActCancel:
		if actor.Role != domain.RoleResident {
			// the reason in the resident's language: the chosen reason plus the dispatcher's own words, if any
			why := comment
			if reason != "" {
				title := s.reasonTitle(ctx, "cancel", reason, lang)
				if _, rest, ok := strings.Cut(comment, ": "); ok {
					title += ": " + rest
				}
				why = title
			}
			if why != "" {
				toResident("req_cancelled_reason", why)
			} else {
				toResident("req_cancelled")
			}
		}
		s.notifyFollowers(ctx, r, "follow_cancelled")
		if actor.Role != domain.RoleWorker {
			toAssignee("staff_cancelled")
		}
	}
}

// notifyPaused tells the managers who paused the request, why, and whether the deadline keeps running.
func (s *Service) notifyPaused(ctx context.Context, r Request, actor Actor, comment string) {
	if r.PauseReason == nil {
		return // resumed or handed over in the meantime
	}
	rsn, err := s.reason(ctx, "pause", *r.PauseReason)
	if err != nil {
		slog.Warn("notify paused", "id", r.ID, "err", err)
		return
	}
	_, _, name := s.staffChat(ctx, actor.ID)
	own := strings.TrimPrefix(strings.TrimPrefix(comment, rsn.TitleRu), ": ") // the worker's own words
	s.notifyManagers(ctx, &r.ComplexID, func(l string) string {
		why, clock := rsn.TitleRu, "staff_paused_running"
		if i18n.Lang(l) == i18n.UZ {
			why = rsn.TitleUz
		}
		if own != "" {
			why += ": " + own
		}
		if rsn.PausesSLA {
			clock = "staff_paused_stopped"
		}
		return i18n.T(l, "staff_paused", r.ID, name, why) + "\n" + i18n.T(l, clock)
	})
}

// RunSLA checks deadlines every minute until ctx is cancelled:
// auto-closes requests the resident did not answer, alerts about overdue and idle emergency requests.
func (s *Service) RunSLA(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.slaTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) slaTick(ctx context.Context) {
	s.sendPendingAnnouncements(ctx)
	s.autoPlanTick(ctx)
	rows, _ := s.db.Query(ctx, `SELECT id FROM requests WHERE status = 'resident_review'
		AND resident_review_at < now() - make_interval(hours => $1)`, s.Settings(ctx).AutoCloseHours)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		slog.Warn("sla auto-close query", "err", err)
	}
	for _, id := range ids {
		if err := s.Transition(ctx, id, Actor{Role: domain.RoleSystem}, TransitionInput{Action: domain.ActAutoClose}); err != nil {
			slog.Warn("auto-close", "id", id, "err", err)
		}
	}

	rows, _ = s.db.Query(ctx, `UPDATE requests SET overdue_notified = true
		WHERE status NOT IN ('closed','cancelled','resident_review') AND resolve_deadline < now() AND NOT overdue_notified
		RETURNING id`)
	ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		slog.Warn("sla overdue query", "err", err)
	}
	for _, id := range ids {
		_ = s.addEvent(ctx, s.db, id, Actor{Role: domain.RoleSystem}, "overdue", "", "", "")
		s.notifyManagers(ctx, s.requestComplex(ctx, id), func(l string) string { return i18n.T(l, "staff_overdue", id) })
	}

	rows, _ = s.db.Query(ctx, `UPDATE requests SET emergency_alerted = true
		WHERE priority = 'emergency' AND reacted_at IS NULL AND status IN ('new','assigned')
		  AND created_at < now() - interval '10 minutes' AND NOT emergency_alerted
		RETURNING id`)
	ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		slog.Warn("sla emergency query", "err", err)
	}
	for _, id := range ids {
		s.notifyManagers(ctx, s.requestComplex(ctx, id), func(l string) string { return i18n.T(l, "staff_emergency_idle", id) })
	}
}

// reasonTitle returns the reason text in lang (the code itself if the reason is gone).
func (s *Service) reasonTitle(ctx context.Context, kind, code, lang string) string {
	var uz, ru string
	if err := s.db.QueryRow(ctx, `SELECT title_uz, title_ru FROM reasons WHERE kind = $1 AND code = $2`, kind, code).Scan(&uz, &ru); err != nil {
		return code
	}
	if lang == i18n.UZ {
		return uz
	}
	return ru
}
