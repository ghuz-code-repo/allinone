// Package bot runs the Telegram bot: onboarding (language, phone), Mini App entry point,
// quick acceptance of finished work and staff account binding. It also delivers notifications.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	tg "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"allinone/backend/internal/auth"
	"allinone/backend/internal/config"
	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
	"allinone/backend/internal/service"
)

type Bot struct {
	tg  *tg.Bot
	svc *service.Service
	cfg config.Config
}

func New(cfg config.Config, svc *service.Service) (*Bot, error) {
	b := &Bot{svc: svc, cfg: cfg}
	opts := []tg.Option{
		tg.WithDefaultHandler(b.onMessage),
		tg.WithCallbackQueryDataHandler("", tg.MatchTypePrefix, b.onCallback),
	}
	if cfg.BotAPIURL != "" {
		opts = append(opts, tg.WithServerURL(cfg.BotAPIURL))
	}
	t, err := tg.New(cfg.BotToken, opts...)
	if err != nil {
		return nil, err
	}
	b.tg = t
	return b, nil
}

// Username asks Telegram for the bot's @username (used for staff deep links).
func (b *Bot) Username(ctx context.Context) string {
	me, err := b.tg.GetMe(ctx)
	if err != nil {
		slog.Warn("getMe failed", "err", err)
		return ""
	}
	return me.Username
}

// Start runs long polling until ctx is cancelled.
func (b *Bot) Start(ctx context.Context) { b.tg.Start(ctx) }

// Send implements service.Notifier.
func (b *Bot) Send(ctx context.Context, chatID int64, text string, buttons [][]service.Button) error {
	kb, links := b.inlineKeyboard(buttons)
	params := &tg.SendMessageParams{ChatID: chatID, Text: text + links}
	if kb != nil {
		params.ReplyMarkup = kb
	}
	_, err := b.tg.SendMessage(ctx, params)
	return err
}

// inlineKeyboard converts buttons to Telegram markup. Telegram accepts Mini App buttons only for
// HTTPS URLs and rejects localhost links, so without HTTPS such buttons become plain text links.
func (b *Bot) inlineKeyboard(buttons [][]service.Button) (*models.InlineKeyboardMarkup, string) {
	kb := &models.InlineKeyboardMarkup{}
	var links strings.Builder
	for _, row := range buttons {
		var r []models.InlineKeyboardButton
		for _, btn := range row {
			ib := models.InlineKeyboardButton{Text: btn.Text, CallbackData: btn.Data, URL: btn.URL}
			if btn.WebAppPath != "" {
				url := b.webAppURL(btn.WebAppPath)
				if url == "" {
					fmt.Fprintf(&links, "\n%s: %s%s", btn.Text, b.cfg.WebAppURL, btn.WebAppPath)
					continue
				}
				ib.WebApp = &models.WebAppInfo{URL: url}
			}
			r = append(r, ib)
		}
		if len(r) > 0 {
			kb.InlineKeyboard = append(kb.InlineKeyboard, r)
		}
	}
	if len(kb.InlineKeyboard) == 0 {
		return nil, links.String()
	}
	return kb, links.String()
}

func (b *Bot) reply(ctx context.Context, chatID int64, text string, markup models.ReplyMarkup) {
	if _, err := b.tg.SendMessage(ctx, &tg.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: markup}); err != nil {
		slog.Warn("bot reply failed", "chat", chatID, "err", err)
	}
}

func (b *Bot) onMessage(ctx context.Context, _ *tg.Bot, update *models.Update) {
	msg := update.Message
	if msg == nil || msg.From == nil || msg.Chat.Type != models.ChatTypePrivate {
		return
	}
	from := msg.From
	payload, isStart := strings.CutPrefix(msg.Text, "/start")
	if code, ok := strings.CutPrefix(strings.TrimSpace(payload), "staff_"); isStart && ok {
		b.onStaffLink(ctx, msg.Chat.ID, from, code, i18n.Lang(from.LanguageCode))
		return
	}

	// A Telegram account bound to staff never goes through resident onboarding.
	st, err := b.svc.StaffByTelegram(ctx, from.ID)
	if err == nil {
		b.staffMenu(ctx, msg.Chat.ID, st)
		return
	}
	if !errors.Is(err, service.ErrNotFound) {
		slog.Error("bot staff lookup", "err", err)
		return
	}

	res, err := b.svc.UpsertTelegramUser(ctx, auth.TelegramUser{
		ID: from.ID, FirstName: from.FirstName, Username: from.Username, LanguageCode: from.LanguageCode,
	})
	if err != nil {
		slog.Error("bot upsert user", "err", err)
		return
	}

	if res.Blocked {
		b.reply(ctx, msg.Chat.ID, i18n.T(res.Language, "account_blocked"), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
		return
	}

	invite, isInvite := strings.CutPrefix(strings.TrimSpace(payload), "inv_")
	switch {
	case strings.HasPrefix(msg.Text, "/privacy"):
		b.onPrivacyCommand(ctx, msg.Chat.ID, res)
	case msg.Contact != nil:
		b.onContact(ctx, msg, res)
	case isStart && isInvite:
		b.onInvite(ctx, msg.Chat.ID, from.ID, invite, res)
	case isStart:
		// residents use the bot-wide button; drop any per-chat one (a former staff app or a stale tunnel address)
		b.clearMenuButton(ctx, msg.Chat.ID)
		b.askLanguage(ctx, msg.Chat.ID)
	case !b.consented(ctx, res.ID):
		b.askPrivacy(ctx, msg.Chat.ID, res.Language)
	default:
		b.sendOpenApp(ctx, msg.Chat.ID, res.Language, "/app")
	}
}

// consented reports whether the resident accepted the current privacy policy; on a database error — no.
func (b *Bot) consented(ctx context.Context, residentID int64) bool {
	ok, err := b.svc.PrivacyAccepted(ctx, residentID)
	if err != nil {
		slog.Error("privacy consent", "resident", residentID, "err", err)
	}
	return ok
}

// askPrivacy asks to accept the privacy policy: no personal data is collected before that.
func (b *Bot) askPrivacy(ctx context.Context, chatID int64, lang string) {
	p, err := b.svc.Privacy(ctx)
	if err != nil {
		slog.Error("privacy policy", "err", err)
		b.reply(ctx, chatID, i18n.T(lang, "action_failed"), nil)
		return
	}
	b.reply(ctx, chatID, i18n.T(lang, "privacy_ask"), &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: i18n.T(lang, "btn_privacy_read"), CallbackData: "privacy:read"}},
		{{Text: i18n.T(lang, "btn_privacy_accept"), CallbackData: fmt.Sprintf("privacy:accept:%d", p.Version)}},
	}})
}

// sendPolicy sends the full text in the chat, split into messages Telegram accepts.
func (b *Bot) sendPolicy(ctx context.Context, chatID int64, lang string) {
	p, err := b.svc.Privacy(ctx)
	if err != nil {
		slog.Error("privacy policy", "err", err)
		return
	}
	for _, part := range splitText(strings.ReplaceAll(p.Text(lang), "**", ""), 3900) {
		b.reply(ctx, chatID, part, nil)
	}
}

// splitText cuts a long text at paragraph ends into parts of at most limit characters.
func splitText(s string, limit int) []string {
	var out []string
	cur := ""
	for _, line := range strings.Split(s, "\n") {
		for len([]rune(line)) > limit {
			r := []rune(line)
			if cur != "" {
				out, cur = append(out, cur), ""
			}
			out, line = append(out, string(r[:limit])), string(r[limit:])
		}
		if cur != "" && len([]rune(cur))+1+len([]rune(line)) > limit {
			out, cur = append(out, strings.TrimSpace(cur)), ""
		}
		if cur == "" {
			cur = line
		} else {
			cur += "\n" + line
		}
	}
	if strings.TrimSpace(cur) != "" {
		out = append(out, strings.TrimSpace(cur))
	}
	return out
}

// onPrivacyCommand answers /privacy: the text and, after acceptance, the way to withdraw the consent.
func (b *Bot) onPrivacyCommand(ctx context.Context, chatID int64, res service.Resident) {
	b.sendPolicy(ctx, chatID, res.Language)
	if !b.consented(ctx, res.ID) {
		b.askPrivacy(ctx, chatID, res.Language)
		return
	}
	b.reply(ctx, chatID, i18n.T(res.Language, "privacy_status"), &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: i18n.T(res.Language, "btn_privacy_revoke"), CallbackData: "privacy:revoke"}},
	}})
}

func (b *Bot) onPrivacyButton(ctx context.Context, chatID int64, res service.Resident, parts []string) {
	if len(parts) < 2 {
		return
	}
	switch parts[1] {
	case "read":
		b.sendPolicy(ctx, chatID, res.Language)
		b.askPrivacy(ctx, chatID, res.Language)
	case "accept":
		version, ok := parseID(parts, 2)
		if !ok {
			return
		}
		if err := b.svc.AcceptPrivacy(ctx, res.ID, int(version), "bot"); err != nil {
			if !errors.Is(err, service.ErrConflict) {
				slog.Error("accept privacy", "err", err)
				b.reply(ctx, chatID, i18n.T(res.Language, "action_failed"), nil)
				return
			}
			b.askPrivacy(ctx, chatID, res.Language) // a newer version was published meanwhile
			return
		}
		b.nextStep(ctx, chatID, res)
	case "revoke":
		b.reply(ctx, chatID, i18n.T(res.Language, "privacy_revoke_ask"), &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: i18n.T(res.Language, "btn_privacy_revoke_yes"), CallbackData: "privacy:revoke_yes"}},
		}})
	case "revoke_yes":
		if err := b.svc.RevokePrivacy(ctx, res.ID); err != nil && !errors.Is(err, service.ErrConflict) {
			slog.Error("revoke privacy", "err", err)
			b.reply(ctx, chatID, i18n.T(res.Language, "action_failed"), nil)
			return
		}
		b.reply(ctx, chatID, i18n.T(res.Language, "privacy_revoked"), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
	}
}

// nextStep continues the registration: consent, phone, a waiting invite, the app.
func (b *Bot) nextStep(ctx context.Context, chatID int64, res service.Resident) {
	switch {
	case !b.consented(ctx, res.ID):
		b.askPrivacy(ctx, chatID, res.Language)
	case res.Phone == nil:
		b.askContact(ctx, chatID, res.Language)
	default:
		if address, err := b.svc.AcceptPendingInvite(ctx, res.TelegramID); err != nil || address != "" {
			b.replyInvite(ctx, chatID, res.Language, address, err)
			return
		}
		b.sendOpenApp(ctx, chatID, res.Language, "/app")
	}
}

func (b *Bot) askLanguage(ctx context.Context, chatID int64) {
	b.reply(ctx, chatID, i18n.T(i18n.UZ, "choose_lang"), &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: "🇺🇿 O‘zbekcha", CallbackData: "lang:uz"},
			{Text: "🇷🇺 Русский", CallbackData: "lang:ru"},
		}},
	})
}

func (b *Bot) askContact(ctx context.Context, chatID int64, lang string) {
	b.reply(ctx, chatID, i18n.T(lang, "ask_contact"), &models.ReplyKeyboardMarkup{
		Keyboard:        [][]models.KeyboardButton{{{Text: i18n.T(lang, "btn_contact"), RequestContact: true}}},
		ResizeKeyboard:  true,
		OneTimeKeyboard: true,
	})
}

func (b *Bot) sendOpenApp(ctx context.Context, chatID int64, lang, path string) {
	if err := b.Send(ctx, chatID, i18n.T(lang, "open_app_text"),
		[][]service.Button{{{Text: i18n.T(lang, "btn_open_app"), WebAppPath: path}}}); err != nil {
		slog.Warn("bot open app message failed", "chat", chatID, "err", err)
	}
}

func (b *Bot) onContact(ctx context.Context, msg *models.Message, res service.Resident) {
	lang := res.Language
	if !b.consented(ctx, res.ID) { // an old keyboard or a contact sent by hand: the consent comes first
		b.askPrivacy(ctx, msg.Chat.ID, lang)
		return
	}
	// Accept only the sender's own contact: Telegram sets user_id for contacts shared via request_contact.
	if msg.Contact.UserID != msg.From.ID {
		b.reply(ctx, msg.Chat.ID, i18n.T(lang, "contact_not_own"), nil)
		return
	}
	if err := b.svc.SetPhoneByTelegram(ctx, msg.From.ID, msg.Contact.PhoneNumber); err != nil {
		slog.Warn("save phone", "err", err)
		b.reply(ctx, msg.Chat.ID, i18n.T(lang, "action_failed"), nil)
		return
	}
	if address, err := b.svc.AcceptPendingInvite(ctx, msg.From.ID); err != nil || address != "" {
		b.replyInvite(ctx, msg.Chat.ID, lang, address, err)
		return
	}
	b.reply(ctx, msg.Chat.ID, i18n.T(lang, "registered"), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
	b.sendOpenApp(ctx, msg.Chat.ID, lang, "/app")
}

// onInvite handles a family / tenant invite link. The invite waits until the privacy policy is accepted and the contact is shared.
func (b *Bot) onInvite(ctx context.Context, chatID, telegramID int64, token string, res service.Resident) {
	b.clearMenuButton(ctx, chatID)
	if consented := b.consented(ctx, res.ID); !consented || res.Phone == nil {
		if err := b.svc.SetPendingInvite(ctx, telegramID, token); err != nil {
			slog.Warn("pending invite", "err", err)
		}
		if !consented {
			b.askPrivacy(ctx, chatID, res.Language)
			return
		}
		b.reply(ctx, chatID, i18n.T(res.Language, "invite_need_phone"), nil)
		b.askContact(ctx, chatID, res.Language)
		return
	}
	address, err := b.svc.AcceptInvite(ctx, telegramID, token)
	b.replyInvite(ctx, chatID, res.Language, address, err)
}

func (b *Bot) replyInvite(ctx context.Context, chatID int64, lang, address string, err error) {
	if err != nil {
		if !errors.Is(err, service.ErrInviteInvalid) {
			slog.Warn("accept invite", "err", err)
		}
		b.reply(ctx, chatID, i18n.T(lang, "invite_invalid"), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
		return
	}
	b.reply(ctx, chatID, i18n.T(lang, "invite_accepted", address), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
	b.sendOpenApp(ctx, chatID, lang, "/app")
}

func (b *Bot) onStaffLink(ctx context.Context, chatID int64, from *models.User, code, lang string) {
	id, err := b.svc.LinkStaffTelegram(ctx, code, from.ID, from.Username)
	if err != nil {
		if !errors.Is(err, service.ErrNotFound) {
			slog.Error("staff link", "err", err)
		}
		b.reply(ctx, chatID, i18n.T(lang, "staff_link_invalid"), nil)
		return
	}
	st, err := b.svc.StaffByTelegram(ctx, from.ID)
	if err != nil {
		slog.Warn("staff after link", "err", err)
		return
	}
	b.reply(ctx, chatID, i18n.T(st.Language, "staff_linked"), &models.ReplyKeyboardRemove{RemoveKeyboard: true})
	b.staffMenu(ctx, chatID, st)
	// Telegram was bound in the middle of a login: the browser waits for the code
	if err := b.svc.SendWaitingCode(ctx, id); err != nil {
		slog.Warn("login code after linking", "err", err)
	}
}

// webAppURL returns the Mini App URL for path, or "" when WEBAPP_URL is not HTTPS (Telegram rejects it).
func (b *Bot) webAppURL(path string) string {
	if !strings.HasPrefix(b.cfg.WebAppURL, "https://") {
		return ""
	}
	return strings.TrimRight(b.cfg.WebAppURL, "/") + path
}

// setMenuButton sets the button next to the input field: the Mini App for chatID (0 = bot default).
// Without HTTPS it resets the button so a stale tunnel address is never left behind.
func (b *Bot) setMenuButton(ctx context.Context, chatID int64, text, path string) {
	params := &tg.SetChatMenuButtonParams{MenuButton: models.MenuButtonDefault{Type: models.MenuButtonTypeDefault}}
	if url := b.webAppURL(path); url != "" {
		params.MenuButton = models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: text, WebApp: models.WebAppInfo{URL: url}}
	}
	if chatID != 0 {
		params.ChatID = chatID
	}
	if _, err := b.tg.SetChatMenuButton(ctx, params); err != nil {
		slog.Warn("set menu button", "chat", chatID, "err", err)
	}
}

// clearMenuButton removes the chat's own menu button, so the chat shows the bot-wide one (the resident Mini App).
// Per-chat buttons keep the URL they were created with: after the public address changes they would open a dead page.
func (b *Bot) clearMenuButton(ctx context.Context, chatID int64) {
	if _, err := b.tg.SetChatMenuButton(ctx, &tg.SetChatMenuButtonParams{
		ChatID: chatID, MenuButton: models.MenuButtonDefault{Type: models.MenuButtonTypeDefault},
	}); err != nil && !strings.Contains(err.Error(), "not found") { // test accounts and deleted users
		slog.Warn("clear menu button", "chat", chatID, "err", err)
	}
}

// SetupMenus refreshes menu buttons on startup: the bot-wide Mini App button for residents, staff apps for linked staff.
// Resident chats that still carry an old per-chat button are reset in the background.
func (b *Bot) SetupMenus(ctx context.Context) {
	b.setMenuButton(ctx, 0, "Allinone", "/app")
	go func() {
		ids, err := b.svc.ResidentChatIDs(ctx)
		if err != nil {
			slog.Warn("resident menus", "err", err)
			return
		}
		for _, id := range ids {
			b.clearMenuButton(ctx, id)
			time.Sleep(50 * time.Millisecond) // stay well under Telegram's rate limits
		}
		slog.Info("resident menu buttons reset", "chats", len(ids))
	}()
	staff, err := b.svc.ListStaff(ctx, "", service.Scope{}, 0)
	if err != nil {
		slog.Warn("setup menus", "err", err)
		return
	}
	for _, st := range staff {
		if st.TelegramID != nil && st.Active {
			text, path := staffApp(st)
			b.setMenuButton(ctx, *st.TelegramID, text, path)
		}
	}
}

func staffApp(st service.Staff) (text, path string) {
	if st.Role == string(domain.RoleWorker) {
		return i18n.T(st.Language, "btn_open_worker"), "/worker"
	}
	return i18n.T(st.Language, "btn_open_cabinet"), "/admin"
}

// staffMenu greets a staff member: what arrives in this chat, the app button and language choice.
func (b *Bot) staffMenu(ctx context.Context, chatID int64, st service.Staff) {
	lang := st.Language
	btnText, path := staffApp(st)
	b.setMenuButton(ctx, chatID, btnText, path)
	app := service.Button{Text: btnText, WebAppPath: path}
	text := i18n.T(lang, "staff_menu_manager", st.FullName)
	if st.Role == string(domain.RoleWorker) {
		text = i18n.T(lang, "staff_menu_worker", st.FullName)
	}
	err := b.Send(ctx, chatID, text, [][]service.Button{
		{app},
		{{Text: "🇺🇿 O‘zbekcha", Data: "slang:uz"}, {Text: "🇷🇺 Русский", Data: "slang:ru"}},
	})
	if err != nil {
		slog.Warn("bot staff menu failed", "chat", chatID, "err", err)
	}
}

func (b *Bot) onStaffLanguage(ctx context.Context, telegramID int64, lang string) {
	st, err := b.svc.StaffByTelegram(ctx, telegramID)
	if err != nil {
		return
	}
	if err := b.svc.SetStaffLanguage(ctx, st.ID, lang); err != nil {
		slog.Warn("set staff language", "err", err)
		return
	}
	st.Language = i18n.Lang(lang)
	b.reply(ctx, telegramID, i18n.T(st.Language, "lang_saved"), nil)
	b.staffMenu(ctx, telegramID, st)
}

func (b *Bot) onCallback(ctx context.Context, _ *tg.Bot, update *models.Update) {
	cq := update.CallbackQuery
	if cq == nil {
		return
	}
	defer func() {
		_, _ = b.tg.AnswerCallbackQuery(ctx, &tg.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
	}()
	chatID := cq.From.ID
	// every inline choice in this bot is one-time: language, acceptance, stars, low-rating reason
	b.dropButtons(ctx, cq)
	if lang, ok := strings.CutPrefix(cq.Data, "slang:"); ok {
		b.onStaffLanguage(ctx, cq.From.ID, lang)
		return
	}
	res, err := b.svc.ResidentByTelegram(ctx, cq.From.ID)
	if err != nil {
		return
	}
	lang := res.Language
	if res.Blocked {
		b.reply(ctx, chatID, i18n.T(lang, "account_blocked"), nil)
		return
	}
	parts := strings.Split(cq.Data, ":")

	switch parts[0] {
	case "lang":
		if len(parts) != 2 {
			return
		}
		lang = i18n.Lang(parts[1])
		if err := b.svc.SetLanguageByTelegram(ctx, cq.From.ID, lang); err != nil {
			slog.Warn("set language", "err", err)
		}
		res.Language = lang
		b.nextStep(ctx, chatID, res)

	case "privacy":
		b.onPrivacyButton(ctx, chatID, res, parts)

	case "acc": // resident accepts finished work from the notification
		id, ok := parseID(parts, 1)
		if !ok {
			return
		}
		err := b.svc.Transition(ctx, id, service.Actor{Role: domain.RoleResident, ID: res.ID},
			service.TransitionInput{Action: domain.ActResidentAccept})
		if err != nil {
			if !errors.Is(err, service.ErrConflict) {
				slog.Warn("bot accept", "id", id, "err", err)
			}
			b.sendOpenApp(ctx, chatID, lang, fmt.Sprintf("/app?r=%d", id)) // already accepted or changed: show the request
			return
		}
		var row []models.InlineKeyboardButton
		for n := 1; n <= 5; n++ {
			row = append(row, models.InlineKeyboardButton{Text: strconv.Itoa(n) + "⭐", CallbackData: fmt.Sprintf("rate:%d:%d", id, n)})
		}
		b.reply(ctx, chatID, i18n.T(lang, "rate_ask"), &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}})

	case "rate":
		id, ok1 := parseID(parts, 1)
		n, ok2 := parseID(parts, 2)
		if !ok1 || !ok2 {
			return
		}
		if err := b.svc.RateRequest(ctx, res.ID, id, int(n)); err != nil {
			return
		}
		if n > 2 {
			b.reply(ctx, chatID, i18n.T(lang, "thanks_rating"), nil)
			return
		}
		// low rating: ask what went wrong; a "reopens" reason sends the request back to work
		reasons, err := b.svc.Reasons(ctx, "low_rating", true)
		if err != nil || len(reasons) == 0 {
			b.reply(ctx, chatID, i18n.T(lang, "thanks_rating"), nil)
			return
		}
		var rows [][]models.InlineKeyboardButton
		for _, r := range reasons {
			title := r.TitleRu
			if lang == i18n.UZ {
				title = r.TitleUz
			}
			rows = append(rows, []models.InlineKeyboardButton{{Text: title, CallbackData: fmt.Sprintf("lr:%d:%s", id, r.Code)}})
		}
		b.reply(ctx, chatID, i18n.T(lang, "rate_low_ask"), &models.InlineKeyboardMarkup{InlineKeyboard: rows})

	case "lr": // what went wrong after a 1–2 star rating
		id, ok := parseID(parts, 1)
		if !ok || len(parts) < 3 {
			return
		}
		reopened, err := b.svc.LowRatingFeedback(ctx, res.ID, id, []string{parts[2]}, "")
		switch {
		case err != nil:
			if !errors.Is(err, service.ErrConflict) {
				slog.Warn("bot low rating", "id", id, "err", err)
			}
		case reopened:
			b.reply(ctx, chatID, i18n.T(lang, "req_reopened", id), nil)
		default:
			b.reply(ctx, chatID, i18n.T(lang, "low_rating_thanks"), nil)
		}
	}
}

// dropButtons removes the inline keyboard of the message whose button was pressed, so a choice is not made twice
// and old buttons do not look clickable.
func (b *Bot) dropButtons(ctx context.Context, cq *models.CallbackQuery) {
	m := cq.Message.Message
	if m == nil || m.ReplyMarkup == nil {
		return
	}
	if _, err := b.tg.EditMessageReplyMarkup(ctx, &tg.EditMessageReplyMarkupParams{ChatID: m.Chat.ID, MessageID: m.ID}); err != nil &&
		!strings.Contains(err.Error(), "not modified") {
		slog.Warn("drop buttons", "chat", m.Chat.ID, "err", err)
	}
}

func parseID(parts []string, i int) (int64, bool) {
	if i >= len(parts) {
		return 0, false
	}
	v, err := strconv.ParseInt(parts[i], 10, 64)
	return v, err == nil && v > 0
}
