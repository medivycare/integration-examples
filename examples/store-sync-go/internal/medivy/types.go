package medivy

// Hand-written request and response types, camelCase on the wire, covering only
// the fields this example reads or sends. Nullable fields are pointers. The
// contract is openapi/public-v1.openapi.json at the repo root.

// Product is an item of GET /v1/products (scope catalog:read).
type Product struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	IsActive bool      `json:"isActive"`
	Variants []Variant `json:"variants"`
}

// Variant is what gets sold. SKU is nullable in Medivy.
type Variant struct {
	ID            string   `json:"id"`
	SKU           *string  `json:"sku"`
	Name          *string  `json:"name"`
	IsActive      bool     `json:"isActive"`
	BaseSellPrice *float64 `json:"baseSellPrice"` // IDR per base unit
}

// StockLevel is an item of GET /v1/stock-levels (scope stock:read).
type StockLevel struct {
	OutletID  string   `json:"outletId"`
	VariantID string   `json:"variantId"`
	SKU       *string  `json:"sku"`
	QtyOnHand *float64 `json:"qtyOnHand"` // base units
}

// StockMovement is an item of GET /v1/stock-movements and of the
// POST /v1/stock-adjustments answer.
type StockMovement struct {
	ID         string   `json:"id"`
	Type       *string  `json:"type"`
	Qty        *float64 `json:"qty"`
	VariantID  string   `json:"variantId"`
	SKU        *string  `json:"sku"`
	OutletID   string   `json:"outletId"`
	OccurredAt *string  `json:"occurredAt"` // ISO 8601 with the outlet's offset
}

// PaymentChannel is an item of GET /v1/payment-channels (scope org:read).
type PaymentChannel struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Method    *string `json:"method"`
	IsInbound bool    `json:"isInbound"`
}

// SaleRequest is the body of POST /v1/sales (scope sales:write).
type SaleRequest struct {
	OutletID    string        `json:"outletId"`
	ExternalID  string        `json:"externalId"` // your order id; unique per organization
	OccurredAt  string        `json:"occurredAt,omitempty"`
	StockPolicy string        `json:"stockPolicy,omitempty"` // allow_negative (default) | reject
	Lines       []SaleLine    `json:"lines"`
	Payments    []SalePayment `json:"payments"`
}

// SaleLine: UnitPrice must equal the catalog price (422 price_mismatch);
// a lower price actually charged is expressed as DiscountAmount (total IDR for the line).
type SaleLine struct {
	VariantID      string  `json:"variantId"`
	Qty            float64 `json:"qty"`
	UnitPrice      float64 `json:"unitPrice"`
	DiscountAmount float64 `json:"discountAmount,omitempty"`
}

type SalePayment struct {
	PaymentChannelID string  `json:"paymentChannelId"`
	Amount           float64 `json:"amount"`
	ReferenceNumber  string  `json:"referenceNumber,omitempty"`
}

// Sale is the answer of POST /v1/sales and GET /v1/sales/{id}.
type Sale struct {
	ID          string     `json:"id"`
	ExternalID  *string    `json:"externalId"`
	Status      *string    `json:"status"`
	TotalAmount *float64   `json:"totalAmount"`
	Items       []SaleItem `json:"items"`
}

type SaleItem struct {
	ID        string   `json:"id"` // the lineId a refund refers to
	VariantID *string  `json:"variantId"`
	Qty       *float64 `json:"qty"`
}

// RefundRequest is the body of POST /v1/sales/{id}/refunds (scope sales:write).
type RefundRequest struct {
	Lines            []RefundLine `json:"lines"`
	Reason           string       `json:"reason"`
	RefundTo         string       `json:"refundTo,omitempty"` // payment_channel | credit_note
	PaymentChannelID string       `json:"paymentChannelId,omitempty"`
}

type RefundLine struct {
	LineID string  `json:"lineId"`
	Qty    float64 `json:"qty"`
}

// RefundResult is the answer of the refund call.
type RefundResult struct {
	Sale         Sale     `json:"sale"`
	RefundAmount *float64 `json:"refundAmount"`
}

// AdjustmentRequest is the body of POST /v1/stock-adjustments (scope stock:write):
// one outlet, 1-100 lines, all or none.
type AdjustmentRequest struct {
	OutletID string           `json:"outletId"`
	Lines    []AdjustmentLine `json:"lines"`
}

// AdjustmentLine: Qty is signed, in base units (positive in, negative out).
type AdjustmentLine struct {
	VariantID string  `json:"variantId"`
	Type      string  `json:"type,omitempty"` // adjustment (default) | damaged | expired-writeoff
	Qty       float64 `json:"qty"`
	Notes     string  `json:"notes,omitempty"`
}
