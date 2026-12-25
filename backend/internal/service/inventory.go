package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"allinone/backend/internal/i18n"
)

// ---------- Consumables ----------
//
// Materials lie in the common warehouse of the management company, in the warehouse of a residential complex (ЖК)
// or on a worker's hands. Any dispatcher works with the common warehouse; a complex warehouse — only the dispatchers
// of that complex; administrators — everything.

// ComplexStock is the balance of a material in one complex warehouse.
type ComplexStock struct {
	ComplexID   int64   `json:"complexId"`
	ComplexName string  `json:"complexName"`
	Qty         float64 `json:"qty"`
	MinQty      float64 `json:"minQty"`
	Low         bool    `json:"low"`
}

type Material struct {
	ID           int64          `json:"id" db:"id"`
	NameUz       string         `json:"nameUz" db:"name_uz"`
	NameRu       string         `json:"nameRu" db:"name_ru"`
	Brand        string         `json:"brand" db:"brand"`      // maker: the same goods of another maker are another item
	Article      string         `json:"article" db:"article"`  // the maker's article
	GroupID      *int64         `json:"groupId" db:"group_id"` // analogues share a group
	GroupName    *string        `json:"groupName" db:"group_name"`
	Unit         string         `json:"unit" db:"unit"`
	IKPU         *string        `json:"ikpu" db:"ikpu"`
	Price        *int64         `json:"price" db:"price"`    // sale price for paid requests
	Cost         *int64         `json:"cost" db:"cost"`      // purchase price of the last receipt
	Codes        []string       `json:"codes" db:"codes"`    // bar codes bound to the item
	MinQty       float64        `json:"minQty" db:"min_qty"` // minimum of the common warehouse
	Active       bool           `json:"active" db:"active"`
	WarehouseQty float64        `json:"warehouseQty" db:"warehouse_qty"` // in the common warehouse
	OnHandsQty   float64        `json:"onHandsQty" db:"on_hands_qty"`    // on the hands of the scope's workers
	Low          bool           `json:"low" db:"low"`                    // the common warehouse is below its minimum
	Complexes    []ComplexStock `json:"complexes" db:"complexes"`        // warehouses of the scope's complexes
}

// Materials lists materials with the balances of the common warehouse and of the complex warehouses of the scope.
func (s *Service) Materials(ctx context.Context, sc Scope) ([]Material, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT m.id, m.name_uz, m.name_ru, m.brand, m.article, m.group_id, g.name_ru AS group_name, m.unit, m.ikpu, m.price, m.cost,
		       COALESCE((SELECT array_agg(c.code ORDER BY c.id) FROM item_codes c WHERE c.material_id = m.id), '{}') AS codes,
		       m.min_qty::float8 AS min_qty, m.active,
		       COALESCE(w.qty, 0)::float8 AS warehouse_qty,
		       COALESCE((SELECT sum(h.qty) FROM stock h WHERE h.material_id = m.id AND h.holder_id IS NOT NULL
		                   AND `+workerInScope("h.holder_id", "$1")+`), 0)::float8 AS on_hands_qty,
		       (m.active AND COALESCE(w.qty, 0) < m.min_qty) AS low,
		       COALESCE((SELECT json_agg(json_build_object('complexId', c.id, 'complexName', c.name,
		                   'qty', COALESCE(cs.qty, 0), 'minQty', COALESCE(cs.min_qty, 0),
		                   'low', m.active AND COALESCE(cs.qty, 0) < COALESCE(cs.min_qty, 0)) ORDER BY c.name)
		                 FROM complexes c LEFT JOIN stock cs ON cs.material_id = m.id AND cs.holder_id IS NULL AND cs.complex_id = c.id
		                 WHERE $1::bigint[] IS NULL OR c.id = ANY($1)), '[]') AS complexes
		FROM materials m LEFT JOIN material_groups g ON g.id = m.group_id
		LEFT JOIN stock w ON w.material_id = m.id AND w.holder_id IS NULL AND w.complex_id IS NULL
		ORDER BY m.active DESC, COALESCE(g.name_ru, m.name_ru), m.name_ru, m.brand`, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Material])
}

type MaterialInput struct {
	NameUz  string  `json:"nameUz"`
	NameRu  string  `json:"nameRu"`
	Brand   string  `json:"brand"`
	Article string  `json:"article"`
	Unit    string  `json:"unit"`
	IKPU    string  `json:"ikpu"`
	Price   *int64  `json:"price"`
	Cost    *int64  `json:"cost"`
	MinQty  float64 `json:"minQty"`
	Active  bool    `json:"active"`
	// AnalogOf: the same goods of another maker, 0 = none. Both items join one group; -1 leaves the group.
	AnalogOf int64  `json:"analogOf"`
	Code     string `json:"code"` // a scanned bar code to bind to the item
}

func validateMaterial(in *MaterialInput) error {
	in.NameUz, in.NameRu, in.Unit, in.IKPU = strings.TrimSpace(in.NameUz), strings.TrimSpace(in.NameRu), strings.TrimSpace(in.Unit), strings.TrimSpace(in.IKPU)
	in.Brand, in.Article = strings.TrimSpace(in.Brand), strings.TrimSpace(in.Article)
	if in.NameUz == "" || in.NameRu == "" {
		return invalid("Укажите название на узбекском и русском")
	}
	if in.Unit == "" {
		in.Unit = "шт"
	}
	if in.MinQty < 0 || (in.Price != nil && *in.Price < 0) || (in.Cost != nil && *in.Cost < 0) {
		return invalid("Количество и цена не могут быть отрицательными")
	}
	if in.IKPU != "" && (len(in.IKPU) != 17 || strings.Trim(in.IKPU, "0123456789") != "") {
		return invalid("Код ИКПУ (MXIK) — 17 цифр")
	}
	return nil
}

func (s *Service) CreateMaterial(ctx context.Context, in MaterialInput) (int64, error) {
	return s.saveMaterial(ctx, 0, in)
}

func (s *Service) UpdateMaterial(ctx context.Context, id int64, in MaterialInput) error {
	_, err := s.saveMaterial(ctx, id, in)
	return err
}

func (s *Service) saveMaterial(ctx context.Context, id int64, in MaterialInput) (int64, error) {
	if err := validateMaterial(&in); err != nil {
		return 0, err
	}
	// two active items with the same name, maker and article would only confuse the count
	var twin int64
	err := s.db.QueryRow(ctx, `SELECT id FROM materials WHERE active AND id <> $1 AND lower(name_ru) = lower($2) AND lower(brand) = lower($3)
		AND lower(article) = lower($4) LIMIT 1`, id, in.NameRu, in.Brand, in.Article).Scan(&twin)
	if err == nil && in.Active {
		return 0, invalid("Такой товар уже есть. Если это другая фирма — укажите производителя или артикул")
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO materials (name_uz, name_ru, unit, ikpu, price, min_qty, active, brand, article, cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
			in.NameUz, in.NameRu, in.Unit, nullStr(in.IKPU), in.Price, in.MinQty, in.Active, in.Brand, in.Article, in.Cost).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, `UPDATE materials SET name_uz=$2, name_ru=$3, unit=$4, ikpu=$5, price=$6, min_qty=$7, active=$8, brand=$9, article=$10,
			cost=COALESCE($11, cost) WHERE id=$1 RETURNING id`,
			id, in.NameUz, in.NameRu, in.Unit, nullStr(in.IKPU), in.Price, in.MinQty, in.Active, in.Brand, in.Article, in.Cost).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
	}
	if err != nil {
		return 0, err
	}
	if err := joinGroup(ctx, tx, id, in.AnalogOf, in.Unit); err != nil {
		return 0, err
	}
	if strings.TrimSpace(in.Code) != "" {
		if err := bindCode(ctx, tx, in.Code, &id, nil); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit(ctx)
}

// joinGroup puts the item into the group of its analogue (making the group if needed); -1 takes it out of the group.
func joinGroup(ctx context.Context, tx pgx.Tx, id, analogOf int64, unit string) error {
	switch {
	case analogOf == 0 || analogOf == id:
		return nil
	case analogOf < 0:
		_, err := tx.Exec(ctx, `UPDATE materials SET group_id = NULL WHERE id = $1`, id)
		return err
	}
	var group *int64
	var nameUz, nameRu, otherUnit string
	err := tx.QueryRow(ctx, `SELECT group_id, name_uz, name_ru, unit FROM materials WHERE id = $1 FOR UPDATE`, analogOf).Scan(&group, &nameUz, &nameRu, &otherUnit)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("Аналог не найден")
	}
	if err != nil {
		return err
	}
	if otherUnit != unit {
		return invalid("У аналогов должна быть одна единица измерения: %s и %s", otherUnit, unit)
	}
	if group == nil {
		var g int64
		if err := tx.QueryRow(ctx, `INSERT INTO material_groups (name_uz, name_ru) VALUES ($1, $2) RETURNING id`, nameUz, nameRu).Scan(&g); err != nil {
			return err
		}
		group = &g
	}
	_, err = tx.Exec(ctx, `UPDATE materials SET group_id = $1 WHERE id IN ($2, $3)`, *group, id, analogOf)
	return err
}

// Holding is a quantity of a material on a staff member's sub-account.
type Holding struct {
	HolderID   int64   `json:"holderId" db:"holder_id"`
	HolderName string  `json:"holderName" db:"holder_name"`
	MaterialID int64   `json:"materialId" db:"material_id"`
	NameUz     string  `json:"nameUz" db:"name_uz"`
	NameRu     string  `json:"nameRu" db:"name_ru"`
	Brand      string  `json:"brand" db:"brand"`
	GroupID    *int64  `json:"groupId" db:"group_id"`
	Unit       string  `json:"unit" db:"unit"`
	Qty        float64 `json:"qty" db:"qty"`
}

// Holdings lists materials on hands: of one staff member, or of every worker of the scope when holderID is 0.
func (s *Service) Holdings(ctx context.Context, holderID int64, sc Scope) ([]Holding, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT h.holder_id, st.full_name AS holder_name, m.id AS material_id, m.name_uz, m.name_ru, m.brand, m.group_id, m.unit, h.qty::float8 AS qty
		FROM stock h JOIN materials m ON m.id = h.material_id JOIN staff st ON st.id = h.holder_id
		WHERE h.holder_id IS NOT NULL AND h.qty > 0 AND ($1 = 0 OR h.holder_id = $1) AND `+workerInScope("h.holder_id", "$2")+`
		ORDER BY st.full_name, m.name_ru, m.brand`, holderID, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Holding])
}

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// place is where a balance lives: a worker's hands (holder), a complex warehouse (complex) or the common warehouse.
type place struct {
	holder  *int64
	complex *int64
}

var commonWarehouse = place{}

func warehouse(complexID int64) place {
	if complexID > 0 {
		return place{complex: &complexID}
	}
	return commonWarehouse
}

// addStock changes a balance by delta and returns the new quantity; a balance never goes below zero.
// The conditional UPDATE keeps the transaction alive when stock is short, so the caller gets a clear message.
func addStock(ctx context.Context, q queryer, materialID int64, at place, delta float64) (float64, error) {
	var qty float64
	err := q.QueryRow(ctx, `UPDATE stock SET qty = qty + $4
		WHERE material_id = $1 AND holder_id IS NOT DISTINCT FROM $2 AND complex_id IS NOT DISTINCT FROM $3 AND qty + $4 >= 0
		RETURNING qty::float8`, materialID, at.holder, at.complex, delta).Scan(&qty)
	if !errors.Is(err, pgx.ErrNoRows) {
		return qty, err
	}
	if delta < 0 {
		var name, where string
		_ = q.QueryRow(ctx, `SELECT name_ru FROM materials WHERE id = $1`, materialID).Scan(&name)
		switch {
		case at.holder != nil:
			where = "на руках у исполнителя"
		case at.complex != nil:
			var cx string
			_ = q.QueryRow(ctx, `SELECT name FROM complexes WHERE id = $1`, *at.complex).Scan(&cx)
			where = "на складе ЖК " + cx
		default:
			where = "на общем складе"
		}
		return 0, invalid("Недостаточно «%s» %s", name, where)
	}
	err = q.QueryRow(ctx, `INSERT INTO stock (material_id, holder_id, complex_id, qty) VALUES ($1, $2, $3, $4)
		ON CONFLICT (material_id, holder_id, complex_id) DO UPDATE SET qty = stock.qty + EXCLUDED.qty
		RETURNING qty::float8`, materialID, at.holder, at.complex, delta).Scan(&qty)
	return qty, err
}

// warehouseAllowed: the common warehouse is open to every dispatcher, a complex warehouse to its dispatchers.
func (s *Service) warehouseAllowed(ctx context.Context, sc Scope, complexID int64) error {
	if complexID == 0 {
		return nil
	}
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM complexes WHERE id = $1)`, complexID).Scan(&ok); err != nil {
		return err
	}
	if !ok || !sc.Has(complexID) {
		return invalid("Склад ЖК не найден")
	}
	return nil
}

// SetComplexMin sets the minimum of a material in a complex warehouse (complexID 0: the common warehouse).
func (s *Service) SetComplexMin(ctx context.Context, sc Scope, materialID, complexID int64, minQty float64) error {
	if minQty < 0 {
		return invalid("Минимум не может быть отрицательным")
	}
	if err := s.warehouseAllowed(ctx, sc, complexID); err != nil {
		return err
	}
	var err error
	if complexID == 0 {
		var tag pgconn.CommandTag
		tag, err = s.db.Exec(ctx, `UPDATE materials SET min_qty = $2 WHERE id = $1`, materialID, minQty)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	} else {
		_, err = s.db.Exec(ctx, `INSERT INTO stock (material_id, complex_id, qty, min_qty) VALUES ($1, $2, 0, $3)
			ON CONFLICT (material_id, holder_id, complex_id) DO UPDATE SET min_qty = EXCLUDED.min_qty`, materialID, complexID, minQty)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return ErrNotFound
		}
	}
	if err == nil {
		go s.checkLowStock(context.WithoutCancel(ctx), materialID, warehouse(complexID).complex)
	}
	return err
}

// UsedMaterial is a material written off to a request.
type UsedMaterial struct {
	MaterialID int64   `json:"materialId" db:"material_id"`
	NameUz     string  `json:"nameUz" db:"name_uz"`
	NameRu     string  `json:"nameRu" db:"name_ru"`
	Brand      string  `json:"brand" db:"brand"`
	Article    string  `json:"article" db:"article"`
	Unit       string  `json:"unit" db:"unit"`
	Qty        float64 `json:"qty" db:"qty"`
	Price      *int64  `json:"-" db:"price"` // per unit when written off
	Sum        int64   `json:"-" db:"sum"`
}

func (s *Service) requestMaterials(ctx context.Context, requestID int64) ([]UsedMaterial, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT m.id AS material_id, m.name_uz, m.name_ru, m.brand, m.article, m.unit, sum(mv.qty)::float8 AS qty,
		       round(sum(mv.qty * mv.price) / NULLIF(sum(mv.qty) FILTER (WHERE mv.price IS NOT NULL), 0))::bigint AS price,
		       COALESCE(round(sum(mv.qty * mv.price)), 0)::bigint AS sum
		FROM stock_moves mv JOIN materials m ON m.id = mv.material_id
		WHERE mv.request_id = $1 AND mv.kind = 'writeoff'
		GROUP BY m.id ORDER BY m.name_ru`, requestID)
	return pgx.CollectRows(rows, pgx.RowToStructByName[UsedMaterial])
}

// checkLowStock tells the managers when a warehouse runs below the minimum: the common warehouse — every dispatcher,
// a complex warehouse — the dispatchers of that complex (and the administrators).
func (s *Service) checkLowStock(ctx context.Context, materialID int64, complexID *int64) {
	var name, where string
	var qty, minQty float64
	err := s.db.QueryRow(ctx, `SELECT m.name_ru, COALESCE(w.qty, 0)::float8,
			CASE WHEN $2::bigint IS NULL THEN m.min_qty ELSE COALESCE(w.min_qty, 0) END::float8,
			COALESCE((SELECT name FROM complexes WHERE id = $2), '')
		FROM materials m
		LEFT JOIN stock w ON w.material_id = m.id AND w.holder_id IS NULL AND w.complex_id IS NOT DISTINCT FROM $2
		WHERE m.id = $1 AND m.active`, materialID, complexID).Scan(&name, &qty, &minQty, &where)
	if err != nil || qty >= minQty {
		return
	}
	if complexID == nil {
		s.notifyManagers(ctx, nil, func(l string) string { return i18n.T(l, "stock_low", name, fmtQty(qty), fmtQty(minQty)) })
		return
	}
	s.notifyManagers(ctx, complexID, func(l string) string {
		return i18n.T(l, "stock_low_complex", where, name, fmtQty(qty), fmtQty(minQty))
	})
}

func fmtQty(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}

// ---------- Tools ----------

type Tool struct {
	ID          int64   `json:"id" db:"id"`
	InvNumber   string  `json:"invNumber" db:"inv_number"`
	Name        string  `json:"name" db:"name"`
	Brand       string  `json:"brand" db:"brand"`
	Serial      string  `json:"serial" db:"serial_number"`
	HolderID    *int64  `json:"holderId" db:"holder_id"`
	HolderName  *string `json:"holderName" db:"holder_name"`
	ComplexID   *int64  `json:"complexId" db:"complex_id"` // in the warehouse of this complex (no holder); both empty: common
	ComplexName *string `json:"complexName" db:"complex_name"`
	Status      string  `json:"status" db:"status"`
	NextCheck   *string `json:"nextCheck" db:"next_check"` // "2006-01-02"
	CheckDue    bool    `json:"checkDue" db:"check_due"`
	Comment     *string `json:"comment" db:"comment"`
}

// Tools lists tools: in the common warehouse, in the scope's complex warehouses and on the scope's workers' hands;
// holderID > 0 limits to one staff member, writtenOff includes written-off tools.
func (s *Service) Tools(ctx context.Context, holderID int64, writtenOff bool, sc Scope) ([]Tool, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT t.id, t.inv_number, t.name, t.brand, t.serial_number, t.holder_id, st.full_name AS holder_name, t.complex_id, c.name AS complex_name,
		       t.status, to_char(t.next_check, 'YYYY-MM-DD') AS next_check,
		       (t.next_check IS NOT NULL AND t.next_check <= current_date + 7) AS check_due, t.comment
		FROM tools t LEFT JOIN staff st ON st.id = t.holder_id LEFT JOIN complexes c ON c.id = t.complex_id
		WHERE ($1 = 0 OR t.holder_id = $1) AND ($2 OR t.status <> 'written_off')
		  AND ($3::bigint[] IS NULL OR (t.holder_id IS NULL AND (t.complex_id IS NULL OR t.complex_id = ANY($3)))
		       OR (t.holder_id IS NOT NULL AND `+workerInScope("t.holder_id", "$3")+`))
		ORDER BY t.status = 'written_off', t.inv_number`, holderID, writtenOff, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Tool])
}

type ToolInput struct {
	InvNumber string `json:"invNumber"`
	Name      string `json:"name"`
	Brand     string `json:"brand"`
	Serial    string `json:"serial"`    // the maker's serial number: typed or scanned
	NextCheck string `json:"nextCheck"` // YYYY-MM-DD or empty
	Comment   string `json:"comment"`
	ComplexID int64  `json:"complexId"` // the warehouse: 0 = common
}

func (s *Service) CreateTool(ctx context.Context, in ToolInput, sc Scope) (int64, error) {
	if err := s.warehouseAllowed(ctx, sc, in.ComplexID); err != nil {
		return 0, err
	}
	return s.saveTool(ctx, 0, in)
}

// UpdateTool edits the card of a tool; its place changes only by operations.
func (s *Service) UpdateTool(ctx context.Context, id int64, in ToolInput, sc Scope) error {
	list, err := s.Tools(ctx, 0, true, sc)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(t Tool) bool { return t.ID == id }) {
		return ErrNotFound
	}
	_, err = s.saveTool(ctx, id, in)
	return err
}

func (s *Service) saveTool(ctx context.Context, id int64, in ToolInput) (int64, error) {
	in.InvNumber, in.Name, in.Brand, in.Serial = strings.TrimSpace(in.InvNumber), strings.TrimSpace(in.Name), strings.TrimSpace(in.Brand), strings.TrimSpace(in.Serial)
	if in.InvNumber == "" || in.Name == "" {
		return 0, invalid("Укажите инвентарный номер и название")
	}
	var next *time.Time
	if in.NextCheck != "" {
		d, err := time.Parse("2006-01-02", in.NextCheck)
		if err != nil {
			return 0, invalid("Дата поверки: ГГГГ-ММ-ДД")
		}
		next = &d
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO tools (inv_number, name, next_check, comment, complex_id, brand, serial_number) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			in.InvNumber, in.Name, next, nullStr(in.Comment), warehouse(in.ComplexID).complex, in.Brand, in.Serial).Scan(&id)
	} else {
		// a corrected serial number releases the old code
		var old string
		if err := tx.QueryRow(ctx, `SELECT serial_number FROM tools WHERE id = $1 FOR UPDATE`, id).Scan(&old); err != nil {
			return 0, err
		}
		if old != "" && old != in.Serial {
			if _, err := tx.Exec(ctx, `DELETE FROM item_codes WHERE tool_id = $1 AND code_key = $2`, id, toolKey(old)); err != nil {
				return 0, err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE tools SET inv_number=$2, name=$3, next_check=$4, comment=$5, brand=$6, serial_number=$7 WHERE id=$1`,
			id, in.InvNumber, in.Name, next, nullStr(in.Comment), in.Brand, in.Serial)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, invalid("Инвентарный номер уже занят")
	}
	if err != nil {
		return 0, err
	}
	if in.Serial != "" {
		if err := bindCode(ctx, tx, in.Serial, nil, &id); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit(ctx)
}

type ToolMoveInput struct {
	Kind        string `json:"kind"` // issue | return | transfer | relocate | repair | repaired | writeoff
	ToID        int64  `json:"toId"`
	ToComplexID int64  `json:"toComplexId"` // return / relocate: the warehouse, 0 = common
	Comment     string `json:"comment"`
}

// MoveTool issues, returns, transfers, moves between warehouses, sends to repair or writes off a tool, keeping a journal.
func (s *Service) MoveTool(ctx context.Context, actorID, toolID int64, in ToolMoveInput, sc Scope) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var holder, complexID *int64
	var status string
	err = tx.QueryRow(ctx, `SELECT holder_id, complex_id, status FROM tools WHERE id = $1 FOR UPDATE`, toolID).Scan(&holder, &complexID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// the tool must be visible to the dispatcher: in the common warehouse, in their complex or with their worker
	if holder != nil {
		if ok, err := s.StaffInScope(ctx, sc, *holder); err != nil || !ok {
			if err == nil {
				err = ErrNotFound
			}
			return err
		}
	} else if complexID != nil && !sc.Has(*complexID) {
		return ErrNotFound
	}
	if status == "written_off" {
		return ErrConflict
	}
	var to *int64
	if in.Kind == "issue" || in.Kind == "transfer" {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff s WHERE s.id = $1 AND s.active AND `+workerInScope("s.id", "$2")+`)`,
			in.ToID, sc.param()).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Выберите сотрудника")
		}
		if in.Kind == "issue" && complexID != nil {
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_complexes WHERE staff_id = $1 AND complex_id = $2)`,
				in.ToID, *complexID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return invalid("Исполнитель не обслуживает ЖК этого склада")
			}
		}
		to = &in.ToID
	}
	newStatus, newComplex := status, complexID
	if in.Kind == "return" || in.Kind == "relocate" {
		if err := s.warehouseAllowed(ctx, sc, in.ToComplexID); err != nil {
			return err
		}
		newComplex = warehouse(in.ToComplexID).complex
	}
	switch {
	case in.Kind == "issue" && holder == nil && status == "ok":
		newComplex = nil
	case in.Kind == "transfer" && holder != nil && *holder != in.ToID:
	case in.Kind == "return" && holder != nil:
	case in.Kind == "relocate" && holder == nil && !sameComplex(complexID, newComplex):
	case in.Kind == "repair" && status == "ok": // a tool in repair is taken from the worker
		newStatus = "repair"
	case in.Kind == "repaired" && status == "repair":
		newStatus = "ok"
	case in.Kind == "writeoff":
		if strings.TrimSpace(in.Comment) == "" {
			return invalid("Укажите причину списания")
		}
		newStatus = "written_off"
	default:
		return ErrConflict
	}
	if to != nil {
		newComplex = nil // on a worker's hands
	}
	if _, err := tx.Exec(ctx, `UPDATE tools SET holder_id = $2, complex_id = $3, status = $4 WHERE id = $1`,
		toolID, to, newComplex, newStatus); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tool_moves (tool_id, kind, from_id, to_id, complex_id, to_complex_id, actor_id, comment)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		toolID, in.Kind, holder, to, complexID, newComplex, actorID, nullStr(in.Comment)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func sameComplex(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
