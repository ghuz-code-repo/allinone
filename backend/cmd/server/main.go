// Command server runs the Allinone CRM backend: HTTP API, Telegram bot and SLA watcher.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // Asia/Tashkent without OS time zone files

	"allinone/backend/internal/api"
	"allinone/backend/internal/auth"
	"allinone/backend/internal/bot"
	"allinone/backend/internal/config"
	"allinone/backend/internal/db"
	"allinone/backend/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.TokenSecret == "dev-secret-change-me" && !cfg.DevAuth {
		return errors.New("TOKEN_SECRET must be set in production (DEV_AUTH=false)")
	}
	if cfg.DevAuth {
		slog.Warn("DEV_AUTH is enabled: Mini App accepts fake Telegram users. Never use in production.")
	}

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	svc := service.New(pool, cfg)
	if cfg.SeedDemo {
		if err := db.SeedDemo(ctx, pool); err != nil {
			return err
		}
		if err := svc.SeedDemoStaff(ctx); err != nil {
			return err
		}
	}
	if err := svc.EnsureAdmin(ctx); err != nil {
		return err
	}
	if err := svc.ReloadTexts(ctx); err != nil { // the admin's edits of bot texts
		return err
	}

	if cfg.BotToken != "" && !cfg.BotDisabled {
		b, err := bot.New(cfg, svc)
		if err != nil {
			return err
		}
		svc.SetNotifier(b)
		svc.SetBotUsername(b.Username(ctx))
		b.SetupMenus(ctx)
		go b.Start(ctx)
		slog.Info("telegram bot started", "username", svc.Config().BotUsername)
	} else {
		slog.Warn("Telegram bot is off (no TELEGRAM_BOT_TOKEN or TELEGRAM_BOT_DISABLED=true): notifications are only logged")
	}

	go svc.RunSLA(ctx)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.NewRouter(svc, auth.NewSigner(cfg.TokenSecret, cfg.TokenTTL)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	slog.Info("http server listening", "addr", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
