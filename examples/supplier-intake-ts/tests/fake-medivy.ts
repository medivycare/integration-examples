// A fake Medivy public API v1 for tests: only the endpoints this app calls, with the
// contract's camelCase shapes, the error body `{ error: { code, message, requestId, details? } }`,
// per-key scopes, and Idempotency-Key semantics (same key + same request replays the first
// answer; same key + other request is 422; 4xx answers are stored, 5xx are released).
import { createHash } from "node:crypto"

export const KEYS = {
  intake: { key: "mdv_intake", scopes: ["purchase:read", "purchase:write", "catalog:read"] },
  finance: { key: "mdv_finance", scopes: ["purchase:read", "accounting:write"] },
}
export const OUTLET_ID = "otl-1"
export const SKUS: Record<string, string> = { "PARA-500-10": "prv-para", "AMOX-500-10": "prv-amox", "ORS-SACHET-10": "prv-ors" }

interface Line { variantId: string; qty: number; unitCost: number; batchNumber: string | null; expiryDate: string | null }
interface Invoice {
  id: string; invoiceNumber: string; supplierId: string; type: "normal" | "consignment"; outletId: string
  status: "draft" | "received" | "voided"; journalStatus: "none" | "posted"; journalEntryId: string | null
  invoiceDate: string; dueDate: string | null; lines: Line[]
}

export class FakeMedivy {
  invoices = new Map<string, Invoice>()
  /** every write request seen: method, path, Idempotency-Key, and whether it was a replay */
  writes: { method: string; path: string; key: string; replayed: boolean }[] = []
  /** the next write is executed, but its answer is held back until `releaseHeld()` (a client timeout) */
  holdNextAnswer = false
  /** journal refusals driven by the (fake) ledger settings */
  closedPeriod = false
  postingRuleMissing = false
  private held: (() => void)[] = []
  private stored = new Map<string, { hash: string; status: number; body: unknown }>()
  private seq = 0
  private server = Bun.serve({ port: 0, idleTimeout: 30, fetch: (req) => this.handle(req) })
  readonly url = `http://localhost:${this.server.port}`

  stop() { this.releaseHeld(); this.server.stop(true) }
  releaseHeld() { this.held.splice(0).forEach((r) => r()) }

  /** Seeds an invoice as the API would hold it. */
  seed(over: Partial<Invoice> & { id: string }): Invoice {
    const inv: Invoice = { invoiceNumber: over.id, supplierId: "con-1", type: "normal", outletId: OUTLET_ID, status: "received", journalStatus: "none", journalEntryId: null, invoiceDate: "2026-11-28", dueDate: null, lines: [], ...over }
    this.invoices.set(inv.id, inv)
    return inv
  }

  private json(status: number, body: unknown, headers: Record<string, string> = {}) {
    return Response.json(body, { status, headers: { "x-request-id": `req_${++this.seq}`, ...headers } })
  }
  private fail(status: number, code: string, message: string, details?: object) {
    return this.json(status, { error: { code, message, requestId: `req_${this.seq + 1}`, ...(details ? { details } : {}) } })
  }

  private dto(i: Invoice) {
    const subtotal = i.lines.reduce((s, l) => s + l.qty * l.unitCost, 0)
    return {
      id: i.id, invoiceNumber: i.invoiceNumber, type: i.type, status: i.status, supplierId: i.supplierId, supplierName: `Supplier ${i.supplierId}`,
      outletId: i.outletId, timezone: "Asia/Jakarta", outletName: "Main outlet", invoiceDate: i.invoiceDate, receiptDate: null, dueDate: i.dueDate,
      totalAmount: subtotal, paymentStatus: "unpaid", purchaseOrderId: null, consignmentSettledAt: null, voidedAt: null,
      journalStatus: i.journalStatus, journalEntryId: i.journalEntryId, createdAt: "2026-12-01T00:30:00.000+07:00", updatedAt: null,
      items: i.lines.map((l, n) => ({ id: `pil-${n}`, variantId: l.variantId, qty: l.qty, unitCost: l.unitCost, batchNumber: l.batchNumber, expiryDate: l.expiryDate })),
    }
  }

  private async handle(req: Request): Promise<Response> {
    const url = new URL(req.url)
    const caller = Object.values(KEYS).find((k) => req.headers.get("authorization") === `Bearer ${k.key}`)
    if (!caller) return this.fail(401, "invalid_api_key", "Invalid API key")
    const need = (scope: string) => (caller.scopes.includes(scope) ? null : this.fail(403, "insufficient_scope", `This endpoint needs the \`${scope}\` scope on the API key`))
    const path = url.pathname
    const m = path.match(/^\/v1\/purchase-invoices\/([^/]+)(?:\/(receive|journal))?$/)

    if (req.method === "GET" && path === "/v1/products") return need("catalog:read") ?? this.products(url)
    if (req.method === "GET" && path === "/v1/purchase-invoices") return need("purchase:read") ?? this.list(url, caller.scopes)
    if (req.method === "GET" && m && !m[2]) return need("purchase:read") ?? this.get(m[1]!)
    if (req.method !== "POST") return this.fail(404, "not_found", "No such endpoint")

    const scope = path === "/v1/purchase-invoices" ? "purchase:write" : m?.[2] === "receive" ? "purchase:write" : m?.[2] === "journal" ? "accounting:write" : null
    if (!scope) return this.fail(404, "not_found", "No such endpoint")
    const refused = need(scope)
    if (refused) return refused // a refused request never claims the key
    return this.idempotent(req, path, async (body) => {
      if (path === "/v1/purchase-invoices") return this.create(body)
      return m![2] === "receive" ? this.receive(m![1]!) : this.journal(m![1]!)
    })
  }

  private async idempotent(req: Request, path: string, run: (body: any) => Response | Promise<Response>) {
    const key = req.headers.get("idempotency-key")
    if (!key) return this.fail(428, "idempotency_key_required", "Idempotency-Key header is required")
    const raw = await req.text()
    const hash = createHash("sha256").update(`${req.method} ${path} ${raw}`).digest("hex")
    const seen = this.stored.get(key)
    if (seen) {
      this.writes.push({ method: req.method, path, key, replayed: true })
      if (seen.hash !== hash) return this.fail(422, "idempotency_key_reused", "Idempotency-Key was used with a different request")
      return this.json(seen.status, seen.body, { "idempotency-replayed": "true" })
    }
    this.writes.push({ method: req.method, path, key, replayed: false })
    const res = await run(raw ? JSON.parse(raw) : {})
    if (res.status < 500) this.stored.set(key, { hash, status: res.status, body: await res.clone().json() })
    if (this.holdNextAnswer) {
      this.holdNextAnswer = false
      await new Promise<void>((resolve) => this.held.push(resolve))
    }
    return res
  }

  private products(url: URL) {
    const all = Object.entries(SKUS).map(([sku, variantId]) => ({
      id: `prd-${sku}`, name: sku, isActive: true,
      variants: [{ id: variantId, sku, name: null, options: [], isDefault: true, isActive: true, baseSellPrice: 10000 }],
    }))
    const limit = Number(url.searchParams.get("limit") ?? 50)
    const start = Number(url.searchParams.get("cursor") ?? 0)
    const next = start + limit
    return this.json(200, { data: all.slice(start, next), nextCursor: next < all.length ? String(next) : null })
  }

  private create(body: any) {
    if (body.outletId !== OUTLET_ID) return this.fail(403, "outlet_not_allowed", "Outlet is not one of the key's outlets")
    const dup = [...this.invoices.values()].find((i) => i.supplierId === body.supplierId && i.invoiceNumber === body.invoiceNumber && i.status !== "voided")
    if (dup) return this.fail(409, "duplicate_invoice_number", "The supplier already has a live invoice with this number", { invoiceId: dup.id })
    const inv = this.seed({
      id: `pin-${this.invoices.size + 1}`, invoiceNumber: body.invoiceNumber, supplierId: body.supplierId, status: "draft",
      invoiceDate: body.invoiceDate, dueDate: body.dueDate ?? null, type: body.type ?? "normal", lines: body.lines,
    })
    return this.json(201, { data: this.dto(inv) })
  }

  private get(id: string) {
    const inv = this.invoices.get(id)
    return inv ? this.json(200, { data: this.dto(inv) }) : this.fail(404, "not_found", "Not found")
  }

  private list(url: URL, scopes: string[]) {
    if (!scopes.includes("purchase:read")) return this.fail(403, "insufficient_scope", "needs purchase:read")
    const q = url.searchParams
    if (!q.get("outletId")) return this.fail(400, "invalid_request", "outletId is required")
    if (q.get("outletId") !== OUTLET_ID) return this.fail(403, "outlet_not_allowed", "Outlet is not one of the key's outlets")
    const rows = [...this.invoices.values()].filter(
      (i) => (!q.get("status") || i.status === q.get("status")) && (!q.get("journalStatus") || i.journalStatus === q.get("journalStatus")),
    )
    const limit = Number(q.get("limit") ?? 50)
    const start = Number(q.get("cursor") ?? 0)
    const next = start + limit
    return this.json(200, { data: rows.slice(start, next).map((i) => this.dto(i)), nextCursor: next < rows.length ? String(next) : null })
  }

  private receive(id: string) {
    const inv = this.invoices.get(id)
    if (!inv) return this.fail(404, "not_found", "Not found")
    if (inv.status !== "draft") return this.fail(422, "invoice_not_draft", "Only a draft invoice can be received")
    inv.status = "received" // stock in; v1 never journals on receipt: journalStatus stays "none"
    return this.json(200, { data: this.dto(inv) })
  }

  private journal(id: string) {
    const inv = this.invoices.get(id)
    if (!inv) return this.fail(404, "not_found", "Not found")
    if (inv.journalStatus === "posted") return this.fail(409, "already_journaled", "Invoice already has a journal", { journalEntryId: inv.journalEntryId })
    if (inv.status !== "received") return this.fail(422, "invoice_not_received", "Only a received invoice can be journaled")
    if (inv.type === "consignment") return this.fail(422, "consignment_invoice", "Consignment invoices are journaled at settlement")
    if (this.closedPeriod) return this.fail(422, "accounting_period_closed", "No open accounting period covers the invoice date", { date: inv.invoiceDate })
    if (this.postingRuleMissing) return this.fail(422, "posting_rule_missing", "No usable purchase-invoice posting rule")
    inv.journalStatus = "posted"
    inv.journalEntryId = `jrn-${inv.id}`
    return this.json(200, { data: this.dto(inv) })
  }
}
