import type { MedivyClient } from "@medivy/sdk"
import { isApiError } from "@medivy/sdk"
import { and, eq } from "drizzle-orm"
import type { InvoiceLine } from "../shared/types"
import { parseCsv } from "./csv"
import type { Db } from "./db"
import { supplierInvoices } from "./db/schema"
import { toProblem } from "./errors"

export interface PlannedInvoice {
  supplierId: string
  invoiceNumber: string
  invoiceDate: string
  dueDate: string | null
  lines: InvoiceLine[]
}

export interface IntakeReport {
  created: string[]
  alreadyQueued: string[]
  /** will be resumed (same Idempotency-Key) on the next run */
  interrupted: string[]
  problems: string[]
}

const label = (i: { supplierId: string; invoiceNumber: string }) => `${i.supplierId}/${i.invoiceNumber}`

/** SKU -> variantId over the whole catalog. `listAll` follows `nextCursor` page after page. */
export async function loadSkuMap(intake: MedivyClient): Promise<Map<string, string>> {
  const map = new Map<string, string>()
  for await (const product of intake.products.listAll({ isActive: true, limit: 100 })) {
    for (const variant of product.variants) if (variant.sku) map.set(variant.sku.toLowerCase(), variant.id)
  }
  return map
}

/** Groups CSV rows per (supplier, invoice number) and resolves each SKU to a Medivy variant. */
export function planInvoices(rows: Record<string, string>[], skuToVariant: Map<string, string>) {
  const invoices = new Map<string, PlannedInvoice>()
  const problems: string[] = []
  const bad = new Set<string>()

  rows.forEach((row, i) => {
    const where = `row ${i + 2}`
    const { supplierId = "", invoiceNumber = "", invoiceDate = "", sku = "" } = row
    const qty = Number(row.qty)
    const unitCost = Number(row.unitCost)
    const key = `${supplierId}\u0000${invoiceNumber}`
    const variantId = skuToVariant.get(sku.toLowerCase())
    const fail = (why: string) => { problems.push(`${where} (${supplierId}/${invoiceNumber}): ${why}`); bad.add(key) }

    if (!supplierId || !invoiceNumber || !invoiceDate) return fail("supplierId, invoiceNumber and invoiceDate are required")
    if (!variantId) return fail(`unknown SKU "${sku}"`)
    if (!(qty > 0) || !(unitCost >= 0)) return fail("qty must be > 0 and unitCost >= 0")

    const invoice = invoices.get(key) ?? { supplierId, invoiceNumber, invoiceDate, dueDate: row.dueDate || null, lines: [] }
    if (invoice.invoiceDate !== invoiceDate) return fail("lines of one invoice must share the same invoiceDate")
    invoice.lines.push({ sku, variantId, qty, unitCost, batchNumber: row.batchNumber || null, expiryDate: row.expiryDate || null })
    invoices.set(key, invoice)
  })

  // One bad line holds back the whole invoice: a partial supplier invoice would be wrong.
  return { invoices: [...invoices].filter(([k]) => !bad.has(k)).map(([, v]) => v), problems }
}

/**
 * Creates the DRAFT purchase invoice for one planned invoice.
 *   1. the local row, with its Idempotency-Key, is written BEFORE the call;
 *   2. `invoiceNumber` is also Medivy's natural key (409 duplicate_invoice_number),
 *      so even a lost key cannot create the invoice twice;
 *   3. a row still `creating` (crash or timeout) is resumed with its stored key.
 */
async function submit(db: Db, intake: MedivyClient, outletId: string, plan: PlannedInvoice): Promise<"created" | "alreadyQueued"> {
  const where = and(eq(supplierInvoices.supplierId, plan.supplierId), eq(supplierInvoices.invoiceNumber, plan.invoiceNumber))
  let row = db.select().from(supplierInvoices).where(where).get()
  if (row && row.status !== "creating") return "alreadyQueued"
  row ??= db
    .insert(supplierInvoices)
    .values({ id: crypto.randomUUID(), ...plan, status: "creating", createKey: crypto.randomUUID(), createdAt: new Date() })
    .returning()
    .get()

  try {
    const { data } = await intake.purchaseInvoices.create(
      {
        outletId,
        supplierId: row.supplierId,
        invoiceNumber: row.invoiceNumber,
        invoiceDate: row.invoiceDate,
        ...(row.dueDate ? { dueDate: row.dueDate } : {}),
        lines: row.lines.map(({ variantId, qty, unitCost, batchNumber, expiryDate }) => ({ variantId, qty, unitCost, batchNumber, expiryDate })),
      },
      { idempotencyKey: row.createKey },
    )
    db.update(supplierInvoices)
      .set({ status: "pending_approval", medivyInvoiceId: data.id, medivyTotal: data.totalAmount })
      .where(eq(supplierInvoices.id, row.id))
      .run()
    return "created"
  } catch (e) {
    // A 4xx is final: nothing was created, so forget the row (a later run starts clean with a new key).
    if (isApiError(e) && e.status < 500 && e.status !== 429 && !isApiError(e, "idempotency_in_progress")) {
      db.delete(supplierInvoices).where(eq(supplierInvoices.id, row.id)).run()
    }
    throw e
  }
}

export async function runIntake(db: Db, intake: MedivyClient, outletId: string, csvText: string): Promise<IntakeReport> {
  const { invoices, problems } = planInvoices(parseCsv(csvText), await loadSkuMap(intake))
  const report: IntakeReport = { created: [], alreadyQueued: [], interrupted: [], problems }
  for (const plan of invoices) {
    try {
      report[await submit(db, intake, outletId, plan)].push(label(plan))
    } catch (e) {
      const { problem } = toProblem(e)
      if (problem.code === "medivy_unreachable" || problem.code === "internal_error") report.interrupted.push(label(plan))
      else report.problems.push(`${label(plan)}: ${problem.code}${problem.hint ? ` - ${problem.hint}` : ` - ${problem.message}`}`)
    }
  }
  return report
}
