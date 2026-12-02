// bun run products [search]: prints SKU and name of Medivy variants, to fill sample/supplier-invoices.csv.
import { loadConfig } from "../env"
import { createClients } from "../medivy"

const { intake } = createClients(loadConfig())
for await (const p of intake.products.listAll({ q: process.argv[2], isActive: true, limit: 100 })) {
  for (const v of p.variants) if (v.sku) console.log(`${v.sku}\t${p.name}${v.name ? ` (${v.name})` : ""}`)
}
