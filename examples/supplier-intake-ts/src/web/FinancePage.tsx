import { useEffect, useState } from "react"
import type { UnjournaledInvoiceDto } from "../shared/types"
import { api } from "./api"
import { money } from "./format"
import { ProblemBanner } from "./ProblemBanner"
import { useAction } from "./useAction"

/** Finance: received invoices that are not in the ledger yet. "Post journal" uses the FINANCE key. */
export function FinancePage() {
  const [invoices, setInvoices] = useState<UnjournaledInvoiceDto[]>([])
  const [notice, setNotice] = useState<string | null>(null)
  const { busy, problem, run } = useAction()
  const refresh = () => run("load", async () => setInvoices(await api<UnjournaledInvoiceDto[]>("/api/finance/invoices")))
  useEffect(() => void refresh(), [])

  async function post(inv: UnjournaledInvoiceDto) {
    const done = await run(inv.id, () => api<{ journalEntryId: string | null }>(`/api/finance/invoices/${inv.id}/journal`, "POST"))
    if (!done) return
    setNotice(`${inv.invoiceNumber} posted to the ledger (journal entry ${done.journalEntryId}).`)
    await refresh()
  }

  return (
    <section>
      <h2>Received, not in the ledger</h2>
      {notice && <p className="notice">{notice}</p>}
      {problem && <ProblemBanner problem={problem} />}
      {invoices.length === 0 ? (
        <p className="empty">Every received invoice is journaled.</p>
      ) : (
        <table className="card">
          <thead><tr><th>Invoice</th><th>Supplier</th><th>Date</th><th>Type</th><th className="num">Total</th><th /></tr></thead>
          <tbody>
            {invoices.map((inv) => (
              <tr key={inv.id}>
                <td>{inv.invoiceNumber}</td><td>{inv.supplierName}</td><td>{inv.invoiceDate}</td><td>{inv.type}</td>
                <td className="num">{money(inv.totalAmount)}</td>
                <td><button disabled={busy !== null} onClick={() => post(inv)}>{busy === inv.id ? "Posting..." : "Post journal"}</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
