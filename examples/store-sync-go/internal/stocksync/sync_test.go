package stocksync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/medivy"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/store"
	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/testdb"
)

type recShop struct {
	pushes [][]StockUpdate
	err    error
}

func (s *recShop) PushStock(_ context.Context, u []StockUpdate) error {
	if s.err != nil {
		return s.err
	}
	s.pushes = append(s.pushes, u)
	return nil
}

type harness struct {
	s       *Syncer
	shop    *recShop
	q       *store.Queries
	now     time.Time
	mu      sync.Mutex
	queries []string // "path?rawQuery" of every Medivy GET
	posts   []map[string]any
	keys    []string
}

// Fake Medivy: two pages of products, stock levels for three variants, and one
// movement (variant v2) at 11:58.
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{shop: &recShop{}, now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.queries = append(h.queries, r.URL.Path+"?"+r.URL.RawQuery)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v1/products":
			if q.Get("cursor") == "" {
				fmt.Fprint(w, `{"data":[{"id":"p1","name":"Para","isActive":true,"variants":[{"id":"v1","sku":"PARA","name":null,"isActive":true,"baseSellPrice":5000}]}],"nextCursor":"page2"}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"p2","name":"Gauze","isActive":true,"variants":[{"id":"v2","sku":"GAUZE","name":"Gauze 10cm","isActive":true,"baseSellPrice":null},{"id":"v3","sku":null,"name":null,"isActive":true,"baseSellPrice":1}]},{"id":"p3","name":"Old","isActive":false,"variants":[{"id":"v9","sku":"OLD","name":null,"isActive":false,"baseSellPrice":1}]}],"nextCursor":null}`)
			}
		case "/v1/stock-levels":
			fmt.Fprint(w, `{"data":[{"outletId":"otl-1","variantId":"v1","sku":"PARA","qtyOnHand":40},{"outletId":"otl-1","variantId":"v2","sku":"GAUZE","qtyOnHand":7.5},{"outletId":"otl-1","variantId":"v3","sku":null,"qtyOnHand":1}],"nextCursor":null}`)
		case "/v1/stock-movements":
			fmt.Fprint(w, `{"data":[{"id":"m1","variantId":"v2","sku":"GAUZE","outletId":"otl-1","qty":-1,"occurredAt":"2026-12-01T11:58:00.000+07:00"}],"nextCursor":null}`)
		case "/v1/stock-adjustments":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			h.posts = append(h.posts, b)
			h.keys = append(h.keys, r.Header.Get("Idempotency-Key"))
			w.WriteHeader(201)
			fmt.Fprint(w, `{"data":[{"id":"m2","variantId":"v1","outletId":"otl-1"}]}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	t.Cleanup(fake.Close)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h.q = store.New(testdb.Open(t))
	h.s = &Syncer{Medivy: medivy.New(fake.URL, "mdv_test", log), Q: h.q, Shop: h.shop, OutletID: "otl-1", Log: log, Now: func() time.Time { return h.now }}
	return h
}

func TestCatalogPagesAndStoresVariantMap(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.s.SyncCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := h.q.GetVariantBySKU(ctx, "PARA")
	if err != nil || v.VariantID != "v1" || v.SellPrice.Float64 != 5000 || v.Name != "Para" {
		t.Fatalf("%+v %v", v, err)
	}
	g, _ := h.q.GetVariantBySKU(ctx, "GAUZE")
	if g.Name != "Gauze 10cm" || g.SellPrice.Valid {
		t.Fatalf("%+v", g)
	}
	if _, err := h.q.GetVariantBySKU(ctx, "OLD"); err == nil {
		t.Fatal("inactive variant must not be mapped")
	}
	if c, _ := h.q.GetCursor(ctx, productsCursor); c != "2026-12-01" { // 12:00 WIB = 05:00 UTC: the cursor is a UTC day
		t.Fatalf("cursor %q", c)
	}
	// second run is incremental: updatedFrom = the stored UTC day, and it follows the cursor again
	h.queries = nil
	if err := h.s.SyncCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	if h.queries[0] != "/v1/products?limit=100&updatedFrom=2026-12-01" || h.queries[1] != "/v1/products?cursor=page2&limit=100&updatedFrom=2026-12-01" {
		t.Fatalf("%q", h.queries)
	}
}

func TestStockSyncIsIncrementalAndAdvancesCursor(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// first run: no cursor -> every SKU, cursor set to the run's start with its offset
	if err := h.s.SyncStock(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(h.shop.pushes) != 1 || len(h.shop.pushes[0]) != 2 { // v3 has no SKU
		t.Fatalf("%+v", h.shop.pushes)
	}
	if c, _ := h.q.GetCursor(ctx, movementsCursor); c != "2026-12-01T12:00:00.000+07:00" {
		t.Fatalf("cursor %q", c)
	}

	// second run: movements since cursor - lookback; only v2 changed
	h.now = h.now.Add(5 * time.Minute)
	h.queries = nil
	if err := h.s.SyncStock(ctx, false); err != nil {
		t.Fatal(err)
	}
	if h.queries[0] != "/v1/stock-movements?limit=100&outletId=otl-1&since=2026-12-01T11%3A50%3A00.000%2B07%3A00" {
		t.Fatalf("%q", h.queries[0])
	}
	if got := h.shop.pushes[1]; len(got) != 1 || got[0] != (StockUpdate{SKU: "GAUZE", Qty: 7.5}) {
		t.Fatalf("%+v", got)
	}
	if c, _ := h.q.GetCursor(ctx, movementsCursor); c != "2026-12-01T12:05:00.000+07:00" {
		t.Fatalf("cursor did not advance: %q", c)
	}
}

func TestCursorStaysWhenShopPushFails(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.s.SyncStock(ctx, false); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Hour)
	h.shop.err = errors.New("shop down")
	if err := h.s.SyncStock(ctx, false); err == nil {
		t.Fatal("expected the push error")
	}
	if c, _ := h.q.GetCursor(ctx, movementsCursor); c != "2026-12-01T12:00:00.000+07:00" {
		t.Fatalf("cursor moved despite failed push: %q", c)
	}
}

func TestAdjustSendsSignedBaseQtyAndKey(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_ = h.s.SyncCatalog(ctx)

	key, _, err := h.s.Adjust(ctx, "PARA", -3, "damaged", "dropped box", "")
	if err != nil || key == "" {
		t.Fatal(key, err)
	}
	line := h.posts[0]["lines"].([]any)[0].(map[string]any)
	if h.posts[0]["outletId"] != "otl-1" || line["variantId"] != "v1" || line["qty"] != -3.0 || line["type"] != "damaged" {
		t.Fatalf("%v", h.posts[0])
	}
	// re-running with the printed key re-sends it
	if _, _, err := h.s.Adjust(ctx, "PARA", -3, "damaged", "dropped box", key); err != nil || h.keys[1] != key {
		t.Fatal(h.keys, err)
	}
}
