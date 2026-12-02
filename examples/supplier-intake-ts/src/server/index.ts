import { serveStatic } from "hono/bun"
import { Hono } from "hono"
import { createApp } from "./app"
import { openDb } from "./db"
import { loadConfig, requireAppToken } from "./env"
import { createClients } from "./medivy"

const config = loadConfig()
const api = createApp({ db: openDb(config.databasePath), clients: createClients(config), outletId: config.outletId, appToken: requireAppToken(config) })

// `bun run build` puts the React page in ./dist; in development run `bun run dev:web` (Vite proxies /api here).
const server = new Hono().route("/", api).use("*", serveStatic({ root: "./dist" })).get("*", serveStatic({ path: "./dist/index.html" }))

Bun.serve({ port: config.port, fetch: server.fetch })
console.log(`Supplier intake on http://localhost:${config.port}`)
