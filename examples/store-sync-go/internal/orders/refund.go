package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
)

// Refund is the generic shop refund shape accepted by POST /webhooks/refunds.
type Refund struct {
	RefundID string       `json:"refundId"` // the shop's id for this refund; makes the Medivy call idempotent
	OrderID  string       `json:"orderId"`
	Reason   string       `json:"reason"`
	Lines    []RefundLine `json:"lines"`
}

type RefundLine struct {
	SKU string  `json:"sku"`
	Qty float64 `json:"qty"`
}

// RefundResult is a recorded refund.
type RefundResult struct {
	SaleID       string
	RefundAmount float64
}

// Refund refunds lines of a recorded order in Medivy, to the payment channel.
//
// Medivy refunds refer to the sale's own line ids, which we do not store, so
// the sale is read back first (GET /v1/sales/{id}, scope sales:read) and each
// SKU is matched to the first line of its variant.
//
// The Idempotency-Key is derived from the shop's refundId: stable across retries
// without a table of its own, and Medivy answers a repeat of the same refund
// with the first answer instead of refunding twice (for 24 h; after that the
// remaining quantity of the sale is the guard: 422 refund_qty_exceeds_remaining).
func (p *Processor) Refund(ctx context.Context, r Refund) (*RefundResult, error) {
	if r.RefundID == "" || r.OrderID == "" || len(r.Lines) == 0 {
		return nil, bad("invalid_refund", "refundId, orderId and at least one line are required")
	}
	row, err := p.Q.GetOrder(ctx, r.OrderID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Status != "recorded") {
		// Maybe the order webhook has not arrived yet: let the shop retry.
		return nil, &Failure{Status: http.StatusConflict, Code: "order_not_recorded", Message: "order " + r.OrderID + " is not recorded in Medivy yet"}
	} else if err != nil {
		return nil, &Failure{Status: http.StatusInternalServerError, Code: "store_error", Message: err.Error()}
	}

	sale, err := p.Medivy.GetSale(ctx, row.MedivySaleID.String)
	if err != nil {
		return nil, classify(err)
	}
	req := medivy.RefundRequest{Reason: r.Reason, RefundTo: "payment_channel", PaymentChannelID: p.ChannelID}
	for _, l := range r.Lines {
		v, err := p.Q.GetVariantBySKU(ctx, l.SKU)
		if err != nil {
			return nil, bad("unknown_sku", fmt.Sprintf("SKU %q is not in variant_map", l.SKU))
		}
		lineID := ""
		for _, it := range sale.Items {
			if it.VariantID != nil && *it.VariantID == v.VariantID {
				lineID = it.ID
				break
			}
		}
		if lineID == "" {
			return nil, bad("unknown_line", fmt.Sprintf("order %s has no line for SKU %q", r.OrderID, l.SKU))
		}
		req.Lines = append(req.Lines, medivy.RefundLine{LineID: lineID, Qty: l.Qty})
	}

	res, err := p.Medivy.RefundSale(ctx, sale.ID, "refund-"+r.RefundID, req)
	if err != nil {
		return nil, classify(err)
	}
	out := &RefundResult{SaleID: sale.ID}
	if res.RefundAmount != nil {
		out.RefundAmount = *res.RefundAmount
	}
	return out, nil
}
