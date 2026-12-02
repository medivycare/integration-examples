import { useState } from "react"
import { FinancePage } from "./FinancePage"
import { PendingPage } from "./PendingPage"

export function App() {
  const [tab, setTab] = useState<"pending" | "finance">("pending")
  return (
    <main>
      <h1>Supplier invoice intake</h1>
      <nav>
        <button className={tab === "pending" ? "active" : ""} onClick={() => setTab("pending")}>Approvals</button>
        <button className={tab === "finance" ? "active" : ""} onClick={() => setTab("finance")}>Finance</button>
      </nav>
      {tab === "pending" ? <PendingPage /> : <FinancePage />}
    </main>
  )
}
