import { Hono } from "hono"
import type { Db } from "./db"
import { requireToken } from "./auth"
import { toProblem } from "./errors"
import * as invoices from "./invoices"
import type { MedivyClients } from "./medivy"

export interface AppDeps {
  db: Db
  clients: MedivyClients
  outletId: string
  /** shared secret for every /api route; null = no check (ALLOW_INSECURE_DEV=1) */
  appToken: string | null
}

/** The JSON API the React page calls. Handlers only parse, call and map. */
export function createApp({ db, clients, outletId, appToken }: AppDeps) {
  return new Hono()
    .use("/api/*", requireToken(appToken))
    .onError((e, c) => {
      const { status, problem } = toProblem(e)
      return c.json({ error: problem }, status as 400)
    })
    // Approval queue (INTAKE key)
    .get("/api/invoices", (c) => c.json({ data: invoices.listInvoices(db, "pending_approval") }))
    .post("/api/invoices/:id/approve", async (c) => c.json({ data: await invoices.approve(db, clients.intake, c.req.param("id")) }))
    .post("/api/invoices/:id/reject", (c) => c.json({ data: invoices.reject(db, c.req.param("id")) }))
    // Finance (FINANCE key)
    .get("/api/finance/invoices", async (c) => c.json({ data: await invoices.listUnjournaled(clients.finance, outletId) }))
    .post("/api/finance/invoices/:id/journal", async (c) => c.json({ data: await invoices.postJournal(db, clients.finance, c.req.param("id")) }))
}
