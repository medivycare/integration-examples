package orders

import (
	"fmt"
	"net/http"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
)

// Failure is what a webhook answers when it cannot return 2xx. Status decides
// whether the shop retries: it should retry on 5xx and give up on 4xx.
type Failure struct {
	Status    int
	Code      string
	Message   string
	RequestID string // Medivy's, when it caused the failure
}

func (f *Failure) Error() string { return fmt.Sprintf("%d %s: %s", f.Status, f.Code, f.Message) }

// badData: Medivy refused the order's content. The same payload will be refused
// again, so the shop gets a 422 and must not retry; a person fixes the data
// (or the catalog, then replays the order from the shop).
var badData = map[string]bool{
	"price_mismatch":               true, // details.line + details.unitPrice: our catalog price is stale or the SKU is repriced
	"price_not_set":                true,
	"unknown_variant":              true, // the SKU maps to a variant that no longer exists: re-run cmd/sync
	"payment_total_mismatch":       true, // shop payments do not add up to the sale total
	"discount_exceeds_amount":      true,
	"invalid_request":              true,
	"refund_qty_exceeds_remaining": true,
	"sale_not_refundable":          true,
}

// classify turns any error from a Medivy call into a Failure.
//
//   - badData codes                 -> 422, do not retry
//   - insufficient_stock            -> 503, retry: stock may be received before
//     the shop's next attempt (only happens with STOCK_POLICY=reject)
//   - any other 4xx (outlet_not_allowed, insufficient_scope, forbidden,
//     invalid_api_key, ...)          -> 502, retry: OUR configuration is wrong,
//     the order is fine and succeeds once an operator fixes the key or outlet
//   - 5xx / network, after the client's own retries -> 503, retry
func classify(err error) *Failure {
	apiErr, ok := medivy.AsAPIError(err)
	if !ok || apiErr.Status >= 500 || apiErr.Status == http.StatusTooManyRequests {
		return &Failure{Status: http.StatusServiceUnavailable, Code: "upstream_unavailable", Message: "Medivy is unavailable, retry later", RequestID: requestID(apiErr)}
	}
	f := &Failure{Code: apiErr.Code, Message: apiErr.Message, RequestID: apiErr.RequestID}
	switch {
	case badData[apiErr.Code]:
		f.Status = http.StatusUnprocessableEntity
	case apiErr.Code == "insufficient_stock":
		f.Status = http.StatusServiceUnavailable
	default:
		f.Status = http.StatusBadGateway
	}
	return f
}

func requestID(e *medivy.APIError) string {
	if e == nil {
		return ""
	}
	return e.RequestID
}

// definitive reports whether Medivy gave a final 4xx answer. Its Idempotency-Key
// is then spent (2xx and 4xx answers are stored for 24 h and replayed), so the
// next attempt must use a new key.
func definitive(err error) bool {
	apiErr, ok := medivy.AsAPIError(err)
	return ok && apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != http.StatusTooManyRequests
}
