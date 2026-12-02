package medivy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(url string) (*Client, *[]time.Duration) {
	c := New(url, "mdv_test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.MaxAttempts = 4
	var slept []time.Duration
	c.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	return c, &slept
}

const errBody = `{"error":{"code":%q,"message":"m","requestId":"req_123"}}`

func TestRetriesServerErrorsWithSameKeyAndHonorsRetryAfter(t *testing.T) {
	var keys []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		keys, bodies = append(keys, r.Header.Get("Idempotency-Key")), append(bodies, string(b))
		switch len(keys) {
		case 1:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			fmt.Fprintf(w, errBody, "rate_limited")
		case 2:
			w.WriteHeader(503)
			fmt.Fprintf(w, errBody, "service_unavailable")
		default:
			w.WriteHeader(201)
			fmt.Fprint(w, `{"data":{"id":"sale-1"}}`)
		}
	}))
	defer srv.Close()
	c, slept := testClient(srv.URL)

	sale, err := c.CreateSale(context.Background(), "key-1", SaleRequest{OutletID: "o", ExternalID: "X"})
	if err != nil || sale.ID != "sale-1" {
		t.Fatalf("sale %v err %v", sale, err)
	}
	if len(keys) != 3 || keys[0] != "key-1" || keys[1] != "key-1" || keys[2] != "key-1" {
		t.Fatalf("keys %v", keys)
	}
	if bodies[0] != bodies[2] {
		t.Fatalf("body changed between attempts")
	}
	if (*slept)[0] != 7*time.Second {
		t.Fatalf("Retry-After not honored: %v", *slept)
	}
}

func TestDoesNotRetryOther4xxAndKeepsRequestID(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(422)
		fmt.Fprintf(w, `{"error":{"code":"price_mismatch","message":"m","requestId":"req_9","details":{"line":0,"unitPrice":5000}}}`)
	}))
	defer srv.Close()
	c, _ := testClient(srv.URL)

	_, err := c.CreateSale(context.Background(), "k", SaleRequest{})
	apiErr, ok := AsAPIError(err)
	if !ok || apiErr.Code != "price_mismatch" || apiErr.RequestID != "req_9" || calls != 1 {
		t.Fatalf("err %v calls %d", err, calls)
	}
	if string(apiErr.Details) != `{"line":0,"unitPrice":5000}` {
		t.Fatalf("details %s", apiErr.Details)
	}
}

func TestRetriesNetworkErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 { // drop the connection without answering
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		fmt.Fprint(w, `{"data":[],"nextCursor":null}`)
	}))
	defer srv.Close()
	c, _ := testClient(srv.URL)
	if _, err := c.ListProducts(context.Background(), "", ""); err != nil || calls != 2 {
		t.Fatalf("err %v calls %d", err, calls)
	}
}

func TestPaginateFollowsNextCursor(t *testing.T) {
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := r.URL.Query().Get("cursor")
		cursors = append(cursors, cur)
		switch cur {
		case "":
			fmt.Fprint(w, `{"data":[{"id":"p1","name":"A","isActive":true,"variants":[]}],"nextCursor":"c2"}`)
		case "c2":
			fmt.Fprint(w, `{"data":[{"id":"p2","name":"B","isActive":true,"variants":[]}],"nextCursor":null}`)
		}
	}))
	defer srv.Close()
	c, _ := testClient(srv.URL)

	var ids []string
	err := Paginate(context.Background(), func(ctx context.Context, cur string) (*Page[Product], error) {
		return c.ListProducts(ctx, cur, "")
	}, func(p Product) error { ids = append(ids, p.ID); return nil })
	if err != nil || fmt.Sprint(ids) != "[p1 p2]" || fmt.Sprint(cursors) != "[ c2]" {
		t.Fatalf("ids %v cursors %q err %v", ids, cursors, err)
	}
}
