package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/orders"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/testdb"
)

const secret = "shhh"

// call is one request the fake Medivy received.
type call struct {
	Method, Path, Key string
	Body              map[string]any
}

type env struct {
	web   *httptest.Server
	q     *store.Queries
	db    *sql.DB
	mu    sync.Mutex
	calls []call
}

func (e *env) callsTo(method, path string) []call {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []call
	for _, c := range e.calls {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

// newEnv wires the real server and processor to a fake Medivy. medivy gets the
// request and the 1-based number of the call to that method+path.
func newEnv(t *testing.T, medivyHandler func(w http.ResponseWriter, r *http.Request, n int)) *env {
	t.Helper()
	e := &env{db: testdb.Open(t)}
	e.q = store.New(e.db)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		e.mu.Lock()
		e.calls = append(e.calls, call{r.Method, r.URL.Path, r.Header.Get("Idempotency-Key"), body})
		e.mu.Unlock()
		medivyHandler(w, r, len(e.callsTo(r.Method, r.URL.Path)))
	}))
	t.Cleanup(fake.Close)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mc := medivy.New(fake.URL, "mdv_test", log)
	mc.MaxAttempts = 3
	mc.Sleep = func(context.Context, time.Duration) error { return nil }
	s := &Server{Secret: secret, Log: log, Orders: &orders.Processor{Q: e.q, Medivy: mc, OutletID: "otl-1", ChannelID: "pch-1", StockPolicy: "allow_negative"}}
	e.web = httptest.NewServer(s.Handler())
	t.Cleanup(e.web.Close)

	// catalog as cmd/sync would have left it: PARA costs 5000, GAUZE has no price
	ctx := context.Background()
	must(t, e.q.UpsertVariant(ctx, store.UpsertVariantParams{Sku: "PARA", VariantID: "prv-para", Name: "Paracetamol", SellPrice: sql.NullFloat64{Float64: 5000, Valid: true}, UpdatedAt: "2026-12-01T00:00:00.000Z"}))
	must(t, e.q.UpsertVariant(ctx, store.UpsertVariantParams{Sku: "GAUZE", VariantID: "prv-gauze", Name: "Gauze", UpdatedAt: "2026-12-01T00:00:00.000Z"}))
	return e
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) post(t *testing.T, path, body, sig string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.web.URL+path, strings.NewReader(body))
	if sig == "" {
		sig = Sign(secret, []byte(body))
	}
	req.Header.Set(SignatureHeader, sig)
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

const orderJSON = `{"orderId":"SHOP-1","status":"paid","placedAt":"2026-12-01T10:15:00+07:00",
 "lines":[{"sku":"PARA","qty":2,"unitPrice":5000}],
 "payments":[{"method":"qris","amount":10000,"reference":"QR-1"}]}`

func saleCreated(w http.ResponseWriter, id string) {
	w.WriteHeader(201)
	fmt.Fprintf(w, `{"data":{"id":%q,"externalId":"SHOP-1","status":"completed","items":[{"id":"itm-1","variantId":"prv-para","qty":2}]}}`, id)
}

func TestSignatureIsChecked(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) { t.Error("Medivy must not be called") })
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, "sha256=deadbeef"); code != 401 {
		t.Fatalf("bad signature: %d", code)
	}
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, "sha256="); code != 401 {
		t.Fatalf("empty signature: %d", code)
	}
}

func TestOrderBecomesSaleWithExternalIdAndStoredKey(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) { saleCreated(w, "sal-1") })

	code, out := e.post(t, "/webhooks/orders", orderJSON, "")
	if code != 200 || out["saleId"] != "sal-1" {
		t.Fatalf("%d %v", code, out)
	}
	calls := e.callsTo("POST", "/v1/sales")
	if len(calls) != 1 {
		t.Fatalf("calls %d", len(calls))
	}
	b := calls[0].Body
	if b["externalId"] != "SHOP-1" || b["outletId"] != "otl-1" || b["occurredAt"] != "2026-12-01T10:15:00+07:00" {
		t.Fatalf("body %v", b)
	}
	line := b["lines"].([]any)[0].(map[string]any)
	if line["variantId"] != "prv-para" || line["unitPrice"] != 5000.0 || line["qty"] != 2.0 {
		t.Fatalf("line %v", line)
	}
	if pay := b["payments"].([]any)[0].(map[string]any); pay["paymentChannelId"] != "pch-1" || pay["referenceNumber"] != "QR-1" {
		t.Fatalf("payment %v", pay)
	}
	row, err := e.q.GetOrder(context.Background(), "SHOP-1")
	must(t, err)
	if row.Status != "recorded" || row.MedivySaleID.String != "sal-1" || row.IdempotencyKey != calls[0].Key || calls[0].Key == "" {
		t.Fatalf("row %+v key sent %q", row, calls[0].Key)
	}

	// The shop redelivers the webhook: answered from the local row, no second Medivy call.
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, ""); code != 200 || len(e.callsTo("POST", "/v1/sales")) != 1 {
		t.Fatalf("redelivery: %d, calls %d", code, len(e.callsTo("POST", "/v1/sales")))
	}
}

func TestShopDiscountIsSentAsLineDiscountAtCatalogPrice(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) { saleCreated(w, "sal-1") })
	body := strings.Replace(orderJSON, `"unitPrice":5000`, `"unitPrice":4500`, 1) // customer paid 4500, catalog says 5000
	body = strings.Replace(body, `"amount":10000`, `"amount":9000`, 1)
	if code, out := e.post(t, "/webhooks/orders", body, ""); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	line := e.callsTo("POST", "/v1/sales")[0].Body["lines"].([]any)[0].(map[string]any)
	if line["unitPrice"] != 5000.0 || line["discountAmount"] != 1000.0 {
		t.Fatalf("line %v", line)
	}
}

func TestShopPriceAboveCatalogIsRefusedLocally(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) { t.Error("must not call Medivy") })
	body := strings.Replace(orderJSON, `"unitPrice":5000`, `"unitPrice":6000`, 1)
	if code, out := e.post(t, "/webhooks/orders", body, ""); code != 422 || out["error"].(map[string]any)["code"] != "shop_price_above_catalog" {
		t.Fatalf("%d %v", code, out)
	}
}

func TestRetryAfter503ResendsSameKeyAndCreatesOneSale(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"code":"service_unavailable","message":"m","requestId":"req_1"}}`)
			return
		}
		saleCreated(w, "sal-1")
	})
	if code, out := e.post(t, "/webhooks/orders", orderJSON, ""); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	calls := e.callsTo("POST", "/v1/sales")
	if len(calls) != 2 || calls[0].Key == "" || calls[0].Key != calls[1].Key {
		t.Fatalf("keys: %+v", calls)
	}
}

func TestOutageKeepsKeyAcrossWebhookRedeliveries(t *testing.T) {
	down := true
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if down {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"code":"service_unavailable","message":"m","requestId":"req_1"}}`)
			return
		}
		saleCreated(w, "sal-1")
	})
	code, _ := e.post(t, "/webhooks/orders", orderJSON, "")
	if code != 503 {
		t.Fatalf("outage should be 503 so the shop retries, got %d", code)
	}
	down = false
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, ""); code != 200 {
		t.Fatalf("second delivery %d", code)
	}
	calls := e.callsTo("POST", "/v1/sales")
	if calls[0].Key != calls[len(calls)-1].Key {
		t.Fatalf("key changed across deliveries: %+v", calls)
	}
}

func TestDuplicateExternalIdIsSuccess(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
		w.WriteHeader(409)
		fmt.Fprint(w, `{"error":{"code":"duplicate_external_id","message":"m","requestId":"req_2","details":{"saleId":"sal-existing"}}}`)
	})
	code, out := e.post(t, "/webhooks/orders", orderJSON, "")
	if code != 200 || out["saleId"] != "sal-existing" || out["duplicate"] != true {
		t.Fatalf("%d %v", code, out)
	}
	row, _ := e.q.GetOrder(context.Background(), "SHOP-1")
	if row.Status != "recorded" || row.MedivySaleID.String != "sal-existing" {
		t.Fatalf("row %+v", row)
	}
	if n := len(e.callsTo("POST", "/v1/sales")); n != 1 {
		t.Fatalf("a 409 must not be retried, calls %d", n)
	}
}

func TestErrorCodesMapToShopStatus(t *testing.T) {
	cases := []struct {
		medivyStatus int
		code         string
		want         int
	}{
		{422, "price_mismatch", 422},
		{422, "unknown_variant", 422},
		{422, "payment_total_mismatch", 422},
		{422, "insufficient_stock", 503}, // stock may arrive: let the shop retry
		{403, "outlet_not_allowed", 502}, // our configuration: retry after a fix
		{403, "insufficient_scope", 502},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
				w.WriteHeader(c.medivyStatus)
				fmt.Fprintf(w, `{"error":{"code":%q,"message":"m","requestId":"req_77","details":{"line":0,"unitPrice":5000}}}`, c.code)
			})
			code, out := e.post(t, "/webhooks/orders", orderJSON, "")
			errObj, _ := out["error"].(map[string]any)
			if code != c.want || errObj["code"] != c.code || errObj["requestId"] != "req_77" {
				t.Fatalf("%d %v", code, out)
			}
			if n := len(e.callsTo("POST", "/v1/sales")); n != 1 {
				t.Fatalf("4xx must not be retried, calls %d", n)
			}
			row, _ := e.q.GetOrder(context.Background(), "SHOP-1")
			if row.Status != "failed" || !strings.Contains(row.LastError.String, "req_77") {
				t.Fatalf("row %+v", row)
			}
		})
	}
}

func TestRefusedOrderGetsFreshKeyWhenShopRetries(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 { // e.g. a stale catalog price; fixed by the next sync
			w.WriteHeader(422)
			fmt.Fprint(w, `{"error":{"code":"price_mismatch","message":"m","requestId":"req_3"}}`)
			return
		}
		saleCreated(w, "sal-1")
	})
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, ""); code != 422 {
		t.Fatal(code)
	}
	if code, _ := e.post(t, "/webhooks/orders", orderJSON, ""); code != 200 {
		t.Fatal(code)
	}
	calls := e.callsTo("POST", "/v1/sales")
	if len(calls) != 2 || calls[0].Key == calls[1].Key {
		t.Fatalf("Medivy replays a stored 4xx for the same key, so the retry needs a new one: %+v", calls)
	}
}

func TestRefund(t *testing.T) {
	e := newEnv(t, func(w http.ResponseWriter, r *http.Request, n int) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/sales":
			saleCreated(w, "sal-1")
		case r.Method == "GET" && r.URL.Path == "/v1/sales/sal-1":
			fmt.Fprint(w, `{"data":{"id":"sal-1","items":[{"id":"itm-1","variantId":"prv-para","qty":2}]}}`)
		case r.Method == "POST" && r.URL.Path == "/v1/sales/sal-1/refunds":
			w.WriteHeader(201)
			fmt.Fprint(w, `{"data":{"sale":{"id":"sal-1"},"refundAmount":5000,"creditNote":null,"taxInvoiceWarning":null}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	refund := `{"refundId":"RF-9","orderId":"SHOP-1","reason":"damaged","lines":[{"sku":"PARA","qty":1}]}`

	// before the order is recorded: 409 so the shop retries later
	if code, _ := e.post(t, "/webhooks/refunds", refund, ""); code != 409 {
		t.Fatalf("unrecorded order: %d", code)
	}
	e.post(t, "/webhooks/orders", orderJSON, "")
	code, out := e.post(t, "/webhooks/refunds", refund, "")
	if code != 200 || out["refundAmount"] != 5000.0 {
		t.Fatalf("%d %v", code, out)
	}
	rc := e.callsTo("POST", "/v1/sales/sal-1/refunds")[0]
	line := rc.Body["lines"].([]any)[0].(map[string]any)
	if rc.Key != "refund-RF-9" || line["lineId"] != "itm-1" || line["qty"] != 1.0 || rc.Body["refundTo"] != "payment_channel" || rc.Body["paymentChannelId"] != "pch-1" {
		t.Fatalf("refund call %+v", rc)
	}
}
