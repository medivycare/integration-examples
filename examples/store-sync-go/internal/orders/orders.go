// Package orders turns shop orders into Medivy sales and refunds.
package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
)

// Order is the generic shop order shape accepted by POST /webhooks/orders.
type Order struct {
	OrderID  string    `json:"orderId"`
	Status   string    `json:"status"`   // only "paid" orders are recorded
	PlacedAt string    `json:"placedAt"` // RFC 3339 with offset
	Lines    []Line    `json:"lines"`
	Payments []Payment `json:"payments"`
}

type Line struct {
	SKU       string  `json:"sku"`
	Qty       float64 `json:"qty"`
	UnitPrice float64 `json:"unitPrice"` // what the customer paid per unit, IDR
}

type Payment struct {
	Method    string  `json:"method"` // informational: all payments go to one Medivy channel, see README
	Amount    float64 `json:"amount"`
	Reference string  `json:"reference"`
}

// Processor records shop orders in Medivy.
type Processor struct {
	Q           *store.Queries
	Medivy      *medivy.Client
	OutletID    string
	ChannelID   string // MEDIVY_PAYMENT_CHANNEL_ID
	StockPolicy string // allow_negative | reject
}

// Result is a successfully recorded order.
type Result struct {
	SaleID string
	// Duplicate is true when Medivy already had this externalId (409 duplicate_external_id).
	Duplicate bool
}

func bad(code, msg string) *Failure {
	return &Failure{Status: http.StatusUnprocessableEntity, Code: code, Message: msg}
}

func now() string { return time.Now().Format("2006-01-02T15:04:05.000Z07:00") }

// Process records one order and returns only once the order row says so: the
// webhook answers 2xx after this, so the shop retries on any failure.
//
// Idempotency, in layers:
//  1. the orders row is unique per shop order id, so a redelivered webhook finds it;
//  2. the Idempotency-Key is generated ONCE, stored in that row BEFORE the first
//     Medivy call and re-sent by every retry, so a crash or timeout never double-books;
//  3. externalId = shop order id: even if the key were lost, Medivy answers
//     409 duplicate_external_id with the existing sale id, which we treat as success.
func (p *Processor) Process(ctx context.Context, o Order) (*Result, error) {
	req, f := p.buildSale(ctx, o)
	if f != nil {
		return nil, p.fail(ctx, o.OrderID, f, false)
	}

	row, f := p.claim(ctx, o.OrderID)
	if f != nil {
		return nil, f
	}
	if row.Status == "recorded" {
		return &Result{SaleID: row.MedivySaleID.String, Duplicate: true}, nil
	}

	sale, err := p.Medivy.CreateSale(ctx, row.IdempotencyKey, req)
	if apiErr, ok := medivy.AsAPIError(err); ok && apiErr.Code == "duplicate_external_id" && apiErr.DuplicateSaleID() != "" {
		// Already recorded (an earlier attempt whose answer we never saw): success.
		return p.recorded(ctx, o.OrderID, apiErr.DuplicateSaleID(), true)
	}
	if err != nil {
		f := classify(err)
		return nil, p.fail(ctx, o.OrderID, f, definitive(err))
	}
	return p.recorded(ctx, o.OrderID, sale.ID, false)
}

// claim returns the order's row, creating it (with its key) on first sight.
// A row that Medivy refused with a 4xx gets a fresh key: that key's answer is
// stored by Medivy and would replay the refusal forever.
func (p *Processor) claim(ctx context.Context, shopOrderID string) (store.Order, *Failure) {
	row, err := p.Q.GetOrder(ctx, shopOrderID)
	if errors.Is(err, sql.ErrNoRows) {
		row, err = p.Q.CreateOrder(ctx, store.CreateOrderParams{ShopOrderID: shopOrderID, IdempotencyKey: uuid.NewString(), CreatedAt: now()})
		if errors.Is(err, sql.ErrNoRows) { // a concurrent webhook inserted it first
			row, err = p.Q.GetOrder(ctx, shopOrderID)
		}
	} else if err == nil && row.Status == "failed" {
		key := uuid.NewString()
		if err = p.Q.RotateOrderKey(ctx, store.RotateOrderKeyParams{IdempotencyKey: key, ShopOrderID: shopOrderID}); err == nil {
			row.Status, row.IdempotencyKey = "pending", key
		}
	}
	if err != nil {
		return row, &Failure{Status: http.StatusInternalServerError, Code: "store_error", Message: err.Error()}
	}
	return row, nil
}

func (p *Processor) recorded(ctx context.Context, shopOrderID, saleID string, dup bool) (*Result, error) {
	err := p.Q.MarkOrderRecorded(ctx, store.MarkOrderRecordedParams{MedivySaleID: sql.NullString{String: saleID, Valid: true}, ShopOrderID: shopOrderID})
	if err != nil { // not recorded locally: answer 5xx so the shop retries (the key / externalId make that safe)
		return nil, &Failure{Status: http.StatusInternalServerError, Code: "store_error", Message: err.Error()}
	}
	return &Result{SaleID: saleID, Duplicate: dup}, nil
}

// fail stores the error on the row (if it exists) and returns f. spent says the
// idempotency key was used up by a final 4xx answer.
func (p *Processor) fail(ctx context.Context, shopOrderID string, f *Failure, spent bool) error {
	msg := f.Error()
	if f.RequestID != "" {
		msg += " requestId=" + f.RequestID
	}
	if spent || f.Status == http.StatusUnprocessableEntity {
		_ = p.Q.MarkOrderFailed(ctx, store.MarkOrderFailedParams{LastError: sql.NullString{String: msg, Valid: true}, ShopOrderID: shopOrderID})
	} else {
		_ = p.Q.SetOrderError(ctx, store.SetOrderErrorParams{LastError: sql.NullString{String: msg, Valid: true}, ShopOrderID: shopOrderID})
	}
	return f
}

// buildSale maps SKUs to variants and applies the pricing rule.
//
// Pricing rule: Medivy re-prices every line from its catalog and refuses a
// line whose unitPrice differs (422 price_mismatch). So the example always
// sends the catalog price (variant_map.sell_price, kept fresh by cmd/sync) as
// unitPrice. If the customer paid LESS (a shop discount or sale price) the
// difference goes in the line's discountAmount (rupiah for the whole line), so
// the Medivy sale total equals what the shop charged and payments still match.
// A shop price ABOVE the catalog cannot be expressed (there is no surcharge), so
// that order is refused with a 422 instead of booking the wrong revenue.
func (p *Processor) buildSale(ctx context.Context, o Order) (medivy.SaleRequest, *Failure) {
	req := medivy.SaleRequest{OutletID: p.OutletID, ExternalID: o.OrderID, StockPolicy: p.StockPolicy}
	if o.OrderID == "" || len(o.Lines) == 0 {
		return req, bad("invalid_order", "orderId and at least one line are required")
	}
	if o.PlacedAt != "" {
		t, err := time.Parse(time.RFC3339, o.PlacedAt) // must carry an offset
		if err != nil {
			return req, bad("invalid_order", "placedAt must be RFC 3339 with an offset, e.g. 2026-12-01T10:15:00+07:00")
		}
		req.OccurredAt = t.Format(time.RFC3339)
	}
	for _, l := range o.Lines {
		if l.Qty <= 0 {
			return req, bad("invalid_order", fmt.Sprintf("line %s: qty must be positive", l.SKU))
		}
		v, err := p.Q.GetVariantBySKU(ctx, l.SKU)
		if errors.Is(err, sql.ErrNoRows) {
			return req, bad("unknown_sku", fmt.Sprintf("SKU %q is not in variant_map: run cmd/sync", l.SKU))
		} else if err != nil {
			return req, &Failure{Status: http.StatusInternalServerError, Code: "store_error", Message: err.Error()}
		}
		if !v.SellPrice.Valid {
			return req, bad("price_not_set", fmt.Sprintf("SKU %q has no sell price in Medivy", l.SKU))
		}
		catalog := v.SellPrice.Float64
		if l.UnitPrice > catalog {
			return req, bad("shop_price_above_catalog", fmt.Sprintf("SKU %q: shop price %.2f is above the Medivy price %.2f", l.SKU, l.UnitPrice, catalog))
		}
		req.Lines = append(req.Lines, medivy.SaleLine{
			VariantID: v.VariantID, Qty: l.Qty, UnitPrice: catalog,
			DiscountAmount: round2((catalog - l.UnitPrice) * l.Qty),
		})
	}
	for _, pay := range o.Payments {
		req.Payments = append(req.Payments, medivy.SalePayment{PaymentChannelID: p.ChannelID, Amount: pay.Amount, ReferenceNumber: pay.Reference})
	}
	return req, nil
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
