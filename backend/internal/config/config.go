// Package config loads service settings from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	TokenSecret    string
	TokenTTL       time.Duration
	CabinetTTL     time.Duration // sessions of dispatchers and administrators are shorter
	StaffLoginCode bool          // dispatchers and administrators confirm the password with a code from Telegram
	BotToken       string
	BotDisabled    bool   // keep the token for Mini App signatures but do not run the bot (tests, staging)
	BotAPIURL      string // empty = api.telegram.org; a local Bot API server or the tests' stand-in otherwise
	BotUsername    string
	WebAppURL      string // public HTTPS URL of the frontend, e.g. https://crm.example.uz
	FilesDir       string
	DevAuth        bool // allows Mini App login without Telegram initData (local development only)
	InitDataMaxAge time.Duration
	AutoCloseAfter time.Duration
	AdminLogin     string
	AdminPassword  string
	SeedDemo       bool
	Location       *time.Location
	// Payment links for paid requests. Empty = no online payment, the dispatcher marks payments manually.
	PaymeMerchantID   string
	PaymeAccountField string // account parameter configured in the Payme merchant cabinet
	ClickServiceID    string
	ClickMerchantID   string
}

func Load() Config {
	loc, err := time.LoadLocation(env("TZ_NAME", "Asia/Tashkent"))
	if err != nil {
		loc = time.FixedZone("UTC+5", 5*3600)
	}
	token, botOff := env("TELEGRAM_BOT_TOKEN", ""), envBool("TELEGRAM_BOT_DISABLED", false)
	return Config{
		HTTPAddr:    env("HTTP_ADDR", ":8080"),
		DatabaseURL: env("DATABASE_URL", "postgres://allinone:allinone@localhost:5432/allinone?sslmode=disable"),
		TokenSecret: env("TOKEN_SECRET", "dev-secret-change-me"),
		TokenTTL:    time.Duration(envInt("TOKEN_TTL_HOURS", 24*7)) * time.Hour,
		CabinetTTL:  time.Duration(envInt("CABINET_SESSION_HOURS", 12)) * time.Hour,
		// the code is delivered by the bot: without a running bot nobody could sign in, so it is off unless asked for
		StaffLoginCode: token != "" && envBool("STAFF_LOGIN_CODE", !botOff),
		BotToken:       token,
		BotDisabled:    botOff,
		BotAPIURL:      strings.TrimRight(env("TELEGRAM_API_URL", ""), "/"),
		BotUsername:    strings.TrimPrefix(env("TELEGRAM_BOT_USERNAME", ""), "@"),
		WebAppURL:      strings.TrimRight(env("WEBAPP_URL", "http://localhost:8080"), "/"),
		FilesDir:       env("FILES_DIR", "./data/files"),
		DevAuth:        envBool("DEV_AUTH", false),
		InitDataMaxAge: time.Duration(envInt("INITDATA_MAX_AGE_MIN", 60)) * time.Minute,
		AutoCloseAfter: time.Duration(envInt("AUTO_CLOSE_HOURS", 72)) * time.Hour,
		AdminLogin:     env("ADMIN_LOGIN", "admin"),
		AdminPassword:  env("ADMIN_PASSWORD", ""),
		SeedDemo:       envBool("SEED_DEMO", false),
		Location:       loc,

		PaymeMerchantID:   env("PAYME_MERCHANT_ID", ""),
		PaymeAccountField: env("PAYME_ACCOUNT_FIELD", "order_id"),
		ClickServiceID:    env("CLICK_SERVICE_ID", ""),
		ClickMerchantID:   env("CLICK_MERCHANT_ID", ""),
	}
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
