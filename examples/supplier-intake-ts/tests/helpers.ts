import { createApp } from "../src/server/app"
import { openDb } from "../src/server/db"
import { createClients } from "../src/server/medivy"
import { FakeMedivy, KEYS, OUTLET_ID } from "./fake-medivy"

export const CSV = `supplierId,invoiceNumber,invoiceDate,dueDate,sku,qty,unitCost,batchNumber,expiryDate
con-1,INV-1,2026-11-28,2026-12-28,PARA-500-10,20,4500,B1,2028-10-31
con-1,INV-1,2026-11-28,2026-12-28,AMOX-500-10,12,18500,B2,2028-08-31
con-2,INV-2,2026-11-29,2026-12-14,ORS-SACHET-10,40,9800,B3,2028-11-30
`

/** A fresh fake Medivy, an in-memory DB, and the app wired to both. `clientOptions` tune the SDK (timeouts, retries). */
export const APP_TOKEN = "test-token"

export function setup(clientOptions = {}) {
  const medivy = new FakeMedivy()
  const db = openDb(":memory:")
  const config = { apiUrl: medivy.url, intakeKey: KEYS.intake.key, financeKey: KEYS.finance.key }
  // maxRetries 0: the tests drive the retry themselves, as a crashed-and-restarted process would
  const clients = createClients(config, { maxRetries: 0, ...clientOptions })
  const app = createApp({ db, clients, outletId: OUTLET_ID, appToken: APP_TOKEN })
  const auth = { authorization: `Bearer ${APP_TOKEN}` }
  const get = (path: string) => app.request(path, { headers: auth })
  const post = (path: string) => app.request(path, { method: "POST", headers: auth })
  return { medivy, db, clients, app, get, post }
}
