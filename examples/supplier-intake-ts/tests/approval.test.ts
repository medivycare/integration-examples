import { afterEach, expect, test } from "bun:test"
import { eq } from "drizzle-orm"
import { supplierInvoices } from "../src/server/db/schema"
import { runIntake } from "../src/server/intake"
import { CSV, setup } from "./helpers"

let env: ReturnType<typeof setup>
afterEach(() => env.medivy.stop())

async function queue() {
  env = setup()
  await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  const { data } = await (await env.app.request("/api/invoices")).json()
  return data as { id: string; invoiceNumber: string; medivyInvoiceId: string; linesTotal: number }[]
}

test("the pending list shows lines and totals", async () => {
  const list = await queue()
  expect(list.map((i) => i.invoiceNumber)).toEqual(["INV-1", "INV-2"])
  expect(list[0]!.linesTotal).toBe(20 * 4500 + 12 * 18500)
})

test("approve receives the goods with the INTAKE key and posts NO journal", async () => {
  const [inv] = await queue()
  const res = await env.post(`/api/invoices/${inv!.id}/approve`)
  expect(res.status).toBe(200)
  expect((await res.json()).data.journalStatus).toBe("none")

  const medivyInvoice = env.medivy.invoices.get(inv!.medivyInvoiceId)!
  expect(medivyInvoice.status).toBe("received")
  expect(medivyInvoice.journalStatus).toBe("none")
  expect(env.db.select().from(supplierInvoices).where(eq(supplierInvoices.id, inv!.id)).get()).toMatchObject({ status: "received" })
  expect((await (await env.app.request("/api/invoices")).json()).data).toHaveLength(1) // left the queue
})

test("approve survives a timeout: the stored receive key is re-sent and the receipt happens once", async () => {
  env = setup({ timeoutMs: 150 })
  await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  const [row] = env.db.select().from(supplierInvoices).all()

  env.medivy.holdNextAnswer = true
  const first = await env.post(`/api/invoices/${row!.id}/approve`)
  expect(first.status).toBe(504)
  expect((await first.json()).error.code).toBe("medivy_unreachable")
  const stored = env.db.select().from(supplierInvoices).where(eq(supplierInvoices.id, row!.id)).get()!
  expect(stored.status).toBe("pending_approval")
  expect(stored.receiveKey).toBeTruthy() // saved before the call

  env.medivy.releaseHeld()
  expect((await env.post(`/api/invoices/${row!.id}/approve`)).status).toBe(200)
  const receives = env.medivy.writes.filter((w) => w.path.endsWith("/receive"))
  expect(receives.map((w) => w.key)).toEqual([stored.receiveKey!, stored.receiveKey!])
  expect(receives[1]!.replayed).toBe(true)
})

test("reject is local: it leaves the queue and Medivy keeps the draft", async () => {
  const [inv] = await queue()
  expect((await env.post(`/api/invoices/${inv!.id}/reject`)).status).toBe(200)
  expect(env.medivy.invoices.get(inv!.medivyInvoiceId)!.status).toBe("draft")
  const again = await env.post(`/api/invoices/${inv!.id}/approve`)
  expect(again.status).toBe(409)
  expect((await again.json()).error.code).toBe("not_pending")
})

test("an unknown local id is a 404", async () => {
  await queue()
  expect((await env.post("/api/invoices/nope/approve")).status).toBe(404)
})
