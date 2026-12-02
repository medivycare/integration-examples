// Package config reads the environment shared by both commands.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	MedivyURL, MedivyKey, OutletID, PaymentChannelID string
	StockPolicy                                      string // allow_negative | reject
	WebhookSecret, ShopStockURL                      string
	DatabasePath, Port                               string
}

// Load reads the environment. The server needs every Medivy variable and the
// webhook secret; the sync job only the Medivy ones (needSecret false).
func Load(needSecret bool) (Config, error) {
	c := Config{
		MedivyURL:        strings.TrimRight(os.Getenv("MEDIVY_API_URL"), "/"),
		MedivyKey:        os.Getenv("MEDIVY_API_KEY"),
		OutletID:         os.Getenv("MEDIVY_OUTLET_ID"),
		PaymentChannelID: os.Getenv("MEDIVY_PAYMENT_CHANNEL_ID"),
		StockPolicy:      get("STOCK_POLICY", "allow_negative"),
		WebhookSecret:    os.Getenv("SHOP_WEBHOOK_SECRET"),
		ShopStockURL:     os.Getenv("SHOP_STOCK_URL"),
		DatabasePath:     get("DATABASE_PATH", "store-sync.db"),
		Port:             get("PORT", "8080"),
	}
	var missing []string
	for name, v := range map[string]string{"MEDIVY_API_URL": c.MedivyURL, "MEDIVY_API_KEY": c.MedivyKey, "MEDIVY_OUTLET_ID": c.OutletID} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if needSecret {
		for name, v := range map[string]string{"MEDIVY_PAYMENT_CHANNEL_ID": c.PaymentChannelID, "SHOP_WEBHOOK_SECRET": c.WebhookSecret} {
			if v == "" {
				missing = append(missing, name)
			}
		}
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("missing environment: %s", strings.Join(missing, ", "))
	}
	if c.StockPolicy != "allow_negative" && c.StockPolicy != "reject" {
		return c, fmt.Errorf("STOCK_POLICY must be allow_negative or reject")
	}
	return c, nil
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
