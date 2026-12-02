// Package server is the shop-facing HTTP side: signed webhooks in, Medivy sales out.
package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/medivycare/integration-examples/examples/store-sync-go/internal/orders"
)

const SignatureHeader = "X-Shop-Signature" // "sha256=" + hex(HMAC-SHA256(secret, raw body))

type Server struct {
	Secret string
	Orders *orders.Processor
	Log    *slog.Logger
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Post("/webhooks/orders", s.handleOrder)
	r.Post("/webhooks/refunds", s.handleRefund)
	return r
}

// Sign computes the signature header value for a raw body (used by tests and the README's curl).
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// readSigned reads the raw body and checks its HMAC. The signature covers the
// exact bytes, so verify before parsing. Constant-time compare.
func (s *Server) readSigned(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		write(w, http.StatusRequestEntityTooLarge, errBody("payload_too_large", "body too large", ""))
		return nil, false
	}
	want := Sign(s.Secret, body)
	if !hmac.Equal([]byte(want), []byte(r.Header.Get(SignatureHeader))) {
		write(w, http.StatusUnauthorized, errBody("invalid_signature", "bad or missing "+SignatureHeader, ""))
		return nil, false
	}
	return body, true
}

func (s *Server) handleOrder(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readSigned(w, r)
	if !ok {
		return
	}
	var o orders.Order
	if err := json.Unmarshal(body, &o); err != nil {
		write(w, http.StatusBadRequest, errBody("invalid_json", err.Error(), ""))
		return
	}
	if !strings.EqualFold(o.Status, "paid") {
		// Nothing to book yet. 202 tells the shop we got it and need no retry.
		write(w, http.StatusAccepted, map[string]any{"status": "ignored", "orderId": o.OrderID})
		return
	}
	res, err := s.Orders.Process(r.Context(), o)
	if err != nil {
		s.fail(w, "order", o.OrderID, err)
		return
	}
	// 2xx only now: the order row is marked recorded.
	write(w, http.StatusOK, map[string]any{"status": "recorded", "orderId": o.OrderID, "saleId": res.SaleID, "duplicate": res.Duplicate})
}

func (s *Server) handleRefund(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readSigned(w, r)
	if !ok {
		return
	}
	var rf orders.Refund
	if err := json.Unmarshal(body, &rf); err != nil {
		write(w, http.StatusBadRequest, errBody("invalid_json", err.Error(), ""))
		return
	}
	res, err := s.Orders.Refund(r.Context(), rf)
	if err != nil {
		s.fail(w, "refund", rf.RefundID, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"status": "refunded", "refundId": rf.RefundID, "saleId": res.SaleID, "refundAmount": res.RefundAmount})
}

// fail answers with the Failure's status (4xx = shop must not retry, 5xx = it should)
// and logs Medivy's requestId so the failure can be traced on their side.
func (s *Server) fail(w http.ResponseWriter, kind, id string, err error) {
	var f *orders.Failure
	if !errors.As(err, &f) {
		f = &orders.Failure{Status: http.StatusInternalServerError, Code: "internal_error", Message: "internal error"}
	}
	s.Log.Error("webhook failed", "kind", kind, "id", id, "status", f.Status, "code", f.Code, "message", f.Message, "medivyRequestId", f.RequestID)
	write(w, f.Status, errBody(f.Code, f.Message, f.RequestID))
}

// errBody mirrors Medivy's error shape so the shop sees one format.
func errBody(code, msg, requestID string) map[string]any {
	e := map[string]any{"code": code, "message": msg}
	if requestID != "" {
		e["requestId"] = requestID
	}
	return map[string]any{"error": e}
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "30")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
