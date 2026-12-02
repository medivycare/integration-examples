// Command server receives shop webhooks and records them in Medivy.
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

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/config"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/orders"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/server"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := config.Load(true)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	srv := &server.Server{
		Secret: cfg.WebhookSecret,
		Log:    log,
		Orders: &orders.Processor{
			Q:           store.New(db),
			Medivy:      medivy.New(cfg.MedivyURL, cfg.MedivyKey, log),
			OutletID:    cfg.OutletID,
			ChannelID:   cfg.PaymentChannelID,
			StockPolicy: cfg.StockPolicy,
		},
	}
	// WriteTimeout covers Medivy retries (5 attempts with backoff) behind one webhook.
	httpSrv := &http.Server{Addr: ":" + cfg.Port, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 3 * time.Minute}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", httpSrv.Addr)
	if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}
