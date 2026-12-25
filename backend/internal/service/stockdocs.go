package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ---------- Stock operations ----------
//
// Every change of a balance goes through applyStock, which also writes the journal (stock_moves). Operations come
// as documents with a number and any number of lines (CreateStockDoc) or as a quick single operation without paper
// (MoveStock); quick ones can be gathered into documents later, for a month at once (DocumentMoves).

// stockHead is the common part of an operation: what and where.
type stockHead struct {
	kind    string
	wh      place  // the warehouse
	to      place  // transfer: where to
	holder  *int64 // worker: issue, return, count or write-off from their hands
	actorID int64
	comment string
	docID   *int64
	at      *time.Time // nil: now
}

type stockLine struct {
	materialID   int64
	qty          float64 // adjust: the actual quantity
	price        *int64  // nil: the purchase price of the item, or its sale price
	toMaterialID int64   // regrade: what the goods really are
	requestID    *int64
}

// place of the balance the operation takes from or counts.
func (h stockHead) source() place {
	if h.holder != nil && (h.kind == "adjust" || h.kind == "writeoff" || h.kind == "regrade") {
		return place{holder: h.holder}
	}
	return h.wh
}

func applyStock(ctx context.Context, tx pgx.Tx, h stockHead, l stockLine) error {
	if l.qty < 0 || (l.qty == 0 && h.kind != "adjust") {
		return invalid("Укажите количество больше нуля")
	}
	add := func(material int64, at place, delta float64) error {
		_, err := addStock(ctx, tx, material, at, delta)
		return err
	}
	journal := func(material int64, qty float64, pair *int64) error {
		src := h.source()
		holder := h.holder
		if h.kind == "receipt" || h.kind == "transfer" {
			holder = nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO stock_moves (material_id, kind, qty, holder_id, complex_id, to_complex_id, actor_id, comment,
				doc_id, price, pair_material_id, request_id, created_at)
			SELECT m.id, $2, $3, $4, $5, $6, $7, $8, $9, COALESCE($10::bigint, m.cost, m.price), $11, $12, COALESCE($13, now()) FROM materials m WHERE m.id = $1`,
			material, h.kind, qty, holder, src.complex, h.to.complex, h.actorID, nullStr(h.comment), h.docID, l.price, pair, l.requestID, h.at)
		return err
	}
	var err error
	switch h.kind {
	case "receipt":
		if err = add(l.materialID, h.wh, l.qty); err == nil && l.price != nil && *l.price > 0 {
			_, err = tx.Exec(ctx, `UPDATE materials SET cost = $2 WHERE id = $1`, l.materialID, *l.price)
		}
	case "issue", "return":
		from, dest := h.wh, place{holder: h.holder}
		if h.kind == "return" {
			from, dest = dest, from
		}
		if err = add(l.materialID, from, -l.qty); err == nil {
			err = add(l.materialID, dest, l.qty)
		}
	case "transfer":
		if err = add(l.materialID, h.wh, -l.qty); err == nil {
			err = add(l.materialID, h.to, l.qty)
		}
	case "writeoff":
		err = add(l.materialID, h.source(), -l.qty)
	case "adjust": // inventory count: set the actual quantity; the journal keeps the difference
		at := h.source()
		var current float64
		if err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT qty::float8 FROM stock WHERE material_id = $1
				AND holder_id IS NOT DISTINCT FROM $2 AND complex_id IS NOT DISTINCT FROM $3 FOR UPDATE), 0)`,
			l.materialID, at.holder, at.complex).Scan(&current); err == nil {
			l.qty -= current
			err = add(l.materialID, at, l.qty)
		}
	case "regrade": // counted as one item, really another: one goes down, the analogue goes up
		if err = checkAnalogues(ctx, tx, l.materialID, l.toMaterialID); err != nil {
			return err
		}
		at := h.source()
		if err = add(l.materialID, at, -l.qty); err == nil {
			err = add(l.toMaterialID, at, l.qty)
		}
		if err == nil {
			err = journal(l.materialID, -l.qty, &l.toMaterialID)
		}
		if err == nil {
			err = journal(l.toMaterialID, l.qty, &l.materialID)
		}
		return err
	default:
		return invalid("Неизвестная операция")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return invalid("Материал не найден")
	}
	if err != nil {
		return err
	}
	return journal(l.materialID, l.qty, nil)
}

// checkAnalogues: a regrade is possible only between items of one group, otherwise it would hide a shortage.
func checkAnalogues(ctx context.Context, q queryer, a, b int64) error {
	if a == b || b == 0 {
		return invalid("Пересорт: выберите два разных товара — что числится и что есть на самом деле")
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM materials x JOIN materials y ON y.group_id = x.group_id AND y.unit = x.unit
		WHERE x.id = $1 AND y.id = $2)`, a, b).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalid("Эти товары не отмечены как аналоги: укажите в карточке одного из них «аналог товара» другой фирмы")
	}
	return nil
}

// stockPlaces checks that the actor may work with the places of the operation and returns them.
func (s *Service) stockPlaces(ctx context.Context, kind string, complexID, toComplexID, holderID int64, sc Scope) (stockHead, error) {
	h := stockHead{kind: kind}
	switch kind {
	case "receipt", "issue", "return", "transfer", "writeoff", "adjust", "regrade":
	default:
		return h, invalid("Неизвестная операция")
	}
	if err := s.warehouseAllowed(ctx, sc, complexID); err != nil {
		return h, err
	}
	h.wh = warehouse(complexID)
	if holderID > 0 && kind != "receipt" && kind != "transfer" {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff s WHERE s.id = $1 AND `+workerInScope("s.id", "$2")+`)`,
			holderID, sc.param()).Scan(&ok); err != nil {
			return h, err
		}
		if !ok {
			return h, invalid("Сотрудник не найден")
		}
		h.holder = &holderID
		if kind == "issue" && complexID > 0 {
			// the warehouse of a complex supplies the workers of that complex
			if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_complexes WHERE staff_id = $1 AND complex_id = $2)`,
				holderID, complexID).Scan(&ok); err != nil {
				return h, err
			}
			if !ok {
				return h, invalid("Исполнитель не обслуживает ЖК этого склада — выдайте с общего склада или со склада его ЖК")
			}
		}
	}
	if h.holder == nil && (kind == "issue" || kind == "return") {
		return h, invalid("Выберите исполнителя")
	}
	if kind == "transfer" {
		if err := s.warehouseAllowed(ctx, sc, toComplexID); err != nil {
			return h, err
		}
		if toComplexID == complexID {
			return h, invalid("Выберите другой склад, куда переместить")
		}
		h.to = warehouse(toComplexID)
	}
	return h, nil
}

type MoveInput struct {
	Kind         string  `json:"kind"` // receipt | issue | return | transfer | adjust | writeoff | regrade
	MaterialID   int64   `json:"materialId"`
	ToMaterialID int64   `json:"toMaterialId"` // regrade
	Qty          float64 `json:"qty"`
	Price        *int64  `json:"price"`       // receipt: purchase price per unit
	HolderID     int64   `json:"holderId"`    // worker for issue / return; for adjust, writeoff and regrade 0 = a warehouse
	ComplexID    int64   `json:"complexId"`   // the warehouse: 0 = common, otherwise the complex warehouse
	ToComplexID  int64   `json:"toComplexId"` // transfer: where to (0 = common)
	Comment      string  `json:"comment"`
}

// MoveStock records a quick warehouse operation without a document and updates the balances.
func (s *Service) MoveStock(ctx context.Context, actorID int64, in MoveInput, sc Scope) error {
	if in.Qty < 0 || (in.Qty == 0 && in.Kind != "adjust") {
		return invalid("Укажите количество больше нуля")
	}
	h, err := s.stockPlaces(ctx, in.Kind, in.ComplexID, in.ToComplexID, in.HolderID, sc)
	if err != nil {
		return err
	}
	h.actorID, h.comment = actorID, strings.TrimSpace(in.Comment)
	if in.Kind == "writeoff" && h.comment == "" {
		return invalid("Укажите причину списания")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := applyStock(ctx, tx, h, stockLine{materialID: in.MaterialID, toMaterialID: in.ToMaterialID, qty: in.Qty, price: in.Price}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.afterStock(ctx, h, []int64{in.MaterialID})
	return nil
}

// afterStock warns about items that ran low in the warehouse of the operation.
func (s *Service) afterStock(ctx context.Context, h stockHead, materials []int64) {
	if h.kind == "receipt" || h.kind == "return" || (h.holder != nil && h.kind != "issue") {
		return
	}
	slices.Sort(materials)
	materials = slices.Compact(materials)
	go func() {
		for _, m := range materials {
			s.checkLowStock(context.WithoutCancel(ctx), m, h.wh.complex)
		}
	}()
}

type MaterialUse struct {
	MaterialID int64   `json:"materialId"`
	Qty        float64 `json:"qty"`
	// InsteadOf: the worker used goods of another maker than the one written on their account —
	// the difference is recorded as a regrade before the write-off.
	InsteadOf int64 `json:"insteadOf"`
}

// writeOff takes materials from the worker's sub-account to the request (inside the report transaction).
func writeOff(ctx context.Context, tx pgx.Tx, requestID, workerID int64, items []MaterialUse) error {
	for _, it := range items {
		if it.Qty <= 0 {
			continue
		}
		h := stockHead{kind: "writeoff", holder: &workerID, actorID: workerID}
		if it.InsteadOf > 0 {
			// only what is missing on the account comes from the analogue
			var have float64
			err := tx.QueryRow(ctx, `SELECT COALESCE(sum(qty), 0)::float8 FROM stock WHERE material_id = $1 AND holder_id = $2`, it.MaterialID, workerID).Scan(&have)
			if err != nil {
				return err
			}
			if missing := math.Round((it.Qty-have)*1000) / 1000; missing > 0 {
				rg := h
				rg.kind, rg.comment = "regrade", fmt.Sprintf("Заявка №%d: использован аналог", requestID)
				if err := applyStock(ctx, tx, rg, stockLine{materialID: it.InsteadOf, toMaterialID: it.MaterialID, qty: missing, requestID: &requestID}); err != nil {
					return err
				}
			}
		}
		if err := applyStock(ctx, tx, h, stockLine{materialID: it.MaterialID, qty: it.Qty, requestID: &requestID}); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Warehouse documents ----------

var docPrefix = map[string]string{"receipt": "ПР", "issue": "РС", "return": "ВЗ", "transfer": "ПМ", "writeoff": "СП", "adjust": "ИН", "regrade": "ПС"}

type StockDocInput struct {
	Kind             string         `json:"kind"`
	Date             string         `json:"date"` // YYYY-MM-DD, empty: today
	ComplexID        int64          `json:"complexId"`
	ToComplexID      int64          `json:"toComplexId"`
	HolderID         int64          `json:"holderId"`
	Counterparty     string         `json:"counterparty"`
	CounterpartySTIR string         `json:"counterpartyStir"`
	Basis            string         `json:"basis"`
	Comment          string         `json:"comment"`
	Lines            []StockDocLine `json:"lines"`
}

type StockDocLine struct {
	MaterialID   int64   `json:"materialId"`
	ToMaterialID int64   `json:"toMaterialId"` // regrade
	Qty          float64 `json:"qty"`
	Price        *int64  `json:"price"`
}

type StockDocRef struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
}

// docDay parses the date of a document. A past date puts the operation into that day, so that a waybill entered
// late falls into the right month; the future and dates older than a year are typing errors.
func (s *Service) docDay(date string) (day time.Time, at *time.Time, err error) {
	now := time.Now().In(s.cfg.Location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.cfg.Location)
	if date == "" {
		return today, nil, nil
	}
	day, err = time.ParseInLocation("2006-01-02", date, s.cfg.Location)
	if err != nil {
		return day, nil, invalid("Дата документа: ГГГГ-ММ-ДД")
	}
	if day.After(today) || today.Sub(day) > 366*24*time.Hour {
		return day, nil, invalid("Дата документа — не в будущем и не старше года")
	}
	if day.Before(today) {
		noon := day.Add(12 * time.Hour)
		at = &noon
	}
	return day, at, nil
}

// CreateStockDoc records a document with its lines and updates the balances.
func (s *Service) CreateStockDoc(ctx context.Context, actorID int64, in StockDocInput, sc Scope) (StockDocRef, error) {
	h, err := s.stockPlaces(ctx, in.Kind, in.ComplexID, in.ToComplexID, in.HolderID, sc)
	if err != nil {
		return StockDocRef{}, err
	}
	day, at, err := s.docDay(in.Date)
	if err != nil {
		return StockDocRef{}, err
	}
	if len(in.Lines) == 0 || len(in.Lines) > 500 {
		return StockDocRef{}, invalid("Добавьте в документ хотя бы один товар (не больше 500 строк)")
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if in.Kind == "writeoff" && in.Comment == "" {
		return StockDocRef{}, invalid("Укажите причину списания")
	}
	in.CounterpartySTIR = strings.TrimSpace(in.CounterpartySTIR)
	if in.CounterpartySTIR != "" && ((len(in.CounterpartySTIR) != 9 && len(in.CounterpartySTIR) != 14) || strings.Trim(in.CounterpartySTIR, "0123456789") != "") {
		return StockDocRef{}, invalid("СТИР поставщика — 9 цифр (или 14 цифр ПИНФЛ)")
	}
	h.actorID, h.comment, h.at = actorID, in.Comment, at
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return StockDocRef{}, err
	}
	defer tx.Rollback(ctx)
	ref, err := createDoc(ctx, tx, h, day, in)
	if err != nil {
		return ref, err
	}
	h.docID = &ref.ID
	materials := []int64{}
	for i, l := range in.Lines {
		if err := applyStock(ctx, tx, h, stockLine{materialID: l.MaterialID, toMaterialID: l.ToMaterialID, qty: l.Qty, price: l.Price}); err != nil {
			var v ValidationError
			if errors.As(err, &v) && len(in.Lines) > 1 {
				return StockDocRef{}, invalid("Строка %d: %s", i+1, v.Msg)
			}
			return StockDocRef{}, err
		}
		materials = append(materials, l.MaterialID)
	}
	if err := tx.Commit(ctx); err != nil {
		return StockDocRef{}, err
	}
	s.afterStock(ctx, h, materials)
	return ref, nil
}

func createDoc(ctx context.Context, tx pgx.Tx, h stockHead, day time.Time, in StockDocInput) (StockDocRef, error) {
	var ref StockDocRef
	var n int
	if err := tx.QueryRow(ctx, `INSERT INTO doc_counters (code, year, last) VALUES ($1, $2, 1)
		ON CONFLICT (code, year) DO UPDATE SET last = doc_counters.last + 1 RETURNING last`, h.kind, day.Year()).Scan(&n); err != nil {
		return ref, err
	}
	ref.Number = fmt.Sprintf("%s-%d-%04d", docPrefix[h.kind], day.Year(), n)
	complexID := h.wh.complex
	if h.source().holder != nil {
		complexID = nil
	}
	err := tx.QueryRow(ctx, `INSERT INTO stock_docs (kind, number, doc_date, complex_id, to_complex_id, holder_id, counterparty, counterparty_stir, basis, comment, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
		h.kind, ref.Number, day.Format("2006-01-02"), complexID, h.to.complex, h.holder, nullStr(strings.TrimSpace(in.Counterparty)),
		nullStr(in.CounterpartySTIR), nullStr(strings.TrimSpace(in.Basis)), nullStr(h.comment), h.actorID).Scan(&ref.ID)
	return ref, err
}

type StockDoc struct {
	ID               int64     `json:"id" db:"id"`
	Kind             string    `json:"kind" db:"kind"`
	Number           string    `json:"number" db:"number"`
	Date             string    `json:"date" db:"doc_date"` // YYYY-MM-DD
	ComplexID        *int64    `json:"complexId" db:"complex_id"`
	ComplexName      *string   `json:"complexName" db:"complex_name"`
	ToComplexID      *int64    `json:"toComplexId" db:"to_complex_id"`
	ToComplexName    *string   `json:"toComplexName" db:"to_complex_name"`
	HolderID         *int64    `json:"holderId" db:"holder_id"`
	HolderName       *string   `json:"holderName" db:"holder_name"`
	Counterparty     *string   `json:"counterparty" db:"counterparty"`
	CounterpartySTIR *string   `json:"counterpartyStir" db:"counterparty_stir"`
	Basis            *string   `json:"basis" db:"basis"`
	Comment          *string   `json:"comment" db:"comment"`
	CreatedBy        *string   `json:"createdBy" db:"created_by"`
	CreatedAt        time.Time `json:"createdAt" db:"created_at"`
	Lines            int       `json:"lines" db:"lines"`
	Sum              int64     `json:"sum" db:"sum"`
}

const stockDocSelect = `
SELECT d.id, d.kind, d.number, to_char(d.doc_date, 'YYYY-MM-DD') AS doc_date, d.complex_id, c.name AS complex_name, d.to_complex_id, tc.name AS to_complex_name,
       d.holder_id, hs.full_name AS holder_name, d.counterparty, d.counterparty_stir, d.basis, d.comment, cb.full_name AS created_by, d.created_at,
       (SELECT count(DISTINCT mv.material_id) FROM stock_moves mv WHERE mv.doc_id = d.id)::int AS lines,
       COALESCE((SELECT round(sum(mv.qty * mv.price)) FROM stock_moves mv WHERE mv.doc_id = d.id
                 AND (d.kind <> 'regrade' OR mv.qty > 0)), 0)::bigint AS sum
FROM stock_docs d
LEFT JOIN complexes c ON c.id = d.complex_id
LEFT JOIN complexes tc ON tc.id = d.to_complex_id
LEFT JOIN staff hs ON hs.id = d.holder_id
LEFT JOIN staff cb ON cb.id = d.created_by`

// docInScope: documents of the common warehouse are open to every dispatcher, of a complex warehouse to its dispatchers.
const docInScope = ` ($1::bigint[] IS NULL OR ((d.complex_id IS NULL OR d.complex_id = ANY($1) OR d.to_complex_id = ANY($1))
	AND (d.holder_id IS NULL OR d.complex_id IS NOT NULL OR EXISTS (SELECT 1 FROM staff_complexes x WHERE x.staff_id = d.holder_id AND x.complex_id = ANY($1)))))`

type StockDocFilter struct {
	From, To  time.Time // days, inclusive
	Kind      string
	Warehouse *int64 // nil: every warehouse, 0: the common one
	Query     string
}

func (s *Service) StockDocs(ctx context.Context, f StockDocFilter, sc Scope) ([]StockDoc, error) {
	rows, _ := s.db.Query(ctx, stockDocSelect+` WHERE`+docInScope+` AND d.doc_date BETWEEN $2 AND $3 AND ($4 = '' OR d.kind = $4)
		AND ($5::bigint IS NULL OR COALESCE(d.complex_id, 0) = $5 OR (d.kind = 'transfer' AND COALESCE(d.to_complex_id, 0) = $5))
		AND ($6 = '' OR d.number ILIKE '%' || $6 || '%' OR d.counterparty ILIKE '%' || $6 || '%' OR d.basis ILIKE '%' || $6 || '%'
		     OR hs.full_name ILIKE '%' || $6 || '%' OR EXISTS (SELECT 1 FROM stock_moves mv JOIN materials m ON m.id = mv.material_id
		        WHERE mv.doc_id = d.id AND concat_ws(' ', m.name_ru, m.brand, m.article) ILIKE '%' || $6 || '%'))
		ORDER BY d.doc_date DESC, d.id DESC LIMIT 500`,
		sc.param(), f.From.Format("2006-01-02"), f.To.Format("2006-01-02"), f.Kind, f.Warehouse, strings.TrimSpace(f.Query))
	return pgx.CollectRows(rows, pgx.RowToStructByName[StockDoc])
}

// StockDocItem is a line of a document: moves of one item with one price are shown together.
type StockDocItem struct {
	MaterialID int64   `json:"materialId" db:"material_id"`
	NameUz     string  `json:"nameUz" db:"name_uz"`
	NameRu     string  `json:"nameRu" db:"name_ru"`
	Brand      string  `json:"brand" db:"brand"`
	Article    string  `json:"article" db:"article"`
	Unit       string  `json:"unit" db:"unit"`
	Qty        float64 `json:"qty" db:"qty"`
	Price      *int64  `json:"price" db:"price"`
	Sum        int64   `json:"sum" db:"sum"`
	PairRu     *string `json:"pairRu" db:"pair_ru"` // regrade: what the goods really are
	PairUz     *string `json:"pairUz" db:"pair_uz"`
	Requests   *string `json:"requests" db:"requests"` // write-off: numbers of the requests
}

type StockDocDetail struct {
	StockDoc
	Items []StockDocItem `json:"items"`
}

func (s *Service) StockDoc(ctx context.Context, id int64, sc Scope) (StockDocDetail, error) {
	var d StockDocDetail
	rows, _ := s.db.Query(ctx, stockDocSelect+` WHERE`+docInScope+` AND d.id = $2`, sc.param(), id)
	head, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[StockDoc])
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.StockDoc = head
	rows, _ = s.db.Query(ctx, `
		SELECT m.id AS material_id, m.name_uz, m.name_ru, m.brand, m.article, m.unit,
		       CASE WHEN $2 = 'regrade' THEN -sum(mv.qty) ELSE sum(mv.qty) END::float8 AS qty, mv.price,
		       COALESCE(round(CASE WHEN $2 = 'regrade' THEN -sum(mv.qty) ELSE sum(mv.qty) END * mv.price), 0)::bigint AS sum,
		       concat_ws(' ', pm.name_ru, NULLIF(pm.brand, '')) AS pair_ru, concat_ws(' ', pm.name_uz, NULLIF(pm.brand, '')) AS pair_uz,
		       string_agg(DISTINCT '№' || mv.request_id, ', ') AS requests
		FROM stock_moves mv JOIN materials m ON m.id = mv.material_id LEFT JOIN materials pm ON pm.id = mv.pair_material_id
		WHERE mv.doc_id = $1 AND ($2 <> 'regrade' OR mv.qty < 0)
		GROUP BY m.id, mv.price, pm.id ORDER BY min(mv.id)`, id, head.Kind)
	d.Items, err = pgx.CollectRows(rows, pgx.RowToStructByName[StockDocItem])
	return d, err
}

// ---------- Documents for quick operations of a period ----------

type PendingDocs struct {
	Kind          string  `json:"kind" db:"kind"`
	ComplexID     *int64  `json:"complexId" db:"complex_id"`
	ComplexName   *string `json:"complexName" db:"complex_name"`
	ToComplexID   *int64  `json:"toComplexId" db:"to_complex_id"`
	ToComplexName *string `json:"toComplexName" db:"to_complex_name"`
	HolderID      *int64  `json:"holderId" db:"holder_id"`
	HolderName    *string `json:"holderName" db:"holder_name"`
	Moves         int     `json:"moves" db:"moves"`
	Sum           int64   `json:"sum" db:"sum"`
	Date          string  `json:"date" db:"day"` // the last operation
	ids           []int64
}

// undocumented lists operations without a document in [from, to), one row per future document: the same kind and places
// (and the same day when perDay is set).
func undocumented(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, from, to time.Time, perDay bool, tz string, sc Scope) ([]PendingDocs, error) {
	rows, err := q.Query(ctx, `
		SELECT mv.kind, mv.complex_id, c.name, mv.to_complex_id, tc.name, mv.holder_id, st.full_name, count(*)::int,
		       COALESCE(round(sum(mv.qty * mv.price) FILTER (WHERE mv.kind <> 'regrade' OR mv.qty > 0)), 0)::bigint,
		       to_char(max((mv.created_at AT TIME ZONE $4)::date), 'YYYY-MM-DD'), array_agg(mv.id ORDER BY mv.id)
		FROM stock_moves mv LEFT JOIN complexes c ON c.id = mv.complex_id LEFT JOIN complexes tc ON tc.id = mv.to_complex_id
		LEFT JOIN staff st ON st.id = mv.holder_id
		WHERE mv.doc_id IS NULL AND mv.created_at >= $2 AND mv.created_at < $3
		  AND ($1::bigint[] IS NULL OR ((mv.complex_id IS NULL OR mv.complex_id = ANY($1)) AND (mv.to_complex_id IS NULL OR mv.to_complex_id = ANY($1))
		       AND (mv.holder_id IS NULL OR `+workerInScope("mv.holder_id", "$1")+`)))
		GROUP BY mv.kind, mv.complex_id, c.name, mv.to_complex_id, tc.name, mv.holder_id, st.full_name,
		         CASE WHEN $5 THEN (mv.created_at AT TIME ZONE $4)::date END
		ORDER BY max(mv.created_at)`, sc.param(), from, to, tz, perDay)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (PendingDocs, error) {
		var p PendingDocs
		err := row.Scan(&p.Kind, &p.ComplexID, &p.ComplexName, &p.ToComplexID, &p.ToComplexName, &p.HolderID, &p.HolderName, &p.Moves, &p.Sum, &p.Date, &p.ids)
		return p, err
	})
}

func (s *Service) PendingStockDocs(ctx context.Context, from, to time.Time, perDay bool, sc Scope) ([]PendingDocs, error) {
	return undocumented(ctx, s.db, from, to, perDay, s.cfg.Location.String(), sc)
}

// DocumentMoves makes the missing documents of a period: one per kind of operation and its places.
// Balances do not change — the operations are already in the journal.
func (s *Service) DocumentMoves(ctx context.Context, actorID int64, from, to time.Time, perDay bool, sc Scope) ([]StockDocRef, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// two people pressing the button at once must not make two sets of documents
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('stock_docs_from_moves'))`); err != nil {
		return nil, err
	}
	groups, err := undocumented(ctx, tx, from, to, perDay, s.cfg.Location.String(), sc)
	if err != nil {
		return nil, err
	}
	out := []StockDocRef{}
	for _, g := range groups {
		day, _, err := s.docDay(g.Date)
		if err != nil {
			return nil, err
		}
		h := stockHead{kind: g.Kind, wh: place{complex: g.ComplexID}, to: place{complex: g.ToComplexID}, holder: g.HolderID, actorID: actorID,
			comment: fmt.Sprintf("По операциям за %s — %s", from.In(s.cfg.Location).Format("02.01.2006"), to.Add(-time.Second).In(s.cfg.Location).Format("02.01.2006"))}
		ref, err := createDoc(ctx, tx, h, day, StockDocInput{})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_moves SET doc_id = $1 WHERE id = ANY($2) AND doc_id IS NULL`, ref.ID, g.ids); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, tx.Commit(ctx)
}

// ---------- Inventory count with automatic regrades ----------

type CountInput struct {
	ComplexID int64       `json:"complexId"` // the warehouse: 0 = common
	HolderID  int64       `json:"holderId"`  // or a worker's hands
	Lines     []CountLine `json:"lines"`     // only what was counted; other items are not touched
	Comment   string      `json:"comment"`
	Apply     bool        `json:"apply"` // false: only show what would change
}

type CountLine struct {
	MaterialID int64   `json:"materialId"`
	Qty        float64 `json:"qty"`
}

type CountResult struct {
	Regrades []Regrade     `json:"regrades"` // shortage of one maker covered by a surplus of another
	Adjusts  []CountDiff   `json:"adjusts"`  // real shortages and surpluses left after that
	Matched  int           `json:"matched"`  // items that agree with the books
	Docs     []StockDocRef `json:"docs"`
}

type Regrade struct {
	FromID int64   `json:"fromId"`
	ToID   int64   `json:"toId"`
	Qty    float64 `json:"qty"`
}

type CountDiff struct {
	MaterialID int64   `json:"materialId"`
	Book       float64 `json:"book"`
	Fact       float64 `json:"fact"`
	Diff       float64 `json:"diff"` // left after the regrades: minus — shortage, plus — surplus
	group      int64
	name       string
}

const qtyEps = 0.0005

// matchRegrades covers shortages with surpluses of the same group. Diff of the items is reduced accordingly.
func matchRegrades(items []CountDiff) []Regrade {
	out := []Regrade{}
	for i := range items {
		for j := range items {
			a, b := &items[i], &items[j]
			if a.group == 0 || a.group != b.group || a.Diff >= -qtyEps || b.Diff <= qtyEps {
				continue
			}
			q := min(-a.Diff, b.Diff)
			a.Diff += q
			b.Diff -= q
			out = append(out, Regrade{FromID: a.MaterialID, ToID: b.MaterialID, Qty: q})
		}
	}
	return out
}

// CountStock compares counted quantities with the books. A shortage of one maker's goods and a surplus of its analogue
// become a regrade; the rest becomes an adjustment.
func (s *Service) CountStock(ctx context.Context, actorID int64, in CountInput, sc Scope) (CountResult, error) {
	res := CountResult{Regrades: []Regrade{}, Adjusts: []CountDiff{}, Docs: []StockDocRef{}}
	h, err := s.stockPlaces(ctx, "adjust", in.ComplexID, 0, in.HolderID, sc)
	if err != nil {
		return res, err
	}
	if len(in.Lines) == 0 || len(in.Lines) > 1000 {
		return res, invalid("Добавьте пересчитанные товары")
	}
	facts := map[int64]float64{}
	for _, l := range in.Lines {
		if l.Qty < 0 {
			return res, invalid("Количество не может быть отрицательным")
		}
		facts[l.MaterialID] += l.Qty
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)
	ids := make([]int64, 0, len(facts))
	for id := range facts {
		ids = append(ids, id)
	}
	at := h.source()
	rows, err := tx.Query(ctx, `SELECT m.id, COALESCE(m.group_id, 0), COALESCE(st.qty, 0)::float8, concat_ws(' ', m.name_ru, m.brand) FROM materials m
		LEFT JOIN stock st ON st.material_id = m.id AND st.holder_id IS NOT DISTINCT FROM $2 AND st.complex_id IS NOT DISTINCT FROM $3
		WHERE m.id = ANY($1)`, ids, at.holder, at.complex)
	if err != nil {
		return res, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CountDiff, error) {
		var d CountDiff
		err := row.Scan(&d.MaterialID, &d.group, &d.Book, &d.name)
		return d, err
	})
	if err != nil {
		return res, err
	}
	if len(items) != len(facts) {
		return res, invalid("Материал не найден")
	}
	slices.SortFunc(items, func(a, b CountDiff) int {
		return cmp.Or(strings.Compare(a.name, b.name), cmp.Compare(a.MaterialID, b.MaterialID))
	})
	for i := range items {
		items[i].Fact = facts[items[i].MaterialID]
		items[i].Diff = items[i].Fact - items[i].Book
		if items[i].Diff > -qtyEps && items[i].Diff < qtyEps {
			items[i].Diff = 0
			res.Matched++
		}
	}
	res.Regrades = matchRegrades(items)
	for _, d := range items {
		if d.Diff <= -qtyEps || d.Diff >= qtyEps {
			res.Adjusts = append(res.Adjusts, d)
		}
	}
	if !in.Apply {
		return res, nil
	}
	h.actorID, h.comment = actorID, strings.TrimSpace(in.Comment)
	if h.comment == "" {
		h.comment = "Инвентаризация"
	}
	day, _, _ := s.docDay("")
	record := func(kind string, lines []stockLine) error {
		if len(lines) == 0 {
			return nil
		}
		hd := h
		hd.kind = kind
		ref, err := createDoc(ctx, tx, hd, day, StockDocInput{})
		if err != nil {
			return err
		}
		hd.docID = &ref.ID
		for _, l := range lines {
			if err := applyStock(ctx, tx, hd, l); err != nil {
				return err
			}
		}
		res.Docs = append(res.Docs, ref)
		return nil
	}
	var regrades, adjusts []stockLine
	for _, r := range res.Regrades {
		regrades = append(regrades, stockLine{materialID: r.FromID, toMaterialID: r.ToID, qty: r.Qty})
	}
	for _, d := range res.Adjusts {
		adjusts = append(adjusts, stockLine{materialID: d.MaterialID, qty: d.Fact})
	}
	if err := record("regrade", regrades); err != nil {
		return res, err
	}
	if err := record("adjust", adjusts); err != nil {
		return res, err
	}
	if err := tx.Commit(ctx); err != nil {
		return res, err
	}
	s.afterStock(ctx, h, ids)
	return res, nil
}
