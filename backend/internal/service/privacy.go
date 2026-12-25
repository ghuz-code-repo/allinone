package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/i18n"
)

// ---------- Privacy policy and consent ----------
//
// A resident uses the bot and the app only after accepting the current version of the policy. Every consent keeps
// the version, the language, the time and where it was given, so it can be proved; published versions never change.

type PrivacyPolicy struct {
	Version     int       `json:"version"`
	Uz          string    `json:"uz"`
	Ru          string    `json:"ru"`
	PublishedAt time.Time `json:"publishedAt"`
}

// Text returns the policy in the language.
func (p PrivacyPolicy) Text(lang string) string {
	if i18n.Lang(lang) == i18n.RU {
		return p.Ru
	}
	return p.Uz
}

func (s *Service) currentPolicy(ctx context.Context) (PrivacyPolicy, error) {
	var p PrivacyPolicy
	err := s.db.QueryRow(ctx, `SELECT version, body_uz, body_ru, published_at FROM privacy_policies ORDER BY version DESC LIMIT 1`).
		Scan(&p.Version, &p.Uz, &p.Ru, &p.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Privacy returns the current policy with the company details from the settings filled in.
func (s *Service) Privacy(ctx context.Context) (PrivacyPolicy, error) {
	p, err := s.currentPolicy(ctx)
	if err != nil {
		return p, err
	}
	st := s.Settings(ctx)
	fill := func(text, company string) string {
		return strings.NewReplacer("{company}", orDash(st.Company.Name, company), "{address}", orDash(st.Company.Address, "—"),
			"{stir}", orDash(st.Company.STIR, "—"), "{phone}", orDash(st.DispatcherPhone, "—")).Replace(text)
	}
	p.Uz, p.Ru = fill(p.Uz, "Boshqaruv kompaniyasi"), fill(p.Ru, "Управляющая компания")
	return p, nil
}

func orDash(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// PrivacyAccepted reports whether the resident has accepted the current version and has not withdrawn the consent.
func (s *Service) PrivacyAccepted(ctx context.Context, residentID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_consents
		WHERE tg_user_id = $1 AND revoked_at IS NULL AND version = (SELECT max(version) FROM privacy_policies))`, residentID).Scan(&ok)
	return ok, err
}

// AcceptPrivacy stores the consent. The version must be the one the resident was shown: if a new one was published
// meanwhile, they have to read it first (ErrConflict).
func (s *Service) AcceptPrivacy(ctx context.Context, residentID int64, version int, source string) error {
	tag, err := s.db.Exec(ctx, `INSERT INTO privacy_consents (tg_user_id, version, source, language)
		SELECT u.id, $2, $3, u.language FROM tg_users u
		WHERE u.id = $1 AND $2 = (SELECT max(version) FROM privacy_policies)
		ON CONFLICT (tg_user_id, version) WHERE revoked_at IS NULL DO UPDATE SET version = EXCLUDED.version`, residentID, version, source)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return err
}

// RevokePrivacy withdraws the consent: the app closes for the resident, and the managers are told,
// because destroying the data takes a person's decision (documents have their own storage periods).
func (s *Service) RevokePrivacy(ctx context.Context, residentID int64) error {
	tag, err := s.db.Exec(ctx, `UPDATE privacy_consents SET revoked_at = now() WHERE tg_user_id = $1 AND revoked_at IS NULL`, residentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	var who string
	if err := s.db.QueryRow(ctx, `SELECT concat_ws(', ', COALESCE(NULLIF(u.first_name, ''), '—'), '+' || u.phone,
			(SELECT string_agg(h.name || ' №' || p.number, '; ') FROM resident_premises rp JOIN premises p ON p.id = rp.premise_id
			   JOIN houses h ON h.id = p.house_id WHERE rp.tg_user_id = u.id))
		FROM tg_users u WHERE u.id = $1`, residentID).Scan(&who); err == nil {
		go s.notifyManagers(context.WithoutCancel(ctx), nil, func(l string) string { return i18n.T(l, "staff_privacy_revoked", who) })
	}
	return nil
}

// ---------- editing (admin) ----------

type PolicyVersion struct {
	Version     int       `json:"version" db:"version"`
	Uz          string    `json:"uz" db:"body_uz"`
	Ru          string    `json:"ru" db:"body_ru"`
	PublishedAt time.Time `json:"publishedAt" db:"published_at"`
	PublishedBy *string   `json:"publishedBy" db:"published_by"`
	Accepted    int       `json:"accepted" db:"accepted"` // residents whose consent to this version is in force
}

func (s *Service) PolicyVersions(ctx context.Context) ([]PolicyVersion, error) {
	rows, _ := s.db.Query(ctx, `SELECT p.version, p.body_uz, p.body_ru, p.published_at, st.full_name AS published_by,
		(SELECT count(*) FROM privacy_consents c WHERE c.version = p.version AND c.revoked_at IS NULL)::int AS accepted
		FROM privacy_policies p LEFT JOIN staff st ON st.id = p.published_by ORDER BY p.version DESC`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[PolicyVersion])
}

// PublishPolicy saves a new version of the text; every resident has to accept it again.
func (s *Service) PublishPolicy(ctx context.Context, actor Actor, uz, ru string) (int, error) {
	uz, ru = strings.TrimSpace(uz), strings.TrimSpace(ru)
	if len([]rune(uz)) < 200 || len([]rune(ru)) < 200 {
		return 0, invalid("Текст политики слишком короткий: заполните обе версии, узбекскую и русскую")
	}
	cur, err := s.currentPolicy(ctx)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	if cur.Uz == uz && cur.Ru == ru {
		return 0, invalid("Текст не изменился")
	}
	var v int
	err = s.db.QueryRow(ctx, `INSERT INTO privacy_policies (version, body_uz, body_ru, published_by)
		SELECT COALESCE(max(version), 0) + 1, $1, $2, $3 FROM privacy_policies RETURNING version`, uz, ru, actor.ID).Scan(&v)
	return v, err
}
