import { afterEach, expect, test } from "bun:test"
import { journalKeys } from "../src/server/db/schema"
import { runIntake } from "../src/server/intake"
import { CSV, setup } from "./helpers"

let env: ReturnType<typeof setup>
afterEach(() => env.medivy.stop())

/** Intake + approve INV-1, so Medivy holds one received invoice with journalStatus "none". */
async function receivedInvoice() {
  env = setup()
  await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  const { data } = await (await env.app.request("/api/invoices")).json()
  await env.post(`/api/invoices/${data[0].id}/approve`)
  return data[0].medivyInvoiceId as string
}
const journal = (id: string) => env.post(`/api/finance/invoices/${id}/journal`)
const problem = async (res: Response) => (await res.json()).error

test("finance lists received invoices that are not in the ledger yet (status=received, journalStatus=none)", async () => {
  const id = await receivedInvoice()
  const { data } = await (await env.app.request("/api/finance/invoices")).json()
  expect(data.map((i: { id: string }) => i.id)).toEqual([id]) // INV-2 is still a draft
})

test("Post journal uses the FINANCE key and takes the invoice off the list", async () => {
  const id = await receivedInvoice()
  const res = await journal(id)
  expect(res.status).toBe(200)
  expect((await res.json()).data).toMatchObject({ id, journalStatus: "posted", journalEntryId: `jrn-${id}` })
  expect((await (await env.app.request("/api/finance/invoices")).json()).data).toEqual([])
  expect(env.db.select().from(journalKeys).all()).toHaveLength(1) // the key stays with the record
})

test("a second click re-sends the same key: Medivy replays the first answer, nothing is posted twice", async () => {
  const id = await receivedInvoice()
  await journal(id)
  expect((await journal(id)).status).toBe(200)
  const posts = env.medivy.writes.filter((w) => w.path.endsWith("/journal"))
  expect(posts.map((w) => w.replayed)).toEqual([false, true])
})

test("already_journaled (posted elsewhere, e.g. in the dashboard)", async () => {
  await receivedInvoice()
  const inv = env.medivy.seed({ id: "pin-posted", journalStatus: "posted", journalEntryId: "jrn-9" })
  const res = await journal(inv.id)
  expect(res.status).toBe(409)
  expect(await problem(res)).toMatchObject({ code: "already_journaled", hint: expect.stringContaining("jrn-9"), requestId: expect.stringMatching(/^req_/) })
})

test("accounting_period_closed names the date, and a retry after fixing it works (new key after a refusal)", async () => {
  const id = await receivedInvoice()
  env.medivy.closedPeriod = true
  const res = await journal(id)
  expect(res.status).toBe(422)
  const error = await problem(res)
  expect(error.code).toBe("accounting_period_closed")
  expect(error.hint).toContain("2026-11-28")
  expect(env.db.select().from(journalKeys).all()).toHaveLength(0) // a final refusal forgets its key

  env.medivy.closedPeriod = false // finance opens the period
  expect((await journal(id)).status).toBe(200) // would replay the stored 422 had the key been re-sent
  const keys = env.medivy.writes.filter((w) => w.path.endsWith("/journal")).map((w) => w.key)
  expect(new Set(keys).size).toBe(2)
})

test("posting_rule_missing", async () => {
  const id = await receivedInvoice()
  env.medivy.postingRuleMissing = true
  const res = await journal(id)
  expect(res.status).toBe(422)
  expect(await problem(res)).toMatchObject({ code: "posting_rule_missing", hint: expect.stringContaining("Accounting > Rules") })
})

test("consignment_invoice", async () => {
  await receivedInvoice()
  const inv = env.medivy.seed({ id: "pin-consign", type: "consignment" })
  const res = await journal(inv.id)
  expect(res.status).toBe(422)
  expect((await problem(res)).code).toBe("consignment_invoice")
})

test("invoice_not_received", async () => {
  await receivedInvoice()
  const draft = env.medivy.seed({ id: "pin-draft", status: "draft" })
  const res = await journal(draft.id)
  expect(res.status).toBe(422)
  expect((await problem(res)).code).toBe("invoice_not_received")
})
