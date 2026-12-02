// Package medivy is a small hand-written client for the ~8 Medivy public API v1
// endpoints this example uses (see types.go). It owns the cross-cutting rules:
// Bearer auth, the Idempotency-Key header, the typed error body, and the retry
// policy. Everything above it (orders, stocksync) only sees typed calls.
package medivy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Client talks to one Medivy environment with one API key.
type Client struct {
	BaseURL     string // e.g. https://api.medivy.id (no trailing /v1)
	APIKey      string
	HTTP        *http.Client
	Log         *slog.Logger
	MaxAttempts int                                        // total tries per call, default 5
	BaseDelay   time.Duration                              // first backoff step, default 500ms
	Sleep       func(context.Context, time.Duration) error // replaceable in tests
}

// New returns a client with sane defaults.
func New(baseURL, apiKey string, log *slog.Logger) *Client {
	return &Client{
		BaseURL: baseURL, APIKey: apiKey, Log: log,
		HTTP:        &http.Client{Timeout: 30 * time.Second},
		MaxAttempts: 5, BaseDelay: 500 * time.Millisecond, Sleep: sleep,
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// APIError is Medivy's error body: { error: { code, message, requestId, details? } }.
// Switch on Code (stable), never on Message (for people, may change).
type APIError struct {
	Status    int
	Code      string
	Message   string
	RequestID string // quote this to Medivy support
	Details   json.RawMessage
}

func (e *APIError) Error() string {
	return fmt.Sprintf("medivy %d %s: %s (requestId %s)", e.Status, e.Code, e.Message, e.RequestID)
}

// AsAPIError reports whether err is (or wraps) a Medivy error response.
func AsAPIError(err error) (*APIError, bool) {
	var e *APIError
	return e, errors.As(err, &e)
}

// retryable is the whole retry policy: 429, 5xx and a still-running first
// attempt (409 idempotency_in_progress). Every other 4xx is final: sending it
// again cannot change the answer.
func (e *APIError) retryable() bool {
	return e.Status == 429 || e.Status >= 500 || e.Code == "idempotency_in_progress"
}

// do sends one logical request, retrying per the policy above. The body is
// marshalled once and the Idempotency-Key (writes only) is the caller's, so
// every attempt is byte-for-byte the same request: Medivy replays the first
// answer instead of running a write twice.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, idemKey string, in, out any) error {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return err
		}
	}
	u := c.BaseURL + "/v1" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}

	var lastErr error
	for attempt := 1; attempt <= c.MaxAttempts; attempt++ {
		retryAfter, err := c.once(ctx, method, u, idemKey, payload, out)
		if err == nil {
			return nil
		}
		lastErr = err
		if apiErr, ok := AsAPIError(err); ok {
			// Surface Medivy's requestId in our logs for every failed call.
			c.Log.Warn("medivy error", "method", method, "path", path, "attempt", attempt,
				"status", apiErr.Status, "code", apiErr.Code, "requestId", apiErr.RequestID)
			if !apiErr.retryable() {
				return err
			}
		} else if ctx.Err() != nil {
			return err
		} else {
			c.Log.Warn("medivy network error", "method", method, "path", path, "attempt", attempt, "err", err)
		}
		if attempt == c.MaxAttempts {
			break
		}
		delay := retryAfter // honor Retry-After when the server sent one
		if delay == 0 {
			delay = c.backoff(attempt)
		}
		if err := c.Sleep(ctx, delay); err != nil {
			return err
		}
	}
	return lastErr
}

// backoff is exponential with jitter: ~0.5s, 1s, 2s, ... capped at 30s.
func (c *Client) backoff(attempt int) time.Duration {
	d := float64(c.BaseDelay) * math.Pow(2, float64(attempt-1))
	d = math.Min(d, float64(30*time.Second))
	return time.Duration(d/2 + rand.Float64()*d/2)
}

func (c *Client) once(ctx context.Context, method, u, idemKey string, payload []byte, out any) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode/100 == 2 {
		if out == nil {
			return 0, nil
		}
		return 0, json.Unmarshal(body, out) // unknown fields are ignored: v1 only adds
	}

	apiErr := &APIError{Status: resp.StatusCode, RequestID: resp.Header.Get("X-Request-Id")}
	var env struct {
		Error struct {
			Code      string          `json:"code"`
			Message   string          `json:"message"`
			RequestID string          `json:"requestId"`
			Details   json.RawMessage `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && env.Error.Code != "" {
		apiErr.Code, apiErr.Message, apiErr.Details = env.Error.Code, env.Error.Message, env.Error.Details
		if env.Error.RequestID != "" {
			apiErr.RequestID = env.Error.RequestID
		}
	} else {
		apiErr.Code, apiErr.Message = "unparseable_error", http.StatusText(resp.StatusCode)
	}
	var wait time.Duration
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
		wait = time.Duration(s) * time.Second
	}
	return wait, apiErr
}

// Page is the list envelope: { data: [...], nextCursor: "..." | null }.
type Page[T any] struct {
	Data       []T     `json:"data"`
	NextCursor *string `json:"nextCursor"`
}

// Paginate walks every page, passing each item to each. Cursors are opaque,
// signed and bound to the filters and limit they were issued for, so the fetch
// function must keep both unchanged between pages.
func Paginate[T any](ctx context.Context, fetch func(ctx context.Context, cursor string) (*Page[T], error), each func(T) error) error {
	cursor := ""
	for {
		page, err := fetch(ctx, cursor)
		if err != nil {
			return err
		}
		for _, item := range page.Data {
			if err := each(item); err != nil {
				return err
			}
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			return nil
		}
		cursor = *page.NextCursor
	}
}
