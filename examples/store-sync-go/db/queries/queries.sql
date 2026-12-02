-- name: UpsertVariant :exec
INSERT INTO variant_map (sku, variant_id, name, sell_price, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (sku) DO UPDATE SET
  variant_id = excluded.variant_id,
  name       = excluded.name,
  sell_price = excluded.sell_price,
  updated_at = excluded.updated_at;

-- name: GetVariantBySKU :one
SELECT * FROM variant_map WHERE sku = ?;

-- name: DeleteVariant :exec
DELETE FROM variant_map WHERE variant_id = ?;

-- name: GetOrder :one
SELECT * FROM orders WHERE shop_order_id = ?;

-- name: CreateOrder :one
INSERT INTO orders (shop_order_id, status, idempotency_key, created_at)
VALUES (?, 'pending', ?, ?)
ON CONFLICT (shop_order_id) DO NOTHING
RETURNING *;

-- name: RotateOrderKey :exec
UPDATE orders SET status = 'pending', idempotency_key = ?, last_error = NULL
WHERE shop_order_id = ?;

-- name: MarkOrderRecorded :exec
UPDATE orders SET status = 'recorded', medivy_sale_id = ?, last_error = NULL
WHERE shop_order_id = ?;

-- name: MarkOrderFailed :exec
UPDATE orders SET status = 'failed', last_error = ?
WHERE shop_order_id = ?;

-- name: SetOrderError :exec
UPDATE orders SET last_error = ? WHERE shop_order_id = ?;

-- name: GetCursor :one
SELECT cursor FROM sync_state WHERE name = ?;

-- name: SetCursor :exec
INSERT INTO sync_state (name, cursor) VALUES (?, ?)
ON CONFLICT (name) DO UPDATE SET cursor = excluded.cursor;
