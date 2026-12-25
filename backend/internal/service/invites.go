package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ---------- Family members and tenants ----------
//
// The owner (linked by the personal account) invites people with a one-time bot link:
//   family — sees all requests of the premise and its payments;
//   tenant — sees only the requests they created.

type PremiseMember struct {
	ResidentID int64   `json:"residentId" db:"id"`
	Name       string  `json:"name" db:"name"`
	Phone      *string `json:"phone" db:"phone"`
	Role       string  `json:"role" db:"role"`
	Me         bool    `json:"me" db:"me"`
}

type Invite struct {
	Link      string    `json:"link"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ownerOf checks that the resident is a verified owner of the premise.
func (s *Service) ownerOf(ctx context.Context, residentID, premiseID int64) error {
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM resident_premises
		WHERE tg_user_id = $1 AND premise_id = $2 AND verified AND role = 'owner')`, residentID, premiseID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalid("only_owner")
	}
	return nil
}

func (s *Service) PremiseMembers(ctx context.Context, residentID, premiseID int64) ([]PremiseMember, error) {
	if err := s.ownerOf(ctx, residentID, premiseID); err != nil {
		return nil, err
	}
	rows, _ := s.db.Query(ctx, `
		SELECT u.id, COALESCE(NULLIF(u.first_name, ''), '—') AS name, u.phone, rp.role, u.id = $1 AS me
		FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id
		WHERE rp.premise_id = $2 AND rp.verified
		ORDER BY rp.role = 'owner' DESC, rp.created_at`, residentID, premiseID)
	return pgx.CollectRows(rows, pgx.RowToStructByName[PremiseMember])
}

func (s *Service) CreateInvite(ctx context.Context, residentID, premiseID int64, role string) (Invite, error) {
	if role != "family" && role != "tenant" {
		return Invite{}, invalid("Выберите, кого приглашаете")
	}
	if err := s.ownerOf(ctx, residentID, premiseID); err != nil {
		return Invite{}, err
	}
	if s.cfg.BotUsername == "" {
		return Invite{}, invalid("Бот не настроен: ссылку создать нельзя")
	}
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return Invite{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	exp := time.Now().Add(time.Duration(s.Settings(ctx).InviteHours) * time.Hour)
	if _, err := s.db.Exec(ctx, `INSERT INTO premise_invites (token, premise_id, role, created_by, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		token, premiseID, role, residentID, exp); err != nil {
		return Invite{}, err
	}
	return Invite{Link: fmt.Sprintf("https://t.me/%s?start=inv_%s", s.cfg.BotUsername, token), Role: role, ExpiresAt: exp}, nil
}

// RevokeMember removes a family member's or tenant's access. Owners cannot be removed here.
func (s *Service) RevokeMember(ctx context.Context, residentID, premiseID, memberID int64) error {
	if err := s.ownerOf(ctx, residentID, premiseID); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var role string
	err = tx.QueryRow(ctx, `DELETE FROM resident_premises WHERE premise_id = $1 AND tg_user_id = $2 AND role <> 'owner' RETURNING role`,
		premiseID, memberID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "access_revoked", ResidentID: memberID, PremiseID: premiseID,
		Actor: Actor{Role: domain.RoleResident, ID: residentID}, Details: roleTitles[role]}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetPendingInvite remembers an invite opened in the bot before the phone number is known.
func (s *Service) SetPendingInvite(ctx context.Context, telegramID int64, token string) error {
	_, err := s.db.Exec(ctx, `UPDATE tg_users SET pending_invite = $2 WHERE telegram_id = $1`, telegramID, token)
	return err
}

// AcceptPendingInvite accepts the remembered invite, if any. It returns "" when there was none.
func (s *Service) AcceptPendingInvite(ctx context.Context, telegramID int64) (string, error) {
	var token *string
	if err := s.db.QueryRow(ctx, `WITH old AS (SELECT pending_invite FROM tg_users WHERE telegram_id = $1 FOR UPDATE)
		UPDATE tg_users SET pending_invite = NULL WHERE telegram_id = $1 RETURNING (SELECT pending_invite FROM old)`,
		telegramID).Scan(&token); err != nil || token == nil {
		return "", err
	}
	return s.AcceptInvite(ctx, telegramID, *token)
}

var ErrInviteInvalid = errors.New("invite invalid")

// AcceptInvite links the Telegram user to the invite's premise. It returns the premise address.
func (s *Service) AcceptInvite(ctx context.Context, telegramID int64, token string) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var userID, premiseID, inviter int64
	var role, lang, house, number, kind string
	err = tx.QueryRow(ctx, `
		SELECT u.id, u.language, i.premise_id, i.role, i.created_by, h.name, p.number, p.kind
		FROM premise_invites i JOIN tg_users u ON u.telegram_id = $2
		JOIN premises p ON p.id = i.premise_id JOIN houses h ON h.id = p.house_id
		WHERE i.token = $1 AND i.used_at IS NULL AND i.expires_at > now() FOR UPDATE OF i`, token, telegramID).
		Scan(&userID, &lang, &premiseID, &role, &inviter, &house, &number, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInviteInvalid
	}
	if err != nil {
		return "", err
	}
	// a confirmed link (for example the person is an owner too) is kept as it is; one that waits for the dispatcher becomes the invited one
	tag, err := tx.Exec(ctx, `INSERT INTO resident_premises (tg_user_id, premise_id, verified, method, role, invited_by)
		VALUES ($1, $2, true, 'invite', $3, $4) ON CONFLICT (tg_user_id, premise_id) DO UPDATE SET verified = true, method = 'invite',
		role = EXCLUDED.role, invited_by = EXCLUDED.invited_by WHERE NOT resident_premises.verified`, userID, premiseID, role, inviter)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() > 0 {
		if err := s.logAccess(ctx, tx, AccessEvent{Kind: "access_granted", ResidentID: userID, PremiseID: premiseID,
			Actor: Actor{Role: domain.RoleResident, ID: inviter}, Details: roleTitles[role] + ": приглашение собственника"}); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE premise_invites SET used_by = $2, used_at = now() WHERE token = $1`, token, userID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	addressIn := func(l string) string { return premiseLabel(house, number, kind, l) }
	address := addressIn(lang)
	go func() {
		ctx := context.WithoutCancel(ctx)
		var chat int64
		var name, l string
		if err := s.db.QueryRow(ctx, `SELECT o.telegram_id, o.language, COALESCE(NULLIF(n.first_name, ''), '—')
			FROM tg_users o, tg_users n WHERE o.id = $1 AND n.id = $2`, inviter, userID).Scan(&chat, &l, &name); err == nil {
			s.send(ctx, &chat, i18n.T(l, "invite_used", name, addressIn(l), i18n.T(l, "role_"+role)), nil)
		}
	}()
	return address, nil
}

// AcceptInviteResident accepts an invite inside the app (the resident pasted the link or code).
func (s *Service) AcceptInviteResident(ctx context.Context, residentID int64, token string) (string, error) {
	token = strings.TrimSpace(token)
	if i := strings.LastIndex(token, "inv_"); i >= 0 {
		token = token[i+4:]
	}
	var tgID int64
	var phone *string
	if err := s.db.QueryRow(ctx, `SELECT telegram_id, phone FROM tg_users WHERE id = $1`, residentID).Scan(&tgID, &phone); err != nil {
		return "", err
	}
	if phone == nil {
		return "", invalid("phone_required")
	}
	return s.AcceptInvite(ctx, tgID, token)
}
