# Medivy integration examples

Runnable sample apps that show how to build on the **Medivy public API (v1)**.
Each example is small, uses the narrowest key it can, and shows one rule of the
API that integrators trip over.

| Example | Language / stack | What it shows | Scopes it needs |
|---|---|---|---|
| [`examples/daily-digest-rust`](examples/daily-digest-rust) | Rust | A read-only daily digest: revenue, top sellers, expiring batches, low stock, open shifts | `reports:read`, `stock:read`, `pos:read` (+ `cost:read` for margin) |
| [`examples/store-sync-go`](examples/store-sync-go) | Go (chi, sqlc, atlas) | Online-store stock and order sync: shop orders become Medivy sales, idempotently | `catalog:read`, `stock:read`, `stock:write`, `sales:write`; `sales:read` for refunds, `org:read` once to find the payment channel |
| [`examples/supplier-intake-ts`](examples/supplier-intake-ts) | TypeScript (bun, hono, drizzle, react, `@medivy/sdk`) | Supplier invoice intake with an approval gate; journals are posted as a separate, deliberate step | intake key: `catalog:read`, `purchase:read`, `purchase:write`; finance key: `purchase:read`, `accounting:write` |

## Getting started

1. **A key.** In the Medivy dashboard: Settings → API keys. A key acts as its
   user: it never has more than that user's role, outlets and permissions, and
   it starts with **no scopes** until you grant them. Grant only what the example
   lists. An outlet restriction narrows it further.
2. **The base URL.** Every example reads `MEDIVY_API_URL` and `MEDIVY_API_KEY`
   from the environment (`.env.example` in each folder). Use your dev or
   staging environment; the examples never need production.
3. **The contract.** [`openapi/public-v1.openapi.json`](openapi/public-v1.openapi.json)
   is the published v1 contract, pinned in this repo. `scripts/refresh-openapi.sh`
   re-copies it from a `medivy-platform` checkout.

## Rules every example follows

- **camelCase** keys everywhere (request bodies, responses, query parameters).
  Error and enum *codes* stay snake_case (`duplicate_external_id`).
- **Every write sends an `Idempotency-Key`** (a UUID per logical operation, kept
  with your own record and re-sent on retry). The same key with the same body
  replays the first answer; with a different body it is a 422.
- **Errors** are `{ "error": { "code", "message", "requestId", "details?" } }`.
  Quote `requestId` to Medivy support. Switch on `code`, never on `message`.
- **Paging** is cursor based: `limit` (1–100) and the previous page's
  `nextCursor`; stop when it is `null`.
- **Dates and timezones**: instants carry an explicit offset in the record's
  outlet zone; day filters are whole local days. Never cut a timestamp to get a day.
- **Least privilege**: reads and writes use different keys when the example
  allows it, and nothing here asks for a scope it doesn't use.
- **No journal behind your back.** Receiving purchases and cancelling invoices
  through the API does not touch the ledger; posting and reversing journals are
  separate calls with their own scope.

## Layout

```
examples/<name>/      one app per folder, with its own README, .env.example, tests
openapi/              the pinned v1 contract
scripts/              helpers shared by the examples
.github/workflows/    one CI job per language
```

Status: the public API is being rolled out environment by environment. The
TypeScript SDK is on npm as [`@medivy/sdk`](https://www.npmjs.com/package/@medivy/sdk)
(0.3.0); the Go and Rust examples have no SDK and talk to the API directly,
typed from the pinned contract.
