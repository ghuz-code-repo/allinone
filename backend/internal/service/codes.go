package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
)

// ---------- Codes of goods and serial numbers of tools ----------
//
// Scanning finds the item by our own label, a bound code, an article or a serial number. An unknown code is remembered
// and waits in the list until a dispatcher binds it; for a bar code the system suggests goods of the same maker.

type ScanResult struct {
	Code      string    `json:"code"`
	Kind      string    `json:"kind"`   // barcode | gs1 | label | text
	Status    string    `json:"status"` // material | tool | unknown
	Serial    string    `json:"serial,omitempty"`
	Material  *ScanItem `json:"material,omitempty"`
	Tool      *Tool     `json:"tool,omitempty"`
	CodeID    int64     `json:"codeId,omitempty"` // of a remembered unknown code
	Scans     int       `json:"scans,omitempty"`
	BrandHint string    `json:"brandHint,omitempty"` // a guess by the maker's prefix of the bar code
	Suggest   []int64   `json:"suggest,omitempty"`   // materials this code may belong to
}

type ScanItem struct {
	ID       int64      `json:"id"`
	NameUz   string     `json:"nameUz"`
	NameRu   string     `json:"nameRu"`
	Brand    string     `json:"brand"`
	Article  string     `json:"article"`
	Unit     string     `json:"unit"`
	GroupID  *int64     `json:"groupId"`
	OnHands  float64    `json:"onHands"`  // on the hands of whoever scans
	Analogue *HandsItem `json:"analogue"` // not on hands, but an analogue of another maker is: probably a regrade
}

type HandsItem struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Brand string  `json:"brand"`
	Qty   float64 `json:"qty"`
}

// toolKey is the comparison key of a tool's serial number. A numeric serial may look like a bar code, so the text form is used.
func toolKey(code string) string {
	c := domain.ParseCode(code)
	if c.Serial != "" {
		return "S:" + domain.CodeText(c.Serial)
	}
	return "S:" + domain.CodeText(c.Raw)
}

func (s *Service) Scan(ctx context.Context, staffID int64, raw string) (ScanResult, error) {
	c := domain.ParseCode(raw)
	if c.Key == "" || c.Key == "S:" || len(c.Raw) > 300 {
		return ScanResult{}, invalid("Код не прочитан")
	}
	res := ScanResult{Code: c.Raw, Kind: c.Kind, Serial: c.Serial, Status: "unknown"}
	var materialID, toolID *int64
	switch c.Label {
	case "material":
		materialID = &c.ID
	case "tool":
		toolID = &c.ID
	default:
		// a serial number names one tool, so it is stronger than the bar code of the goods
		err := s.db.QueryRow(ctx, `SELECT material_id, tool_id FROM item_codes
			WHERE code_key = ANY($1) AND num_nonnulls(material_id, tool_id) = 1 ORDER BY tool_id IS NULL LIMIT 1`,
			[]string{c.Key, toolKey(c.Raw)}).Scan(&materialID, &toolID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return res, err
		}
		if materialID == nil && toolID == nil {
			text := domain.CodeText(c.Raw)
			if err := s.db.QueryRow(ctx, `SELECT id FROM tools WHERE status <> 'written_off'
				AND upper(regexp_replace(inv_number, '[^[:alnum:]]', '', 'g')) = $1`, text).Scan(&toolID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return res, err
			}
			if toolID == nil { // the article as printed by the maker; two makers may share one — then a person decides
				rows, _ := s.db.Query(ctx, `SELECT id FROM materials WHERE active AND article <> ''
					AND upper(regexp_replace(article, '[^[:alnum:]]', '', 'g')) = $1`, text)
				ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
				if err != nil {
					return res, err
				}
				if len(ids) == 1 {
					materialID = &ids[0]
				} else {
					res.Suggest = ids
				}
			}
		}
	}
	if toolID != nil {
		list, err := s.Tools(ctx, 0, true, Scope{})
		if err != nil {
			return res, err
		}
		for _, t := range list {
			if t.ID == *toolID {
				res.Status, res.Tool = "tool", &t
				return res, nil
			}
		}
	}
	if materialID != nil {
		var m ScanItem
		err := s.db.QueryRow(ctx, `SELECT m.id, m.name_uz, m.name_ru, m.brand, m.article, m.unit, m.group_id,
				COALESCE((SELECT qty FROM stock WHERE material_id = m.id AND holder_id = $2), 0)::float8
			FROM materials m WHERE m.id = $1`, *materialID, staffID).
			Scan(&m.ID, &m.NameUz, &m.NameRu, &m.Brand, &m.Article, &m.Unit, &m.GroupID, &m.OnHands)
		if err == nil {
			if m.OnHands == 0 && m.GroupID != nil {
				var a HandsItem
				if err := s.db.QueryRow(ctx, `SELECT m.id, m.name_ru, m.brand, st.qty::float8 FROM stock st JOIN materials m ON m.id = st.material_id
					WHERE st.holder_id = $1 AND st.qty > 0 AND m.group_id = $2 ORDER BY st.qty DESC LIMIT 1`, staffID, *m.GroupID).
					Scan(&a.ID, &a.Name, &a.Brand, &a.Qty); err == nil {
					m.Analogue = &a
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return res, err
				}
			}
			res.Status, res.Material = "material", &m
			return res, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return res, err
		}
	}
	if c.Kind == "label" {
		return res, invalid("Этикетка от удалённой карточки или из другой базы")
	}
	if err := s.db.QueryRow(ctx, `INSERT INTO item_codes (code, code_key, seen_by) VALUES ($1, $2, $3)
		ON CONFLICT (code_key) DO UPDATE SET scans = item_codes.scans + 1, last_seen = now(), seen_by = EXCLUDED.seen_by
		RETURNING id, scans`, c.Raw, c.Key, staffID).Scan(&res.CodeID, &res.Scans); err != nil {
		return res, err
	}
	return res, s.suggest(ctx, c, &res)
}

// suggest guesses the maker of unknown goods: other bar codes with the same maker's prefix are already bound.
func (s *Service) suggest(ctx context.Context, c domain.ScannedCode, res *ScanResult) error {
	prefix := domain.MakerPrefix(c.GTIN)
	if prefix == "" {
		return nil
	}
	rows, _ := s.db.Query(ctx, `SELECT DISTINCT m.id, m.brand FROM item_codes ic JOIN materials b ON b.id = ic.material_id
		JOIN materials m ON m.active AND ((b.brand <> '' AND lower(m.brand) = lower(b.brand)) OR m.id = b.id)
		WHERE ic.code_key LIKE 'G:_' || $1 || '%' ORDER BY m.id LIMIT 20`, prefix)
	type row struct {
		ID    int64
		Brand string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return err
	}
	brands := map[string]bool{}
	for _, r := range list {
		res.Suggest = append(res.Suggest, r.ID)
		if r.Brand != "" {
			brands[strings.ToLower(r.Brand)] = true
			res.BrandHint = r.Brand
		}
	}
	if len(brands) > 1 { // several makers share the prefix: no guess
		res.BrandHint = ""
	}
	return nil
}

// bindCode ties a code to a material or a tool. A code of another item is not taken away silently.
func bindCode(ctx context.Context, tx pgx.Tx, raw string, materialID, toolID *int64) error {
	c := domain.ParseCode(raw)
	key := c.Key
	if toolID != nil {
		key = toolKey(raw)
	}
	if key == "" || key == "S:" || len(c.Raw) > 300 {
		return invalid("Код не прочитан")
	}
	if c.Kind == "label" {
		return invalid("Это этикетка CRM: она уже связана со своей карточкой")
	}
	var owner *string
	err := tx.QueryRow(ctx, `SELECT COALESCE(t.inv_number || ' ' || t.name, concat_ws(' ', m.name_ru, NULLIF(m.brand, '')))
		FROM item_codes ic LEFT JOIN materials m ON m.id = ic.material_id LEFT JOIN tools t ON t.id = ic.tool_id
		WHERE ic.code_key = $1 AND num_nonnulls(ic.material_id, ic.tool_id) = 1
		  AND (ic.material_id IS DISTINCT FROM $2::bigint OR ic.tool_id IS DISTINCT FROM $3::bigint)`, key, materialID, toolID).Scan(&owner)
	if err == nil && owner != nil {
		return invalid("Код %s уже привязан: %s", c.Raw, *owner)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if toolID != nil && c.Key != key { // the same code remembered as unknown goods
		if _, err := tx.Exec(ctx, `DELETE FROM item_codes WHERE code_key = $1 AND material_id IS NULL AND tool_id IS NULL`, c.Key); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO item_codes (code, code_key, material_id, tool_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (code_key) DO UPDATE SET material_id = EXCLUDED.material_id, tool_id = EXCLUDED.tool_id`, c.Raw, key, materialID, toolID)
	return err
}

type ItemCode struct {
	ID           int64     `json:"id" db:"id"`
	Code         string    `json:"code" db:"code"`
	Barcode      bool      `json:"barcode" db:"barcode"`
	MaterialID   *int64    `json:"materialId" db:"material_id"`
	MaterialName *string   `json:"materialName" db:"material_name"`
	ToolID       *int64    `json:"toolId" db:"tool_id"`
	ToolName     *string   `json:"toolName" db:"tool_name"`
	Scans        int       `json:"scans" db:"scans"`
	LastSeen     time.Time `json:"lastSeen" db:"last_seen"`
	SeenBy       *string   `json:"seenBy" db:"seen_by"`
}

// ItemCodes lists remembered codes: the unbound ones first.
func (s *Service) ItemCodes(ctx context.Context, unbound bool) ([]ItemCode, error) {
	rows, _ := s.db.Query(ctx, `SELECT ic.id, ic.code, ic.code_key LIKE 'G:%' AS barcode, ic.material_id,
			concat_ws(' ', m.name_ru, NULLIF(m.brand, '')) AS material_name, ic.tool_id, t.inv_number || ' ' || t.name AS tool_name,
			ic.scans, ic.last_seen, st.full_name AS seen_by
		FROM item_codes ic LEFT JOIN materials m ON m.id = ic.material_id LEFT JOIN tools t ON t.id = ic.tool_id LEFT JOIN staff st ON st.id = ic.seen_by
		WHERE NOT $1 OR num_nonnulls(ic.material_id, ic.tool_id) = 0
		ORDER BY num_nonnulls(ic.material_id, ic.tool_id), ic.last_seen DESC LIMIT 500`, unbound)
	return pgx.CollectRows(rows, pgx.RowToStructByName[ItemCode])
}

type BindInput struct {
	Code       string `json:"code"`
	MaterialID int64  `json:"materialId"`
	ToolID     int64  `json:"toolId"`
}

func (s *Service) BindCode(ctx context.Context, in BindInput, sc Scope) error {
	if (in.MaterialID > 0) == (in.ToolID > 0) {
		return invalid("Выберите товар или инструмент")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if in.MaterialID > 0 {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM materials WHERE id = $1)`, in.MaterialID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Материал не найден")
		}
		err = bindCode(ctx, tx, in.Code, &in.MaterialID, nil)
	} else {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tools t WHERE t.id = $1 AND ($2::bigint[] IS NULL
			OR (t.holder_id IS NULL AND (t.complex_id IS NULL OR t.complex_id = ANY($2))) OR (t.holder_id IS NOT NULL AND `+workerInScope("t.holder_id", "$2")+`)))`,
			in.ToolID, sc.param()).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Инструмент не найден")
		}
		if err = bindCode(ctx, tx, in.Code, nil, &in.ToolID); err == nil {
			serial := domain.ParseCode(in.Code)
			value := serial.Raw
			if serial.Serial != "" {
				value = serial.Serial
			}
			_, err = tx.Exec(ctx, `UPDATE tools SET serial_number = $2 WHERE id = $1 AND serial_number = ''`, in.ToolID, value)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteCode forgets a code (scanned by mistake or bound to a wrong item).
func (s *Service) DeleteCode(ctx context.Context, id int64) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM item_codes WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
