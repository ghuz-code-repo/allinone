package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ---------- Premise search (dispatcher) ----------

type PremiseInfo struct {
	ID       int64    `json:"id" db:"id"`
	House    string   `json:"house" db:"house"`
	Number   string   `json:"number" db:"number"`
	Kind     string   `json:"kind" db:"kind"`
	Entrance *string  `json:"entrance" db:"entrance"`
	Floor    *int32   `json:"floor" db:"floor"`
	Area     *float64 `json:"area" db:"area"`
	Cadastre *string  `json:"cadastre" db:"cadastre"` // cadastral numbers: new and old form
	Accounts *string  `json:"accounts" db:"accounts"` // personal accounts, for the accounting system
	Owners   *string  `json:"owners" db:"owners"`
}

const premiseInfoSelect = `
		SELECT p.id, h.name AS house, p.number, p.kind, p.entrance, p.floor, p.area::float8 AS area,
		       (SELECT string_agg(a.value, ', ' ORDER BY length(a.value_norm)) FROM account_ids a WHERE a.premise_id = p.id AND a.kind = 'cadastre') AS cadastre,
		       (SELECT string_agg(a.value, ', ' ORDER BY a.kind) FROM account_ids a WHERE a.premise_id = p.id AND a.kind <> 'cadastre') AS accounts,
		       (SELECT string_agg(o.full_name || COALESCE(' +' || o.phone, ''), '; ') FROM premise_owners po
		          JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = p.id) AS owners
		FROM premises p JOIN houses h ON h.id = p.house_id`

type PremiseInput struct {
	HouseID     int64  `json:"houseId"`
	Entrance    string `json:"entrance"`
	Floor       string `json:"floor"`
	Number      string `json:"number"`
	Kind        string `json:"kind"`
	Area        string `json:"area"`
	Cadastre    string `json:"cadastre"`
	AccountKind string `json:"accountKind"`
	Account     string `json:"account"` // optional: only the accounting system needs it
	OwnerName   string `json:"ownerName"`
	OwnerPhone  string `json:"ownerPhone"`
}

// AddPremise adds a premise with its cadastral number to the registry by hand — for a resident whose premise
// is missing from the last import (the dispatcher has checked the ownership document).
func (s *Service) AddPremise(ctx context.Context, actor Actor, in PremiseInput) (PremiseInfo, error) {
	var house string
	if err := s.db.QueryRow(ctx, `SELECT name FROM houses WHERE id = $1`, in.HouseID).Scan(&house); err != nil {
		return PremiseInfo{}, invalid("Выберите дом")
	}
	switch in.Kind {
	case "", "apartment", "storage", "parking", "commercial":
	default:
		return PremiseInfo{}, invalid("Неизвестный тип помещения")
	}
	switch in.AccountKind {
	case "", "uk", "supplier", "contract":
	default:
		return PremiseInfo{}, invalid("Неизвестный тип лицевого счёта")
	}
	if strings.TrimSpace(in.Number) == "" {
		return PremiseInfo{}, invalid("Укажите номер помещения")
	}
	cadastre, key, err := domain.ParseCadastre(in.Cadastre)
	if err != nil {
		return PremiseInfo{}, invalid("%v", err)
	}
	if existing, err := s.numberOwner(ctx, "cadastre", key, 0); err != nil {
		return PremiseInfo{}, err
	} else if existing != "" {
		return PremiseInfo{}, invalid("Этот кадастровый номер уже есть в реестре: %s. Найдите помещение поиском.", existing)
	}
	if norm := domain.NormalizeAccount(in.Account); norm != "" {
		kind := in.AccountKind
		if kind == "" {
			kind = "uk"
		}
		if existing, err := s.numberOwner(ctx, kind, norm, 0); err != nil {
			return PremiseInfo{}, err
		} else if existing != "" {
			return PremiseInfo{}, invalid("Этот лицевой счёт уже есть в реестре: %s. Найдите помещение поиском.", existing)
		}
	}
	fields := map[string]string{
		"house": house, "entrance": in.Entrance, "floor": in.Floor, "number": strings.TrimSpace(in.Number), "kind": in.Kind,
		"area": in.Area, "cadastre": cadastre, "account_kind": in.AccountKind, "account": strings.TrimSpace(in.Account),
		"owner_name": strings.TrimSpace(in.OwnerName), "owner_phone": in.OwnerPhone,
	}
	if err := s.importRow(ctx, func(_ []string, name string) string { return strings.TrimSpace(fields[name]) }, nil); err != nil {
		var v ValidationError
		if errors.As(err, &v) {
			return PremiseInfo{}, err
		}
		return PremiseInfo{}, invalid("%v", err)
	}
	slog.Info("premise added by hand", "staff", actor.ID, "house", house, "number", in.Number, "cadastre", cadastre)
	rows, _ := s.db.Query(ctx, premiseInfoSelect+` WHERE p.id = (SELECT premise_id FROM account_ids WHERE kind = 'cadastre' AND value_norm = $1)`, key)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[PremiseInfo])
}

// numberOwner returns the address of the premise that already has this number (except the premise itself), or "".
func (s *Service) numberOwner(ctx context.Context, kind, norm string, except int64) (string, error) {
	var address string
	err := s.db.QueryRow(ctx, `SELECT h.name || ', №' || p.number FROM account_ids a JOIN premises p ON p.id = a.premise_id
		JOIN houses h ON h.id = p.house_id WHERE a.kind = $1 AND a.value_norm = $2 AND p.id <> $3`, kind, norm, except).Scan(&address)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return address, err
}

// SetCadastre replaces the cadastral numbers of a premise: usually one, or two — the new form and the old one.
func (s *Service) SetCadastre(ctx context.Context, actor Actor, premiseID int64, numbers []string, sc Scope) error {
	if ok, err := s.PremiseInScope(ctx, sc, premiseID); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	values, keys := []string{}, []string{}
	for _, n := range numbers {
		if strings.TrimSpace(n) == "" {
			continue
		}
		value, key, err := domain.ParseCadastre(n)
		if err != nil {
			return invalid("%v", err)
		}
		if existing, err := s.numberOwner(ctx, "cadastre", key, premiseID); err != nil {
			return err
		} else if existing != "" {
			return invalid("Номер %s уже записан за помещением: %s", value, existing)
		}
		if !slices.Contains(keys, key) {
			values, keys = append(values, value), append(keys, key)
		}
	}
	if len(values) > 4 {
		return invalid("Не больше четырёх кадастровых номеров на помещение")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM account_ids WHERE premise_id = $1 AND kind = 'cadastre'`, premiseID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO account_ids (premise_id, kind, value, value_norm)
		SELECT $1, 'cadastre', v, k FROM unnest($2::text[], $3::text[]) AS x(v, k)`, premiseID, values, keys); err != nil {
		return err
	}
	slog.Info("cadastral numbers changed", "staff", actor.ID, "premise", premiseID, "numbers", len(values))
	return tx.Commit(ctx)
}

// SearchPremises finds premises the way a dispatcher types: "кв 12", "Allinone 12", "12", a cadastral number, a personal account,
// an owner's name or phone. Every word must match the house, the number, an account, an owner or a resident phone.
func (s *Service) SearchPremises(ctx context.Context, q string, sc Scope) ([]PremiseInfo, error) {
	tokens := searchTokens(q)
	if len(tokens) == 0 {
		return []PremiseInfo{}, nil
	}
	where := []string{"($1::bigint[] IS NULL OR h.complex_id = ANY($1))"} // only the dispatcher's complexes
	args := []any{sc.param()}
	for _, t := range tokens {
		args = append(args, t, domain.NormalizeAccount(t), domain.NormalizePhone(t))
		n := len(args)
		raw, acc, phone := fmt.Sprintf("$%d", n-2), fmt.Sprintf("$%d", n-1), fmt.Sprintf("$%d", n)
		// a word of digits is a premise number, an account or a phone, not part of a house or owner name
		where = append(where, `((`+raw+` !~ '^[0-9]+$' AND h.name ILIKE '%' || `+raw+` || '%')
			OR lower(p.number) = lower(`+raw+`) OR (length(`+raw+`) >= 2 AND p.number ILIKE `+raw+` || '%')
			OR p.id IN (SELECT premise_id FROM account_ids WHERE value_norm = `+acc+` OR (length(`+acc+`) >= 4 AND value_norm LIKE '%' || `+acc+` || '%'))
			OR p.id IN (SELECT po.premise_id FROM premise_owners po JOIN owners o ON o.id = po.owner_id
			            WHERE (`+raw+` !~ '^[0-9]+$' AND o.full_name ILIKE '%' || `+raw+` || '%') OR (length(`+phone+`) >= 9 AND o.phone = `+phone+`))
			OR p.id IN (SELECT rp.premise_id FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id
			            WHERE length(`+phone+`) >= 9 AND u.phone = `+phone+`))`)
	}
	// exact premise-number hits first, then by house and number
	args = append(args, tokens[len(tokens)-1])
	order := fmt.Sprintf(` ORDER BY (lower(p.number) = lower($%d)) DESC, h.name, p.kind, length(p.number), p.number LIMIT 20`, len(args))
	rows, _ := s.db.Query(ctx, premiseInfoSelect+` WHERE `+strings.Join(where, " AND ")+order, args...)
	return pgx.CollectRows(rows, pgx.RowToStructByName[PremiseInfo])
}

// searchTokens splits a query into words and drops filler like "кв", "№", "дом", "uy".
func searchTokens(q string) []string {
	if _, key, err := domain.ParseCadastre(q); err == nil {
		return []string{key} // a whole cadastral number, whatever separators it was typed with
	}
	// a phone typed with spaces, dashes or brackets ("+998 90 111-22-33") is one number, not five words
	if strings.Trim(q, "0123456789+-() ") == "" {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, q)
		if len(digits) >= 7 && strings.ContainsAny(strings.TrimSpace(q), " -()+") {
			return []string{digits}
		}
	}
	filler := map[string]bool{"кв": true, "квартира": true, "квартиры": true, "дом": true, "№": true, "no": true, "n": true,
		"xonadon": true, "uy": true, "подъезд": true, "podyezd": true}
	var out []string
	for _, t := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '.' }) {
		t = strings.TrimPrefix(t, "№")
		if t == "" || filler[t] {
			continue
		}
		out = append(out, t)
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// ---------- Verification queue (dispatcher) ----------

type Verification struct {
	ID           int64     `json:"id" db:"id"`
	AccountInput string    `json:"accountInput" db:"account_input"`
	Phone        *string   `json:"phone" db:"phone"`
	ResidentName *string   `json:"residentName" db:"resident_name"`
	PremiseID    *int64    `json:"premiseId" db:"premise_id"`
	Premise      *string   `json:"premise" db:"premise"`
	Owners       *string   `json:"owners" db:"owners"`
	FailedTries  int       `json:"failedTries" db:"failed_tries"`
	Status       string    `json:"status" db:"status"`
	CreatedAt    time.Time `json:"createdAt" db:"created_at"`
}

// ListVerifications: requests for a premise of the scope, and those whose account was not found (anyone may take them).
func (s *Service) ListVerifications(ctx context.Context, status string, sc Scope) ([]Verification, error) {
	if status == "" {
		status = "pending"
	}
	rows, _ := s.db.Query(ctx, `
		SELECT v.id, v.account_input, v.phone, u.first_name AS resident_name, v.premise_id,
		       h.name || ', №' || p.number AS premise,
		       (SELECT string_agg(o.full_name || COALESCE(' +' || o.phone, ''), '; ') FROM premise_owners po
		          JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = v.premise_id) AS owners,
		       (SELECT count(*) FROM link_attempts la WHERE la.tg_user_id = v.tg_user_id AND NOT la.success)::int AS failed_tries,
		       v.status, v.created_at
		FROM verification_requests v
		JOIN tg_users u ON u.id = v.tg_user_id
		LEFT JOIN premises p ON p.id = v.premise_id
		LEFT JOIN houses h ON h.id = p.house_id
		WHERE v.status = $1 AND ($2::bigint[] IS NULL OR v.premise_id IS NULL OR h.complex_id = ANY($2))
		ORDER BY v.created_at`, status, sc.param())
	return pgx.CollectRows(rows, pgx.RowToStructByName[Verification])
}

type ResolveInput struct {
	Approve   bool   `json:"approve"`
	PremiseID int64  `json:"premiseId"` // dispatcher may pick the premise when the account was not found
	Role      string `json:"role"`      // owner | family | tenant: what the documents say; required to approve
	SavePhone bool   `json:"savePhone"` // owners only
	// SaveCadastre: the number the resident typed is right (seen in the document) and joins the registry
	SaveCadastre bool   `json:"saveCadastre"`
	Comment      string `json:"comment"`
}

func (s *Service) ResolveVerification(ctx context.Context, id, staffID int64, in ResolveInput, sc Scope) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var residentID int64
	var premiseID *int64
	var phone *string
	var status, input string
	err = tx.QueryRow(ctx, `SELECT tg_user_id, premise_id, phone, status, account_input FROM verification_requests WHERE id = $1 FOR UPDATE`, id).
		Scan(&residentID, &premiseID, &phone, &status, &input)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if premiseID != nil {
		if ok, err := s.PremiseInScope(ctx, sc, *premiseID); err != nil || !ok {
			if err == nil {
				err = ErrNotFound // a resident of another complex
			}
			return err
		}
	}
	if status != "pending" {
		return ErrConflict
	}
	if in.PremiseID > 0 {
		if ok, err := s.PremiseInScope(ctx, sc, in.PremiseID); err != nil || !ok {
			if err == nil {
				err = invalid("Помещение не найдено в ваших ЖК")
			}
			return err
		}
		premiseID = &in.PremiseID
	}

	newStatus := "rejected"
	if in.Approve {
		if premiseID == nil {
			return invalid("Выберите помещение")
		}
		newStatus = "approved"
		if roleTitles[in.Role] == "" {
			return invalid("Укажите, кто это: собственник, член семьи или арендатор")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO resident_premises (tg_user_id, premise_id, verified, method, role) VALUES ($1, $2, true, 'dispatcher', $3)
			ON CONFLICT (tg_user_id, premise_id) DO UPDATE SET verified = true, method = 'dispatcher', role = EXCLUDED.role, invited_by = NULL`,
			residentID, *premiseID, in.Role); err != nil {
			return err
		}
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "access_granted", ResidentID: residentID, PremiseID: *premiseID,
			Actor: Actor{ID: staffID}, Details: roleTitles[in.Role] + ": проверил диспетчер"}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE requests SET unverified = false WHERE tg_user_id = $1 AND premise_id = $2`, residentID, *premiseID); err != nil {
			return err
		}
		if in.SavePhone && in.Role == "owner" && phone != nil {
			if err := fillOwnerPhone(ctx, tx, *premiseID, *phone, residentID); err != nil {
				return err
			}
		}
		if in.SaveCadastre {
			// a number that already belongs to a premise stays where it is
			if value, key, err := domain.ParseCadastre(input); err == nil {
				if _, err := tx.Exec(ctx, `INSERT INTO account_ids (premise_id, kind, value, value_norm) VALUES ($1, 'cadastre', $2, $3)
					ON CONFLICT (kind, value_norm) DO NOTHING`, *premiseID, value, key); err != nil {
					return err
				}
			}
		}
	} else if premiseID != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM resident_premises WHERE tg_user_id = $1 AND premise_id = $2 AND NOT verified`, residentID, *premiseID); err != nil {
			return err
		}
	}
	if !in.Approve {
		e := AccessEvent{Kind: "verification_rejected", ResidentID: residentID, Actor: Actor{ID: staffID}, Details: "номер " + input + ". " + in.Comment}
		if premiseID != nil {
			e.PremiseID = *premiseID
		}
		if err := s.logAccess(ctx, tx, e); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE verification_requests SET status = $2, comment = NULLIF($3, ''), resolved_by = $4, resolved_at = now(),
		premise_id = $5 WHERE id = $1`, id, newStatus, in.Comment, staffID, premiseID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	var chat int64
	var lang string
	if err := s.db.QueryRow(ctx, `SELECT telegram_id, language FROM tg_users WHERE id = $1`, residentID).Scan(&chat, &lang); err == nil {
		if in.Approve {
			s.send(ctx, &chat, i18n.T(lang, "verify_approved"), nil)
		} else {
			s.send(ctx, &chat, i18n.T(lang, "verify_rejected", in.Comment), nil)
		}
	}
	return nil
}

// ---------- Registry import (admin) ----------

type ImportResult struct {
	Rows     int           `json:"rows"`
	Imported int           `json:"imported"`
	Errors   []ImportError `json:"errors"`
}

type ImportError struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// ImportColumns is the expected CSV header (separator ";" or ","). "complex" (ЖК) is optional: it is used for
// houses that are new to the registry; without it a new house joins the complex named after it ("X, 3-uy" -> "X").
// "cadastre" is what residents sign in with; "account" is needed only for the exchange with the accounting system.
var ImportColumns = []string{"complex", "house", "entrance", "floor", "number", "kind", "area", "cadastre", "account_kind", "account", "owner_name", "owner_phone"}

// ImportRegistry upserts houses, premises, cadastral numbers, personal accounts and owners from a CSV export.
// Rows with errors are skipped and reported; valid rows are imported.
func (s *Service) ImportRegistry(ctx context.Context, r io.Reader) (ImportResult, error) {
	data, err := io.ReadAll(io.LimitReader(r, 20<<20))
	if err != nil {
		return ImportResult{}, err
	}
	text := strings.TrimPrefix(string(data), string(rune(0xFEFF))) // Excel adds a BOM
	reader := csv.NewReader(strings.NewReader(text))
	firstLine, _, _ := strings.Cut(text, "\n")
	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		reader.Comma = ';'
	}
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return ImportResult{}, invalid("Не удалось прочитать CSV: %v", err)
	}
	if len(records) < 2 {
		return ImportResult{}, invalid("Файл пуст")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, c := range []string{"house", "number"} {
		if _, ok := col[c]; !ok {
			return ImportResult{}, invalid("Нет обязательной колонки %q. Ожидаемые колонки: %s", c, strings.Join(ImportColumns, ";"))
		}
	}
	_, hasCadastre := col["cadastre"]
	if _, hasAccount := col["account"]; !hasCadastre && !hasAccount {
		return ImportResult{}, invalid("Нужна колонка \"cadastre\" (кадастровый номер) или \"account\" (лицевой счёт). Ожидаемые колонки: %s", strings.Join(ImportColumns, ";"))
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	res := ImportResult{Errors: []ImportError{}}
	for i, rec := range records[1:] {
		line := i + 2
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		res.Rows++
		if err := s.importRow(ctx, get, rec); err != nil {
			res.Errors = append(res.Errors, ImportError{Line: line, Message: err.Error()})
			continue
		}
		res.Imported++
	}
	return res, nil
}

func (s *Service) importRow(ctx context.Context, get func([]string, string) string, rec []string) error {
	house, number, account := get(rec, "house"), get(rec, "number"), get(rec, "account")
	cadastre := get(rec, "cadastre")
	if house == "" || number == "" || (account == "" && cadastre == "") {
		return errors.New("пустые house, number или оба номера: cadastre и account")
	}
	var cadastreKey string
	if cadastre != "" {
		var err error
		if cadastre, cadastreKey, err = domain.ParseCadastre(cadastre); err != nil {
			return fmt.Errorf("cadastre: %q — %w", get(rec, "cadastre"), err)
		}
	}
	kind := get(rec, "kind")
	if kind == "" {
		kind = "apartment"
	}
	accKind := get(rec, "account_kind")
	if accKind == "" {
		accKind = "uk"
	}
	var floor *int
	if f := get(rec, "floor"); f != "" {
		v, err := strconv.Atoi(f)
		if err != nil {
			return fmt.Errorf("floor: %q не число", f)
		}
		floor = &v
	}
	var area *float64
	if a := get(rec, "area"); a != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(a, ",", "."), 64)
		if err != nil {
			return fmt.Errorf("area: %q не число", a)
		}
		area = &v
	}
	norm := domain.NormalizeAccount(account)
	if norm == "" && account != "" {
		return fmt.Errorf("account: %q пустой после нормализации", account)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var houseID, premiseID int64
	complexTitle := strings.Join(strings.Fields(get(rec, "complex")), " ")
	if complexTitle != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO complexes (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, complexTitle); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, `INSERT INTO houses (name, complex_id) VALUES ($1, (SELECT id FROM complexes WHERE name = NULLIF($2, '')))
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id`, house, complexTitle).Scan(&houseID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO premises (house_id, kind, entrance, floor, number, area) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)
		ON CONFLICT (house_id, kind, number) DO UPDATE SET
			entrance = COALESCE(EXCLUDED.entrance, premises.entrance),
			floor = COALESCE(EXCLUDED.floor, premises.floor),
			area = COALESCE(EXCLUDED.area, premises.area)
		RETURNING id`, houseID, kind, get(rec, "entrance"), floor, number, area).Scan(&premiseID); err != nil {
		return err
	}
	if cadastreKey != "" { // residents sign in with it: a typing error must not hand somebody's flat over to a neighbour
		if existing, err := s.numberOwner(ctx, "cadastre", cadastreKey, premiseID); err != nil {
			return err
		} else if existing != "" {
			return fmt.Errorf("кадастровый номер %s уже записан за помещением: %s", cadastre, existing)
		}
	}
	for _, n := range [][3]string{{"cadastre", cadastre, cadastreKey}, {accKind, account, norm}} {
		if n[2] == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO account_ids (premise_id, kind, value, value_norm) VALUES ($1, $2, $3, $4)
			ON CONFLICT (kind, value_norm) DO UPDATE SET premise_id = EXCLUDED.premise_id, value = EXCLUDED.value`,
			premiseID, n[0], n[1], n[2]); err != nil {
			return err
		}
	}

	if name := get(rec, "owner_name"); name != "" {
		phone := domain.NormalizePhone(get(rec, "owner_phone"))
		var ownerID int64
		err := tx.QueryRow(ctx, `
			SELECT o.id FROM owners o
			WHERE (o.id IN (SELECT owner_id FROM premise_owners WHERE premise_id = $1) AND lower(o.full_name) = lower($2))
			   OR ($3 <> '' AND o.phone = $3 AND lower(o.full_name) = lower($2))
			LIMIT 1`, premiseID, name, phone).Scan(&ownerID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := tx.QueryRow(ctx, `INSERT INTO owners (full_name, phone) VALUES ($1, NULLIF($2, '')) RETURNING id`,
				name, phone).Scan(&ownerID); err != nil {
				return err
			}
		case err != nil:
			return err
		case phone != "":
			if _, err := tx.Exec(ctx, `UPDATE owners SET phone = $2 WHERE id = $1`, ownerID, phone); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO premise_owners (premise_id, owner_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			premiseID, ownerID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
