package stocksync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// StockUpdate is the new on-hand quantity of one SKU, in Medivy base units.
type StockUpdate struct {
	SKU string  `json:"sku"`
	Qty float64 `json:"qty"`
}

// ShopClient is where stock goes. Replace it with your shop platform's API.
type ShopClient interface {
	PushStock(ctx context.Context, updates []StockUpdate) error
}

// StdoutShop prints the updates as JSON lines: the default, handy for trying the job.
type StdoutShop struct{ W io.Writer }

func (s StdoutShop) PushStock(_ context.Context, updates []StockUpdate) error {
	enc := json.NewEncoder(s.W)
	for _, u := range updates {
		if err := enc.Encode(u); err != nil {
			return err
		}
	}
	return nil
}

// HTTPShop POSTs {"updates":[{"sku","qty"}]} to URL. Any non-2xx is an error, so
// the sync cursor does not advance and the same changes are pushed again next run.
type HTTPShop struct {
	URL    string
	Client *http.Client
}

func (s HTTPShop) PushStock(ctx context.Context, updates []StockUpdate) error {
	body, _ := json.Marshal(map[string]any{"updates": updates})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := s.Client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("shop answered %d", resp.StatusCode)
	}
	return nil
}
