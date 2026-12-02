import { isApiError, MedivyApiError, MedivyConnectionError } from "@medivy/sdk"
import type { ApiProblem } from "../shared/types"

/** A refusal of this app's own (not Medivy's): unknown local id, wrong local state. */
export class AppError extends Error {
  constructor(readonly status: 404 | 409, readonly problem: ApiProblem) {
    super(problem.message)
  }
}

const str = (v: unknown) => (typeof v === "string" ? v : "?")

/** What to do about a Medivy refusal, by `code` (never by message). */
function hintFor(e: MedivyApiError): string | undefined {
  const d = e.details ?? {}
  switch (e.code) {
    case "accounting_period_closed":
      return `No open accounting period covers the invoice date (${str(d.date)}). Open that period in Medivy (Accounting), then post again. Nothing was posted.`
    case "posting_rule_missing":
      return "Medivy has no usable `purchase-invoice` posting rule. Set it up under Accounting > Rules, then post again. Nothing was posted."
    case "already_journaled":
      return `This invoice is already in the ledger (journal entry ${str(d.journalEntryId)}). Refresh the list.`
    case "consignment_invoice":
      return "Consignment invoices are journaled when the consignment is settled in the Medivy dashboard, so there is nothing to post here."
    case "invoice_not_received":
      return "Only a received invoice has a journal to post. This one is still a draft or was voided."
    case "invoice_not_draft":
      return "This invoice was already received (maybe in the Medivy dashboard). Check it there."
    case "duplicate_invoice_number":
      return `The supplier already has a live invoice with this number in Medivy (${str(d.invoiceId)}).`
    case "insufficient_scope":
      return "The API key lacks the scope this call needs. Grant it in Settings > API keys, or use the other key."
    case "outlet_not_allowed":
      return "MEDIVY_OUTLET_ID is not one of this key's outlets."
    default:
      return undefined
  }
}

/** Turns anything thrown into an HTTP status and the `{ error }` body the UI shows. */
export function toProblem(e: unknown): { status: number; problem: ApiProblem } {
  if (e instanceof AppError) return { status: e.status, problem: e.problem }
  if (isApiError(e)) {
    return {
      status: e.status >= 400 && e.status < 500 ? e.status : 502,
      problem: { code: e.code, message: e.message, hint: hintFor(e), requestId: e.requestId, details: e.details },
    }
  }
  if (e instanceof MedivyConnectionError) {
    return {
      status: 504,
      problem: {
        code: "medivy_unreachable",
        message: e.message,
        hint: "No answer from Medivy. If this was a write it may or may not have happened: try again, the same Idempotency-Key is re-sent so it cannot run twice.",
      },
    }
  }
  console.error(e)
  return { status: 500, problem: { code: "internal_error", message: "Unexpected error" } }
}
