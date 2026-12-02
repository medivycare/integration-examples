import { afterEach, expect, test } from "bun:test"
import { isApiError, MedivyConnectionError } from "@medivy/sdk"
import { eq } from "drizzle-orm"
import { supplierInvoices } from "../src/server/db/schema"
import { parseCsv } from "../src/server/csv"
import { loadSkuMap, planInvoices, runIntake } from "../src/server/intake"
import { SKUS } from "./fake-medivy"
import { CSV, setup } from "./helpers"

let env: ReturnType<typeof setup>
afterEach(() => env.medivy.stop())

test("groups CSV rows into one invoice per (supplier, invoiceNumber) and resolves SKUs to variants", async () => {
  env = setup()
  const skus = await loadSkuMap(env.clients.intake)
  const { invoices, problems } = planInvoices(parseCsv(CSV), skus)
  expect(problems).toEqual([])
  expect(invoices.map((i) => [i.supplierId, i.invoiceNumber, i.lines.length])).toEqual([["con-1", "INV-1", 2], ["con-2", "INV-2", 1]])
  expect(invoices[0]!.lines[0]).toMatchObject({ sku: "PARA-500-10", variantId: SKUS["PARA-500-10"], qty: 20, unitCost: 4500, batchNumber: "B1" })
})

test("an unknown SKU holds back its whole invoice and is reported", () => {
  const bad = CSV.replace("AMOX-500-10", "NOPE-1")
  const { invoices, problems } = planInvoices(parseCsv(bad), new Map(Object.entries(SKUS).map(([k, v]) => [k.toLowerCase(), v])))
  expect(invoices.map((i) => i.invoiceNumber)).toEqual(["INV-2"])
  expect(problems[0]).toContain('unknown SKU "NOPE-1"')
})

test("intake creates DRAFTS in Medivy and queues them as pending_approval with their keys", async () => {
  env = setup()
  const report = await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  expect(report.created).toEqual(["con-1/INV-1", "con-2/INV-2"])
  const rows = env.db.select().from(supplierInvoices).all()
  expect(rows).toHaveLength(2)
  for (const row of rows) {
    expect(row.status).toBe("pending_approval")
    expect(env.medivy.invoices.get(row.medivyInvoiceId!)!.status).toBe("draft")
    expect(env.medivy.writes.find((w) => w.key === row.createKey)).toBeDefined() // the stored key is the one sent
  }
})

test("running the same CSV again creates nothing new", async () => {
  env = setup()
  await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  const again = await runIntake(env.db, env.clients.intake, "otl-1", CSV)
  expect(again.alreadyQueued).toHaveLength(2)
  expect(env.medivy.invoices.size).toBe(2)
})

test("a timeout is retried with the SAME Idempotency-Key and Medivy holds one invoice", async () => {
  env = setup({ timeoutMs: 150 })
  const one = CSV.split("\n").slice(0, 3).join("\n") + "\n" // INV-1 only
  env.medivy.holdNextAnswer = true // Medivy creates the draft but the answer never arrives in time
  const first = await runIntake(env.db, env.clients.intake, "otl-1", one)
  expect(first.interrupted).toEqual(["con-1/INV-1"])
  const [row] = env.db.select().from(supplierInvoices).all()
  expect(row!.status).toBe("creating") // key stored before the call, id still unknown
  expect(env.medivy.invoices.size).toBe(1)

  env.medivy.releaseHeld()
  const second = await runIntake(env.db, env.clients.intake, "otl-1", one) // "restart" and rerun
  expect(second.created).toEqual(["con-1/INV-1"])
  expect(env.medivy.invoices.size).toBe(1)
  const keys = env.medivy.writes.map((w) => w.key)
  expect(keys).toEqual([row!.createKey, row!.createKey]) // same key twice
  expect(env.medivy.writes[1]!.replayed).toBe(true)
  expect(env.db.select().from(supplierInvoices).where(eq(supplierInvoices.id, row!.id)).get()!.status).toBe("pending_approval")
})

test("a refused create (4xx) forgets the local row so a fixed rerun starts clean", async () => {
  env = setup()
  const report = await runIntake(env.db, env.clients.intake, "otl-OTHER", CSV)
  expect(report.problems[0]).toContain("outlet_not_allowed")
  expect(env.db.select().from(supplierInvoices).all()).toHaveLength(0)
})

test("least privilege: the intake key cannot post a journal", async () => {
  env = setup()
  const inv = env.medivy.seed({ id: "pin-x" })
  const err = await env.clients.intake.purchaseInvoices.journal(inv.id, { idempotencyKey: "k" }).catch((e) => e)
  expect(isApiError(err, "insufficient_scope")).toBe(true)
  expect(err).not.toBeInstanceOf(MedivyConnectionError)
  expect(inv.journalStatus).toBe("none")
})
