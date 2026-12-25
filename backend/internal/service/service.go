// Package service implements the CRM business logic on top of PostgreSQL.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"allinone/backend/internal/billing"
	"allinone/backend/internal/config"
	"allinone/backend/internal/domain"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrForbidden   = errors.New("forbidden")
	ErrConflict    = errors.New("conflict")
	ErrRateLimited = errors.New("too many attempts")
)

// ValidationError carries a message that is safe to show to the user.
type ValidationError struct{ Msg string }

func (e ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// Actor is whoever performs an action: resident (tg_users.id), staff (staff.id) or the system.
type Actor struct {
	Role domain.Role
	ID   int64
}

func (a Actor) kind() string {
	switch a.Role {
	case domain.RoleResident:
		return "resident"
	case domain.RoleSystem:
		return "system"
	}
	return "staff"
}

func (a Actor) isStaffManager() bool {
	return a.Role == domain.RoleDispatcher || a.Role == domain.RoleAdmin
}

// Button is a transport-neutral message button. WebAppPath opens the Mini App at that path.
type Button struct {
	Text       string
	Data       string
	WebAppPath string
	URL        string // external link, e.g. a payment page
}

// Notifier delivers messages to Telegram chats. Implemented by the bot package.
type Notifier interface {
	Send(ctx context.Context, chatID int64, text string, buttons [][]Button) error
}

type logNotifier struct{}

func (logNotifier) Send(_ context.Context, chatID int64, text string, _ [][]Button) error {
	slog.Info("notification (bot disabled)", "chat", chatID, "text", text)
	return nil
}

type Service struct {
	db       *pgxpool.Pool
	cfg      config.Config
	notifier Notifier
	billing  billing.Adapter
}

func New(db *pgxpool.Pool, cfg config.Config) *Service {
	return &Service{db: db, cfg: cfg, notifier: logNotifier{}, billing: billing.Stub{DB: db}}
}

func (s *Service) SetNotifier(n Notifier) { s.notifier = n }

func (s *Service) Config() config.Config { return s.cfg }

// SetBotUsername fills the bot username when it is not configured explicitly. Call before serving requests.
func (s *Service) SetBotUsername(name string) {
	if s.cfg.BotUsername == "" {
		s.cfg.BotUsername = name
	}
}

// DemoChatFloor: Telegram ids from here on belong to demo and test residents (real ids are far below);
// messages to them are only logged, so a demo database never makes the bot write to strangers or fail on unknown chats.
const DemoChatFloor int64 = 900_000_000_000

func (s *Service) send(ctx context.Context, chatID *int64, text string, buttons [][]Button) {
	if chatID == nil || *chatID == 0 {
		return
	}
	var blocked bool // a blocked resident gets nothing; staff may have a blocked resident account of their own
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_users u WHERE u.telegram_id = $1 AND u.blocked
		AND NOT EXISTS (SELECT 1 FROM staff st WHERE st.telegram_id = u.telegram_id AND st.active))`, *chatID).Scan(&blocked); err != nil {
		slog.Warn("notification: check of the chat", "chat", *chatID, "err", err)
	}
	if blocked {
		return
	}
	if err := s.deliver(ctx, *chatID, text, buttons); err != nil {
		slog.Warn("notification failed", "chat", *chatID, "err", err)
	}
}

// deliver sends a message and reports a failure.
func (s *Service) deliver(ctx context.Context, chatID int64, text string, buttons [][]Button) error {
	if chatID >= DemoChatFloor {
		slog.Info("notification (demo account)", "chat", chatID, "text", text)
		return nil
	}
	return s.notifier.Send(ctx, chatID, text, buttons)
}
