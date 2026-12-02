-- Desired schema (source of truth). Atlas diffs this against db/migrations to
-- generate migration files; sqlc reads it to type the queries in db/queries.

-- SKU -> Medivy variant, refreshed by `cmd/sync` from GET /v1/products.
CREATE TABLE variant_map (
  sku        TEXT PRIMARY KEY,
  variant_id TEXT NOT NULL,
  name       TEXT NOT NULL,
  -- baseSellPrice in IDR: the price POST /v1/sales checks every line against.
  -- NULL = the product has no sell price and cannot be sold (price_not_set).
  sell_price REAL,
  -- ISO 8601 instant with offset.
  updated_at TEXT NOT NULL
);

-- One row per shop order. The idempotency key lives here so a retry (or a
-- restart after a crash) re-sends the very same key.
CREATE TABLE orders (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  shop_order_id   TEXT NOT NULL UNIQUE,
  medivy_sale_id  TEXT,
  -- pending: key stored, not recorded yet (retryable) | recorded | failed: Medivy refused it with a 4xx
  status          TEXT NOT NULL CHECK (status IN ('pending', 'recorded', 'failed')),
  idempotency_key TEXT NOT NULL,
  last_error      TEXT,
  created_at      TEXT NOT NULL
);

-- Named cursors, e.g. the stock-movements `since` instant.
CREATE TABLE sync_state (
  name   TEXT PRIMARY KEY,
  cursor TEXT NOT NULL
);
