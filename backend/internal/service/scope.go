package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/domain"
)

// ---------- residential complexes (ЖК) and what a staff member may see ----------
//
// Houses belong to residential complexes. Dispatchers and workers serve a list of complexes: a dispatcher sees
// and manages only the requests, residents' verifications, incidents and workers of those complexes; a worker is
// assigned (by hand or by the planner) only there. Administrators and the system see everything.

// Scope is the set of complexes a staff member works with. Complexes == nil: every complex.
type Scope struct {
	Complexes []int64
}

// All reports whether the scope has no limits (administrators, the system).
func (sc Scope) All() bool { return sc.Complexes == nil }

// Has reports whether the complex is in the scope.
func (sc Scope) Has(complexID int64) bool {
	return sc.All() || slices.Contains(sc.Complexes, complexID)
}

// param is the SQL value of the scope: NULL for "everything", otherwise the array of complexes (maybe empty).
func (sc Scope) param() any {
	if sc.All() {
		return nil
	}
	return sc.Complexes
}

// premiseInScope is an SQL condition: the premise column belongs to a complex of the scope passed as placeholder p.
func premiseInScope(col, p string) string {
	return "(" + p + "::bigint[] IS NULL OR " + col + " IN (SELECT sp.id FROM premises sp JOIN houses sh ON sh.id = sp.house_id WHERE sh.complex_id = ANY(" + p + ")))"
}

// workerInScope is an SQL condition: the staff column serves at least one complex of the scope p.
func workerInScope(col, p string) string {
	return "(" + p + "::bigint[] IS NULL OR " + col + " IN (SELECT ss.staff_id FROM staff_complexes ss WHERE ss.complex_id = ANY(" + p + ")))"
}

// incidentInScope is an SQL condition on incidents "i": it covers a complex of the scope p, or every house
// (announcements for the whole management company are shown to every dispatcher).
func incidentInScope(p string) string {
	return "(" + p + "::bigint[] IS NULL OR i.complex_id IS NULL OR i.complex_id = ANY(" + p + "))"
}

// StaffScope returns the complexes the actor works with: administrators and the system see every complex.
func (s *Service) StaffScope(ctx context.Context, actor Actor) (Scope, error) {
	if actor.Role != domain.RoleDispatcher && actor.Role != domain.RoleWorker {
		return Scope{}, nil
	}
	rows, _ := s.db.Query(ctx, `SELECT complex_id FROM staff_complexes WHERE staff_id = $1 ORDER BY complex_id`, actor.ID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if ids == nil {
		ids = []int64{}
	}
	return Scope{Complexes: ids}, err
}

// RequestInScope hides requests of other complexes: ErrNotFound, so a dispatcher does not learn they exist.
func (s *Service) RequestInScope(ctx context.Context, sc Scope, id int64) error {
	if sc.All() {
		return nil
	}
	var complexID int64
	err := s.db.QueryRow(ctx, `SELECT h.complex_id FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id
		WHERE r.id = $1`, id).Scan(&complexID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !sc.Has(complexID)) {
		return ErrNotFound
	}
	return err
}

// PremiseInScope reports whether the premise exists and belongs to a complex of the scope.
func (s *Service) PremiseInScope(ctx context.Context, sc Scope, premiseID int64) (bool, error) {
	var complexID int64
	err := s.db.QueryRow(ctx, `SELECT h.complex_id FROM premises p JOIN houses h ON h.id = p.house_id WHERE p.id = $1`, premiseID).Scan(&complexID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && sc.Has(complexID), err
}

// HouseInScope reports whether the house exists and belongs to a complex of the scope.
func (s *Service) HouseInScope(ctx context.Context, sc Scope, houseID int64) (bool, error) {
	var complexID int64
	err := s.db.QueryRow(ctx, `SELECT complex_id FROM houses WHERE id = $1`, houseID).Scan(&complexID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && sc.Has(complexID), err
}

// StaffInScope reports whether a worker or dispatcher shares a complex with the scope (administrators: always).
func (s *Service) StaffInScope(ctx context.Context, sc Scope, staffID int64) (bool, error) {
	if sc.All() {
		return true, nil // the action itself reports an unknown staff member
	}
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff s WHERE s.id = $1 AND `+workerInScope("s.id", "$2")+`)`,
		staffID, sc.param()).Scan(&ok)
	return ok, err
}

// requestComplex returns the complex of the request's premise (nil if the request is gone).
func (s *Service) requestComplex(ctx context.Context, id int64) *int64 {
	var c int64
	if err := s.db.QueryRow(ctx, `SELECT h.complex_id FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id
		WHERE r.id = $1`, id).Scan(&c); err != nil {
		return nil
	}
	return &c
}

// ---------- the administrator's list of complexes ----------

type ComplexHouse struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Premises int    `json:"premises"`
}

type Complex struct {
	ID          int64          `json:"id" db:"id"`
	Name        string         `json:"name" db:"name"`
	Houses      []ComplexHouse `json:"houses" db:"houses"`
	Dispatchers []string       `json:"dispatchers" db:"dispatchers"` // active dispatchers serving the complex
	Workers     int            `json:"workers" db:"workers"`         // active workers serving the complex
}

// Complexes lists the complexes of the scope with their houses and staff.
func (s *Service) Complexes(ctx context.Context, sc Scope) ([]Complex, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT c.id, c.name,
		       COALESCE((SELECT json_agg(json_build_object('id', h.id, 'name', h.name,
		                  'premises', (SELECT count(*) FROM premises p WHERE p.house_id = h.id)) ORDER BY h.name)
		                 FROM houses h WHERE h.complex_id = c.id), '[]') AS houses,
		       COALESCE((SELECT array_agg(st.full_name ORDER BY st.full_name) FROM staff st JOIN staff_complexes sc ON sc.staff_id = st.id
		                 WHERE sc.complex_id = c.id AND st.role = 'dispatcher' AND st.active), '{}') AS dispatchers,
		       (SELECT count(*) FROM staff st JOIN staff_complexes sc ON sc.staff_id = st.id
		         WHERE sc.complex_id = c.id AND st.role = 'worker' AND st.active)::int AS workers
		FROM complexes c WHERE $1::bigint[] IS NULL OR c.id = ANY($1) ORDER BY c.name`, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Complex])
}

func complexName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", invalid("Укажите название ЖК")
	}
	if len([]rune(name)) > 120 {
		return "", invalid("Название ЖК длиннее 120 символов")
	}
	return name, nil
}

func uniqueName(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return invalid("ЖК с таким названием уже есть")
	}
	return err
}

func (s *Service) CreateComplex(ctx context.Context, name string) (int64, error) {
	name, err := complexName(name)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO complexes (name) VALUES ($1) RETURNING id`, name).Scan(&id)
	return id, uniqueName(err)
}

func (s *Service) RenameComplex(ctx context.Context, id int64, name string) error {
	name, err := complexName(name)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE complexes SET name = $2 WHERE id = $1`, id, name)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return uniqueName(err)
}

// DeleteComplex removes an empty complex (its houses must be moved first).
func (s *Service) DeleteComplex(ctx context.Context, id int64) error {
	var houses int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM houses WHERE complex_id = $1`, id).Scan(&houses); err != nil {
		return err
	}
	if houses > 0 {
		return invalid("В ЖК есть дома — сначала перенесите их в другой ЖК")
	}
	var stocked int
	if err := s.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock WHERE complex_id = $1 AND qty > 0)
		+ (SELECT count(*) FROM tools WHERE complex_id = $1 AND status <> 'written_off')`, id).Scan(&stocked); err != nil {
		return err
	}
	if stocked > 0 {
		return invalid("На складе ЖК есть материалы или инструмент — сначала переместите их на другой склад")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE incidents SET complex_id = NULL WHERE complex_id = $1 AND status = 'resolved'`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock WHERE complex_id = $1 AND qty = 0`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM complexes WHERE id = $1`, id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return invalid("ЖК нельзя удалить: по нему есть активное объявление или история склада — его можно переименовать")
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// MoveHouse puts a house into another complex. Staff of the old complex lose its requests, so open requests
// assigned to workers who do not serve the new complex block the move.
func (s *Service) MoveHouse(ctx context.Context, houseID, complexID int64) error {
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM complexes WHERE id = $1)`, complexID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return invalid("ЖК не найден")
	}
	var stuck int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM requests r JOIN premises p ON p.id = r.premise_id
		WHERE p.house_id = $1 AND r.assignee_id IS NOT NULL AND r.status IN ('assigned','in_progress','paused')
		  AND r.assignee_id NOT IN (SELECT staff_id FROM staff_complexes WHERE complex_id = $2)`, houseID, complexID).Scan(&stuck); err != nil {
		return err
	}
	if stuck > 0 {
		return invalid("В доме %d заявок в работе у мастеров, которые не обслуживают новый ЖК — добавьте им этот ЖК или переназначьте заявки", stuck)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE houses SET complex_id = $2 WHERE id = $1`, houseID, complexID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	// announcements of this house follow it to the new complex
	if _, err := tx.Exec(ctx, `UPDATE incidents SET complex_id = $2 WHERE house_id = $1`, houseID, complexID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// setStaffComplexes replaces the complexes a dispatcher or worker serves.
func setStaffComplexes(ctx context.Context, tx pgx.Tx, staffID int64, ids []int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM staff_complexes WHERE staff_id = $1`, staffID); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO staff_complexes (staff_id, complex_id) SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING`, staffID, ids)
	return err
}

// checkComplexes validates the complexes chosen for a staff member: dispatchers and workers need at least one.
func (s *Service) checkComplexes(ctx context.Context, role string, ids []int64) ([]int64, error) {
	if role == string(domain.RoleAdmin) {
		return nil, nil // administrators see every complex
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil, invalid("Выберите хотя бы один ЖК, который обслуживает сотрудник")
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM complexes WHERE id = ANY($1)`, ids).Scan(&n); err != nil {
		return nil, err
	}
	if n != len(ids) {
		return nil, invalid("ЖК не найден")
	}
	return ids, nil
}
