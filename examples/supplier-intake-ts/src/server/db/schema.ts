import { index, integer, real, sqliteTable, text, uniqueIndex } from "drizzle-orm/sqlite-core"
import type { InvoiceLine, InvoiceStatus } from "../../shared/types"

/**
 * The local approval queue: one row per (supplier, invoice number).
 *
 * The idempotency keys are columns on purpose. A key is generated ONCE, written
 * here BEFORE the Medivy call, and re-sent on every retry of that same step, so
 * a crash or a timeout can never turn into a second invoice or a second receipt.
 */
export const supplierInvoices = sqliteTable(
  "supplier_invoices",
  {
    id: text("id").primaryKey(),
    supplierId: text("supplier_id").notNull(),
    invoiceNumber: text("invoice_number").notNull(),
    invoiceDate: text("invoice_date").notNull(),
    dueDate: text("due_date"),
    status: text("status").$type<InvoiceStatus>().notNull(),
    lines: text("lines", { mode: "json" }).$type<InvoiceLine[]>().notNull(),
    /** the draft's id in Medivy; null until the create call has answered */
    medivyInvoiceId: text("medivy_invoice_id"),
    medivyTotal: real("medivy_total"),
    /** Idempotency-Key of POST /v1/purchase-invoices */
    createKey: text("create_key").notNull(),
    /** Idempotency-Key of POST /v1/purchase-invoices/{id}/receive; set when approving */
    receiveKey: text("receive_key"),
    createdAt: integer("created_at", { mode: "timestamp" }).notNull(),
  },
  (t) => [uniqueIndex("supplier_invoice_uq").on(t.supplierId, t.invoiceNumber), index("supplier_invoice_status").on(t.status)],
)

/**
 * Journal keys, by Medivy invoice id. The finance page lists invoices straight
 * from Medivy (some may not come from this app), so these keys do not hang off
 * a supplier_invoices row.
 */
export const journalKeys = sqliteTable("journal_keys", {
  medivyInvoiceId: text("medivy_invoice_id").primaryKey(),
  idempotencyKey: text("idempotency_key").notNull(),
})
