import type { MedivyClient } from "@medivy/sdk"
import { eq } from "drizzle-orm"
import type { InvoiceDto, InvoiceStatus, UnjournaledInvoiceDto } from "../shared/types"
import type { Db } from "./db"
import { journalKeys, supplierInvoices } from "./db/schema"
import { AppError } from "./errors"
import { withStoredKey } from "./idempotency"

type Row = typeof supplierInvoices.$inferSelect

function toDto(row: Row): InvoiceDto {
  const { receiveKey, createKey, createdAt, ...rest } = row // keys stay server-side
  return {
    ...rest,
    linesTotal: row.lines.reduce((sum, l) => sum + l.qty * l.unitCost, 0),
    createdAt: createdAt.toISOString(),
  }
}

function load(db: Db, id: string): Row {
  const row = db.select().from(supplierInvoices).where(eq(supplierInvoices.id, id)).get()
  if (!row) throw new AppError(404, { code: "not_found", message: "No such invoice" })
  return row
}

export function listInvoices(db: Db, status: InvoiceStatus): InvoiceDto[] {
  return db.select().from(supplierInvoices).where(eq(supplierInvoices.status, status)).all().map(toDto)
}

function requirePending(row: Row) {
  if (row.status !== "pending_approval" || !row.medivyInvoiceId) {
    throw new AppError(409, { code: "not_pending", message: `Invoice is ${row.status}, not pending approval` })
  }
  return row.medivyInvoiceId
}

/**
 * Approve = receive the goods (stock in) with the INTAKE key.
 * Receiving posts stock, PO roll-up and buy prices but NO journal: the invoice
 * stays out of the ledger (journalStatus "none") until finance posts it.
 */
export async function approve(db: Db, intake: MedivyClient, id: string) {
  const row = load(db, id)
  const medivyId = requirePending(row)
  const { data } = await withStoredKey(
    {
      load: () => load(db, id).receiveKey,
      save: (key) => db.update(supplierInvoices).set({ receiveKey: key }).where(eq(supplierInvoices.id, id)).run(),
      clear: () => db.update(supplierInvoices).set({ receiveKey: null }).where(eq(supplierInvoices.id, id)).run(),
    },
    (idempotencyKey) => intake.purchaseInvoices.receive(medivyId, {}, { idempotencyKey }),
  )
  db.update(supplierInvoices).set({ status: "received" }).where(eq(supplierInvoices.id, id)).run()
  return { invoice: toDto(load(db, id)), journalStatus: data.journalStatus }
}

/** Reject is local only: v1 cannot delete the draft, so it stays a draft in Medivy (delete it in the dashboard). */
export function reject(db: Db, id: string): InvoiceDto {
  requirePending(load(db, id))
  db.update(supplierInvoices).set({ status: "rejected" }).where(eq(supplierInvoices.id, id)).run()
  return toDto(load(db, id))
}

/** Finance view, straight from Medivy: received invoices that are not in the ledger yet. */
export async function listUnjournaled(finance: MedivyClient, outletId: string): Promise<UnjournaledInvoiceDto[]> {
  const out: UnjournaledInvoiceDto[] = []
  for await (const i of finance.purchaseInvoices.listAll({ outletId, status: "received", journalStatus: "none", limit: 100 })) {
    out.push({ id: i.id, invoiceNumber: i.invoiceNumber, supplierName: i.supplierName, invoiceDate: i.invoiceDate, totalAmount: i.totalAmount, type: i.type })
  }
  return out
}

/** Posts the invoice's journal with the FINANCE key (scope accounting:write). Once per invoice. */
export async function postJournal(db: Db, finance: MedivyClient, medivyInvoiceId: string) {
  const { data } = await withStoredKey(
    {
      load: () => db.select().from(journalKeys).where(eq(journalKeys.medivyInvoiceId, medivyInvoiceId)).get()?.idempotencyKey ?? null,
      save: (idempotencyKey) => db.insert(journalKeys).values({ medivyInvoiceId, idempotencyKey }).run(),
      clear: () => db.delete(journalKeys).where(eq(journalKeys.medivyInvoiceId, medivyInvoiceId)).run(),
    },
    (idempotencyKey) => finance.purchaseInvoices.journal(medivyInvoiceId, { idempotencyKey }),
  )
  return { id: data.id, journalStatus: data.journalStatus, journalEntryId: data.journalEntryId }
}
