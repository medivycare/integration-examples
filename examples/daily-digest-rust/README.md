# Owner's daily digest (Rust)

A small, **read-only** command-line app that prints (and can post to Slack) a
digest of one day of a Medivy organization:

1. revenue and sales summary (`GET /v1/reports/revenue`, `/v1/reports/sales-summary`)
2. top sellers (`GET /v1/reports/product-performance`)
3. batches expiring within N days (`GET /v1/batches?expiringWithinDays=N`, cursor paged)
4. items below minimum stock (`GET /v1/stock-levels?belowMin=true`, cursor paged)
5. shifts open right now with cash movement totals (`GET /v1/pos-sessions`, then `GET /v1/pos-sessions/{id}`)
6. a gross margin line, **only if** the key has `cost:read`

It is an example, not a product: about 900 lines of Rust under `src/` (a third of it comments and unit tests), no database, one
blocking HTTP client. There is no Rust SDK, so `src/models.rs` holds small serde
structs for only the fields the digest reads (the contract is
[`openapi/public-v1.openapi.json`](../../openapi/public-v1.openapi.json)).

## What it demonstrates

| Rule of the API | Where |
|---|---|
| **A read-only key.** No `*:write` scope is ever needed, and the code only issues `GET`. | the whole app |
| **A missing scope is a 403 `insufficient_scope`.** The section is skipped with a note, the rest of the digest is still produced. Other errors (bad key, 5xx) still abort. | `digest.rs` `section()`, `client.rs` `is_access_denied()` |
| **Report window rules.** `from`/`to` are required, at most 92 days (inclusive), `to` not after today in the organization's timezone. | `window.rs` |
| **The report's `timezone`.** Day filters are whole *local* days; the reports answer with the zone they used and the digest prints it. `--timezone` forces one zone for the whole request. | `digest.rs`, `main.rs` |
| **Instants carry an offset.** Shift timestamps are parsed as instants with their own offset and printed as is; nothing cuts a timestamp to get a "day". Date-only fields (`expiryDate`) stay `YYYY-MM-DD`. | `models.rs`, `render.rs` |
| **`product-performance` is not a calendar window.** It takes `days` (1 to 31) and rolls back from now, so the digest labels it that way. | `digest.rs` |
| **Cursor paging.** `limit=100` and the previous `nextCursor` until it is `null`; the filters stay identical on every page because a cursor is bound to them. `GET /v1/pos-sessions` is not paged (no `limit`). | `client.rs` `get_all()` / `get_list()` |
| **Rate limits.** On 429 (and 503) it waits `Retry-After` seconds (capped at 60) and retries up to 3 times. Reports are limited to 10 per 60 s per key; the digest makes 3 report calls. | `client.rs` |
| **Error body** `{ "error": { "code", "message", "requestId" } }`. The code is switched on, the `requestId` is part of every error message and warning, so you can quote it to Medivy support. | `client.rs` |
| **Cost fields are absent, not zero.** Without `cost:read` (and the user's `cost.read`) `cogs`, `grossProfit`, `grossMarginPct`, `margin` are missing from the JSON. They are `Option` and the margin line is simply left out; `--format json` omits them too. | `models.rs`, `render.rs` |
| camelCase keys; **money** is a JSON number in IDR (printed `Rp 1.250.000`); **quantities** are base units. | `models.rs`, `render.rs` |

## Scopes and permissions (least privilege)

One key, read-only. A key's access on a request is the endpoint's **scope** ∩ the
key user's **dash permission** ∩ the user's outlets ∩ the key's outlet
restriction. A scope is a ceiling, never a grant: grant the scope on the key
**and** the permission to the key's user.

| Endpoint | Scope | Dash permission of the key's user |
|---|---|---|
| `GET /v1/reports/revenue`, `/v1/reports/sales-summary` | `reports:read` | `report.default` |
| `GET /v1/reports/product-performance` | `reports:read` | `product.read` |
| `GET /v1/batches` | `stock:read` | `stock.batch.read` |
| `GET /v1/stock-levels` | `stock:read` | `stock.level.read` |
| `GET /v1/pos-sessions`, `/{id}` | `pos:read` | `transaction.read` |
| (modifier) cost and margin fields | `cost:read` | `cost.read` |

Grant `reports:read`, `stock:read`, `pos:read`, and `cost:read` only if you want
the margin line. Without a permission the API answers 403 `forbidden`, without a
scope 403 `insufficient_scope`; the digest treats both (and `feature_disabled`)
as "this section is not available to this key".

## Mint a read-only test key

In the Medivy dashboard (as the organization owner, on a dev or staging
organization):

1. **Settings → API Keys → Create API User.** An API user is a machine identity
   that cannot sign in and starts with no permissions.
2. On the API user's member page, grant only the permissions in the table above
   (`report.default`, `product.read`, `stock.batch.read`, `stock.level.read`,
   `transaction.read`, and `cost.read` if wanted). Assign it the outlet(s) it
   should see.
3. **Generate a key** for that API user. Pick the shortest expiry that works
   (1 to 365 days) and, for a server with fixed egress IPs, an IP allowlist.
4. **Edit access** on the key: tick `reports:read`, `stock:read`, `pos:read`
   (and `cost:read` if wanted). Optionally restrict it to one outlet.
5. Copy the key now: it is shown once. Put it in `.env` (git-ignored), never in
   the repository.

To see the degradation, remove one scope (say `pos:read`) and run it again: the
"Open shifts" section turns into `unavailable: no access (insufficient_scope: ...)`.

## Run

```sh
cd examples/daily-digest-rust
cp .env.example .env        # fill in MEDIVY_API_URL and MEDIVY_API_KEY
set -a; source .env; set +a

cargo run --release                                  # today, organization's zone (default Asia/Jakarta)
cargo run --release -- --date 2026-12-01 --outlet <outletId>
cargo run --release -- --days 7                      # the last 7 days ending today
cargo run --release -- --format json                 # machine readable, cost fields omitted when absent
cargo run --release -- --slack-webhook "$SLACK_WEBHOOK_URL"
```

Options: `--outlet`, `--date YYYY-MM-DD` (last day), `--days 1-92`,
`--timezone <IANA>`, `--expiring-days` (default 30), `--top` (default 5),
`--slack-webhook`, `--format text|json`. Environment: `MEDIVY_API_URL`,
`MEDIVY_API_KEY`, optional `MEDIVY_OUTLET_ID`, `SLACK_WEBHOOK_URL`.

"Today" and the 92-day / not-in-the-future checks are done up front in
`--timezone` (default `Asia/Jakarta`, the organization default). If your
organization uses another zone, pass `--timezone`; the server stays the
authority and answers 400 `invalid_request` for a window it refuses.

### Sample output

Produced by running the binary against a local stub with made-up data (not a real
Medivy organization):

```text
Daily digest, 2026-12-03 (Asia/Makassar; all outlets)

Revenue
  revenue Rp 5.250.000, gross sales Rp 5.400.000, discounts Rp 150.000, refunds Rp 50.000
  gross profit Rp 1.650.000 (31.4%)

Sales
  42 sales totalling Rp 5.200.000, average basket Rp 123.810, 1 refunds, 0 voids

Top sellers (rolling window ending now)
  1. Paracetamol 500 mg / Strip of 10: 80 sold, Rp 400.000
  2. Vitamin C / Bottle: 25 sold, Rp 625.000

Batches expiring within 30 days
  2026-12-20 Amoxicillin / Box of 100 batch B-7: 12 left (Makassar 1)

Below minimum stock
  Insulin / Pen: 2 on hand, minimum 10 (Makassar 1)

Open shifts
  SH-0001 Kasir 1 at Makassar 1, Sari since 2026-12-03 08:00 +08:00: 15 sales, Rp 1.800.000 takings, float Rp 500.000
      cash-in x1: Rp 200.000
      bank-drop x2: Rp 1.000.000
```

Without `cost:read` the `gross profit` line is not there.

## Schedule it

Cron, every day at 21:00 server time (after closing; `to` may be today):

```cron
0 21 * * * cd /opt/daily-digest && set -a && . ./.env && set +a && ./daily-digest --slack-webhook "$SLACK_WEBHOOK_URL" >> digest.log 2>&1
```

Or a GitHub Actions `schedule` in **your own** repository (secrets
`MEDIVY_API_URL`, `MEDIVY_API_KEY`, `SLACK_WEBHOOK_URL`; cron times are UTC, so
14:00 UTC is 21:00 in Jakarta):

```yaml
on:
  schedule:
    - cron: "0 14 * * *"
  workflow_dispatch:
jobs:
  digest:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: dtolnay/rust-toolchain@stable
      - run: cargo run --release --locked
        working-directory: examples/daily-digest-rust
        env:
          MEDIVY_API_URL: ${{ secrets.MEDIVY_API_URL }}
          MEDIVY_API_KEY: ${{ secrets.MEDIVY_API_KEY }}
          SLACK_WEBHOOK_URL: ${{ secrets.SLACK_WEBHOOK_URL }}
```

If the key has an IP allowlist, GitHub-hosted runners do not have fixed IPs; use
a self-hosted runner or a server for scheduled runs.

## Tests and checks

No network is needed: the tests run the real client against a local
[wiremock](https://crates.io/crates/wiremock) server with realistic camelCase
bodies and the v1 error shape.

```sh
cargo fmt --check
cargo clippy --all-targets -- -D warnings
cargo test
cargo build --release
```

They cover building the digest from fixtures, cursor paging over two pages, a 403
`insufficient_scope` on one section, a 429 with `Retry-After` followed by
success, absent cost fields (and present ones), the Slack payload, and the window
rules (92 days, `to` not in the future).

## Intentionally left out

- **Any write.** There is no cash-in/out, adjustment or refund here; those need
  `*:write` scopes and an `Idempotency-Key`. See the other examples.
- A database, state, retries across runs, or de-duplication of digests.
- Per-outlet digests in one run (run it once per `--outlet`), compare-to-yesterday
  deltas, and charts.
- Reading more than 200 open shifts, or more than 25 000 rows from a paged list
  (the API's own limit; narrow the filters).
- HTML or e-mail output, and Slack interactivity.
- Async/Tokio. A blocking client is the simplest thing that works for a cron job.
- A `.env` loader: source the file from the shell.
