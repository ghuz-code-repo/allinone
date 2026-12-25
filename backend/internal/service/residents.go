package service

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/auth"
	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

type Resident struct {
	ID         int64   `json:"id"`
	TelegramID int64   `json:"telegramId"`
	FirstName  string  `json:"firstName"`
	Phone      *string `json:"phone"`
	Language   string  `json:"language"`
	Blocked    bool    `json:"-"`
}

type ResidentPremise struct {
	ID       int64   `json:"id" db:"id"`
	HouseID  int64   `json:"houseId" db:"house_id"`
	House    string  `json:"house" db:"house"`
	Number   string  `json:"number" db:"number"`
	Kind     string  `json:"kind" db:"kind"`
	Entrance *string `json:"entrance" db:"entrance"`
	Floor    *int32  `json:"floor" db:"floor"`
	Verified bool    `json:"verified" db:"verified"`
	Role     string  `json:"role" db:"role"` // owner | family | tenant
}

type ResidentProfile struct {
	Resident
	Premises             []ResidentPremise `json:"premises"`
	PendingVerifications int               `json:"pendingVerifications"`
	PrivacyAccepted      bool              `json:"privacyAccepted"` // consent to the current version of the privacy policy
}

// UpsertTelegramUser creates or refreshes a resident record from Telegram user data.
func (s *Service) UpsertTelegramUser(ctx context.Context, u auth.TelegramUser) (Resident, error) {
	lang := i18n.Lang(u.LanguageCode)
	var r Resident
	err := s.db.QueryRow(ctx, `
		INSERT INTO tg_users (telegram_id, first_name, username, language)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (telegram_id) DO UPDATE SET first_name = EXCLUDED.first_name, username = EXCLUDED.username
		RETURNING id, telegram_id, COALESCE(first_name, ''), phone, language, blocked`,
		u.ID, u.FirstName, u.Username, lang).Scan(&r.ID, &r.TelegramID, &r.FirstName, &r.Phone, &r.Language, &r.Blocked)
	return r, err
}

func (s *Service) ResidentByTelegram(ctx context.Context, telegramID int64) (Resident, error) {
	var r Resident
	err := s.db.QueryRow(ctx, `SELECT id, telegram_id, COALESCE(first_name, ''), phone, language, blocked FROM tg_users WHERE telegram_id = $1`,
		telegramID).Scan(&r.ID, &r.TelegramID, &r.FirstName, &r.Phone, &r.Language, &r.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// SetPhoneByTelegram stores the phone shared via the bot's request_contact button.
func (s *Service) SetPhoneByTelegram(ctx context.Context, telegramID int64, phone string) error {
	p := domain.NormalizePhone(phone)
	if p == "" {
		return invalid("invalid phone")
	}
	_, err := s.db.Exec(ctx, `UPDATE tg_users SET phone = $2 WHERE telegram_id = $1`, telegramID, p)
	return err
}

// SetPhoneDev lets a resident set a phone without Telegram (DEV_AUTH only).
func (s *Service) SetPhoneDev(ctx context.Context, residentID int64, phone string) error {
	p := domain.NormalizePhone(phone)
	if p == "" {
		return invalid("Неверный номер телефона")
	}
	_, err := s.db.Exec(ctx, `UPDATE tg_users SET phone = $2 WHERE id = $1`, residentID, p)
	return err
}

func (s *Service) SetLanguage(ctx context.Context, residentID int64, lang string) error {
	_, err := s.db.Exec(ctx, `UPDATE tg_users SET language = $2 WHERE id = $1`, residentID, i18n.Lang(lang))
	return err
}

func (s *Service) SetLanguageByTelegram(ctx context.Context, telegramID int64, lang string) error {
	_, err := s.db.Exec(ctx, `UPDATE tg_users SET language = $2 WHERE telegram_id = $1`, telegramID, i18n.Lang(lang))
	return err
}

func (s *Service) ResidentProfile(ctx context.Context, residentID int64) (ResidentProfile, error) {
	var p ResidentProfile
	err := s.db.QueryRow(ctx, `SELECT id, telegram_id, COALESCE(first_name, ''), phone, language FROM tg_users WHERE id = $1 AND NOT blocked`,
		residentID).Scan(&p.ID, &p.TelegramID, &p.FirstName, &p.Phone, &p.Language)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	rows, _ := s.db.Query(ctx, `
		SELECT p.id, p.house_id, h.name AS house, p.number, p.kind, p.entrance, p.floor, rp.verified, rp.role
		FROM resident_premises rp
		JOIN premises p ON p.id = rp.premise_id
		JOIN houses h ON h.id = p.house_id
		WHERE rp.tg_user_id = $1
		ORDER BY h.name, p.kind, p.number`, residentID)
	p.Premises, err = pgx.CollectRows(rows, pgx.RowToStructByName[ResidentPremise])
	if err != nil {
		return p, err
	}
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM verification_requests WHERE tg_user_id = $1 AND status = 'pending'`,
		residentID).Scan(&p.PendingVerifications)
	if err != nil {
		return p, err
	}
	p.PrivacyAccepted, err = s.PrivacyAccepted(ctx, residentID)
	return p, err
}

// LinkResult tells the Mini App what to do next.
//   - linked: premise attached and verified
//   - bad_format: the input is not a cadastral number (Message says what is wrong); not counted as an attempt
//   - failed: the number is not in the registry or the phone is not the owner's. One answer for both,
//     so it does not reveal which premises are in the registry; the resident may turn to the dispatcher
//   - rate_limited: too many failed attempts
type LinkResult struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

const (
	maxFailsPerHour = 5
	maxFailsPerDay  = 10
)

// LinkByCadastre attaches a premise to the resident by its cadastral number (the new or the old form).
// The number only names the premise: it is not a secret, and neither is the area. The proof is the phone confirmed by
// Telegram: it must be the owner's phone in the registry. Everybody else is checked by the dispatcher or invited by the owner.
func (s *Service) LinkByCadastre(ctx context.Context, residentID int64, input string) (LinkResult, error) {
	if _, _, err := domain.ParseCadastre(input); err != nil {
		return LinkResult{Status: "bad_format", Message: cadastreHint(err)}, nil
	}
	var hour, day int
	if err := s.db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE created_at > now() - interval '1 hour'),
		       count(*) FILTER (WHERE created_at > now() - interval '1 day')
		FROM link_attempts WHERE tg_user_id = $1 AND NOT success`, residentID).Scan(&hour, &day); err != nil {
		return LinkResult{}, err
	}
	if hour >= maxFailsPerHour || day >= maxFailsPerDay {
		return LinkResult{Status: "rate_limited"}, nil
	}

	premiseID, err := s.findPremiseByCadastre(ctx, input)
	if err != nil {
		return LinkResult{}, err
	}
	var ownerID int64
	err = s.db.QueryRow(ctx, `
		SELECT o.id FROM premise_owners po JOIN owners o ON o.id = po.owner_id JOIN tg_users u ON u.id = $2
		WHERE po.premise_id = $1 AND o.phone = u.phone ORDER BY o.id LIMIT 1`, premiseID, residentID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.recordAttempt(ctx, residentID, input, false)
		_ = s.logAccess(ctx, s.db, AccessEvent{Kind: "access_denied", ResidentID: residentID, PremiseID: premiseID,
			Details: "номер " + strings.TrimSpace(input) + ": нет в реестре или телефон не совпал"})
		return LinkResult{Status: "failed"}, nil
	}
	if err != nil {
		return LinkResult{}, err
	}
	if err := s.linkOwner(ctx, residentID, ownerID, "phone"); err != nil {
		return LinkResult{}, err
	}
	s.recordAttempt(ctx, residentID, input, true)
	return LinkResult{Status: "linked"}, nil
}

// cadastreHint is the code of an input error for the app, which shows the text in the resident's language.
func cadastreHint(err error) string {
	switch {
	case errors.Is(err, domain.ErrCadastreEmpty):
		return "empty"
	case errors.Is(err, domain.ErrCadastreNoFlat):
		return "no_flat"
	}
	return "format"
}

// findPremiseByCadastre returns the premise with this cadastral number, or 0 if there is none.
func (s *Service) findPremiseByCadastre(ctx context.Context, input string) (int64, error) {
	_, key, err := domain.ParseCadastre(input)
	if err != nil {
		return 0, nil
	}
	var id int64
	err = s.db.QueryRow(ctx, `SELECT premise_id FROM account_ids
		WHERE kind = 'cadastre' AND value_norm = $1 AND (valid_to IS NULL OR valid_to >= current_date)`, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// linkOwner attaches every premise of the owner to the resident as verified.
func (s *Service) linkOwner(ctx context.Context, residentID, ownerID int64, method string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE tg_users SET owner_id = $2 WHERE id = $1`, residentID, ownerID); err != nil {
		return err
	}
	// a former tenant or family member who turned out to be the owner stops depending on the one who invited them
	rows, _ := tx.Query(ctx, `
		INSERT INTO resident_premises AS rp (tg_user_id, premise_id, verified, method)
		SELECT $1, premise_id, true, $3 FROM premise_owners WHERE owner_id = $2
		ON CONFLICT (tg_user_id, premise_id) DO UPDATE SET verified = true, method = EXCLUDED.method, role = 'owner', invited_by = NULL
		WHERE NOT (rp.verified AND rp.role = 'owner')
		RETURNING premise_id`, residentID, ownerID, method)
	opened, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range opened {
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "access_granted", ResidentID: residentID, PremiseID: id,
			Details: "собственник: телефон из Telegram совпал с реестром"}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// fillOwnerPhone saves the phone to the premise's only owner when that owner has no phone yet.
func fillOwnerPhone(ctx context.Context, tx pgx.Tx, premiseID int64, phone string, residentID int64) error {
	var ownerID int64
	err := tx.QueryRow(ctx, `
		SELECT o.id FROM premise_owners po JOIN owners o ON o.id = po.owner_id
		WHERE po.premise_id = $1 AND o.phone IS NULL
		  AND (SELECT count(*) FROM premise_owners WHERE premise_id = $1) = 1`, premiseID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE owners SET phone = $2 WHERE id = $1`, ownerID, phone); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE tg_users SET owner_id = $2 WHERE id = $1`, residentID, ownerID)
	return err
}

func (s *Service) recordAttempt(ctx context.Context, residentID int64, input string, success bool) {
	_, _ = s.db.Exec(ctx, `INSERT INTO link_attempts (tg_user_id, account_input, success) VALUES ($1, $2, $3)`,
		residentID, input, success)
}

// RequestVerification sends the cadastral number to the dispatcher for manual verification.
// If the number is in the registry, the resident gets limited (unverified) access to the premise meanwhile.
func (s *Service) RequestVerification(ctx context.Context, residentID int64, input string) error {
	input, _, err := domain.ParseCadastre(input)
	if err != nil {
		return invalid("%v", err)
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM verification_requests
		WHERE tg_user_id = $1 AND account_input = $2 AND status = 'pending')`, residentID, input).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	premiseID, err := s.findPremiseByCadastre(ctx, input)
	if err != nil {
		return err
	}
	var pid *int64
	if premiseID > 0 {
		pid = &premiseID
		if _, err := s.db.Exec(ctx, `INSERT INTO resident_premises (tg_user_id, premise_id, verified)
			VALUES ($1, $2, false) ON CONFLICT DO NOTHING`, residentID, premiseID); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO verification_requests (tg_user_id, premise_id, account_input, phone)
		SELECT $1, $2, $3, phone FROM tg_users WHERE id = $1`, residentID, pid, input); err != nil {
		return err
	}
	var complexID *int64 // the number was found: the dispatchers of that complex; not found: everyone
	if pid != nil {
		var c int64
		if err := s.db.QueryRow(ctx, `SELECT h.complex_id FROM premises p JOIN houses h ON h.id = p.house_id WHERE p.id = $1`, *pid).Scan(&c); err == nil {
			complexID = &c
		}
	}
	s.notifyManagers(ctx, complexID, func(lang string) string { return i18n.T(lang, "staff_verification", input) })
	return nil
}

// ResidentChatIDs lists Telegram chats of residents (accounts not bound to staff), skipping test accounts.
func (s *Service) ResidentChatIDs(ctx context.Context) ([]int64, error) {
	rows, _ := s.db.Query(ctx, `SELECT u.telegram_id FROM tg_users u
		WHERE NOT u.blocked AND u.telegram_id < $1
		  AND NOT EXISTS (SELECT 1 FROM staff st WHERE st.telegram_id = u.telegram_id) ORDER BY u.id`, DemoChatFloor)
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
