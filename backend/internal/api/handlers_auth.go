package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/auth"
	"allinone/backend/internal/domain"
	"allinone/backend/internal/service"
)

// authTelegram exchanges Mini App init data for a session token.
// With DEV_AUTH=true a fake Telegram user can be passed as {"devUser": {...}} for local testing.
func (a *API) authTelegram(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InitData string             `json:"initData"`
		DevUser  *auth.TelegramUser `json:"devUser"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	cfg := a.svc.Config()
	var tgUser auth.TelegramUser
	switch {
	case body.InitData != "":
		u, err := auth.ValidateInitData(body.InitData, cfg.BotToken, cfg.InitDataMaxAge, time.Now())
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		tgUser = u
	case cfg.DevAuth && body.DevUser != nil && body.DevUser.ID != 0:
		tgUser = *body.DevUser
	default:
		writeError(w, http.StatusUnauthorized, "init data required")
		return
	}
	res, err := a.svc.UpsertTelegramUser(r.Context(), tgUser)
	if err != nil {
		fail(w, r, err)
		return
	}
	if res.Blocked {
		failIdentify(w, r, errResidentBlocked)
		return
	}
	token, err := a.signer.Issue(auth.KindResident, res.ID, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "devAuth": cfg.DevAuth})
}

// authStaff checks the login and the password. Dispatchers and administrators then confirm themselves with their Telegram:
// the answer names the next step instead of a session. Inside Telegram the signed initData is that confirmation.
func (a *API) authStaff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		InitData string `json:"initData"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	var telegramID int64
	if body.InitData != "" {
		cfg := a.svc.Config()
		if u, err := auth.ValidateInitData(body.InitData, cfg.BotToken, cfg.InitDataMaxAge, time.Now()); err == nil {
			telegramID = u.ID // an old signature is not an error: the code from the bot is asked then
		}
	}
	res, err := a.svc.StaffLogin(r.Context(), body.Login, body.Password, telegramID)
	a.loginAnswer(w, r, res, err)
}

// authStaffCode is the second step of the login.
func (a *API) authStaffCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	res, err := a.svc.StaffLoginCode(r.Context(), body.Challenge, body.Code)
	a.loginAnswer(w, r, res, err)
}

// authStaffTelegram signs in a worker whose Telegram account is bound to the CRM, so the app opened from the bot
// needs no password. For dispatchers and administrators it returns the login to fill in: the password is still needed.
func (a *API) authStaffTelegram(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InitData string `json:"initData"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	cfg := a.svc.Config()
	u, err := auth.ValidateInitData(body.InitData, cfg.BotToken, cfg.InitDataMaxAge, time.Now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	res, login, err := a.svc.StaffTelegramLogin(r.Context(), u.ID)
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "telegram is not linked to a staff account")
		return
	}
	if err == nil && res.Staff == nil {
		writeJSON(w, http.StatusOK, map[string]any{"step": "password", "login": login})
		return
	}
	a.loginAnswer(w, r, res, err)
}

// loginAnswer turns the result of a login step into a session, the next step or an error with a code for the login form.
func (a *API) loginAnswer(w http.ResponseWriter, r *http.Request, res service.LoginResult, err error) {
	refuse := func(status int, code, msg string, more map[string]any) {
		out := map[string]any{"error": msg, "code": code}
		for k, v := range more {
			out[k] = v
		}
		writeJSON(w, status, out)
	}
	var locked service.LockedError
	switch {
	case errors.As(err, &locked):
		refuse(http.StatusTooManyRequests, "locked", fmt.Sprintf("Слишком много попыток. Повторите через %d мин или попросите администратора снять блокировку", locked.Minutes()),
			map[string]any{"minutes": locked.Minutes()})
	case errors.Is(err, service.ErrBadCredentials):
		time.Sleep(500 * time.Millisecond) // slow down password guessing
		refuse(http.StatusUnauthorized, "bad_credentials", "Неверный логин или пароль", nil)
	case errors.Is(err, service.ErrBadCode):
		refuse(http.StatusUnauthorized, "bad_code", "Неверный код", nil)
	case errors.Is(err, service.ErrCodeExpired):
		refuse(http.StatusUnauthorized, "code_expired", "Код устарел. Войдите заново", nil)
	case errors.Is(err, service.ErrLinkFirst):
		refuse(http.StatusConflict, "link_first", "Сначала откройте бота по ссылке и нажмите «Старт»", nil)
	case errors.Is(err, service.ErrCodeNotSent):
		refuse(http.StatusBadGateway, "code_not_sent", "Не удалось отправить код в Telegram. Откройте бота, нажмите «Старт» и попробуйте ещё раз", nil)
	case err != nil:
		fail(w, r, err)
	case res.Staff != nil:
		ttl := a.svc.Config().CabinetTTL
		if res.Staff.Role == string(domain.RoleWorker) {
			ttl = a.svc.Config().TokenTTL
		}
		token, err := a.signer.IssueStaff(res.Staff.ID, res.Staff.Role, res.Staff.SessionVersion, ttl)
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"token": token, "staff": res.Staff})
	default:
		out := map[string]any{"step": res.Step, "challenge": res.Challenge}
		if res.Link != "" {
			out["link"], out["qr"] = res.Link, res.QR
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// file serves an attachment to those who may open its request: the same rules as for the request itself.
func (a *API) file(w http.ResponseWriter, r *http.Request) {
	ctx, err := a.identify(r.Context(), r.URL.Query().Get("t"))
	if err != nil {
		failIdentify(w, r, err)
		return
	}
	r = r.WithContext(ctx)
	c := claimsFrom(ctx)
	id := chi.URLParam(r, "id")
	mime, requestID, err := a.svc.AttachmentInfo(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		a.mediaFile(w, r, c, id)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if c.Kind == auth.KindResident {
		ok, err := a.svc.CanResidentAct(r.Context(), c.ID, requestID)
		if err != nil || !ok {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
	} else if err := a.svc.StaffCanSeeRequest(ctx, actorFrom(ctx), scopeFrom(ctx), requestID); err != nil {
		fail(w, r, err)
		return
	}
	f, err := os.Open(a.svc.FilePath(id))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (a *API) catalog(w http.ResponseWriter, r *http.Request) {
	nodes, err := a.svc.Catalog(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nodes)
}

// mediaFile serves a photo, video or PDF of a FAQ answer or a "My house" section.
// ServeContent answers Range requests, so videos can be scrolled.
func (a *API) mediaFile(w http.ResponseWriter, r *http.Request, c auth.Claims, id string) {
	f, err := a.svc.MediaInfo(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	if c.Kind == auth.KindResident {
		ok, err := a.svc.CanResidentSeeMedia(r.Context(), c.ID, id)
		if err != nil || !ok {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
	}
	file, err := os.Open(a.svc.FilePath(id))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", f.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if f.Name != "" {
		w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(f.Name))
	}
	http.ServeContent(w, r, "", time.Time{}, file)
}
