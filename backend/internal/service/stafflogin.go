package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"rsc.io/qr"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ---------- Staff login ----------
//
// Workers: login and password, or the app opened from the bot by a bound Telegram account.
// Dispatchers and administrators: the password and, as the second factor, their own Telegram —
// a code from the bot, or the cabinet opened inside the bot (Telegram signs who opened it).
// Whoever has no Telegram bound yet binds it during the login; a session is never issued before the second step.

const (
	maxLoginFails = 5                // wrong passwords and codes in a row …
	loginLock     = 15 * time.Minute // … within this time close the login until the oldest of them is this old
	codeTTL       = 5 * time.Minute
	linkStepTTL   = 15 * time.Minute // time to open the bot and bind Telegram during the login
	staffLinkTTL  = 24 * time.Hour   // a binding link sent by the administrator
)

var (
	ErrBadCredentials = errors.New("bad credentials")
	ErrBadCode        = errors.New("wrong code")
	ErrCodeExpired    = errors.New("code expired")
	ErrLinkFirst      = errors.New("telegram is not linked yet")
	ErrCodeNotSent    = errors.New("the bot could not deliver the code")
)

// LockedError: too many wrong attempts. It looks the same for logins that do not exist.
type LockedError struct{ Until time.Time }

func (e LockedError) Error() string { return "login is locked until " + e.Until.Format(time.RFC3339) }

// Minutes left, at least one.
func (e LockedError) Minutes() int {
	return max(1, int((time.Until(e.Until)+59*time.Second)/time.Minute))
}

// LoginResult is either a signed-in person or the next step.
type LoginResult struct {
	Staff     *Staff
	Step      string // code — enter the code from Telegram; link — first bind Telegram with Link, then enter the code
	Challenge string // names this login attempt; the code is accepted only together with it
	Link      string
	QR        string // Link as a PNG data URL, to open it on the phone
}

// a hash nobody has the password of: unknown logins take as long to check as real ones
var noSuchStaffHash, _ = bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)

// StaffLogin checks the password. telegramID is the Telegram account that opened the app (0 in a browser).
func (s *Service) StaffLogin(ctx context.Context, login, password string, telegramID int64) (LoginResult, error) {
	login = strings.ToLower(strings.TrimSpace(login))
	if r := []rune(login); len(r) > 64 {
		login = string(r[:64])
	}
	var id int64
	var hash, role string
	var bound *int64
	err := s.db.QueryRow(ctx, `SELECT id, password_hash, role, telegram_id FROM staff WHERE login = $1 AND active`, login).Scan(&id, &hash, &role, &bound)
	known := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		hash = string(noSuchStaffHash)
	} else if err != nil {
		return LoginResult{}, err
	}
	// Attempts from the person's own Telegram are counted apart: somebody guessing the password in a browser
	// cannot lock the owner out of the bot.
	channel := "web"
	if known && telegramID != 0 && bound != nil && *bound == telegramID {
		channel = "telegram"
	}
	a, err := s.beginAttempt(ctx, id, login, channel, "login_failed")
	if err != nil {
		return LoginResult{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil || !known {
		return LoginResult{}, ErrBadCredentials // the attempt stays in the journal as failed
	}

	switch {
	case role == string(domain.RoleWorker) || !s.cfg.StaffLoginCode:
		return s.signedIn(ctx, a, "пароль")
	case channel == "telegram":
		return s.signedIn(ctx, a, "пароль и свой Telegram")
	}
	res := LoginResult{Challenge: rand.Text()}
	if bound == nil {
		if res.Link, err = s.staffLink(ctx, id, linkStepTTL); err != nil {
			return LoginResult{}, err
		}
		if code, err := qr.Encode(res.Link, qr.M); err == nil && strings.HasPrefix(res.Link, "https://") {
			code.Scale = 6
			res.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
		}
		res.Step = "link"
		if err := s.saveChallenge(ctx, id, res.Challenge, "", linkStepTTL); err != nil {
			return LoginResult{}, err
		}
		return res, s.finishAttempt(ctx, a, "link_offered", "пароль верный, Telegram ещё не привязан")
	}
	res.Step = "code"
	if err := s.sendLoginCode(ctx, id, res.Challenge); err != nil {
		_ = s.finishAttempt(ctx, a, "code_not_sent", "")
		return LoginResult{}, err
	}
	return res, s.finishAttempt(ctx, a, "code_sent", "")
}

// StaffLoginCode is the second step: the code the bot has sent.
func (s *Service) StaffLoginCode(ctx context.Context, challenge, code string) (LoginResult, error) {
	var id int64
	var login string
	var hash *string
	err := s.db.QueryRow(ctx, `SELECT s.id, s.login, c.code_hash FROM staff_login_codes c JOIN staff s ON s.id = c.staff_id
		WHERE c.id = $1 AND c.expires_at > now() AND s.active`, challenge).Scan(&id, &login, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoginResult{}, ErrCodeExpired
	}
	if err != nil {
		return LoginResult{}, err
	}
	if hash == nil {
		return LoginResult{}, ErrLinkFirst
	}
	a, err := s.beginAttempt(ctx, id, login, "web", "code_failed")
	if err != nil {
		return LoginResult{}, err
	}
	if !hmac.Equal([]byte(*hash), []byte(s.codeHash(challenge, strings.Join(strings.Fields(code), "")))) {
		return LoginResult{}, ErrBadCode
	}
	// the code works once, even if it is sent twice at the same moment
	tag, err := s.db.Exec(ctx, `DELETE FROM staff_login_codes WHERE id = $1 AND code_hash = $2`, challenge, *hash)
	if err != nil {
		return LoginResult{}, err
	}
	if tag.RowsAffected() == 0 {
		return LoginResult{}, ErrCodeExpired
	}
	return s.signedIn(ctx, a, "пароль и код из Telegram")
}

// StaffTelegramLogin signs in the person bound to the Telegram account that opened the app. Dispatchers and
// administrators still need the password: login is their login to fill in, the session is empty.
func (s *Service) StaffTelegramLogin(ctx context.Context, telegramID int64) (res LoginResult, login string, err error) {
	st, err := s.StaffByTelegram(ctx, telegramID)
	if err != nil {
		return LoginResult{}, "", err
	}
	if st.Role != string(domain.RoleWorker) && s.cfg.StaffLoginCode {
		return LoginResult{}, st.Login, nil
	}
	s.logAccess(ctx, s.db, AccessEvent{Kind: "login", StaffID: st.ID, Login: st.Login, Channel: "telegram", Details: "свой Telegram"})
	return LoginResult{Staff: &st}, st.Login, nil
}

func (s *Service) signedIn(ctx context.Context, a attempt, how string) (LoginResult, error) {
	st, err := s.GetStaff(ctx, a.staffID)
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Staff: &st}, s.finishAttempt(ctx, a, "login", how)
}

// attempt is a row of the journal written before the password or the code is checked.
type attempt struct{ id, staffID int64 }

// Failures that count: after the last successful login the same way and after the administrator's unlock.
const recentFails = `
	FROM access_log l WHERE l.login = $1 AND l.channel = $2 AND l.at > now() - make_interval(secs => $3)
	  AND l.id > COALESCE((SELECT max(r.id) FROM access_log r WHERE r.login = $1 AND (r.kind = 'unlocked' OR (r.kind = 'login' AND r.channel = $2))), 0)`

// beginAttempt records the attempt as failed and only then counts: parallel guesses see each other,
// so no more than maxLoginFails of them ever get to the check.
func (s *Service) beginAttempt(ctx context.Context, staffID int64, login, channel, kind string) (attempt, error) {
	a := attempt{staffID: staffID}
	if err := s.db.QueryRow(ctx, `INSERT INTO access_log (kind, staff_id, login, channel, ip) VALUES ($1, NULLIF($2, 0), $3, $4, NULLIF($5, ''))
		RETURNING id`, kind, staffID, login, channel, ipFrom(ctx)).Scan(&a.id); err != nil {
		return a, err
	}
	// The codes sent count too: a stolen password must not become a way to flood the owner with messages.
	var oldest *time.Time
	err := s.db.QueryRow(ctx, `SELECT max(at) FROM (
			SELECT l.at, row_number() OVER (PARTITION BY l.kind IN ('code_sent','link_offered') ORDER BY l.id DESC) AS n`+recentFails+`
			  AND l.id <> $4 AND l.kind IN ('login_failed','code_failed','code_sent','link_offered')) x
		WHERE n = $5`, login, channel, loginLock.Seconds(), a.id, maxLoginFails).Scan(&oldest)
	if err != nil {
		return a, err
	}
	if oldest == nil {
		return a, nil
	}
	// one journal row per lock, however long the guessing goes on
	if _, err := s.db.Exec(ctx, `WITH seen AS (SELECT 1`+recentFails+` AND l.kind = 'login_locked' LIMIT 1),
		gone AS (DELETE FROM access_log WHERE id = $4 AND EXISTS (SELECT 1 FROM seen))
		UPDATE access_log SET kind = 'login_locked' WHERE id = $4 AND NOT EXISTS (SELECT 1 FROM seen)`,
		login, channel, loginLock.Seconds(), a.id); err != nil {
		return a, err
	}
	return a, LockedError{Until: oldest.Add(loginLock)}
}

func (s *Service) finishAttempt(ctx context.Context, a attempt, kind, details string) error {
	_, err := s.db.Exec(ctx, `UPDATE access_log SET kind = $2, details = NULLIF($3, '') WHERE id = $1`, a.id, kind, details)
	return err
}

func (s *Service) codeHash(challenge, code string) string {
	m := hmac.New(sha256.New, []byte(s.cfg.TokenSecret))
	m.Write([]byte("staff-code|" + challenge + "|" + code))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Service) saveChallenge(ctx context.Context, staffID int64, challenge, code string, ttl time.Duration) error {
	var hash *string
	if code != "" {
		h := s.codeHash(challenge, code)
		hash = &h
	}
	_, err := s.db.Exec(ctx, `INSERT INTO staff_login_codes (id, staff_id, code_hash, expires_at) VALUES ($1, $2, $3, now() + make_interval(secs => $4))
		ON CONFLICT (staff_id) DO UPDATE SET id = EXCLUDED.id, code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at`,
		challenge, staffID, hash, ttl.Seconds())
	return err
}

// sendLoginCode makes a code for the login attempt and sends it to the person's Telegram.
func (s *Service) sendLoginCode(ctx context.Context, staffID int64, challenge string) error {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n)
	chat, lang, _ := s.staffChat(ctx, staffID)
	if chat == nil {
		return ErrCodeNotSent
	}
	if err := s.saveChallenge(ctx, staffID, challenge, code, codeTTL); err != nil {
		return err
	}
	if err := s.deliver(ctx, *chat, i18n.T(lang, "staff_login_code", code, int(codeTTL.Minutes())), nil); err != nil {
		slog.Warn("login code", "staff", staffID, "err", err)
		return ErrCodeNotSent
	}
	return nil
}

// SendWaitingCode sends the code to a person who has just bound Telegram in the middle of a login.
func (s *Service) SendWaitingCode(ctx context.Context, staffID int64) error {
	var challenge string
	err := s.db.QueryRow(ctx, `SELECT id FROM staff_login_codes WHERE staff_id = $1 AND code_hash IS NULL AND expires_at > now()`, staffID).Scan(&challenge)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.sendLoginCode(ctx, staffID, challenge)
}

// StaffLocks: until when the password login is closed, for the administrator's list of staff.
func (s *Service) StaffLocks(ctx context.Context) (map[int64]time.Time, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT s.id, max(x.at) FROM staff s
		CROSS JOIN LATERAL (
			SELECT l.at, l.channel, row_number() OVER (PARTITION BY l.channel, l.kind IN ('code_sent','link_offered') ORDER BY l.id DESC) AS n
			FROM access_log l WHERE l.login = s.login AND l.at > now() - make_interval(secs => $1)
			  AND l.kind IN ('login_failed','code_failed','code_sent','link_offered')
			  AND l.id > COALESCE((SELECT max(r.id) FROM access_log r WHERE r.login = s.login
			                       AND (r.kind = 'unlocked' OR (r.kind = 'login' AND r.channel = l.channel))), 0)) x
		WHERE x.n = $2 GROUP BY s.id`, loginLock.Seconds(), maxLoginFails)
	out := map[int64]time.Time{}
	var id int64
	var at time.Time
	_, err := pgx.ForEachRow(rows, []any{&id, &at}, func() error {
		out[id] = at.Add(loginLock)
		return nil
	})
	return out, err
}

// UnlockStaff forgets the failed attempts, so the person can sign in at once.
func (s *Service) UnlockStaff(ctx context.Context, actor Actor, id int64) error {
	st, err := s.GetStaff(ctx, id)
	if err != nil {
		return err
	}
	return s.logAccess(ctx, s.db, AccessEvent{Kind: "unlocked", StaffID: id, Login: st.Login, Actor: actor})
}

// EndSessions signs the person out on every device.
func (s *Service) EndSessions(ctx context.Context, actor Actor, id int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := endSessions(ctx, tx, id); err != nil {
		return err
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "sessions_ended", StaffID: id, Actor: actor}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func endSessions(ctx context.Context, tx pgx.Tx, staffID int64) error {
	tag, err := tx.Exec(ctx, `UPDATE staff SET session_version = session_version + 1 WHERE id = $1`, staffID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(ctx, `DELETE FROM staff_login_codes WHERE staff_id = $1`, staffID)
	return err
}

// staffLink returns a one-time deep link that binds the staff member's Telegram account.
func (s *Service) staffLink(ctx context.Context, staffID int64, ttl time.Duration) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	code := hex.EncodeToString(b)
	if _, err := s.db.Exec(ctx, `UPDATE staff SET tg_link_code = $2, tg_link_expires = now() + make_interval(secs => $3) WHERE id = $1`,
		staffID, code, ttl.Seconds()); err != nil {
		return "", err
	}
	if s.cfg.BotUsername == "" {
		return fmt.Sprintf("/start staff_%s", code), nil
	}
	return fmt.Sprintf("https://t.me/%s?start=staff_%s", s.cfg.BotUsername, code), nil
}

// StaffTelegramLink is the link the administrator sends to a staff member.
func (s *Service) StaffTelegramLink(ctx context.Context, staffID int64) (string, error) {
	return s.staffLink(ctx, staffID, staffLinkTTL)
}

// MyTelegramLink is the same for the person themselves. Telegram is the second factor of the login, so a session
// left open somewhere must not be enough to replace it: that is done by the administrator.
func (s *Service) MyTelegramLink(ctx context.Context, staffID int64) (string, error) {
	st, err := s.GetStaff(ctx, staffID)
	if err != nil {
		return "", err
	}
	if st.TelegramLinked {
		return "", invalid("Telegram уже привязан. Чтобы сменить его, попросите администратора отвязать старый")
	}
	return s.staffLink(ctx, staffID, staffLinkTTL)
}

// LinkStaffTelegram binds a Telegram chat to the staff member who owns the one-time code and returns their id.
func (s *Service) LinkStaffTelegram(ctx context.Context, code string, telegramID int64, username string) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE staff SET telegram_id = NULL WHERE telegram_id = $1`, telegramID); err != nil {
		return 0, err
	}
	var id int64
	var name, login, role string
	err = tx.QueryRow(ctx, `UPDATE staff SET telegram_id = $2, tg_link_code = NULL, tg_link_expires = NULL
		WHERE tg_link_code = $1 AND tg_link_expires > now() AND active RETURNING id, full_name, login, role`, code, telegramID).Scan(&id, &name, &login, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	who := fmt.Sprint("Telegram ID ", telegramID)
	if username != "" {
		who = "@" + username
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "telegram_linked", StaffID: id, Login: login, Channel: "telegram", Details: who}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if role != string(domain.RoleWorker) { // whoever knew the password could do this: the administrators should notice
		s.notifyAdmins(ctx, telegramID, func(lang string) string { return i18n.T(lang, "staff_telegram_bound", name, who) })
	}
	return id, nil
}

// UnlinkStaffTelegram detaches the Telegram account; the person then sees the resident bot again
// and is signed out everywhere (the phone may be lost).
func (s *Service) UnlinkStaffTelegram(ctx context.Context, actor Actor, id int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE staff SET telegram_id = NULL, tg_link_code = NULL, tg_link_expires = NULL WHERE id = $1`, id); err != nil {
		return err
	}
	if err := endSessions(ctx, tx, id); err != nil {
		return err
	}
	if err := s.logAccess(ctx, tx, AccessEvent{Kind: "telegram_unlinked", StaffID: id, Actor: actor}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// notifyAdmins writes to the administrators linked to Telegram, except the chat the news is about.
func (s *Service) notifyAdmins(ctx context.Context, except int64, text func(lang string) string) {
	rows, _ := s.db.Query(ctx, `SELECT telegram_id, language FROM staff WHERE active AND role = 'admin' AND telegram_id IS NOT NULL AND telegram_id <> $1`, except)
	var chat int64
	var lang string
	type to struct {
		chat int64
		lang string
	}
	var list []to
	if _, err := pgx.ForEachRow(rows, []any{&chat, &lang}, func() error {
		list = append(list, to{chat, lang})
		return nil
	}); err != nil {
		slog.Warn("load administrators", "err", err)
	}
	for _, a := range list {
		s.send(ctx, &a.chat, text(a.lang), nil)
	}
}
