# Online store stock and order sync (Go)

An online shop and Medivy kept in step:

- **Orders in.** The shop POSTs a signed webhook for every paid order; the server records it as a Medivy **sale** (`POST /v1/sales`). Refunds go the same way (`POST /v1/sales/{id}/refunds`).
- **Stock out.** A job (`cmd/sync`) mirrors the catalog and on-hand stock from Medivy to the shop, incrementally, and has a CLI path for manual corrections (`POST /v1/stock-adjustments`).

Stack: Go, [chi](https://github.com/go-chi/chi), [sqlc](https://sqlc.dev) for queries, [Atlas](https://atlasgo.io) for migrations, SQLite through the pure-Go `modernc.org/sqlite` (no database server, no cgo).

It is a teaching example, small on purpose. Read it in this order: `internal/medivy/client.go` (idempotency, retries, errors), `internal/orders/orders.go` (the sale flow and pricing rule), `internal/orders/errors.go` (error code → HTTP status), `internal/stocksync/sync.go` (cursors).

## What it demonstrates

| Medivy rule | Where |
|---|---|
| **Idempotency-Key**: generated once per order, **stored in the `orders` row before the first call**, re-sent on every retry and every webhook redelivery | `orders.Process`, `claim` |
| **`externalId`** = the shop order id: Medivy rejects a second sale with it (`409 duplicate_external_id`, `details.saleId`). We treat that as **success** and record the existing sale id | `orders.Process` |
| **Retry policy**: 429 (honoring `Retry-After`), 5xx and network errors, exponential backoff with jitter, **same key and same bytes**. Never other 4xx. `409 idempotency_in_progress` is retried too. | `medivy.Client.do` |
| **Spent keys**: Medivy stores 2xx *and 4xx* answers for 24 h per key. After a 4xx the row is marked `failed`; when the shop redelivers, a **new** key is generated | `orders.claim` |
| **`requestId`** from every error body is logged and kept in `orders.last_error` and the webhook answer | `medivy.Client.do`, `server.fail` |
| **Typed errors by `code`**, each decided as 4xx (shop must not retry) or 5xx (retry) | table below |
| **Pricing rule** (`price_mismatch`) | below |
| **Cursor paging** (`limit=100`, follow `nextCursor`, filters unchanged between pages) | `medivy.Paginate` |
| **Timestamps with offset**: `placedAt` is parsed as RFC 3339 and sent as `occurredAt` with its offset; the stock cursor is an instant with offset (`2026-12-01T12:00:00.000+07:00`), never a bare day | `buildSale`, `SyncStock` |
| **camelCase** on every request, response and query parameter; error `code`s stay snake_case | `internal/medivy/types.go` |

### Error handling

| Medivy answer | Webhook answers | Why |
|---|---|---|
| `422 price_mismatch` (`details.line`, `details.unitPrice`), `price_not_set`, `unknown_variant`, `payment_total_mismatch`, `discount_exceeds_amount`, `400 invalid_request`, refund `refund_qty_exceeds_remaining` / `sale_not_refundable` | **422**, shop must not retry | The data is wrong; resending it gets the same answer. A person fixes it (often by running `cmd/sync`) and replays the order from the shop; the row is `failed`, so the replay uses a fresh key. |
| `422 insufficient_stock` (only with `STOCK_POLICY=reject`) | **503**, shop retries | Stock may be received before the next attempt. |
| `403 outlet_not_allowed`, `insufficient_scope`, `forbidden`, `401 invalid_api_key`, `idempotency_key_reused`, any other 4xx | **502**, shop retries | The order is fine; *our* configuration is wrong. It goes through once an operator fixes the key, scopes or outlet. |
| 429 / 5xx / network error after the client's own retries | **503** + `Retry-After`, shop retries | The row stays `pending` with its key; the next delivery re-sends the same key. |
| bad signature | 401 | |
| `status` other than `paid` | 202 `ignored` | nothing to book yet |

The webhook answers 2xx **only after** the order row is `recorded` in the local database, so a crash anywhere before that makes the shop retry (safely, because of the key and the `externalId`).

### Pricing rule

Medivy prices each sale line from its own catalog (outlet > sales channel > unit > base price) and requires `lines[].unitPrice` to **equal** it (`422 price_mismatch`). The shop's prices may differ (sale prices, coupons), so:

- `unitPrice` is always the **catalog price** from `variant_map.sell_price` (kept fresh by `cmd/sync`; it is the variant's `baseSellPrice`).
- If the customer paid **less** than the catalog price, the difference goes in the line's **`discountAmount`** (rupiah for the whole line: `(catalog - paid) × qty`). The sale total then equals what the shop charged, so `payments` still add up (`payment_total_mismatch` otherwise).
- If the customer paid **more** than the catalog price, that cannot be expressed (there is no surcharge) and booking it at catalog price would leave the payments not matching. The order is refused locally with `422 shop_price_above_catalog`; fix the price in one of the two systems.
- Not handled: outlet or channel-specific prices and unit prices (`GET /v1/prices`), so a SKU priced that way will get `price_mismatch`; and a stale `variant_map` between two sync runs (same error; run the sync more often).

One more consequence of idempotency: the same key with a *different* body is `422 idempotency_key_reused`. Within one webhook call every attempt sends identical bytes. If the catalog changes between two *deliveries* of a still-pending order, Medivy answers `idempotency_key_reused`; the row is marked `failed`, answered 502, and the next delivery uses a new key. `externalId` guarantees the sale still cannot be recorded twice.

## API keys and scopes

Create a dedicated **API user** (Settings → API keys → *Create API user*), give that user only the permissions the integration needs (cashier and stock permissions for the outlet), then *Generate key* for it and tick the scopes below. Expiry is required (1–365 days). The full key is shown once. Use a **dev or staging** environment to try this example, and keep the key in `.env` (git-ignored), never in code.

| Scope | Used for |
|---|---|
| `catalog:read` | `GET /v1/products`: SKU → variant and sell price |
| `stock:read` | `GET /v1/stock-levels`, `GET /v1/stock-movements` |
| `stock:write` | `POST /v1/stock-adjustments` (`sync adjust` only) |
| `sales:write` | `POST /v1/sales`, `POST /v1/sales/{id}/refunds` |
| `sales:read` | `GET /v1/sales/{id}`, **only for refunds**: a refund refers to the sale's own line ids. Leave it off if you do not forward refunds. |
| `org:read` | one-off discovery of the payment channel id (below). Not needed at runtime. |

Optionally restrict the key to the one outlet. A scope is a ceiling, never a grant: the API user's permissions and outlets apply as well.

## Run it

Needs `go`, `make` and `curl`. sqlc and Atlas are pinned in the `Makefile` and fetched on demand.

```sh
cp .env.example .env        # fill in MEDIVY_* and SHOP_WEBHOOK_SECRET
set -a; . ./.env; set +a    # the programs read the environment, not the file

# find the ids for .env (needs org:read)
curl -s -H "Authorization: Bearer $MEDIVY_API_KEY" "$MEDIVY_API_URL/v1/outlets"
curl -s -H "Authorization: Bearer $MEDIVY_API_KEY" "$MEDIVY_API_URL/v1/payment-channels?isInbound=true&outletId=$MEDIVY_OUTLET_ID"

make migrate                # Atlas applies db/migrations to $DATABASE_PATH
go run ./cmd/sync --full    # fill variant_map, push all stock (stdout by default)
go run ./cmd/server         # webhooks on :$PORT
```

Sync options: `go run ./cmd/sync` (once, incremental), `--every 5m` (loop), `--full` (ignore the stock cursor and push everything, e.g. to reconcile). Set `SHOP_STOCK_URL` to POST `{"updates":[{"sku","qty"}]}` to your shop instead of printing; replace `stocksync.ShopClient` with your platform's API.

Manual stock correction (one outlet, signed **base-unit** quantity: negative is stock out):

```sh
go run ./cmd/sync adjust --sku PARA-500 --qty -3 --type damaged --notes "dropped box"
# on failure it prints the Idempotency-Key; re-run with --key <it> to retry without double-posting
```

### Try the order webhook

```sh
BODY='{"orderId":"SHOP-1001","status":"paid","placedAt":"2026-12-01T10:15:00+07:00",
 "lines":[{"sku":"PARA-500","qty":2,"unitPrice":5000}],
 "payments":[{"method":"qris","amount":10000,"reference":"QR-7781"}]}'
SIG=$(printf %s "$BODY" | openssl dgst -sha256 -hmac "$SHOP_WEBHOOK_SECRET" | awk '{print "sha256="$2}')
curl -i -X POST localhost:8080/webhooks/orders -H "X-Shop-Signature: $SIG" -d "$BODY"
# 200 {"status":"recorded","orderId":"SHOP-1001","saleId":"...","duplicate":false}; run it again: duplicate:true, no second sale
```

Webhook shapes (JSON, camelCase):

- `POST /webhooks/orders`: `{ orderId, status ("paid"), placedAt (RFC 3339 with offset), lines: [{ sku, qty, unitPrice }], payments: [{ method, amount, reference }] }`
- `POST /webhooks/refunds`: `{ refundId, orderId, reason, lines: [{ sku, qty }] }`; refunds go back to the payment channel. `refundId` makes it idempotent (key `refund-<refundId>`). Answers 409 `order_not_recorded` until the order itself is recorded.
- Signature: header `X-Shop-Signature: sha256=<hex HMAC-SHA256 of the raw body>` with `SHOP_WEBHOOK_SECRET`.

## How the pieces map to API calls

| Piece | Medivy calls |
|---|---|
| `cmd/server` order webhook | `POST /v1/sales` |
| `cmd/server` refund webhook | `GET /v1/sales/{id}`, `POST /v1/sales/{id}/refunds` |
| `cmd/sync` catalog | `GET /v1/products?updatedFrom=<UTC day>` (cursor-paged; `updatedFrom` is a UTC calendar day, so the cursor's day is re-read, which upserts make harmless) |
| `cmd/sync` stock | `GET /v1/stock-movements?outletId&since=<instant>` to find changed variants, then `GET /v1/stock-levels?outletId` (paged) for their `qtyOnHand` |
| `sync adjust` | `POST /v1/stock-adjustments` |

Stock cursor: `sync_state.stock_movements_since` is the instant the **last successful run started**. It is written only after the shop accepted the push, and each run reads from `cursor - 10 min` because a movement is dated by its `occurredAt`, which can be earlier than when it was written. Pushes are on-hand snapshots, so re-reading is harmless. A movement backdated further than the overlap (sales may be backdated up to 7 days) is only caught by `--full`; schedule one now and then.

## Database, sqlc and Atlas

`db/schema.sql` is the source of truth: `variant_map`, `orders`, `sync_state`.

```sh
make migrate-diff name=add_x   # after editing db/schema.sql: Atlas writes db/migrations/<ts>_add_x.sql
make migrate                   # apply to $DATABASE_PATH
make sqlc                      # regenerate internal/store from db/queries (generated code is committed)
make migrate-check             # what CI runs: validate, no un-migrated schema change, apply to an empty DB, sqlc output unchanged
make test                      # vet, gofmt check, go test (no network: Medivy is faked with httptest)
```

## Why the client is hand-written

`internal/medivy` covers the eight endpoints used. The published contract (`../../openapi/public-v1.openapi.json`) is OpenAPI 3.1 with `anyOf: [T, null]` nullables, which Go generators handle only partly, and 58 paths of generated code would dwarf the 400 lines that matter here. I did not run a generator; the types are written from the contract (nullable fields are pointers, unknown fields are ignored as the versioning policy requires). The tests fake Medivy with the documented bodies, but nothing checks the hand-written types against the contract automatically, so if you grow this, generate the client.

## Intentionally left out

- A real shop integration: orders and stock are a generic JSON shape and a `ShopClient` interface.
- Webhook replay protection (a signed timestamp), a queue and a worker pool; one process, SQLite, one outlet.
- Payment method → channel mapping: every payment goes to `MEDIVY_PAYMENT_CHANNEL_ID`. A real shop maps `method` to channels.
- Cash change rules, customers (`contactId`), sales channels (`channelId`), units other than the base unit, bundles, shipping fees.
- Order cancellation (v1 has no sale void), partial-shipment handling, a local table of refunds (the 24 h idempotency window plus Medivy's remaining-quantity check guard against doubles).
- Outlet/channel-specific price lists, product writes, multi-outlet stock.
- Production ops: metrics, auth on `/healthz`, TLS (put it behind your proxy), key rotation.
