package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"allinone/backend/internal/domain"
)

type Staff struct {
	ID             int64   `json:"id" db:"id"`
	FullName       string  `json:"fullName" db:"full_name"`
	Login          string  `json:"login" db:"login"`
	Role           string  `json:"role" db:"role"`
	Specialization *string `json:"specialization" db:"specialization"`
	Phone          *string `json:"phone" db:"phone"`
	Language       string  `json:"language" db:"language"`
	Active         bool    `json:"active" db:"active"`
	TelegramLinked bool    `json:"telegramLinked" db:"telegram_linked"`
	OpenRequests   int     `json:"openRequests" db:"open_requests"`
	TelegramID     *int64  `json:"-" db:"telegram_id"`
	ItemsOnHands   int     `json:"itemsOnHands" db:"items_on_hands"`
	ComplexIDs     []int64 `json:"complexIds" db:"complex_ids"` // residential complexes served (empty for administrators: all)
	SessionVersion int     `json:"-" db:"session_version"`      // sessions of other versions are over
}

const staffSelect = `
SELECT s.id, s.full_name, s.login, s.role, s.specialization, s.phone, s.language, s.active,
       s.telegram_id IS NOT NULL AS telegram_linked, s.telegram_id, s.session_version,
       ((SELECT count(*) FROM stock h WHERE h.holder_id = s.id AND h.qty > 0) +
        (SELECT count(*) FROM tools t WHERE t.holder_id = s.id))::int AS items_on_hands,
       (SELECT count(*) FROM requests r WHERE r.assignee_id = s.id AND r.status IN ('assigned','in_progress','paused'))::int AS open_requests,
       COALESCE((SELECT array_agg(sc.complex_id ORDER BY sc.complex_id) FROM staff_complexes sc WHERE sc.staff_id = s.id), '{}') AS complex_ids
FROM staff s`

func (s *Service) GetStaff(ctx context.Context, id int64) (Staff, error) {
	rows, _ := s.db.Query(ctx, staffSelect+` WHERE s.id = $1`, id)
	st, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Staff])
	if errors.Is(err, pgx.ErrNoRows) {
		return st, ErrNotFound
	}
	return st, err
}

// StaffByTelegram finds the active staff member bound to a Telegram account.
func (s *Service) StaffByTelegram(ctx context.Context, telegramID int64) (Staff, error) {
	rows, _ := s.db.Query(ctx, staffSelect+` WHERE s.telegram_id = $1 AND s.active`, telegramID)
	st, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Staff])
	if errors.Is(err, pgx.ErrNoRows) {
		return st, ErrNotFound
	}
	return st, err
}

// SetStaffLanguage changes the interface and notification language of a staff member.
func (s *Service) SetStaffLanguage(ctx context.Context, id int64, lang string) error {
	_, err := s.db.Exec(ctx, `UPDATE staff SET language = $2 WHERE id = $1`, id, staffLang(lang))
	return err
}

func staffLang(lang string) string {
	if lang == "uz" {
		return "uz"
	}
	return "ru"
}

// ListStaff lists staff of a role (all roles: ""): those sharing a complex with the scope,
// and only those serving complexID when it is set.
func (s *Service) ListStaff(ctx context.Context, role string, sc Scope, complexID int64) ([]Staff, error) {
	q := staffSelect + ` WHERE ($1 = '' OR s.role = $1) AND ` + workerInScope("s.id", "$2") + `
		AND ($3 = 0 OR s.id IN (SELECT staff_id FROM staff_complexes WHERE complex_id = $3))
		ORDER BY s.active DESC, s.role, s.full_name`
	rows, _ := s.db.Query(ctx, q, role, sc.param(), complexID)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Staff])
}

type StaffInput struct {
	FullName       string  `json:"fullName"`
	Login          string  `json:"login"`
	Password       string  `json:"password"`
	Role           string  `json:"role"`
	Specialization string  `json:"specialization"`
	Phone          string  `json:"phone"`
	Language       string  `json:"language"`
	ComplexIDs     []int64 `json:"complexIds"` // residential complexes served; required for dispatchers and workers
}

func (s *Service) CreateStaff(ctx context.Context, actor Actor, in StaffInput) (int64, error) {
	in.Login = strings.ToLower(strings.TrimSpace(in.Login))
	if in.FullName == "" || in.Login == "" {
		return 0, invalid("Укажите ФИО и логин")
	}
	if len(in.Password) < 8 {
		return 0, invalid("Пароль должен быть не короче 8 символов")
	}
	switch domain.Role(in.Role) {
	case domain.RoleAdmin, domain.RoleDispatcher, domain.RoleWorker:
	default:
		return 0, invalid("Неизвестная роль")
	}
	in.Language = staffLang(in.Language)
	complexes, err := s.checkComplexes(ctx, in.Role, in.ComplexIDs)
	if err != nil {
		return 0, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO staff (full_name, login, password_hash, role, specialization, phone, language)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7) RETURNING id`,
		strings.TrimSpace(in.FullName), in.Login, string(hash), in.Role, in.Specialization, domain.NormalizePhone(in.Phone), in.Language).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, invalid("Логин уже занят")
	}
	if err != nil {
		return 0, err
	}
	if err := setStaffComplexes(ctx, tx, id, complexes); err != nil {
		return 0, err
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "staff_created", StaffID: id, Actor: actor, Details: staffRoles[in.Role]}); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

var staffRoles = map[string]string{"admin": "администратор", "dispatcher": "диспетчер", "worker": "исполнитель"}

// UpdateStaff edits a staff member; an empty password keeps the current one.
// A new password or role ends the person's sessions everywhere, so they sign in again.
func (s *Service) UpdateStaff(ctx context.Context, actor Actor, id int64, in StaffInput) error {
	in.FullName = strings.TrimSpace(in.FullName)
	if in.FullName == "" {
		return invalid("Укажите ФИО")
	}
	switch domain.Role(in.Role) {
	case domain.RoleAdmin, domain.RoleDispatcher, domain.RoleWorker:
	default:
		return invalid("Неизвестная роль")
	}
	if in.Password != "" && len(in.Password) < 8 {
		return invalid("Пароль должен быть не короче 8 символов")
	}
	cur, err := s.GetStaff(ctx, id)
	if err != nil {
		return err
	}
	if cur.Role != in.Role {
		if id == actor.ID {
			return invalid("Нельзя сменить роль самому себе")
		}
		if cur.Role == string(domain.RoleWorker) && cur.OpenRequests > 0 {
			return invalid("У исполнителя %d заявок в работе — сначала переназначьте их", cur.OpenRequests)
		}
	}
	if in.Role != string(domain.RoleWorker) {
		in.Specialization = ""
	}
	complexes, err := s.checkComplexes(ctx, in.Role, in.ComplexIDs)
	if err != nil {
		return err
	}
	if cur.Role == string(domain.RoleWorker) && cur.OpenRequests > 0 {
		// requests in work stay with the worker: the complexes they are in cannot be taken away
		var stuck int
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id
			WHERE r.assignee_id = $1 AND r.status IN ('assigned','in_progress','paused') AND NOT (h.complex_id = ANY($2))`,
			id, append([]int64{}, complexes...)).Scan(&stuck); err != nil {
			return err
		}
		if stuck > 0 && in.Role == string(domain.RoleWorker) {
			return invalid("У исполнителя %d заявок в работе в ЖК, который вы убираете, — сначала переназначьте их", stuck)
		}
	}
	var hash *string
	if in.Password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		v := string(h)
		hash = &v
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE staff SET full_name = $2, role = $3, specialization = NULLIF($4, ''), phone = NULLIF($5, ''),
		language = $6, password_hash = COALESCE($7, password_hash) WHERE id = $1`,
		id, in.FullName, in.Role, in.Specialization, domain.NormalizePhone(in.Phone), staffLang(in.Language), hash); err != nil {
		return err
	}
	if err := setStaffComplexes(ctx, tx, id, complexes); err != nil {
		return err
	}
	if hash != nil {
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "password_changed", StaffID: id, Login: cur.Login, Actor: actor}); err != nil {
			return err
		}
	}
	if cur.Role != in.Role {
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "staff_role", StaffID: id, Actor: actor,
			Details: staffRoles[cur.Role] + " на " + staffRoles[in.Role]}); err != nil {
			return err
		}
	}
	if hash != nil || cur.Role != in.Role {
		if err := endSessions(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetStaffActive switches a staff member off (the sessions end at once) or on again.
func (s *Service) SetStaffActive(ctx context.Context, actor Actor, id int64, active bool) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE staff SET active = $2 WHERE id = $1`, id, active); err != nil {
		return err
	}
	if err := endSessions(ctx, tx, id); err != nil {
		return err
	}
	kind := "staff_off"
	if active {
		kind = "staff_on"
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: kind, StaffID: id, Actor: actor}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EnsureAdmin creates the first administrator from ADMIN_LOGIN / ADMIN_PASSWORD when there is none.
func (s *Service) EnsureAdmin(ctx context.Context) error {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM staff WHERE role = 'admin'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if s.cfg.AdminPassword == "" {
		slog.Warn("no administrator exists; set ADMIN_PASSWORD to create one on startup")
		return nil
	}
	_, err := s.CreateStaff(ctx, Actor{}, StaffInput{FullName: "Администратор", Login: s.cfg.AdminLogin, Password: s.cfg.AdminPassword, Role: "admin"})
	if err == nil {
		slog.Info("administrator created", "login", s.cfg.AdminLogin)
	}
	return err
}

// SeedDemoStaff creates demo dispatcher and workers (SEED_DEMO=true only); they serve every complex.
func (s *Service) SeedDemoStaff(ctx context.Context) error {
	rows, _ := s.db.Query(ctx, `SELECT id FROM complexes ORDER BY id`)
	all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	demo := []StaffInput{
		{FullName: "Диспетчер Малика", Login: "dispatcher", Password: "dispatcher123", Role: "dispatcher"},
		{FullName: "Usta Bobur", Login: "usta1", Password: "worker1234", Role: "worker", Specialization: "plumber"},
		{FullName: "Usta Sardor", Login: "usta2", Password: "worker1234", Role: "worker", Specialization: "electrician"},
	}
	for _, d := range demo {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff WHERE login = $1)`, d.Login).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if d.Role != "admin" {
			d.ComplexIDs = all
		}
		if _, err := s.CreateStaff(ctx, Actor{}, d); err != nil {
			return err
		}
	}
	return nil
}
