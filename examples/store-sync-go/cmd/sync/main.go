// Command sync mirrors the Medivy catalog and stock to the shop, once or on a timer.
//
//	sync [--every 5m] [--full]
//	sync adjust --sku SKU --qty -3 [--type damaged] [--notes text] [--key idempotency-key]
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/config"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/stocksync"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("sync", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	args := os.Args[1:]
	adjust := len(args) > 0 && args[0] == "adjust"
	if adjust {
		args = args[1:]
	}
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	every := fs.Duration("every", 0, "repeat on this interval (0 = run once)")
	full := fs.Bool("full", false, "push every on-hand quantity, ignoring the cursor")
	sku := fs.String("sku", "", "adjust: SKU")
	qty := fs.Float64("qty", 0, "adjust: signed quantity in base units (negative = stock out)")
	kind := fs.String("type", "", "adjust: adjustment | damaged | expired-writeoff")
	notes := fs.String("notes", "", "adjust: free text")
	key := fs.String("key", "", "adjust: Idempotency-Key to re-send when retrying a failed run")
	_ = fs.Parse(args)

	cfg, err := config.Load(false)
	if err != nil {
		return err
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()

	var shop stocksync.ShopClient = stocksync.StdoutShop{W: os.Stdout}
	if cfg.ShopStockURL != "" {
		shop = stocksync.HTTPShop{URL: cfg.ShopStockURL}
	}
	s := &stocksync.Syncer{Medivy: medivy.New(cfg.MedivyURL, cfg.MedivyKey, log), Q: store.New(db), Shop: shop, OutletID: cfg.OutletID, Log: log, Now: time.Now}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if adjust {
		if *sku == "" || *qty == 0 {
			return fmt.Errorf("adjust needs --sku and a non-zero --qty")
		}
		k, moves, err := s.Adjust(ctx, *sku, *qty, *kind, *notes, *key)
		if err != nil {
			return fmt.Errorf("%w (retry with --key %s)", err, k)
		}
		fmt.Printf("recorded %d movement(s), idempotency key %s\n", len(moves), k)
		return nil
	}

	for {
		if err := s.Run(ctx, *full); err != nil {
			if *every == 0 {
				return err
			}
			log.Error("sync pass failed, will retry next tick", "err", err)
		}
		if *every == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*every):
		}
	}
}
