import { useEffect, useState } from "react"
import type { InvoiceDto } from "../shared/types"
import { api } from "./api"
import { money } from "./format"
import { ProblemBanner } from "./ProblemBanner"
import { useAction } from "./useAction"

/** Approval gate: Approve = receive the goods (stock in, no journal); Reject = drop it locally. */
export function PendingPage() {
  const [invoices, setInvoices] = useState<InvoiceDto[]>([])
  const [notice, setNotice] = useState<string | null>(null)
  const { busy, problem, run } = useAction()
  const refresh = () => run("load", async () => setInvoices(await api<InvoiceDto[]>("/api/invoices")))
  useEffect(() => void refresh(), [])

  async function decide(inv: InvoiceDto, verb: "approve" | "reject") {
    const done = await run(inv.id, () => api<{ journalStatus?: string }>(`/api/invoices/${inv.id}/${verb}`, "POST"))
    if (!done) return
    setNotice(
      verb === "approve"
        ? `${inv.invoiceNumber} received into stock. Journal status: ${done.journalStatus}. Finance must post it before it reaches the ledger.`
        : `${inv.invoiceNumber} rejected here. Its draft still exists in Medivy; delete it in the dashboard.`,
    )
    await refresh()
  }

  return (
    <section>
      <h2>Pending approval</h2>
      {notice && <p className="notice">{notice}</p>}
      {problem && <ProblemBanner problem={problem} />}
      {invoices.length === 0 && <p className="empty">Nothing waiting. Run <code>bun run intake sample/supplier-invoices.csv</code>.</p>}
      {invoices.map((inv) => (
        <article key={inv.id} className="card">
          <header>
            <div>
              <h3>{inv.invoiceNumber}</h3>
              <small>{inv.supplierId} · invoice date {inv.invoiceDate}{inv.dueDate && ` · due ${inv.dueDate}`}</small>
            </div>
            <div className="actions">
              <button disabled={busy !== null} onClick={() => decide(inv, "approve")}>{busy === inv.id ? "Working..." : "Approve and receive"}</button>
              <button className="secondary" disabled={busy !== null} onClick={() => decide(inv, "reject")}>Reject</button>
            </div>
          </header>
          <table>
            <thead><tr><th>SKU</th><th>Batch</th><th>Expiry</th><th className="num">Qty</th><th className="num">Unit cost</th><th className="num">Line total</th></tr></thead>
            <tbody>
              {inv.lines.map((l, i) => (
                <tr key={i}>
                  <td>{l.sku}</td><td>{l.batchNumber ?? "-"}</td><td>{l.expiryDate ?? "-"}</td>
                  <td className="num">{l.qty}</td><td className="num">{money(l.unitCost)}</td><td className="num">{money(l.qty * l.unitCost)}</td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr><td colSpan={5}>Lines total</td><td className="num">{money(inv.linesTotal)}</td></tr>
              <tr><td colSpan={5}>Medivy draft total (after its own tax and discount rules)</td><td className="num">{money(inv.medivyTotal)}</td></tr>
            </tfoot>
          </table>
        </article>
      ))}
    </section>
  )
}
