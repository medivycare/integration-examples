// Shapes shared by the Hono API and the React UI (types only: the browser
// never imports server code, and never sees an API key).

export type InvoiceStatus = "creating" | "pending_approval" | "rejected" | "received"

export interface InvoiceLine {
  sku: string
  variantId: string
  qty: number
  unitCost: number
  batchNumber: string | null
  expiryDate: string | null
}

/** A supplier invoice in the local approval queue. */
export interface InvoiceDto {
  id: string
  supplierId: string
  invoiceNumber: string
  invoiceDate: string
  dueDate: string | null
  status: InvoiceStatus
  medivyInvoiceId: string | null
  lines: InvoiceLine[]
  /** qty x unitCost, before any tax or discount Medivy applies */
  linesTotal: number
  /** Medivy's own total of the draft (what the invoice will be worth) */
  medivyTotal: number | null
  createdAt: string
}

/** A received purchase invoice in Medivy that is not in the ledger yet. */
export interface UnjournaledInvoiceDto {
  id: string
  invoiceNumber: string | null
  supplierName: string | null
  invoiceDate: string | null
  totalAmount: number | null
  type: string | null
}

/** Every failure the API answers with: `{ error: ApiProblem }`. */
export interface ApiProblem {
  /** Medivy's stable error code (or one of this app's own: `not_pending`, ...) */
  code: string
  message: string
  /** what to do about it, for the known refusals */
  hint?: string
  /** Medivy's request id: quote it to Medivy support */
  requestId?: string | null
  details?: Record<string, unknown>
}
