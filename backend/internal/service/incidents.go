package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

type Incident struct {
	ID            int64      `json:"id" db:"id"`
	Kind          string     `json:"kind" db:"kind"`
	ComplexID     *int64     `json:"complexId" db:"complex_id"` // set: one residential complex (and maybe one house of it)
	ComplexName   *string    `json:"complexName" db:"complex_name"`
	HouseID       *int64     `json:"houseId" db:"house_id"`
	HouseName     *string    `json:"houseName" db:"house_name"`
	Entrance      *string    `json:"entrance" db:"entrance"`
	CatalogNodeID *int64     `json:"catalogNodeId" db:"catalog_node_id"`
	CategoryRu    *string    `json:"categoryRu" db:"category_ru"`
	TitleUz       string     `json:"titleUz" db:"title_uz"`
	TitleRu       string     `json:"titleRu" db:"title_ru"`
	BodyUz        *string    `json:"bodyUz" db:"body_uz"`
	BodyRu        *string    `json:"bodyRu" db:"body_ru"`
	EndsAt        *time.Time `json:"endsAt" db:"ends_at"`
	Status        string     `json:"status" db:"status"`
	Notified      bool       `json:"notified" db:"notified"`
	ResolutionUz  *string    `json:"resolutionUz" db:"resolution_uz"`
	ResolutionRu  *string    `json:"resolutionRu" db:"resolution_ru"`
	CreatedAt     time.Time  `json:"createdAt" db:"created_at"`
	ResolvedAt    *time.Time `json:"resolvedAt" db:"resolved_at"`
	Requests      int        `json:"requests" db:"requests"`
	Followers     int        `json:"followers" db:"followers"`
	Following     bool       `json:"following" db:"following"` // for the resident who asks
}

const incidentSelect = `
SELECT i.id, i.kind, i.complex_id, cx.name AS complex_name, i.house_id, h.name AS house_name, i.entrance, i.catalog_node_id, c.title_ru AS category_ru,
       i.title_uz, i.title_ru, i.body_uz, i.body_ru, i.ends_at, i.status, i.notified, i.resolution_uz, i.resolution_ru,
       i.created_at, i.resolved_at,
       (SELECT count(*) FROM requests r WHERE r.incident_id = i.id)::int AS requests,
       (SELECT count(*) FROM followers f WHERE f.incident_id = i.id)::int AS followers,
       EXISTS(SELECT 1 FROM followers f WHERE f.incident_id = i.id AND f.tg_user_id = $1) AS following
FROM incidents i
LEFT JOIN complexes cx ON cx.id = i.complex_id
LEFT JOIN houses h ON h.id = i.house_id
LEFT JOIN catalog_nodes c ON c.id = i.catalog_node_id`

// Incidents lists incidents for staff: active ones, or the latest resolved ones too;
// those of the complexes of the scope and those for every house.
func (s *Service) Incidents(ctx context.Context, withResolved bool, sc Scope) ([]Incident, error) {
	rows, _ := s.db.Query(ctx, incidentSelect+`
		WHERE (i.status = 'active' OR ($2 AND i.resolved_at > now() - interval '30 days')) AND `+incidentInScope("$3")+`
		ORDER BY i.status, i.created_at DESC`, int64(0), withResolved, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Incident])
}

// ResidentIncidents lists active incidents and announcements that cover any premise linked to the resident.
func (s *Service) ResidentIncidents(ctx context.Context, residentID int64) ([]Incident, error) {
	rows, _ := s.db.Query(ctx, incidentSelect+`
		WHERE i.status = 'active' AND ((i.house_id IS NULL AND i.complex_id IS NULL) OR EXISTS(
			SELECT 1 FROM resident_premises rp JOIN premises p ON p.id = rp.premise_id JOIN houses h ON h.id = p.house_id
			WHERE rp.tg_user_id = $1 AND (i.house_id IS NULL OR p.house_id = i.house_id) AND (i.complex_id IS NULL OR h.complex_id = i.complex_id)
			  AND (i.entrance IS NULL OR p.entrance = i.entrance)))
		ORDER BY i.kind, i.created_at DESC`, residentID)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Incident])
}

type IncidentInput struct {
	Kind          string     `json:"kind"`
	ComplexID     *int64     `json:"complexId"` // the whole complex; with HouseID it is taken from the house
	HouseID       *int64     `json:"houseId"`
	Entrance      string     `json:"entrance"`
	CatalogNodeID *int64     `json:"catalogNodeId"`
	TitleUz       string     `json:"titleUz"`
	TitleRu       string     `json:"titleRu"`
	BodyUz        string     `json:"bodyUz"`
	BodyRu        string     `json:"bodyRu"`
	EndsAt        *time.Time `json:"endsAt"`
	Notify        bool       `json:"notify"` // send to residents of the scope in Telegram
}

// CreateIncident publishes an incident or announcement for a house (or its entrance), a whole complex or, for
// administrators only, every house.
func (s *Service) CreateIncident(ctx context.Context, actor Actor, in IncidentInput, sc Scope) (int64, error) {
	in.TitleUz, in.TitleRu, in.Entrance = strings.TrimSpace(in.TitleUz), strings.TrimSpace(in.TitleRu), strings.TrimSpace(in.Entrance)
	if in.Kind != "incident" && in.Kind != "announcement" {
		return 0, invalid("Укажите тип: инцидент или объявление")
	}
	if in.TitleUz == "" || in.TitleRu == "" {
		return 0, invalid("Укажите заголовок на узбекском и русском")
	}
	if in.Entrance != "" && in.HouseID == nil {
		return 0, invalid("Подъезд указывается вместе с домом")
	}
	switch {
	case in.HouseID != nil:
		var c int64
		if err := s.db.QueryRow(ctx, `SELECT complex_id FROM houses WHERE id = $1`, *in.HouseID).Scan(&c); err != nil || !sc.Has(c) {
			return 0, invalid("Дом не найден")
		}
		in.ComplexID = &c
	case in.ComplexID != nil:
		if !sc.Has(*in.ComplexID) {
			return 0, invalid("ЖК не найден")
		}
	case !sc.All():
		return 0, invalid("Выберите ЖК или дом: сообщение для всех домов публикует администратор")
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO incidents (kind, complex_id, house_id, entrance, catalog_node_id, title_uz, title_ru, body_uz, body_ru, ends_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		in.Kind, in.ComplexID, in.HouseID, nullStr(in.Entrance), in.CatalogNodeID, in.TitleUz, in.TitleRu, nullStr(in.BodyUz), nullStr(in.BodyRu),
		in.EndsAt, actor.ID).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return 0, invalid("ЖК, дом или категория не найдены")
	}
	if err != nil {
		return 0, err
	}
	if in.Notify {
		if _, err := s.db.Exec(ctx, `UPDATE incidents SET notified = true WHERE id = $1`, id); err != nil {
			return 0, err
		}
		if in.Kind == "announcement" && s.quietNow(ctx, time.Now()) {
			// planned works wait for the morning; incidents go out at once
			if _, err := s.db.Exec(ctx, `UPDATE incidents SET notify_pending = true WHERE id = $1`, id); err != nil {
				return id, err
			}
		} else {
			go s.broadcastIncident(context.WithoutCancel(ctx), id)
		}
	}
	return id, nil
}

type chatLang struct {
	Chat int64
	Lang string
}

// scopeChats returns Telegram chats of residents with a verified premise in the incident scope.
func (s *Service) scopeChats(ctx context.Context, inc Incident) ([]chatLang, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT DISTINCT u.telegram_id, u.language FROM resident_premises rp
		JOIN tg_users u ON u.id = rp.tg_user_id
		JOIN premises p ON p.id = rp.premise_id
		JOIN houses h ON h.id = p.house_id
		WHERE rp.verified AND NOT u.blocked AND ($1::bigint IS NULL OR p.house_id = $1) AND ($2::text IS NULL OR p.entrance = $2)
		  AND ($3::bigint IS NULL OR h.complex_id = $3)`,
		inc.HouseID, inc.Entrance, inc.ComplexID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[chatLang])
}

func (s *Service) getIncident(ctx context.Context, id int64) (Incident, error) {
	rows, _ := s.db.Query(ctx, incidentSelect+` WHERE i.id = $2`, int64(0), id)
	inc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Incident])
	if errors.Is(err, pgx.ErrNoRows) {
		return inc, ErrNotFound
	}
	return inc, err
}

func incidentText(inc Incident, lang string, loc *time.Location) string {
	title, body := inc.TitleRu, inc.BodyRu
	if lang == i18n.UZ {
		title, body = inc.TitleUz, inc.BodyUz
	}
	icon := "⚠️"
	if inc.Kind == "announcement" {
		icon = "📢"
	}
	text := icon + " " + title
	if body != nil {
		text += "\n" + *body
	}
	if inc.EndsAt != nil {
		text += "\n" + i18n.T(lang, "incident_until", fullDate(inc.EndsAt.In(loc), lang))
	}
	return text
}

// broadcastIncident sends the incident to every resident of its scope, each in their own language.
func (s *Service) broadcastIncident(ctx context.Context, id int64) {
	inc, err := s.getIncident(ctx, id)
	if err != nil {
		slog.Warn("broadcast incident", "id", id, "err", err)
		return
	}
	chats, err := s.scopeChats(ctx, inc)
	if err != nil {
		slog.Warn("broadcast incident", "id", id, "err", err)
		return
	}
	for _, c := range chats {
		lang := i18n.Lang(c.Lang)
		s.send(ctx, &c.Chat, incidentText(inc, lang, s.cfg.Location), [][]Button{{{Text: i18n.T(lang, "btn_open_app"), WebAppPath: "/app"}}})
		if c.Chat < DemoChatFloor {
			time.Sleep(40 * time.Millisecond) // stay under Telegram's ~30 messages per second
		}
	}
	slog.Info("incident broadcast", "id", id, "recipients", len(chats))
}

// IncidentInScope: a dispatcher manages incidents of their complexes; those for every house — administrators only.
func (s *Service) IncidentInScope(ctx context.Context, sc Scope, id int64) error {
	if sc.All() {
		return nil
	}
	var complexID *int64
	err := s.db.QueryRow(ctx, `SELECT complex_id FROM incidents WHERE id = $1`, id).Scan(&complexID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if complexID == nil {
		return invalid("Сообщение для всех домов закрывает администратор")
	}
	if !sc.Has(*complexID) {
		return ErrNotFound
	}
	return nil
}

// ResolveIncident closes the incident and its open requests and tells everybody concerned.
func (s *Service) ResolveIncident(ctx context.Context, actor Actor, id int64, resolutionUz, resolutionRu string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE incidents SET status = 'resolved', resolved_at = now(), resolution_uz = $2, resolution_ru = $3
		WHERE id = $1 AND status = 'active'`, id, nullStr(resolutionUz), nullStr(resolutionRu))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	rows, _ := tx.Query(ctx, `UPDATE requests r SET status = 'closed', closed_at = now(), updated_at = now()
		FROM requests old WHERE old.id = r.id AND r.incident_id = $1 AND r.status NOT IN ('closed','cancelled')
		RETURNING r.id, old.status`, id)
	type closed struct {
		ID     int64
		Status string
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[closed])
	if err != nil {
		return err
	}
	comment := strings.TrimSpace(resolutionRu)
	for _, c := range children {
		if err := s.addEvent(ctx, tx, c.ID, actor, "incident_resolved", c.Status, string(domain.StatusClosed), comment); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	go s.notifyIncidentResolved(context.WithoutCancel(ctx), id)
	return nil
}

func (s *Service) notifyIncidentResolved(ctx context.Context, id int64) {
	inc, err := s.getIncident(ctx, id)
	if err != nil {
		return
	}
	chats := map[int64]string{}
	if inc.Notified {
		if scope, err := s.scopeChats(ctx, inc); err == nil {
			for _, c := range scope {
				chats[c.Chat] = c.Lang
			}
		}
	}
	rows, _ := s.db.Query(ctx, `
		SELECT u.telegram_id, u.language FROM followers f JOIN tg_users u ON u.id = f.tg_user_id WHERE f.incident_id = $1
		UNION
		SELECT u.telegram_id, u.language FROM requests r JOIN tg_users u ON u.id = r.tg_user_id WHERE r.incident_id = $1
		UNION
		SELECT u.telegram_id, u.language FROM followers f JOIN requests r ON r.id = f.request_id
		JOIN tg_users u ON u.id = f.tg_user_id WHERE r.incident_id = $1`, id)
	if extra, err := pgx.CollectRows(rows, pgx.RowToStructByPos[chatLang]); err == nil {
		for _, c := range extra {
			chats[c.Chat] = c.Lang
		}
	}
	for chat, l := range chats {
		lang := i18n.Lang(l)
		title, res := inc.TitleRu, inc.ResolutionRu
		if lang == i18n.UZ {
			title, res = inc.TitleUz, inc.ResolutionUz
		}
		text := i18n.T(lang, "incident_resolved", title)
		if res != nil {
			text += "\n" + *res
		}
		s.send(ctx, &chat, text, nil)
		if chat < DemoChatFloor {
			time.Sleep(40 * time.Millisecond)
		}
	}
}

// AttachRequests merges requests into an active incident (the dispatcher's mass action).
func (s *Service) AttachRequests(ctx context.Context, actor Actor, incidentID int64, requestIDs []int64, sc Scope) (int, error) {
	if len(requestIDs) == 0 {
		return 0, invalid("Выберите заявки")
	}
	var title string
	err := s.db.QueryRow(ctx, `SELECT title_ru FROM incidents WHERE id = $1 AND status = 'active'`, incidentID).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, invalid("Активный инцидент не найден")
	}
	if err != nil {
		return 0, err
	}
	rows, _ := s.db.Query(ctx, `UPDATE requests SET incident_id = $1, updated_at = now()
		WHERE id = ANY($2) AND status NOT IN ('closed','cancelled') AND incident_id IS DISTINCT FROM $1
		  AND `+premiseInScope("premise_id", "$3")+` RETURNING id`, incidentID, requestIDs, sc.param())
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.addEvent(ctx, s.db, id, actor, "incident", "", "", fmt.Sprintf("#%d %s", incidentID, title)); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (s *Service) DetachRequest(ctx context.Context, actor Actor, requestID int64) error {
	tag, err := s.db.Exec(ctx, `UPDATE requests SET incident_id = NULL, updated_at = now() WHERE id = $1 AND incident_id IS NOT NULL`, requestID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return s.addEvent(ctx, s.db, requestID, actor, "incident_detach", "", "", "")
}

// ---------- following instead of duplicates ----------

// SimilarRequests finds neighbours' open requests with the same common-area problem near the resident's premise.
func (s *Service) SimilarRequests(ctx context.Context, residentID, premiseID, nodeID int64) ([]Request, error) {
	var scope string
	err := s.db.QueryRow(ctx, `SELECT dedupe_scope FROM catalog_nodes WHERE id = $1`, nodeID).Scan(&scope)
	if errors.Is(err, pgx.ErrNoRows) || scope == "none" {
		return []Request{}, nil
	}
	if err != nil {
		return nil, err
	}
	var linked bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM resident_premises WHERE tg_user_id = $1 AND premise_id = $2)`,
		residentID, premiseID).Scan(&linked); err != nil {
		return nil, err
	}
	if !linked {
		return nil, ErrForbidden
	}
	rows, _ := s.db.Query(ctx, requestSelect+`
		JOIN premises mine ON mine.id = $2
		WHERE r.catalog_node_id = $1 AND r.status NOT IN ('closed','cancelled','resident_review')
		  AND p.house_id = mine.house_id AND ($3 = 'house' OR p.entrance IS NOT DISTINCT FROM mine.entrance)
		  AND r.tg_user_id IS DISTINCT FROM $4
		ORDER BY r.created_at LIMIT 3`, nodeID, premiseID, scope, residentID)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[Request])
	for i := range list { // neighbours' contacts are not shown
		list[i].ResidentName, list[i].ResidentPhone, list[i].ContactPhone = nil, nil, nil
	}
	return list, err
}

// FollowRequest subscribes the resident to a neighbour's request (they are told when it is done).
func (s *Service) FollowRequest(ctx context.Context, residentID, requestID int64) error {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM requests r JOIN premises p ON p.id = r.premise_id JOIN catalog_nodes c ON c.id = r.catalog_node_id
			WHERE r.id = $2 AND c.dedupe_scope <> 'none' AND r.status NOT IN ('closed','cancelled')
			  AND EXISTS(SELECT 1 FROM resident_premises rp JOIN premises mine ON mine.id = rp.premise_id
			             WHERE rp.tg_user_id = $1 AND mine.house_id = p.house_id))`, residentID, requestID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	_, err = s.db.Exec(ctx, `INSERT INTO followers (tg_user_id, request_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, residentID, requestID)
	return err
}

// FollowIncident subscribes the resident to "tell me when it is fixed".
func (s *Service) FollowIncident(ctx context.Context, residentID, incidentID int64) error {
	list, err := s.ResidentIncidents(ctx, residentID)
	if err != nil {
		return err
	}
	for _, inc := range list {
		if inc.ID == incidentID {
			_, err = s.db.Exec(ctx, `INSERT INTO followers (tg_user_id, incident_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, residentID, incidentID)
			return err
		}
	}
	return ErrNotFound
}

func (s *Service) isFollower(ctx context.Context, residentID, requestID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM followers WHERE tg_user_id = $1 AND request_id = $2)`, residentID, requestID).Scan(&ok)
	return ok, err
}

// notifyFollowers tells residents who joined a request that it is done or cancelled.
func (s *Service) notifyFollowers(ctx context.Context, r Request, key string) {
	rows, _ := s.db.Query(ctx, `SELECT u.telegram_id, u.language FROM followers f JOIN tg_users u ON u.id = f.tg_user_id
		WHERE f.request_id = $1 AND NOT u.blocked`, r.ID)
	chats, err := pgx.CollectRows(rows, pgx.RowToStructByPos[chatLang])
	if err != nil {
		return
	}
	for _, c := range chats {
		lang := i18n.Lang(c.Lang)
		s.send(ctx, &c.Chat, i18n.T(lang, key, r.ID, category(r, lang)), nil)
	}
}

// ---------- FAQ ----------

type FAQ struct {
	ID         int64   `json:"id" db:"id"`
	QuestionUz string  `json:"questionUz" db:"question_uz"`
	QuestionRu string  `json:"questionRu" db:"question_ru"`
	AnswerUz   string  `json:"answerUz" db:"answer_uz"`
	AnswerRu   string  `json:"answerRu" db:"answer_ru"`
	Sort       int     `json:"sort" db:"sort"`
	Active     bool    `json:"active" db:"active"`
	Media      []Media `json:"media" db:"-"`
}

func (s *Service) FAQ(ctx context.Context, all bool) ([]FAQ, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, question_uz, question_ru, answer_uz, answer_ru, sort, active FROM faq
		WHERE $1 OR active ORDER BY sort, id`, all)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[FAQ])
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	media, err := s.mediaOf(ctx, MediaFAQ, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Media = media[list[i].ID]
		if list[i].Media == nil {
			list[i].Media = []Media{}
		}
	}
	return list, nil
}

func (s *Service) SaveFAQ(ctx context.Context, id int64, in FAQ) (int64, error) {
	in.QuestionUz, in.QuestionRu = strings.TrimSpace(in.QuestionUz), strings.TrimSpace(in.QuestionRu)
	in.AnswerUz, in.AnswerRu = strings.TrimSpace(in.AnswerUz), strings.TrimSpace(in.AnswerRu)
	if in.QuestionUz == "" || in.QuestionRu == "" || in.AnswerUz == "" || in.AnswerRu == "" {
		return 0, invalid("Заполните вопрос и ответ на узбекском и русском")
	}
	if id == 0 {
		err := s.db.QueryRow(ctx, `INSERT INTO faq (question_uz, question_ru, answer_uz, answer_ru, sort, active)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, in.QuestionUz, in.QuestionRu, in.AnswerUz, in.AnswerRu, in.Sort, in.Active).Scan(&id)
		return id, err
	}
	tag, err := s.db.Exec(ctx, `UPDATE faq SET question_uz=$2, question_ru=$3, answer_uz=$4, answer_ru=$5, sort=$6, active=$7 WHERE id=$1`,
		id, in.QuestionUz, in.QuestionRu, in.AnswerUz, in.AnswerRu, in.Sort, in.Active)
	if err == nil && tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return id, err
}

// ---------- houses (scope selection) ----------

type House struct {
	ID          int64    `json:"id" db:"id"`
	Name        string   `json:"name" db:"name"`
	ComplexID   int64    `json:"complexId" db:"complex_id"`
	ComplexName string   `json:"complexName" db:"complex_name"`
	Entrances   []string `json:"entrances" db:"entrances"`
}

// Houses lists the houses of the complexes of the scope.
func (s *Service) Houses(ctx context.Context, sc Scope) ([]House, error) {
	rows, _ := s.db.Query(ctx, `SELECT h.id, h.name, h.complex_id, c.name AS complex_name,
		COALESCE(array_agg(DISTINCT p.entrance ORDER BY p.entrance) FILTER (WHERE p.entrance IS NOT NULL), '{}') AS entrances
		FROM houses h JOIN complexes c ON c.id = h.complex_id LEFT JOIN premises p ON p.house_id = h.id
		WHERE $1::bigint[] IS NULL OR h.complex_id = ANY($1)
		GROUP BY h.id, c.name ORDER BY c.name, h.name`, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[House])
}

var monthsRu = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
var monthsUz = [...]string{"yanvar", "fevral", "mart", "aprel", "may", "iyun", "iyul", "avgust", "sentabr", "oktabr", "noyabr", "dekabr"}

// fullDate: "1 января 2027, 17:21" / "1-yanvar 2027, 17:21" for notices that residents read later.
func fullDate(t time.Time, lang string) string {
	if lang == i18n.UZ {
		return fmt.Sprintf("%d-%s %d, %s", t.Day(), monthsUz[t.Month()-1], t.Year(), t.Format("15:04"))
	}
	return fmt.Sprintf("%d %s %d, %s", t.Day(), monthsRu[t.Month()-1], t.Year(), t.Format("15:04"))
}

// sendPendingAnnouncements broadcasts announcements held back by the quiet hours.
func (s *Service) sendPendingAnnouncements(ctx context.Context) {
	if s.quietNow(ctx, time.Now()) {
		return
	}
	rows, _ := s.db.Query(ctx, `UPDATE incidents SET notify_pending = false WHERE notify_pending AND status = 'active' RETURNING id`)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		slog.Warn("pending announcements", "err", err)
		return
	}
	for _, id := range ids {
		s.broadcastIncident(ctx, id)
	}
}
