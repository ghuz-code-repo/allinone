package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
)

// ---------- System settings ----------

type UsefulLink struct {
	TitleUz string `json:"titleUz"`
	TitleRu string `json:"titleRu"`
	URL     string `json:"url"`
}

// Settings are edited by the admin in the cabinet. Stored as one JSON document; missing fields take defaults.
type Settings struct {
	DispatcherPhone  string       `json:"dispatcherPhone"`  // shown to residents: "Call the dispatcher"
	AutoCloseHours   int          `json:"autoCloseHours"`   // done and not accepted by the resident -> closed
	QuietFrom        int          `json:"quietFrom"`        // announcements wait for the morning: [from, to) local hours
	QuietTo          int          `json:"quietTo"`          //
	VisitWindows     [][2]int     `json:"visitWindows"`     // visit windows offered to residents, local hours [from, to)
	VisitDaysAhead   int          `json:"visitDaysAhead"`   //
	VisitLeadMinutes int          `json:"visitLeadMinutes"` // a window must start at least this far ahead
	ReopenDays       int          `json:"reopenDays"`       // a closed request can be reopened by a low rating within N days
	InviteHours      int          `json:"inviteHours"`      // family / tenant invite link lifetime
	UsefulLinks      []UsefulLink `json:"usefulLinks"`      // supplier sites and payment pages shown to residents
	AutoPlan         bool         `json:"autoPlan"`         // new requests get a worker and a visit time by themselves
	AutoPlanWaitMin  int          `json:"autoPlanWaitMin"`  // time the resident has to choose a window before the planner picks the earliest
	TravelMin        int          `json:"travelMin"`        // gap between two visits of one worker (getting from house to house)
	BreakMin         int          `json:"breakMin"`         // unpaid break, taken off a shift longer than 6 hours in the timesheet
	Company          Company      `json:"company"`          // printed on acts, waybills and in the privacy policy
}

// Company holds the details of the management company.
type Company struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	STIR     string `json:"stir"` // tax number, 9 digits
	Director string `json:"director"`
}

func (s *Service) defaultSettings() Settings {
	return Settings{
		AutoCloseHours:   int(s.cfg.AutoCloseAfter.Hours()),
		QuietFrom:        22,
		QuietTo:          8,
		VisitWindows:     [][2]int{{9, 11}, {11, 13}, {14, 16}, {16, 18}},
		VisitDaysAhead:   7,
		VisitLeadMinutes: 120,
		ReopenDays:       7,
		InviteHours:      48,
		UsefulLinks:      []UsefulLink{},
		AutoPlan:         true,
		AutoPlanWaitMin:  15,
		TravelMin:        15,
		BreakMin:         60,
	}
}

var settingsCache atomic.Pointer[Settings]

// Settings returns the current settings (cached; refreshed on save).
func (s *Service) Settings(ctx context.Context) Settings {
	if c := settingsCache.Load(); c != nil {
		return *c
	}
	st := s.defaultSettings()
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'system'`).Scan(&raw)
	if err == nil {
		_ = json.Unmarshal(raw, &st) // fields present in the document override the defaults
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return st // database hiccup: defaults, do not cache
	}
	settingsCache.Store(&st)
	return st
}

func validateSettings(st *Settings) error {
	st.DispatcherPhone = strings.TrimSpace(st.DispatcherPhone)
	if st.DispatcherPhone != "" && len(domain.NormalizePhone(st.DispatcherPhone)) < 9 {
		return invalid("Телефон диспетчерской: укажите номер полностью, например +998 71 200-00-00")
	}
	if st.AutoCloseHours < 1 || st.AutoCloseHours > 24*30 {
		return invalid("Автозакрытие: от 1 часа до 30 дней")
	}
	if st.QuietFrom < 0 || st.QuietFrom > 23 || st.QuietTo < 0 || st.QuietTo > 23 {
		return invalid("Тихие часы: часы от 0 до 23")
	}
	if len(st.VisitWindows) == 0 {
		return invalid("Окна визита: нужно хотя бы одно окно")
	}
	for _, w := range st.VisitWindows {
		if w[0] < 6 || w[1] > 23 || w[0] >= w[1] {
			return invalid("Окно визита %d–%d: начало раньше конца, с 6 до 23 часов", w[0], w[1])
		}
	}
	if st.VisitDaysAhead < 1 || st.VisitDaysAhead > 30 {
		return invalid("Окна визита: на 1–30 дней вперёд")
	}
	if st.VisitLeadMinutes < 0 || st.VisitLeadMinutes > 24*60 {
		return invalid("Запас до окна визита: от 0 до 24 часов")
	}
	if st.ReopenDays < 0 || st.ReopenDays > 90 {
		return invalid("Переоткрытие по низкой оценке: от 0 до 90 дней")
	}
	if st.AutoPlanWaitMin < 0 || st.AutoPlanWaitMin > 24*60 {
		return invalid("Автопланирование: ожидание выбора окна — от 0 минут до 24 часов")
	}
	if st.TravelMin < 0 || st.TravelMin > 180 {
		return invalid("Время на дорогу между визитами — от 0 до 180 минут")
	}
	if st.InviteHours < 1 || st.InviteHours > 24*14 {
		return invalid("Срок ссылки-приглашения: от 1 часа до 14 дней")
	}
	if st.BreakMin < 0 || st.BreakMin > 180 {
		return invalid("Перерыв в смене — от 0 до 180 минут")
	}
	c := &st.Company
	c.Name, c.Address, c.STIR, c.Director = strings.TrimSpace(c.Name), strings.TrimSpace(c.Address), strings.TrimSpace(c.STIR), strings.TrimSpace(c.Director)
	if c.STIR != "" && (len(c.STIR) != 9 || strings.Trim(c.STIR, "0123456789") != "") {
		return invalid("СТИР (ИНН) управляющей компании — 9 цифр")
	}
	links := st.UsefulLinks[:0]
	for _, l := range st.UsefulLinks {
		l.TitleUz, l.TitleRu, l.URL = strings.TrimSpace(l.TitleUz), strings.TrimSpace(l.TitleRu), strings.TrimSpace(l.URL)
		if l.TitleRu == "" && l.URL == "" {
			continue
		}
		u, err := url.Parse(l.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "tel") || (u.Scheme != "tel" && u.Host == "") {
			return invalid("Ссылка «%s»: адрес должен начинаться с https:// (или tel: для телефона)", l.TitleRu)
		}
		if l.TitleRu == "" || l.TitleUz == "" {
			return invalid("Ссылка %s: укажите название на русском и узбекском", l.URL)
		}
		links = append(links, l)
	}
	st.UsefulLinks = links
	return nil
}

func (s *Service) SaveSettings(ctx context.Context, actor Actor, st Settings) error {
	if err := validateSettings(&st); err != nil {
		return err
	}
	raw, _ := json.Marshal(st)
	if _, err := s.db.Exec(ctx, `INSERT INTO settings (key, value, updated_by) VALUES ('system', $1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		raw, actor.ID); err != nil {
		return err
	}
	settingsCache.Store(&st)
	return nil
}

// quietNow reports whether non-urgent messages should wait (local time inside [QuietFrom, QuietTo)).
func (s *Service) quietNow(ctx context.Context, now time.Time) bool {
	st := s.Settings(ctx)
	if st.QuietFrom == st.QuietTo {
		return false
	}
	h := now.In(s.cfg.Location).Hour()
	if st.QuietFrom < st.QuietTo {
		return h >= st.QuietFrom && h < st.QuietTo
	}
	return h >= st.QuietFrom || h < st.QuietTo
}

// ---------- Reasons ----------

type Reason struct {
	ID        int64  `json:"id" db:"id"`
	Kind      string `json:"kind" db:"kind"`
	Code      string `json:"code" db:"code"`
	TitleUz   string `json:"titleUz" db:"title_uz"`
	TitleRu   string `json:"titleRu" db:"title_ru"`
	Active    bool   `json:"active" db:"active"`
	Sort      int    `json:"sort" db:"sort"`
	PausesSLA bool   `json:"pausesSla" db:"pauses_sla"`
	Reopens   bool   `json:"reopens" db:"reopens"`
	Builtin   bool   `json:"builtin" db:"builtin"`
}

var reasonKinds = map[string]bool{"pause": true, "decline": true, "cancel": true, "low_rating": true}

// Reasons lists reasons of a kind ("" = all); onlyActive hides switched-off ones.
func (s *Service) Reasons(ctx context.Context, kind string, onlyActive bool) ([]Reason, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, kind, code, title_uz, title_ru, active, sort, pauses_sla, reopens, builtin FROM reasons
		WHERE ($1 = '' OR kind = $1) AND (active OR NOT $2) ORDER BY kind, sort, id`, kind, onlyActive)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Reason])
}

func (s *Service) reason(ctx context.Context, kind, code string) (Reason, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, kind, code, title_uz, title_ru, active, sort, pauses_sla, reopens, builtin FROM reasons
		WHERE kind = $1 AND code = $2 AND active`, kind, code)
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Reason])
	if errors.Is(err, pgx.ErrNoRows) {
		return r, invalid("Выберите причину из списка")
	}
	return r, err
}

type ReasonInput struct {
	Kind      string `json:"kind"`
	TitleUz   string `json:"titleUz"`
	TitleRu   string `json:"titleRu"`
	Active    bool   `json:"active"`
	Sort      int    `json:"sort"`
	PausesSLA bool   `json:"pausesSla"`
	Reopens   bool   `json:"reopens"`
}

func (in *ReasonInput) validate() error {
	in.TitleUz, in.TitleRu = strings.TrimSpace(in.TitleUz), strings.TrimSpace(in.TitleRu)
	if in.TitleUz == "" || in.TitleRu == "" {
		return invalid("Укажите причину на русском и узбекском")
	}
	if in.Kind != "pause" {
		in.PausesSLA = false
	}
	if in.Kind != "low_rating" {
		in.Reopens = false
	}
	return nil
}

func (s *Service) CreateReason(ctx context.Context, in ReasonInput) (int64, error) {
	if !reasonKinds[in.Kind] {
		return 0, invalid("Неизвестный вид причины")
	}
	if err := in.validate(); err != nil {
		return 0, err
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO reasons (kind, code, title_uz, title_ru, active, sort, pauses_sla, reopens)
		VALUES ($1, 'c' || nextval('reasons_id_seq'), $2, $3, true, $4, $5, $6) RETURNING id`,
		in.Kind, in.TitleUz, in.TitleRu, in.Sort, in.PausesSLA, in.Reopens).Scan(&id)
	return id, err
}

func (s *Service) UpdateReason(ctx context.Context, id int64, in ReasonInput) error {
	var kind string
	if err := s.db.QueryRow(ctx, `SELECT kind FROM reasons WHERE id = $1`, id).Scan(&kind); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	in.Kind = kind
	if err := in.validate(); err != nil {
		return err
	}
	if !in.Active {
		var left int
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reasons WHERE kind = $1 AND active AND id <> $2`, kind, id).Scan(&left); err != nil {
			return err
		}
		if left == 0 {
			return invalid("Нужна хотя бы одна видимая причина")
		}
	}
	_, err := s.db.Exec(ctx, `UPDATE reasons SET title_uz = $2, title_ru = $3, active = $4, sort = $5, pauses_sla = $6, reopens = $7 WHERE id = $1`,
		id, in.TitleUz, in.TitleRu, in.Active, in.Sort, in.PausesSLA, in.Reopens)
	return err
}

// ---------- Texts of the bot and the resident app ----------

type TextOverride struct {
	Key string  `json:"key" db:"key"` // "bot:<key>" or "app:<key>"
	Uz  *string `json:"uz" db:"uz"`
	Ru  *string `json:"ru" db:"ru"`
}

// BotText is a built-in bot message with the admin's override.
type BotText struct {
	Key       string  `json:"key"`
	DefaultUz string  `json:"defaultUz"`
	DefaultRu string  `json:"defaultRu"`
	Uz        *string `json:"uz"`
	Ru        *string `json:"ru"`
}

func (s *Service) textOverrides(ctx context.Context) ([]TextOverride, error) {
	rows, _ := s.db.Query(ctx, `SELECT key, uz, ru FROM text_overrides ORDER BY key`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[TextOverride])
}

// ReloadTexts pushes the bot overrides into the message catalog.
func (s *Service) ReloadTexts(ctx context.Context) error {
	list, err := s.textOverrides(ctx)
	if err != nil {
		return err
	}
	m := map[string]map[string]string{}
	for _, o := range list {
		key, ok := strings.CutPrefix(o.Key, "bot:")
		if !ok {
			continue
		}
		m[key] = map[string]string{i18n.UZ: deref(o.Uz), i18n.RU: deref(o.Ru)}
	}
	i18n.SetOverrides(m)
	return nil
}

// BotTexts lists every bot message with its override.
func (s *Service) BotTexts(ctx context.Context) ([]BotText, error) {
	list, err := s.textOverrides(ctx)
	if err != nil {
		return nil, err
	}
	over := map[string]TextOverride{}
	for _, o := range list {
		over[o.Key] = o
	}
	out := []BotText{}
	for _, k := range i18n.Keys() {
		uz, _ := i18n.Default(i18n.UZ, k)
		ru, _ := i18n.Default(i18n.RU, k)
		o := over["bot:"+k]
		out = append(out, BotText{Key: k, DefaultUz: uz, DefaultRu: ru, Uz: o.Uz, Ru: o.Ru})
	}
	return out, nil
}

// AppTexts returns the overrides of the resident app texts: key -> {uz, ru}. Public: the app merges them over its own.
func (s *Service) AppTexts(ctx context.Context) (map[string]map[string]string, error) {
	list, err := s.textOverrides(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, o := range list {
		if key, ok := strings.CutPrefix(o.Key, "app:"); ok {
			out[key] = map[string]string{}
			if o.Uz != nil {
				out[key][i18n.UZ] = *o.Uz
			}
			if o.Ru != nil {
				out[key][i18n.RU] = *o.Ru
			}
		}
	}
	return out, nil
}

// SaveText stores an override; empty uz and ru remove it (back to the built-in text).
// Bot texts must keep the placeholders of the built-in text, otherwise messages would break.
func (s *Service) SaveText(ctx context.Context, actor Actor, key string, uz, ru string) error {
	uz, ru = strings.TrimSpace(uz), strings.TrimSpace(ru)
	switch {
	case strings.HasPrefix(key, "bot:"):
		k := strings.TrimPrefix(key, "bot:")
		for lang, text := range map[string]string{i18n.UZ: uz, i18n.RU: ru} {
			def, ok := i18n.Default(lang, k)
			if !ok {
				return invalid("Неизвестный текст")
			}
			if text != "" && i18n.Verbs(text) != i18n.Verbs(def) {
				return invalid("Текст (%s) должен сохранить подстановки исходного: %s", lang, placeholders(def))
			}
		}
	case strings.HasPrefix(key, "app:") && len(key) > 4 && len(key) < 80:
	default:
		return invalid("Неизвестный текст")
	}
	var err error
	if uz == "" && ru == "" {
		_, err = s.db.Exec(ctx, `DELETE FROM text_overrides WHERE key = $1`, key)
	} else {
		_, err = s.db.Exec(ctx, `INSERT INTO text_overrides (key, uz, ru, updated_by) VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), $4)
			ON CONFLICT (key) DO UPDATE SET uz = EXCLUDED.uz, ru = EXCLUDED.ru, updated_at = now(), updated_by = EXCLUDED.updated_by`,
			key, uz, ru, actor.ID)
	}
	if err != nil {
		return err
	}
	return s.ReloadTexts(ctx)
}

// placeholders lists fmt verbs of a text for the error message: "%d, %s".
func placeholders(text string) string {
	v := i18n.Verbs(text)
	if v == "" {
		return "без подстановок"
	}
	parts := make([]string, len(v))
	for i, c := range v {
		parts[i] = "%" + string(c)
	}
	return strings.Join(parts, ", ")
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
