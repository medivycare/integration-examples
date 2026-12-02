import { Database } from "bun:sqlite"
import { drizzle } from "drizzle-orm/bun-sqlite"
import { migrate } from "drizzle-orm/bun-sqlite/migrator"
import * as schema from "./schema"

export type Db = ReturnType<typeof openDb>

/** Opens the SQLite file (":memory:" in tests) and applies ./drizzle migrations: no setup step. */
export function openDb(path: string) {
  const db = drizzle(new Database(path, { create: true }), { schema })
  migrate(db, { migrationsFolder: new URL("../../../drizzle", import.meta.url).pathname })
  return db
}
