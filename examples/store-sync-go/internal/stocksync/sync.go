// Package stocksync mirrors the Medivy catalog and stock to the online shop.
package stocksync

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
)

const (
	productsCursor  = "products_updated_from" // a UTC day, YYYY-MM-DD
	movementsCursor = "stock_movements_since" // an ISO 8601 instant
	instant         = "2006-01-02T15:04:05.000Z07:00"

	// Lookback re-reads a little before the cursor on every run. A movement is
	// dated by its occurredAt, which can be earlier than the moment it was
	// written (a sale entered a few minutes late, a clock skew); without the
	// overlap it would fall behind the cursor and never be seen. Re-reading is
	// harmless: we push on-hand snapshots, not deltas.
	Lookback = 10 * time.Minute
)

type Syncer struct {
	Medivy   *medivy.Client
	Q        *store.Queries
	Shop     ShopClient
	OutletID string
	Log      *slog.Logger
	Now      func() time.Time
}

// Run does one pass: catalog, then stock. full ignores the stock cursor and
// pushes every on-hand quantity (use it for the first run and for reconciling).
func (s *Syncer) Run(ctx context.Context, full bool) error {
	if err := s.SyncCatalog(ctx); err != nil {
		return err
	}
	return s.SyncStock(ctx, full)
}

// SyncCatalog pages GET /v1/products and refreshes SKU -> variant + sell price.
// Incremental: updatedFrom is a UTC calendar day (inclusive), so a run re-reads
// the cursor's day; upserts make that harmless.
func (s *Syncer) SyncCatalog(ctx context.Context) error {
	start := s.Now().UTC()
	from, err := s.Q.GetCursor(ctx, productsCursor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	n := 0
	err = medivy.Paginate(ctx, func(ctx context.Context, cursor string) (*medivy.Page[medivy.Product], error) {
		return s.Medivy.ListProducts(ctx, cursor, from)
	}, func(p medivy.Product) error {
		for _, v := range p.Variants {
			if v.SKU == nil || *v.SKU == "" {
				continue // no SKU, nothing for the shop to refer to
			}
			if !p.IsActive || !v.IsActive {
				if err := s.Q.DeleteVariant(ctx, v.ID); err != nil { // no longer sellable
					return err
				}
				continue
			}
			name := p.Name
			if v.Name != nil && *v.Name != "" {
				name = *v.Name
			}
			price := sql.NullFloat64{}
			if v.BaseSellPrice != nil {
				price = sql.NullFloat64{Float64: *v.BaseSellPrice, Valid: true}
			}
			n++
			if err := s.Q.UpsertVariant(ctx, store.UpsertVariantParams{Sku: *v.SKU, VariantID: v.ID, Name: name, SellPrice: price, UpdatedAt: start.Format(instant)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err // cursor untouched: the next run starts from the same day
	}
	s.Log.Info("catalog synced", "variants", n, "updatedFrom", from)
	return s.Q.SetCursor(ctx, store.SetCursorParams{Name: productsCursor, Cursor: start.Format("2006-01-02")})
}

// SyncStock pushes the on-hand quantity of every variant that had a stock
// movement since the stored cursor, then advances the cursor.
//
// The cursor is the instant this run STARTED, taken before reading anything
// and written only after the shop accepted the push: a failure anywhere
// repeats the same window next time, and movements that land mid-run are
// picked up by the next one.
func (s *Syncer) SyncStock(ctx context.Context, full bool) error {
	start := s.Now()
	cursor, err := s.Q.GetCursor(ctx, movementsCursor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var changed map[string]bool // nil = everything
	if cursor != "" && !full {
		since, err := time.Parse(time.RFC3339, cursor)
		if err != nil {
			return err
		}
		changed = map[string]bool{}
		sinceStr := since.Add(-Lookback).Format(instant) // offset included, never a bare day
		err = medivy.Paginate(ctx, func(ctx context.Context, c string) (*medivy.Page[medivy.StockMovement], error) {
			return s.Medivy.ListStockMovements(ctx, c, s.OutletID, sinceStr)
		}, func(m medivy.StockMovement) error {
			changed[m.VariantID] = true
			return nil
		})
		if err != nil {
			return err
		}
	}

	var updates []StockUpdate
	if changed == nil || len(changed) > 0 {
		err = medivy.Paginate(ctx, func(ctx context.Context, c string) (*medivy.Page[medivy.StockLevel], error) {
			return s.Medivy.ListStockLevels(ctx, c, s.OutletID)
		}, func(l medivy.StockLevel) error {
			if l.SKU == nil || *l.SKU == "" || (changed != nil && !changed[l.VariantID]) {
				return nil
			}
			qty := 0.0
			if l.QtyOnHand != nil {
				qty = *l.QtyOnHand
			}
			updates = append(updates, StockUpdate{SKU: *l.SKU, Qty: qty})
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(updates) > 0 {
		if err := s.Shop.PushStock(ctx, updates); err != nil {
			return err
		}
	}
	s.Log.Info("stock synced", "pushed", len(updates), "full", full || cursor == "")
	return s.Q.SetCursor(ctx, store.SetCursorParams{Name: movementsCursor, Cursor: start.Format(instant)})
}

// Adjust is the manual correction path: POST /v1/stock-adjustments for ONE
// outlet. qty is signed, in base units (positive = stock in, negative = stock
// out); kind is adjustment | damaged | expired-writeoff (the last two stock out only).
// key is the Idempotency-Key: pass the same one to retry safely, e.g. after a
// timeout; empty generates a fresh one and returns it so it can be re-sent.
func (s *Syncer) Adjust(ctx context.Context, sku string, qty float64, kind, notes, key string) (string, []medivy.StockMovement, error) {
	v, err := s.Q.GetVariantBySKU(ctx, sku)
	if err != nil {
		return "", nil, err // unknown SKU: run the catalog sync first
	}
	if key == "" {
		key = uuid.NewString()
	}
	moves, err := s.Medivy.CreateStockAdjustment(ctx, key, medivy.AdjustmentRequest{
		OutletID: s.OutletID,
		Lines:    []medivy.AdjustmentLine{{VariantID: v.VariantID, Type: kind, Qty: qty, Notes: notes}},
	})
	return key, moves, err
}
