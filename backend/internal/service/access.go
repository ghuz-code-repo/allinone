package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
	"allinone/backend/internal/office"
)

// ---------- Access journal ----------

type ipKey struct{}

// WithIP remembers the address of the client for the journal.
func WithIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, ipKey{}, ip)
}

func ipFrom(ctx context.Context) string {
	ip, _ := ctx.Value(ipKey{}).(string)
	return ip
}

// AccessEvent is one line of the journal: whose account or access, to what, who did it and on what grounds.
type AccessEvent struct {
	Kind       string
	StaffID    int64
	ResidentID int64
	PremiseID  int64
	Actor      Actor // empty: the person themselves
	Login      string
	Channel    string
	Details    string
}

// accessKinds: the title in the cabinet and the group of the filter.
var accessKinds = map[string]struct{ title, group string }{
	"login":                 {"Вход", "logins"},
	"code_sent":             {"Отправлен код для входа", "logins"},
	"link_offered":          {"Предложено привязать Telegram", "logins"},
	"login_failed":          {"Неверный логин или пароль", "failures"},
	"code_failed":           {"Неверный код", "failures"},
	"code_not_sent":         {"Код не доставлен в Telegram", "failures"},
	"login_locked":          {"Вход закрыт после 5 ошибок", "failures"},
	"unlocked":              {"Снята блокировка входа", "staff"},
	"sessions_ended":        {"Выход на всех устройствах", "staff"},
	"password_changed":      {"Сменён пароль", "staff"},
	"telegram_linked":       {"Привязан Telegram", "staff"},
	"telegram_unlinked":     {"Отвязан Telegram", "staff"},
	"staff_created":         {"Создан сотрудник", "staff"},
	"staff_role":            {"Изменена роль", "staff"},
	"staff_off":             {"Сотрудник отключён", "staff"},
	"staff_on":              {"Сотрудник включён", "staff"},
	"access_granted":        {"Доступ открыт", "residents"},
	"access_denied":         {"Доступ не подтверждён", "residents"},
	"verification_rejected": {"Диспетчер отказал в доступе", "residents"},
	"access_revoked":        {"Доступ закрыт", "residents"},
	"owner_saved":           {"Изменён собственник", "residents"},
	"owner_removed":         {"Снят собственник", "residents"},
	"resident_blocked":      {"Житель заблокирован", "residents"},
	"resident_unblocked":    {"Житель разблокирован", "residents"},
}

// logAccess writes a line of the journal, usually in the transaction of the change itself.
func (s *Service) logAccess(ctx context.Context, q execer, e AccessEvent) error {
	var byStaff, byResident int64
	if e.Actor.Role == domain.RoleResident {
		byResident = e.Actor.ID
	} else {
		byStaff = e.Actor.ID
	}
	_, err := q.Exec(ctx, `INSERT INTO access_log (kind, staff_id, tg_user_id, premise_id, actor_staff_id, actor_tg_user_id, login, channel, ip, details)
		VALUES ($1, NULLIF($2::bigint, 0), NULLIF($3::bigint, 0), NULLIF($4::bigint, 0), NULLIF($5::bigint, 0), NULLIF($6::bigint, 0),
		        NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''))`,
		e.Kind, e.StaffID, e.ResidentID, e.PremiseID, byStaff, byResident, e.Login, e.Channel, ipFrom(ctx), e.Details)
	if err != nil {
		slog.Error("access journal", "kind", e.Kind, "err", err)
	}
	return err
}

type AccessLogFilter struct {
	From, To      *time.Time // To is exclusive
	Group         string     // logins | failures | staff | residents
	Query         string
	Limit, Offset int
}

// AccessLog returns the journal, the latest first.
func (s *Service) AccessLog(ctx context.Context, f AccessLogFilter) (Table, int, error) {
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"true"}
	if f.From != nil {
		where = append(where, "l.at >= "+arg(*f.From))
	}
	if f.To != nil {
		where = append(where, "l.at < "+arg(*f.To))
	}
	if f.Group != "" {
		kinds := []string{}
		for k, v := range accessKinds {
			if v.group == f.Group {
				kinds = append(kinds, k)
			}
		}
		where = append(where, "l.kind = ANY("+arg(kinds)+")")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := arg(q)
		where = append(where, `(st.full_name ILIKE '%' || `+p+` || '%' OR l.login ILIKE '%' || `+p+` || '%' OR u.first_name ILIKE '%' || `+p+` || '%'
			OR u.username ILIKE '%' || ltrim(`+p+`, '@') || '%' OR u.phone LIKE '%' || ltrim(`+p+`, '+') || '%' OR l.ip = `+p+` OR l.details ILIKE '%' || `+p+` || '%'
			OR h.name || ' ' || pr.number ILIKE '%' || `+p+` || '%')`)
	}
	from := `
		FROM access_log l
		LEFT JOIN staff st ON st.id = l.staff_id LEFT JOIN tg_users u ON u.id = l.tg_user_id
		LEFT JOIN premises pr ON pr.id = l.premise_id LEFT JOIN houses h ON h.id = pr.house_id
		LEFT JOIN staff ast ON ast.id = l.actor_staff_id LEFT JOIN tg_users au ON au.id = l.actor_tg_user_id
		WHERE ` + strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+from, args...).Scan(&total); err != nil {
		return Table{}, 0, err
	}
	titles := make([]string, 0, len(accessKinds))
	for k, v := range accessKinds {
		titles = append(titles, "WHEN '"+k+"' THEN '"+v.title+"'")
	}
	sort.Strings(titles)
	t, err := s.queryTable(ctx, "Журнал доступа", "", []tcol{
		{"at", "Время", office.DateTime, false}, {"event", "Событие", office.Text, false}, {"who", "Кто", office.Text, false},
		{"premise", "Помещение", office.Text, false}, {"details", "Основание, подробности", office.Text, false},
		{"actor", "Кем сделано", office.Text, false}, {"ip", "IP-адрес", office.Text, false},
	}, `SELECT l.at, CASE l.kind `+strings.Join(titles, " ")+` ELSE l.kind END,
		CASE WHEN l.tg_user_id IS NOT NULL THEN COALESCE(NULLIF(u.first_name, ''), 'житель') || COALESCE(' +' || u.phone, ' @' || NULLIF(u.username, ''), '')
		     WHEN st.id IS NOT NULL THEN st.full_name || ' (' || st.login || ')' ELSE 'логин «' || l.login || '»' END,
		CASE WHEN pr.id IS NOT NULL THEN h.name || ', ' || CASE pr.kind WHEN 'apartment' THEN 'кв. ' WHEN 'parking' THEN 'машиноместо ' WHEN 'storage' THEN 'кладовка ' ELSE 'помещение ' END || pr.number END,
		l.details, COALESCE(ast.full_name, CASE WHEN au.id IS NOT NULL THEN COALESCE(NULLIF(au.first_name, ''), 'житель') || ' (житель)' END), l.ip`+
		from+` ORDER BY l.id DESC LIMIT `+arg(f.Limit)+` OFFSET `+arg(max(f.Offset, 0)), args...)
	return t, total, err
}

// ---------- Who has access to a premise ----------

type RegistryOwner struct {
	ID    int64   `json:"id" db:"id"`
	Name  string  `json:"name" db:"name"`
	Phone *string `json:"phone" db:"phone"`
	InBot bool    `json:"inBot" db:"in_bot"`
}

type PremisePerson struct {
	ResidentID    int64     `json:"residentId" db:"id"`
	Name          string    `json:"name" db:"name"`
	Username      *string   `json:"username" db:"username"`
	Phone         *string   `json:"phone" db:"phone"`
	Role          string    `json:"role" db:"role"`
	Verified      bool      `json:"verified" db:"verified"`
	Method        *string   `json:"method" db:"method"` // phone | question (by the area, no longer used) | dispatcher | invite
	Since         time.Time `json:"since" db:"since"`
	InvitedBy     *string   `json:"invitedBy" db:"invited_by"`
	Blocked       bool      `json:"blocked" db:"blocked"`
	BlockedReason *string   `json:"blockedReason" db:"blocked_reason"`
	Owner         bool      `json:"owner" db:"owner"` // is in the registry as an owner and will get in again by phone
}

type PremiseAccess struct {
	Owners []RegistryOwner `json:"owners"`
	People []PremisePerson `json:"people"`
}

// PremiseAccess lists the owners from the registry and everybody who sees the premise in the bot.
func (s *Service) PremiseAccess(ctx context.Context, sc Scope, premiseID int64) (PremiseAccess, error) {
	var out PremiseAccess
	if err := s.premiseIn(ctx, sc, premiseID); err != nil {
		return out, err
	}
	rows, _ := s.db.Query(ctx, `SELECT o.id, o.full_name AS name, o.phone,
			EXISTS (SELECT 1 FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id
			        WHERE rp.premise_id = $1 AND rp.verified AND (u.owner_id = o.id OR u.phone = o.phone)) AS in_bot
		FROM premise_owners po JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = $1 ORDER BY o.full_name, o.id`, premiseID)
	var err error
	if out.Owners, err = pgx.CollectRows(rows, pgx.RowToStructByName[RegistryOwner]); err != nil {
		return out, err
	}
	rows, _ = s.db.Query(ctx, `SELECT u.id, COALESCE(NULLIF(u.first_name, ''), '—') AS name, NULLIF(u.username, '') AS username, u.phone, rp.role, rp.verified,
			rp.method, rp.created_at AS since, (SELECT i.first_name FROM tg_users i WHERE i.id = rp.invited_by) AS invited_by, u.blocked, u.blocked_reason,
			EXISTS (SELECT 1 FROM premise_owners po JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = $1 AND o.phone = u.phone) AS owner
		FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id
		WHERE rp.premise_id = $1 ORDER BY rp.role = 'owner' DESC, rp.created_at`, premiseID)
	out.People, err = pgx.CollectRows(rows, pgx.RowToStructByName[PremisePerson])
	return out, err
}

// premiseIn answers ErrNotFound for premises of other complexes.
func (s *Service) premiseIn(ctx context.Context, sc Scope, premiseID int64) error {
	ok, err := s.PremiseInScope(ctx, sc, premiseID)
	if err == nil && !ok {
		err = ErrNotFound
	}
	return err
}

// RevokeAccess closes the premise to a resident and to everybody they invited.
func (s *Service) RevokeAccess(ctx context.Context, actor Actor, sc Scope, premiseID, residentID int64) error {
	if err := s.premiseIn(ctx, sc, premiseID); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	gone, err := s.revoke(ctx, tx, actor, premiseID, []int64{residentID}, "")
	if err != nil {
		return err
	}
	if len(gone) == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.notifyRevoked(ctx, premiseID, gone)
	return nil
}

// revoke removes the links of the residents and of the people they invited, and their unused invitations.
func (s *Service) revoke(ctx context.Context, tx pgx.Tx, actor Actor, premiseID int64, residents []int64, why string) ([]int64, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM premise_invites WHERE premise_id = $1 AND created_by = ANY($2) AND used_at IS NULL`, premiseID, residents); err != nil {
		return nil, err
	}
	type link struct {
		ID      int64
		Role    string
		Invited bool
	}
	rows, _ := tx.Query(ctx, `DELETE FROM resident_premises WHERE premise_id = $1 AND (tg_user_id = ANY($2) OR invited_by = ANY($2))
		RETURNING tg_user_id, role, NOT (tg_user_id = ANY($2))`, premiseID, residents)
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[link])
	if err != nil {
		return nil, err
	}
	gone := make([]int64, 0, len(links))
	for _, l := range links {
		details := []string{roleTitles[l.Role]}
		if l.Invited {
			details = append(details, "вместе с тем, кто пригласил")
		}
		if why != "" {
			details = append(details, why)
		}
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "access_revoked", ResidentID: l.ID, PremiseID: premiseID, Actor: actor, Details: strings.Join(details, ", ")}); err != nil {
			return nil, err
		}
		gone = append(gone, l.ID)
	}
	return gone, nil
}

var roleTitles = map[string]string{"owner": "собственник", "family": "член семьи", "tenant": "арендатор"}

func (s *Service) notifyRevoked(ctx context.Context, premiseID int64, residents []int64) {
	for _, id := range residents {
		var chat int64
		var lang, house, number, kind string
		if err := s.db.QueryRow(ctx, `SELECT u.telegram_id, u.language, h.name, p.number, p.kind FROM tg_users u, premises p JOIN houses h ON h.id = p.house_id
			WHERE u.id = $1 AND p.id = $2`, id, premiseID).Scan(&chat, &lang, &house, &number, &kind); err != nil {
			slog.Warn("notify revoked", "resident", id, "err", err)
			continue
		}
		s.send(ctx, &chat, i18n.T(lang, "access_revoked", premiseLabel(house, number, kind, lang)), nil)
	}
}

func premiseLabel(house, number, kind, lang string) string {
	label := premiseKinds[kind][i18n.Lang(lang)]
	if label == "" {
		label = "№"
	}
	return fmt.Sprintf("%s, %s %s", house, label, number)
}

type OwnerInput struct {
	OwnerID  int64  `json:"ownerId"` // 0: a new owner of the premise
	FullName string `json:"fullName"`
	Phone    string `json:"phone"`
}

// SaveOwner adds an owner to the premise or corrects the name and the phone. The phone opens the access by itself:
// a resident with this number in Telegram gets every premise of the owner.
func (s *Service) SaveOwner(ctx context.Context, actor Actor, sc Scope, premiseID int64, in OwnerInput) error {
	if err := s.premiseIn(ctx, sc, premiseID); err != nil {
		return err
	}
	in.FullName = strings.Join(strings.Fields(in.FullName), " ")
	if in.FullName == "" {
		return invalid("Укажите ФИО собственника")
	}
	phone := domain.NormalizePhone(in.Phone)
	if strings.TrimSpace(in.Phone) != "" && len(phone) < 9 {
		return invalid("Укажите телефон полностью, например +998 90 123-45-67")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	e := AccessEvent{Kind: "owner_saved", PremiseID: premiseID, Actor: actor}
	if in.OwnerID == 0 {
		var same bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM premise_owners po JOIN owners o ON o.id = po.owner_id
			WHERE po.premise_id = $1 AND lower(o.full_name) = lower($2))`, premiseID, in.FullName).Scan(&same); err != nil {
			return err
		}
		if same {
			return invalid("Такой собственник у помещения уже есть")
		}
		// the same person may already own another premise
		err := tx.QueryRow(ctx, `SELECT id FROM owners WHERE $2 <> '' AND phone = $2 AND lower(full_name) = lower($1) ORDER BY id LIMIT 1`, in.FullName, phone).Scan(&in.OwnerID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO owners (full_name, phone) VALUES ($1, NULLIF($2, '')) RETURNING id`, in.FullName, phone).Scan(&in.OwnerID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO premise_owners (premise_id, owner_id) VALUES ($1, $2)`, premiseID, in.OwnerID); err != nil {
			return err
		}
		e.Details = "добавлен: " + in.FullName
	} else {
		var name string
		var old *string
		err := tx.QueryRow(ctx, `SELECT o.full_name, o.phone FROM premise_owners po JOIN owners o ON o.id = po.owner_id
			WHERE po.premise_id = $1 AND po.owner_id = $2 FOR UPDATE OF o`, premiseID, in.OwnerID).Scan(&name, &old)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		changes := []string{}
		if name != in.FullName {
			changes = append(changes, "ФИО: "+name+" на "+in.FullName)
		}
		if deref(old) != phone {
			changes = append(changes, "телефон: "+plus(deref(old))+" на "+plus(phone))
			var foreign bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM premise_owners po WHERE po.owner_id = $1 AND NOT `+premiseInScope("po.premise_id", "$2")+`)`,
				in.OwnerID, sc.param()).Scan(&foreign); err != nil {
				return err
			}
			if foreign {
				return invalid("У собственника есть помещения в другом ЖК. Телефон открывает доступ ко всем, поэтому его меняет администратор")
			}
		}
		if len(changes) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE owners SET full_name = $2, phone = NULLIF($3, '') WHERE id = $1`, in.OwnerID, in.FullName, phone); err != nil {
			return err
		}
		e.Details = in.FullName + ", " + strings.Join(changes, "; ")
	}
	if err := s.logAccess(ctx, tx, e); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func plus(phone string) string {
	if phone == "" {
		return "нет"
	}
	return "+" + phone
}

// RemoveOwner takes a former owner off the premise (it was sold) and closes the access
// to them, their family and tenants. Other premises of the owner stay.
func (s *Service) RemoveOwner(ctx context.Context, actor Actor, sc Scope, premiseID, ownerID int64) error {
	if err := s.premiseIn(ctx, sc, premiseID); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var name string
	err = tx.QueryRow(ctx, `DELETE FROM premise_owners po USING owners o WHERE o.id = po.owner_id AND po.premise_id = $1 AND po.owner_id = $2
		RETURNING o.full_name`, premiseID, ownerID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "owner_removed", PremiseID: premiseID, Actor: actor, Details: name}); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `SELECT u.id FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id, owners o
		WHERE rp.premise_id = $1 AND rp.role = 'owner' AND o.id = $2 AND (u.owner_id = o.id OR u.phone = o.phone)`, premiseID, ownerID)
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	gone, err := s.revoke(ctx, tx, actor, premiseID, people, "больше не собственник: "+name)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.notifyRevoked(ctx, premiseID, gone)
	return nil
}

// ---------- Blocked residents ----------

// SetResidentBlocked closes the bot and the app to a Telegram account altogether, or opens them again.
// A dispatcher can do it with people of their complexes.
func (s *Service) SetResidentBlocked(ctx context.Context, actor Actor, sc Scope, residentID int64, blocked bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if blocked && reason == "" {
		return invalid("Укажите причину блокировки")
	}
	if len([]rune(reason)) > 300 {
		return invalid("Причина длиннее 300 символов")
	}
	if !sc.All() {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM (
				SELECT premise_id FROM resident_premises WHERE tg_user_id = $1
				UNION SELECT premise_id FROM requests WHERE tg_user_id = $1
				UNION SELECT premise_id FROM verification_requests WHERE tg_user_id = $1 AND premise_id IS NOT NULL) x
			WHERE `+premiseInScope("x.premise_id", "$2")+`)`, residentID, sc.param()).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var chat int64
	var lang string
	var staff bool
	err = tx.QueryRow(ctx, `UPDATE tg_users u SET blocked = $2, blocked_at = CASE WHEN $2 THEN now() END,
			blocked_by = CASE WHEN $2 THEN $3::bigint END, blocked_reason = CASE WHEN $2 THEN $4 END
		WHERE id = $1 AND blocked <> $2 RETURNING telegram_id, language, EXISTS (SELECT 1 FROM staff st WHERE st.telegram_id = u.telegram_id AND st.active)`,
		residentID, blocked, actor.ID, reason).Scan(&chat, &lang, &staff)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	kind, text := "resident_unblocked", "account_unblocked"
	if blocked {
		kind, text = "resident_blocked", "account_blocked"
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: kind, ResidentID: residentID, Actor: actor, Details: reason}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if !staff {
		if err := s.deliver(ctx, chat, i18n.T(lang, text), nil); err != nil {
			slog.Warn("notify blocked", "resident", residentID, "err", err)
		}
	}
	return nil
}

type BlockedResident struct {
	ID       int64     `json:"id" db:"id"`
	Name     string    `json:"name" db:"name"`
	Username *string   `json:"username" db:"username"`
	Phone    *string   `json:"phone" db:"phone"`
	At       time.Time `json:"at" db:"at"`
	By       *string   `json:"by" db:"by"`
	Reason   *string   `json:"reason" db:"reason"`
}

// BlockedResidents also lists people without any premise left, who are not among the subscribers.
func (s *Service) BlockedResidents(ctx context.Context) ([]BlockedResident, error) {
	rows, _ := s.db.Query(ctx, `SELECT u.id, COALESCE(NULLIF(u.first_name, ''), '—') AS name, NULLIF(u.username, '') AS username, u.phone,
			COALESCE(u.blocked_at, u.created_at) AS at, st.full_name AS by, u.blocked_reason AS reason
		FROM tg_users u LEFT JOIN staff st ON st.id = u.blocked_by WHERE u.blocked ORDER BY u.blocked_at DESC NULLS LAST`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[BlockedResident])
}

// ResidentBlocked is checked on every request of a resident.
func (s *Service) ResidentBlocked(ctx context.Context, residentID int64) (bool, error) {
	var blocked bool
	err := s.db.QueryRow(ctx, `SELECT blocked FROM tg_users WHERE id = $1`, residentID).Scan(&blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	return blocked, err
}

// StaffCanSeeRequest: a worker sees the requests assigned to them, a dispatcher — those of their complexes.
func (s *Service) StaffCanSeeRequest(ctx context.Context, actor Actor, sc Scope, requestID int64) error {
	if actor.Role != domain.RoleWorker {
		return s.RequestInScope(ctx, sc, requestID)
	}
	var mine bool
	err := s.db.QueryRow(ctx, `SELECT assignee_id IS NOT DISTINCT FROM $2::bigint FROM requests WHERE id = $1`, requestID, actor.ID).Scan(&mine)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !mine) {
		return ErrNotFound
	}
	return err
}
