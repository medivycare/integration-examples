# Supplier invoice intake with an approval gate (TypeScript)

Supplier invoices arrive as a CSV. They become **draft purchase invoices** in
Medivy, wait in a local approval queue, and only an explicit **Approve**
receives the goods. Posting the accounting journal is a *separate, deliberate*
step done by a *different API key*.

Stack: [bun](https://bun.sh) (runtime, package manager, test runner), [Hono](https://hono.dev)
(HTTP API), [Drizzle](https://orm.drizzle.team) on `bun:sqlite` (zero setup),
React 19 + Vite (approval UI), and the typed client [`@medivy/sdk`](https://www.npmjs.com/package/@medivy/sdk).

## What it shows

| Rule of the Medivy API | Where |
|---|---|
| **Idempotency-Key is generated once, stored before the call, re-sent on retry.** Columns `createKey` / `receiveKey` and table `journalKeys` in [`schema.ts`](src/server/db/schema.ts); the pattern is [`idempotency.ts`](src/server/idempotency.ts). | every write |
| **Which writes need your own key.** `purchaseInvoices.create` has a natural key (`invoiceNumber`: a repeat is 409 `duplicate_invoice_number`), so the SDK would invent a key for you. `receive` and `journal` have none, so the SDK *requires* `{ idempotencyKey }` (a TypeScript error without it). We store a key for all three anyway. | [`intake.ts`](src/server/intake.ts), [`invoices.ts`](src/server/invoices.ts) |
| **A 4xx is a final answer and is stored by Medivy for 24 h.** Re-sending the same key after you fixed the cause (reopened a period) would replay the refusal, so a refusal forgets the key; 5xx, timeouts, 429 and `idempotency_in_progress` keep it. | `isFinalRefusal` in [`idempotency.ts`](src/server/idempotency.ts) |
| **Receiving does not post a journal.** After `receive` the invoice has `journalStatus: "none"`: stock is in, but AP aging and the balance sheet do not show it. `POST /v1/purchase-invoices/{id}/journal` is a separate call needing the `accounting:write` scope. | `approve` / `postJournal` |
| **Least privilege, two keys.** The intake key cannot journal (403 `insufficient_scope`); the finance key cannot create or receive. | [`medivy.ts`](src/server/medivy.ts), test `least privilege` |
| **Error handling by `code`**, never by message, with a hint per known refusal: `accounting_period_closed`, `posting_rule_missing`, `already_journaled`, `consignment_invoice`, `invoice_not_received`, plus `requestId` for support. | [`errors.ts`](src/server/errors.ts), [`ProblemBanner.tsx`](src/web/ProblemBanner.tsx) |
| **Cursor paging** with `listAll` (`products.listAll`, `purchaseInvoices.listAll`). | [`intake.ts`](src/server/intake.ts), [`invoices.ts`](src/server/invoices.ts) |
| **`outletId`** is required on purchase lists and creates and must be one of the key's outlets (403 `outlet_not_allowed`). | `MEDIVY_OUTLET_ID` |
| **camelCase** everywhere (`invoiceNumber`, `nextCursor`, `journalStatus`). Error *codes* stay snake_case. | all |

## Keys and scopes

Create two keys in the Medivy dashboard (use **dev or staging**, never production):
Settings > API keys. Best practice is a dedicated *API user* per key, with only the
permissions its job needs, then *Create key* and *Edit access* to grant the scopes.
A key starts with no scopes and never exceeds its user's permissions and outlets.
The key is shown once.

| Env var | Scopes | Used for |
|---|---|---|
| `MEDIVY_INTAKE_API_KEY` | `purchase:read`, `purchase:write`, `catalog:read` | read products, create drafts, receive |
| `MEDIVY_FINANCE_API_KEY` | `purchase:read`, `accounting:write` | list received invoices, post the journal |

The intake user needs purchasing permissions (`purchase.*`); the finance user needs
`accounting.*`. Both keys must reach the outlet in `MEDIVY_OUTLET_ID`.
If your organization requires a second person to receive (Settings > Purchasing), the
approving key's user must not be the invoice's author.

## Run it

```sh
bun install
cp .env.example .env            # fill in MEDIVY_API_URL, both keys, MEDIVY_OUTLET_ID
bun run intake sample/supplier-invoices.csv   # creates drafts, queues them
bun run build && bun run start  # http://localhost:3000
```

Development: `bun run dev:server` and `bun run dev:web` (Vite on :5173 proxies `/api`).

### Pick real SKUs and supplier ids

`sample/supplier-invoices.csv` holds **placeholders** (there is no standard demo seed in
Medivy). Replace them with ids from your own environment:

- **SKUs:** `bun run products` lists `SKU<TAB>name` of every active variant (the intake key's
  `catalog:read`); `bun run products para` narrows by search. Same data as `GET /v1/products`.
  An unknown SKU holds back its whole invoice and is reported by the CLI.
- **Supplier ids:** `supplierId` is the supplier's Medivy contact id, as in `GET /v1/contacts?q=<name>`
  (scope `crm:read`, which neither example key has: use a throwaway read-only key, or copy the id
  from the supplier's page in the dashboard). Medivy rejects an id that is not a usable supplier
  with a 4xx, which the CLI prints.

Set `APP_TOKEN` in `.env`: the page asks for it once per load (kept in memory, never in
`localStorage`) and sends it as `Authorization: Bearer <token>` on every `/api` call. The server
won't start without it unless you set `ALLOW_INSECURE_DEV=1` for a local experiment. The
intake CLI never needs it.

**This is a placeholder for your real authentication, not a production design.** One shared
secret means everyone who has it can approve and post journals. In a real system put the
app behind your own login or SSO and give approving and journal posting to different roles.

Quality: `bun test` (no network), `bun run typecheck`, `bun run build`.

## How the pieces map to API calls

| Step | Medivy call | Key |
|---|---|---|
| `bun run intake file.csv`: resolve SKUs (`bun run products` is the same call) | `GET /v1/products` (`products.listAll`) | intake |
| ...create one draft per (supplier, invoiceNumber) | `POST /v1/purchase-invoices` (`purchaseInvoices.create`) | intake |
| Approve | `POST /v1/purchase-invoices/{id}/receive` | intake |
| Finance list | `GET /v1/purchase-invoices?outletId&status=received&journalStatus=none` | finance |
| Post journal | `POST /v1/purchase-invoices/{id}/journal` | finance |

Local API (Hono): `GET /api/invoices`, `POST /api/invoices/:id/approve|reject`,
`GET /api/finance/invoices`, `POST /api/finance/invoices/:id/journal`.

The local `intake.db` (SQLite, migrations in `drizzle/`, applied on start; change
the schema with `bun run db:generate`) holds the queue. A row is written with status
`creating` and its key *before* the create call. If the process dies or times out
there, rerunning the CLI resumes that row with the same key, and Medivy replays the
first answer instead of creating a second invoice.

## Tests

`tests/fake-medivy.ts` is a small Medivy impersonator on `Bun.serve` (products,
purchase-invoices create/get/list/receive/journal, per-key scopes, error bodies
`{ error: { code, message, requestId, details? } }`, Idempotency-Key replay). The suite
covers the token gate, CSV grouping, a retry after a simulated timeout (same key re-sent, one invoice),
approve with `journalStatus` staying `none`, the finance journal, a key forgotten after a
refusal, and every typed refusal. The fake is an approximation of the contract
([`openapi/public-v1.openapi.json`](../../openapi/public-v1.openapi.json)); it does
not replace trying the example against a dev environment.

## Intentionally left out

Real authentication and roles (only the shared `APP_TOKEN` placeholder), purchase orders, tax codes and discounts on the invoice, units
other than the base unit, deleting the Medivy draft on reject (v1 cannot; delete it in
the dashboard), voiding, supplier payments, reconciling an invoice received outside this
app, multiple outlets, and a production-grade CSV parser or job runner.
