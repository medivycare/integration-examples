import { useState } from "react"
import { FinancePage } from "./FinancePage"
import { PendingPage } from "./PendingPage"
import { TokenGate } from "./TokenGate"

export function App() {
  const [tab, setTab] = useState<"pending" | "finance">("pending")
  return (
    <main>
      <h1>Supplier invoice intake</h1>
      <nav>
        <button className={tab === "pending" ? "active" : ""} onClick={() => setTab("pending")}>Approvals</button>
        <button className={tab === "finance" ? "active" : ""} onClick={() => setTab("finance")}>Finance</button>
      </nav>
      <TokenGate>{tab === "pending" ? <PendingPage /> : <FinancePage />}</TokenGate>
    </main>
  )
}
