package medivy

import (
	"context"
	"encoding/json"
	"net/url"
)

const pageSize = "100" // the maximum; fewer round trips

func listQuery(cursor string, kv ...string) url.Values {
	q := url.Values{"limit": {pageSize}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q
}

// ListProducts is GET /v1/products. updatedFrom is a UTC calendar day
// (YYYY-MM-DD, inclusive), not an instant.
func (c *Client) ListProducts(ctx context.Context, cursor, updatedFrom string) (*Page[Product], error) {
	var p Page[Product]
	return &p, c.do(ctx, "GET", "/products", listQuery(cursor, "updatedFrom", updatedFrom), "", nil, &p)
}

// ListStockLevels is GET /v1/stock-levels for one outlet.
func (c *Client) ListStockLevels(ctx context.Context, cursor, outletID string) (*Page[StockLevel], error) {
	var p Page[StockLevel]
	return &p, c.do(ctx, "GET", "/stock-levels", listQuery(cursor, "outletId", outletID), "", nil, &p)
}

// ListStockMovements is GET /v1/stock-movements. since is an ISO 8601 instant
// (inclusive, on occurredAt, not in the future); it is the sync cursor.
func (c *Client) ListStockMovements(ctx context.Context, cursor, outletID, since string) (*Page[StockMovement], error) {
	var p Page[StockMovement]
	return &p, c.do(ctx, "GET", "/stock-movements", listQuery(cursor, "outletId", outletID, "since", since), "", nil, &p)
}

// ListPaymentChannels is GET /v1/payment-channels (not paged): use it once to
// find the id for MEDIVY_PAYMENT_CHANNEL_ID.
func (c *Client) ListPaymentChannels(ctx context.Context, outletID string) ([]PaymentChannel, error) {
	var p Page[PaymentChannel]
	q := url.Values{"isInbound": {"true"}}
	if outletID != "" {
		q.Set("outletId", outletID)
	}
	if err := c.do(ctx, "GET", "/payment-channels", q, "", nil, &p); err != nil {
		return nil, err
	}
	return p.Data, nil
}

// CreateSale is POST /v1/sales. idemKey is required by the server on every
// write; the caller stores it and re-sends it on every retry.
func (c *Client) CreateSale(ctx context.Context, idemKey string, r SaleRequest) (*Sale, error) {
	var out struct{ Data Sale }
	if err := c.do(ctx, "POST", "/sales", nil, idemKey, r, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// GetSale is GET /v1/sales/{id} (scope sales:read; used only to resolve the
// line ids a refund needs).
func (c *Client) GetSale(ctx context.Context, id string) (*Sale, error) {
	var out struct{ Data Sale }
	if err := c.do(ctx, "GET", "/sales/"+url.PathEscape(id), nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// RefundSale is POST /v1/sales/{id}/refunds.
func (c *Client) RefundSale(ctx context.Context, saleID, idemKey string, r RefundRequest) (*RefundResult, error) {
	var out struct{ Data RefundResult }
	if err := c.do(ctx, "POST", "/sales/"+url.PathEscape(saleID)+"/refunds", nil, idemKey, r, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// CreateStockAdjustment is POST /v1/stock-adjustments.
func (c *Client) CreateStockAdjustment(ctx context.Context, idemKey string, r AdjustmentRequest) ([]StockMovement, error) {
	var out struct{ Data []StockMovement }
	if err := c.do(ctx, "POST", "/stock-adjustments", nil, idemKey, r, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// DuplicateSaleID extracts details.saleId from a 409 duplicate_external_id:
// the sale Medivy already holds for that externalId.
func (e *APIError) DuplicateSaleID() string {
	var d struct {
		SaleID string `json:"saleId"`
	}
	_ = json.Unmarshal(e.Details, &d)
	return d.SaleID
}
