package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

type Request struct {
	ID                 int64      `json:"id" db:"id"`
	PremiseID          int64      `json:"premiseId" db:"premise_id"`
	HouseName          string     `json:"houseName" db:"house_name"`
	ComplexID          int64      `json:"complexId" db:"complex_id"`
	ComplexName        string     `json:"complexName" db:"complex_name"`
	PremiseNumber      string     `json:"premiseNumber" db:"premise_number"`
	PremiseKind        string     `json:"premiseKind" db:"premise_kind"`
	Entrance           *string    `json:"entrance" db:"entrance"`
	Floor              *int32     `json:"floor" db:"floor"`
	CatalogNodeID      *int64     `json:"catalogNodeId" db:"catalog_node_id"`
	CategoryUz         *string    `json:"categoryUz" db:"category_uz"`
	CategoryRu         *string    `json:"categoryRu" db:"category_ru"`
	Description        string     `json:"description" db:"description"`
	Language           string     `json:"language" db:"language"`
	Priority           string     `json:"priority" db:"priority"`
	Status             string     `json:"status" db:"status"`
	WorkStage          *string    `json:"workStage" db:"work_stage"`
	PauseReason        *string    `json:"pauseReason" db:"pause_reason"`
	PauseReasonUz      *string    `json:"pauseReasonUz" db:"pause_reason_uz"`
	PauseReasonRu      *string    `json:"pauseReasonRu" db:"pause_reason_ru"`
	AssigneeID         *int64     `json:"assigneeId" db:"assignee_id"`
	AssigneeName       *string    `json:"assigneeName" db:"assignee_name"`
	Unverified         bool       `json:"unverified" db:"unverified"`
	Source             string     `json:"source" db:"source"`
	ContactPhone       *string    `json:"contactPhone" db:"contact_phone"`
	TgUserID           *int64     `json:"-" db:"tg_user_id"`
	ResidentName       *string    `json:"residentName" db:"resident_name"`
	ResidentPhone      *string    `json:"residentPhone" db:"resident_phone"`
	ResidentTelegramID *int64     `json:"-" db:"resident_telegram_id"`
	ResidentLanguage   *string    `json:"-" db:"resident_language"`
	ResidentInTelegram bool       `json:"residentInTelegram" db:"resident_in_telegram"` // can accept the work in the bot
	ReactDeadline      time.Time  `json:"reactDeadline" db:"react_deadline"`
	ResolveDeadline    time.Time  `json:"resolveDeadline" db:"resolve_deadline"`
	ReactedAt          *time.Time `json:"reactedAt" db:"reacted_at"`
	ResidentReviewAt   *time.Time `json:"residentReviewAt" db:"resident_review_at"`
	ClosedAt           *time.Time `json:"closedAt" db:"closed_at"`
	Rating             *int32     `json:"rating" db:"rating"`
	RatingComment      *string    `json:"ratingComment" db:"rating_comment"`
	ReopenCount        int32      `json:"reopenCount" db:"reopen_count"`
	CreatedAt          time.Time  `json:"createdAt" db:"created_at"`
	UpdatedAt          time.Time  `json:"updatedAt" db:"updated_at"`
	Overdue            bool       `json:"overdue" db:"overdue"`
	// paid requests (zone "owner")
	Paid            bool       `json:"paid" db:"paid"`
	ServiceTitleUz  *string    `json:"serviceTitleUz" db:"service_title_uz"`
	ServiceTitleRu  *string    `json:"serviceTitleRu" db:"service_title_ru"`
	PriceType       *string    `json:"priceType" db:"price_type"`
	AgreedPrice     *int64     `json:"agreedPrice" db:"agreed_price"`
	FinalPrice      *int64     `json:"finalPrice" db:"final_price"`
	OfferAcceptedAt *time.Time `json:"offerAcceptedAt" db:"offer_accepted_at"`
	PaymentStatus   string     `json:"paymentStatus" db:"payment_status"`
	PaymentMethod   *string    `json:"paymentMethod" db:"payment_method"`
	PaidAt          *time.Time `json:"paidAt" db:"paid_at"`
	// calendar
	VisitAt          *time.Time `json:"visitAt" db:"visit_at"`
	VisitDurationMin int        `json:"visitDurationMin" db:"visit_duration_min"`
	// mass incident this request belongs to
	IncidentID      *int64  `json:"incidentId" db:"incident_id"`
	IncidentTitleUz *string `json:"incidentTitleUz" db:"incident_title_uz"`
	IncidentTitleRu *string `json:"incidentTitleRu" db:"incident_title_ru"`
	// window chosen by the resident
	VisitAsap     bool       `json:"visitAsap" db:"visit_asap"` // the resident asked to come as soon as possible
	RatingReasons []string   `json:"ratingReasons" db:"rating_reasons"`
	PreferredFrom *time.Time `json:"preferredFrom" db:"preferred_from"`
	PreferredTo   *time.Time `json:"preferredTo" db:"preferred_to"`
	// control of closed requests by the dispatcher (after closing; the resident does not wait for it)
	CheckedAt     *time.Time `json:"checkedAt" db:"checked_at"`
	CheckedByName *string    `json:"checkedByName" db:"checked_by_name"`
	CheckRemark   *string    `json:"checkRemark" db:"check_remark"`
}

type Event struct {
	ID         int64     `json:"id" db:"id"`
	ActorKind  string    `json:"actorKind" db:"actor_kind"`
	ActorName  *string   `json:"actorName" db:"actor_name"`
	Action     string    `json:"action" db:"action"`
	FromStatus *string   `json:"fromStatus" db:"from_status"`
	ToStatus   *string   `json:"toStatus" db:"to_status"`
	Comment    *string   `json:"comment" db:"comment"`
	CreatedAt  time.Time `json:"createdAt" db:"created_at"`
}

type Attachment struct {
	ID        string    `json:"id" db:"id"`
	Kind      string    `json:"kind" db:"kind"`
	Mime      string    `json:"mime" db:"mime"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`
}

type RequestDetail struct {
	Request
	Events       []Event        `json:"events"`
	Attachments  []Attachment   `json:"attachments"`
	PaymentLinks []PaymentLink  `json:"paymentLinks"`
	Materials    []UsedMaterial `json:"materials"`
	Acts         []RequestAct   `json:"acts"`
	ReadOnly     bool           `json:"readOnly"` // a neighbour following the request
}

const requestSelect = `
SELECT r.id, r.premise_id, h.name AS house_name, h.complex_id, cx.name AS complex_name, p.number AS premise_number, p.kind AS premise_kind, p.entrance, p.floor,
       r.catalog_node_id, COALESCE(r.category_uz, c.title_uz) AS category_uz, COALESCE(r.category_ru, c.title_ru) AS category_ru,
       r.description, r.language, r.priority,
       r.status, r.work_stage, r.pause_reason, r.assignee_id, st.full_name AS assignee_name, r.unverified, r.source,
       r.contact_phone, r.tg_user_id, u.first_name AS resident_name, u.phone AS resident_phone,
       u.telegram_id AS resident_telegram_id, u.language AS resident_language, (u.telegram_id IS NOT NULL) AS resident_in_telegram,
       r.react_deadline, r.resolve_deadline, r.reacted_at, r.resident_review_at, r.closed_at, r.rating, r.rating_comment,
       r.checked_at, ck.full_name AS checked_by_name, r.check_remark,
       r.reopen_count, r.created_at, r.updated_at,
       (r.status NOT IN ('closed','cancelled') AND now() > r.resolve_deadline) AS overdue,
       r.paid, sv.title_uz AS service_title_uz, sv.title_ru AS service_title_ru, r.price_type, r.agreed_price, r.final_price,
       r.offer_accepted_at, r.payment_status, r.payment_method, r.paid_at, r.visit_at, r.visit_duration_min,
       r.incident_id, inc.title_uz AS incident_title_uz, inc.title_ru AS incident_title_ru, r.visit_asap, r.rating_reasons, r.preferred_from, r.preferred_to,
       (SELECT x.title_uz FROM reasons x WHERE x.kind = 'pause' AND x.code = r.pause_reason) AS pause_reason_uz,
       (SELECT x.title_ru FROM reasons x WHERE x.kind = 'pause' AND x.code = r.pause_reason) AS pause_reason_ru
FROM requests r
JOIN premises p ON p.id = r.premise_id
JOIN houses h ON h.id = p.house_id
JOIN complexes cx ON cx.id = h.complex_id
LEFT JOIN catalog_nodes c ON c.id = r.catalog_node_id
LEFT JOIN staff st ON st.id = r.assignee_id
LEFT JOIN staff ck ON ck.id = r.checked_by
LEFT JOIN tg_users u ON u.id = r.tg_user_id
LEFT JOIN services sv ON sv.id = r.service_id
LEFT JOIN incidents inc ON inc.id = r.incident_id`

type ListFilter struct {
	Statuses   []string
	AssigneeID int64
	ResidentID int64 // requests created by the resident or on the resident's verified premises
	Scope      Scope // complexes a dispatcher serves
	ComplexID  int64 // one complex
	Query      string
	Limit      int
}

func (s *Service) ListRequests(ctx context.Context, f ListFilter) ([]Request, error) {
	where := []string{"true"}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if len(f.Statuses) > 0 {
		where = append(where, "r.status = ANY("+arg(f.Statuses)+")")
	}
	if f.AssigneeID > 0 {
		where = append(where, "r.assignee_id = "+arg(f.AssigneeID))
	}
	if !f.Scope.All() {
		where = append(where, "h.complex_id = ANY("+arg(f.Scope.Complexes)+")")
	}
	if f.ComplexID > 0 {
		where = append(where, "h.complex_id = "+arg(f.ComplexID))
	}
	if f.ResidentID > 0 {
		p := arg(f.ResidentID)
		where = append(where, "(r.tg_user_id = "+p+" OR r.premise_id IN (SELECT premise_id FROM resident_premises WHERE tg_user_id = "+p+" AND verified AND role <> 'tenant')"+
			" OR r.id IN (SELECT request_id FROM followers WHERE tg_user_id = "+p+"))")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := arg("%" + q + "%")
		where = append(where, "(r.id::text = "+arg(strings.TrimPrefix(q, "#"))+" OR r.description ILIKE "+p+
			" OR p.number ILIKE "+p+" OR h.name ILIKE "+p+" OR r.category_ru ILIKE "+p+" OR r.category_uz ILIKE "+p+")")
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	order := " ORDER BY (r.status IN ('closed','cancelled')), r.resolve_deadline ASC"
	if f.ResidentID > 0 {
		order = " ORDER BY r.created_at DESC"
	}
	rows, _ := s.db.Query(ctx, requestSelect+" WHERE "+strings.Join(where, " AND ")+order+fmt.Sprintf(" LIMIT %d", limit), args...)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Request])
}

func (s *Service) GetRequest(ctx context.Context, id int64) (Request, error) {
	rows, _ := s.db.Query(ctx, requestSelect+" WHERE r.id = $1", id)
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Request])
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Service) RequestDetail(ctx context.Context, id int64) (RequestDetail, error) {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		return RequestDetail{}, err
	}
	d := RequestDetail{Request: r}
	rows, _ := s.db.Query(ctx, `
		SELECT e.id, e.actor_kind,
		       CASE e.actor_kind WHEN 'staff' THEN st.full_name WHEN 'resident' THEN u.first_name END AS actor_name,
		       e.action, e.from_status, e.to_status, e.comment, e.created_at
		FROM request_events e
		LEFT JOIN staff st ON e.actor_kind = 'staff' AND st.id = e.actor_id
		LEFT JOIN tg_users u ON e.actor_kind = 'resident' AND u.id = e.actor_id
		WHERE e.request_id = $1 ORDER BY e.created_at, e.id`, id)
	if d.Events, err = pgx.CollectRows(rows, pgx.RowToStructByName[Event]); err != nil {
		return d, err
	}
	rows, _ = s.db.Query(ctx, `SELECT id::text, kind, mime, created_at FROM attachments WHERE request_id = $1 ORDER BY created_at`, id)
	d.Attachments, err = pgx.CollectRows(rows, pgx.RowToStructByName[Attachment])
	if err != nil {
		return d, err
	}
	d.PaymentLinks = s.PaymentLinks(r)
	if d.Materials, err = s.requestMaterials(ctx, id); err != nil {
		return d, err
	}
	d.Acts, err = s.requestActs(ctx, id)
	return d, err
}

// CanResidentAct reports whether the resident created the request or has a verified owner/family link to its premise
// (a tenant sees only their own requests):
// such a resident sees everything and may accept, reject or cancel.
func (s *Service) CanResidentAct(ctx context.Context, residentID, requestID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM requests r WHERE r.id = $2 AND (r.tg_user_id = $1 OR r.premise_id IN
			(SELECT premise_id FROM resident_premises WHERE tg_user_id = $1 AND verified AND role <> 'tenant')))`, residentID, requestID).Scan(&ok)
	return ok, err
}

// CanResidentSee also lets a neighbour who joined the request follow its status (read only).
func (s *Service) CanResidentSee(ctx context.Context, residentID, requestID int64) (canSee, canAct bool, err error) {
	if canAct, err = s.CanResidentAct(ctx, residentID, requestID); err != nil || canAct {
		return canAct, canAct, err
	}
	canSee, err = s.isFollower(ctx, residentID, requestID)
	return canSee, false, err
}

type CreateInput struct {
	PremiseID     int64
	CatalogNodeID *int64
	Description   string
	Urgent        bool   // resident answered "yes" to the node's urgent question
	Priority      string // staff may override
	Source        string // telegram | phone | staff
	ResidentID    *int64
	StaffID       *int64
	ContactPhone  string
	PhotoCount    int
	OfferAccepted bool // resident agreed to the price of a paid service
	// Other: "Other" chosen inside a catalog branch: CatalogNodeID is that branch and the description is required.
	Other bool
	// ServiceID: ordered straight from the price list (used only without CatalogNodeID).
	ServiceID *int64
}

var defaultSLA = map[string][2]int{ // minutes: react, resolve
	"emergency": {30, 1440},
	"urgent":    {120, 1440},
	"normal":    {1440, 4320},
	"planned":   {1440, 10080},
}

func (s *Service) CreateRequest(ctx context.Context, in CreateInput) (int64, error) {
	priority, react, resolve := "normal", defaultSLA["normal"][0], defaultSLA["normal"][1]
	lang := i18n.RU
	unverified := false

	if in.ResidentID == nil { // staff: the premise comes from the search, but may have been removed meanwhile
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM premises WHERE id = $1)`, in.PremiseID).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return 0, invalid("Помещение не найдено")
		}
	}
	if in.ResidentID != nil {
		var verified *bool
		err := s.db.QueryRow(ctx, `
			SELECT rp.verified, u.language FROM tg_users u
			LEFT JOIN resident_premises rp ON rp.tg_user_id = u.id AND rp.premise_id = $2
			WHERE u.id = $1`, *in.ResidentID, in.PremiseID).Scan(&verified, &lang)
		if err != nil {
			return 0, err
		}
		if verified == nil {
			return 0, ErrForbidden // premise not linked to this resident
		}
		unverified = !*verified
	}

	var catUz, catRu, priceType *string
	var serviceID, price *int64
	paid := false
	duration := 60
	if in.CatalogNodeID != nil {
		var hasChildren, requiresPhoto, hasUrgentQ bool
		var responsibility string
		err := s.db.QueryRow(ctx, `
			SELECT n.priority, n.sla_react_min, n.sla_resolve_min, n.requires_photo, n.urgent_question_ru IS NOT NULL,
			       EXISTS(SELECT 1 FROM catalog_nodes ch WHERE ch.parent_id = n.id AND ch.active),
			       n.title_uz, n.title_ru, n.responsibility, sv.id, sv.price_type, sv.price, COALESCE(sv.duration_min, n.duration_min)
			FROM catalog_nodes n LEFT JOIN services sv ON sv.id = n.service_id AND sv.active
			WHERE n.id = $1 AND n.active`, *in.CatalogNodeID).
			Scan(&priority, &react, &resolve, &requiresPhoto, &hasUrgentQ, &hasChildren,
				&catUz, &catRu, &responsibility, &serviceID, &priceType, &price, &duration)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, invalid("Категория не найдена")
		}
		if err != nil {
			return 0, err
		}
		if hasChildren && !in.Other {
			return 0, invalid("Выберите конкретную проблему")
		}
		if in.Other {
			// free-text problem inside the branch: the dispatcher sorts it out, no price list or photo rules
			if !hasChildren {
				return 0, invalid("Выберите конкретную проблему")
			}
			if strings.TrimSpace(in.Description) == "" {
				return 0, invalid("Опишите проблему")
			}
			*catUz, *catRu = *catUz+" › Boshqa", *catRu+" › Другое"
			requiresPhoto, hasUrgentQ, serviceID, priceType, price = false, false, nil, nil, nil
			// the problem is not classified yet: the dispatcher decides who handles and who pays
			responsibility = "uk"
		}
		if requiresPhoto && in.PhotoCount == 0 && in.Source == "telegram" {
			return 0, invalid("photo_required")
		}
		if responsibility == "supplier" && in.Source == "telegram" {
			return 0, invalid("supplier_zone") // the resident is shown the supplier's contacts instead
		}
		if responsibility == "owner" {
			if priceType == nil { // no price list item: the worker prices the job on site
				estimate := "estimate"
				priceType = &estimate
			}
			paid = *priceType != "free"
			if paid && in.Source == "telegram" && !in.OfferAccepted {
				return 0, invalid("offer_required")
			}
		}
		if in.Urgent && hasUrgentQ {
			priority = "emergency"
			react, resolve = defaultSLA["emergency"][0], min(resolve, defaultSLA["emergency"][1])
		}
	} else if in.ServiceID != nil {
		var title [2]string
		var pt string
		var p int64
		err := s.db.QueryRow(ctx, `SELECT title_uz, title_ru, price_type, price, duration_min FROM services WHERE id = $1 AND active`,
			*in.ServiceID).Scan(&title[0], &title[1], &pt, &p, &duration)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, invalid("Услуга не найдена")
		}
		if err != nil {
			return 0, err
		}
		catUz, catRu, serviceID, priceType, price = &title[0], &title[1], in.ServiceID, &pt, &p
		paid = pt != "free"
		if paid && in.Source == "telegram" && !in.OfferAccepted {
			return 0, invalid("offer_required")
		}
	} else if strings.TrimSpace(in.Description) == "" {
		return 0, invalid("Опишите проблему")
	}

	if in.Priority != "" && in.StaffID != nil {
		sla, ok := defaultSLA[in.Priority]
		if !ok {
			return 0, invalid("Неизвестный приоритет")
		}
		priority, react, resolve = in.Priority, sla[0], sla[1]
	}

	now := time.Now()
	reactAt, resolveAt := now.Add(time.Duration(react)*time.Minute), now.Add(time.Duration(resolve)*time.Minute)
	if priority != "emergency" { // public holidays do not count for non-emergency deadlines
		reactAt, resolveAt = s.extendForHolidays(ctx, now, reactAt), s.extendForHolidays(ctx, now, resolveAt)
	}
	var id int64
	err := s.db.QueryRow(ctx, `
		INSERT INTO requests (premise_id, tg_user_id, created_by_staff, source, catalog_node_id, description, language,
		                      priority, unverified, contact_phone, react_deadline, resolve_deadline,
		                      category_uz, category_ru, paid, service_id, price_type, agreed_price, offer_accepted_at, visit_duration_min)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), $11, $12, $13, $14, $15, $16, $17, $18,
		        CASE WHEN $15 THEN now() END, $19) RETURNING id`,
		in.PremiseID, in.ResidentID, in.StaffID, in.Source, in.CatalogNodeID, strings.TrimSpace(in.Description), lang,
		priority, unverified, domain.NormalizePhone(in.ContactPhone),
		reactAt, resolveAt, catUz, catRu, paid, serviceID, priceType, price, duration).Scan(&id)
	if err != nil {
		return 0, err
	}
	// A new request for exactly the problem of an active incident joins that incident (and is closed with it).
	// An incident on a whole branch ("Plumbing") does not swallow other problems of that branch: the resident
	// is shown the incident and either follows it or files their own, different problem.
	if in.CatalogNodeID != nil && !in.Other {
		_, err := s.db.Exec(ctx, `
			UPDATE requests SET incident_id = (
				SELECT i.id FROM incidents i JOIN premises p ON p.id = $3
				WHERE i.status = 'active' AND i.kind = 'incident' AND i.catalog_node_id = $2
				  AND (i.house_id IS NULL OR i.house_id = p.house_id) AND (i.entrance IS NULL OR i.entrance = p.entrance)
				  AND (i.complex_id IS NULL OR i.complex_id = (SELECT complex_id FROM houses WHERE id = p.house_id))
				ORDER BY i.created_at DESC LIMIT 1)
			WHERE id = $1`, id, *in.CatalogNodeID, in.PremiseID)
		if err != nil {
			return 0, err
		}
	}

	actor := Actor{Role: domain.RoleResident}
	if in.ResidentID != nil {
		actor.ID = *in.ResidentID
	} else if in.StaffID != nil {
		actor = Actor{Role: domain.RoleDispatcher, ID: *in.StaffID}
	}
	if err := s.addEvent(ctx, s.db, id, actor, "create", "", string(domain.StatusNew), ""); err != nil {
		return 0, err
	}

	if !s.Settings(ctx).AutoPlan {
		// made while planning is off: stays with the dispatcher even if planning is switched on later
		if _, err := s.db.Exec(ctx, `UPDATE requests SET autoplan = false WHERE id = $1`, id); err != nil {
			return 0, err
		}
	}
	go s.notifyCreated(context.WithoutCancel(ctx), id)
	if in.Source != "telegram" || priority == "emergency" {
		s.autoPlanSoon(ctx, id) // the resident gets time to choose a window; the others are planned at once
	}
	return id, nil
}

type TransitionInput struct {
	Action     domain.Action `json:"action"`
	AssigneeID int64         `json:"assigneeId"`
	Comment    string        `json:"comment"`
	Reason     string        `json:"reason"` // reason code (reasons table) for pause, decline and cancel
	Rating     int           `json:"rating"`
	Amount     int64         `json:"amount"`    // final price of a paid request, set with the report
	Materials  []MaterialUse `json:"materials"` // consumables used, written off from the worker with the report
	quiet      bool          // the caller sends its own message (the planner and the calendar)
}

// reasonKindOf maps an action to the kind of reasons it offers.
var reasonKindOf = map[domain.Action]string{domain.ActPause: "pause", domain.ActDecline: "decline", domain.ActCancel: "cancel"}

// Transition applies a workflow action to a request inside a transaction and notifies participants.
func (s *Service) Transition(ctx context.Context, id int64, actor Actor, in TransitionInput) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var status domain.Status
	var assignee, owner, agreed *int64
	var paid bool
	var priceType *string
	err = tx.QueryRow(ctx, `SELECT status, assignee_id, tg_user_id, paid, price_type, agreed_price FROM requests WHERE id = $1 FOR UPDATE`, id).
		Scan(&status, &assignee, &owner, &paid, &priceType, &agreed)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	switch actor.Role {
	case domain.RoleWorker:
		if assignee == nil || *assignee != actor.ID {
			return ErrForbidden
		}
	case domain.RoleResident:
		ok, err := s.CanResidentAct(ctx, actor.ID, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrForbidden
		}
	}

	next, err := domain.Next(status, in.Action, actor.Role)
	switch {
	case errors.Is(err, domain.ErrForbidden):
		return ErrForbidden
	case errors.Is(err, domain.ErrBadTransition):
		return ErrConflict
	case err != nil:
		return invalid("Неизвестное действие")
	}

	comment := strings.TrimSpace(in.Comment)
	// A reason chosen from the list goes first in the comment the other side sees.
	if kind, ok := reasonKindOf[in.Action]; ok && in.Reason != "" {
		rsn, err := s.reason(ctx, kind, in.Reason)
		if err != nil {
			return err
		}
		if comment == "" {
			comment = rsn.TitleRu
		} else if !strings.HasPrefix(comment, rsn.TitleRu) {
			comment = rsn.TitleRu + ": " + comment
		}
	}
	exec := func(sql string, args ...any) error {
		_, err := tx.Exec(ctx, sql, append([]any{id}, args...)...)
		return err
	}
	const setStatus = `UPDATE requests SET status = $2, updated_at = now()`

	switch in.Action {
	case domain.ActAssign:
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff WHERE id = $1 AND role = 'worker' AND active)`,
			in.AssigneeID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Исполнитель не найден")
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_complexes sc JOIN houses h ON h.complex_id = sc.complex_id
			JOIN premises p ON p.house_id = h.id JOIN requests r ON r.premise_id = p.id WHERE sc.staff_id = $1 AND r.id = $2)`,
			in.AssigneeID, id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Исполнитель не обслуживает ЖК этой заявки — выберите другого или добавьте ему ЖК в «Сотрудниках»")
		}
		if status == domain.StatusInProgress || status == domain.StatusPaused {
			// handing over started work: the next worker accepts it anew, and a visit that has already begun is not theirs
			if assignee != nil && *assignee == in.AssigneeID {
				return invalid("Этот исполнитель уже работает над заявкой — выберите другого")
			}
			if err := exec(`UPDATE requests SET visit_at = NULL, visit_auto = false WHERE id = $1 AND visit_at <= now()`); err != nil {
				return err
			}
		}
		if status == domain.StatusPaused {
			if err := exec(endPause); err != nil {
				return err
			}
		}
		err = exec(setStatus+`, assignee_id = $3, work_stage = NULL WHERE id = $1`, next, in.AssigneeID)
	case domain.ActAccept:
		err = exec(setStatus+`, work_stage = 'accepted', reacted_at = COALESCE(reacted_at, now()) WHERE id = $1`, next)
	case domain.ActDecline:
		if comment == "" {
			return invalid("Укажите причину отказа")
		}
		// the visit goes with the worker; the request is back without time (the planner may place it again)
		err = exec(setStatus+`, assignee_id = NULL, work_stage = NULL, visit_at = NULL, visit_auto = false WHERE id = $1`, next)
	case domain.ActEnRoute, domain.ActOnSite, domain.ActStartWork:
		stage := map[domain.Action]string{domain.ActEnRoute: domain.StageEnRoute, domain.ActOnSite: domain.StageOnSite,
			domain.ActStartWork: domain.StageWorking}[in.Action]
		err = exec(setStatus+`, work_stage = $3, reacted_at = COALESCE(reacted_at, now()) WHERE id = $1`, next, stage)
	case domain.ActPause:
		if in.Reason == "" {
			return invalid("Укажите причину паузы")
		}
		err = exec(setStatus+`, pause_reason = $3, paused_at = now() WHERE id = $1`, next, in.Reason)
	case domain.ActResume:
		if err := exec(endPause); err != nil {
			return err
		}
		err = exec(setStatus+` WHERE id = $1`, next)
	case domain.ActReport:
		var photos int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM attachments WHERE request_id = $1 AND kind = 'after'`, id).Scan(&photos); err != nil {
			return err
		}
		if photos == 0 {
			return invalid("Добавьте фото выполненной работы")
		}
		var final *int64
		if paid {
			amount := in.Amount
			if amount <= 0 && agreed != nil && priceType != nil && *priceType == "fixed" {
				amount = *agreed
			}
			if amount <= 0 {
				return invalid("Укажите итоговую сумму к оплате")
			}
			final = &amount
		}
		if err := writeOff(ctx, tx, id, actor.ID, in.Materials); err != nil {
			return err
		}
		// straight to the resident for acceptance; the dispatcher reviews it after closing
		err = exec(setStatus+`, final_price = $3, resident_review_at = now() WHERE id = $1`, next, final)
	case domain.ActRework:
		if comment == "" {
			return invalid("Укажите, что доработать")
		}
		err = exec(setStatus+`, work_stage = 'working', reopen_count = reopen_count + 1, resident_review_at = NULL WHERE id = $1`, next)
	case domain.ActResidentAccept:
		var rating *int
		if in.Rating >= 1 && in.Rating <= 5 {
			rating = &in.Rating
		}
		err = exec(setStatus+`, closed_at = now(), rating = $3, rating_comment = NULLIF($4, ''),
			rated_at = CASE WHEN $3::int IS NOT NULL THEN now() END, `+paymentDue+` WHERE id = $1`, next, rating, comment)
	case domain.ActResidentReject:
		if comment == "" {
			return invalid("comment_required")
		}
		err = exec(setStatus+`, reopen_count = reopen_count + 1, resident_review_at = NULL WHERE id = $1`, next)
	case domain.ActAutoClose, domain.ActClose:
		err = exec(setStatus+`, closed_at = now(), `+paymentDue+` WHERE id = $1`, next)
	case domain.ActCancel:
		if actor.isStaffManager() && comment == "" {
			return invalid("Укажите причину отмены — её увидит житель")
		}
		err = exec(setStatus+`, closed_at = now() WHERE id = $1`, next)
	}
	if err != nil {
		return err
	}
	if err := s.addEvent(ctx, tx, id, actor, string(in.Action), string(status), string(next), comment); err != nil {
		return err
	}
	if in.Action == domain.ActAssign {
		if _, err := tx.Exec(ctx, `UPDATE request_events SET target_staff_id = $2
			WHERE id = (SELECT max(id) FROM request_events WHERE request_id = $1 AND action = 'assign')`, id, in.AssigneeID); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if in.Action == domain.ActResidentAccept || in.Action == domain.ActAutoClose || in.Action == domain.ActClose {
		s.recordCharge(ctx, id) // the charge goes to the personal account via the billing adapter
	}
	if !in.quiet {
		go s.notifyTransition(context.WithoutCancel(ctx), id, actor, in.Action, comment, in.Reason, assignee)
	}
	if in.Action == domain.ActDecline {
		s.autoPlanSoon(ctx, id) // to another worker: the one who declined is skipped
	}
	return nil
}

// endPause clears the pause of a request. The deadline does not run while paused for a reason marked "SLA stops"
// (no access, supplier, approval…), so it moves by the length of such a pause.
const endPause = `WITH stop AS (SELECT EXISTS(SELECT 1 FROM reasons x JOIN requests q ON q.id = $1
		WHERE x.kind = 'pause' AND x.code = q.pause_reason AND x.pauses_sla) AS yes)
	UPDATE requests SET
	react_deadline   = CASE WHEN (SELECT yes FROM stop) THEN react_deadline + (now() - paused_at) ELSE react_deadline END,
	resolve_deadline = CASE WHEN (SELECT yes FROM stop) THEN resolve_deadline + (now() - paused_at) ELSE resolve_deadline END,
	pause_reason = NULL, paused_at = NULL WHERE id = $1`

// paymentDue opens the payment of a paid request when the work is accepted.
const paymentDue = `payment_status = CASE WHEN paid AND COALESCE(final_price, 0) > 0 AND payment_status = 'none'
	THEN 'pending' ELSE payment_status END`

// RateRequest sets the rating of a closed request once (used from the bot after acceptance).
func (s *Service) RateRequest(ctx context.Context, residentID, id int64, rating int) error {
	if rating < 1 || rating > 5 {
		return invalid("rating")
	}
	// the author or a family member of the premise (whoever accepted the work in the bot)
	if ok, err := s.CanResidentAct(ctx, residentID, id); err != nil || !ok {
		if err == nil {
			err = ErrForbidden
		}
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE requests SET rating = $2, rated_at = now()
		WHERE id = $1 AND status = 'closed' AND rating IS NULL`, id, rating)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// execer is satisfied by both *pgxpool.Pool and pgx.Tx.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (s *Service) addEvent(ctx context.Context, q execer, id int64, actor Actor, action, from, to, comment string) error {
	var actorID *int64
	if actor.ID != 0 {
		actorID = &actor.ID
	}
	_, err := q.Exec(ctx, `INSERT INTO request_events (request_id, actor_kind, actor_id, action, from_status, to_status, comment)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''))`, id, actor.kind(), actorID, action, from, to, comment)
	return err
}

var allowedMime = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

// IsPhotoMime reports whether an uploaded request photo has an accepted type (detected from its content).
func IsPhotoMime(mime string) bool {
	_, ok := allowedMime[mime]
	return ok
}

// SaveAttachment stores an uploaded photo on disk and registers it for the request.
func (s *Service) SaveAttachment(ctx context.Context, requestID int64, kind, mime string, data io.Reader) (string, error) {
	if _, ok := allowedMime[mime]; !ok {
		return "", invalid("Допустимы только фото JPEG, PNG или WebP")
	}
	var id string
	if err := s.db.QueryRow(ctx, `INSERT INTO attachments (request_id, kind, mime) VALUES ($1, $2, $3) RETURNING id::text`,
		requestID, kind, mime).Scan(&id); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.cfg.FilesDir, 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(s.FilePath(id))
	if err == nil {
		_, err = io.Copy(f, data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		_, _ = s.db.Exec(ctx, `DELETE FROM attachments WHERE id = $1::uuid`, id)
		return "", err
	}
	return id, nil
}

func (s *Service) FilePath(id string) string {
	return filepath.Join(s.cfg.FilesDir, filepath.Base(id))
}

// AttachmentInfo returns mime type and request of an attachment.
func (s *Service) AttachmentInfo(ctx context.Context, id string) (mime string, requestID int64, err error) {
	if !isUUID(id) {
		return "", 0, ErrNotFound
	}
	err = s.db.QueryRow(ctx, `SELECT mime, request_id FROM attachments WHERE id = $1::uuid`, id).Scan(&mime, &requestID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// isUUID checks the canonical 8-4-4-4-12 hex form, so a malformed file id is "not found", not a database error.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'):
		default:
			return false
		}
	}
	return true
}

// LowRatingFeedback records why the resident gave 1–2 stars. A reason marked "reopens" sends the request
// back to work (within the reopen period from the settings); otherwise the managers get the complaint.
// It returns true when the request was reopened.
func (s *Service) LowRatingFeedback(ctx context.Context, residentID, id int64, codes []string, comment string) (bool, error) {
	comment = strings.TrimSpace(comment)
	if len(codes) == 0 && comment == "" {
		return false, invalid("Выберите, что не так, или напишите")
	}
	titles, reopen := []string{}, false
	for _, c := range codes {
		r, err := s.reason(ctx, "low_rating", c)
		if err != nil {
			return false, err
		}
		titles = append(titles, r.TitleRu)
		reopen = reopen || r.Reopens
	}
	text := strings.Join(titles, ", ")
	if comment != "" {
		text = strings.TrimLeft(text+": "+comment, ": ")
	}

	if ok, err := s.CanResidentAct(ctx, residentID, id); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return false, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var rating *int
	var closedAt *time.Time
	var reasons []string
	err = tx.QueryRow(ctx, `SELECT rating, closed_at, rating_reasons FROM requests
		WHERE id = $1 AND status = 'closed' FOR UPDATE`, id).Scan(&rating, &closedAt, &reasons)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if rating == nil || *rating > 2 || reasons != nil {
		return false, ErrConflict // feedback only once and only for a low rating
	}
	days := s.Settings(ctx).ReopenDays
	reopen = reopen && closedAt != nil && time.Since(*closedAt) <= time.Duration(days)*24*time.Hour
	if _, err := tx.Exec(ctx, `UPDATE requests SET rating_reasons = $2,
		rating_comment = CASE WHEN $3 = '' THEN rating_comment ELSE concat_ws(' · ', rating_comment, $3) END WHERE id = $1`,
		id, append([]string{}, codes...), comment); err != nil {
		return false, err
	}
	actor := Actor{Role: domain.RoleResident, ID: residentID}
	if reopen {
		// back in work: the next closing gets its own control by the dispatcher
		if _, err := tx.Exec(ctx, `UPDATE requests SET status = 'returned', closed_at = NULL, resident_review_at = NULL,
			checked_at = NULL, checked_by = NULL, check_remark = NULL,
			reopen_count = reopen_count + 1, work_stage = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return false, err
		}
		if err := s.addEvent(ctx, tx, id, actor, "reopen", string(domain.StatusClosed), string(domain.StatusReturned), text); err != nil {
			return false, err
		}
	} else if err := s.addEvent(ctx, tx, id, actor, "low_rating", "", "", fmt.Sprintf("%d★ %s", *rating, text)); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	stars := *rating
	go s.notifyManagers(context.WithoutCancel(ctx), s.requestComplex(ctx, id), func(l string) string {
		if reopen {
			return i18n.T(l, "staff_reopened", id, stars, text)
		}
		return i18n.T(l, "staff_low_rating", stars, id, text)
	})
	return reopen, nil
}
