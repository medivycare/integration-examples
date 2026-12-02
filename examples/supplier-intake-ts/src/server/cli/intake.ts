// bun run intake <file.csv>: CSV lines -> DRAFT purchase invoices in Medivy + local approval queue.
import { loadConfig } from "../env"
import { openDb } from "../db"
import { runIntake } from "../intake"
import { createClients } from "../medivy"

const file = process.argv[2]
if (!file) {
  console.error("usage: bun run intake <file.csv>")
  process.exit(2)
}

const config = loadConfig()
const report = await runIntake(openDb(config.databasePath), createClients(config).intake, config.outletId, await Bun.file(file).text())

for (const [title, items] of [["Created (pending approval)", report.created], ["Already queued", report.alreadyQueued], ["Interrupted, rerun to resume", report.interrupted]] as const) {
  if (items.length) console.log(`${title}:\n${items.map((i) => `  ${i}`).join("\n")}`)
}
if (report.problems.length) console.error(`Problems:\n${report.problems.map((p) => `  ${p}`).join("\n")}`)
process.exit(report.problems.length || report.interrupted.length ? 1 : 0)
