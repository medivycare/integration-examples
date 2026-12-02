import { afterEach, expect, test } from "bun:test"
import { createApp } from "../src/server/app"
import { loadConfig, requireAppToken } from "../src/server/env"
import { runIntake } from "../src/server/intake"
import { OUTLET_ID } from "./fake-medivy"
import { APP_TOKEN, CSV, setup } from "./helpers"

let env: ReturnType<typeof setup>
afterEach(() => env.medivy.stop())

const routes = [
  ["GET", "/api/invoices"],
  ["POST", "/api/invoices/x/approve"],
  ["POST", "/api/invoices/x/reject"],
  ["GET", "/api/finance/invoices"],
  ["POST", "/api/finance/invoices/x/journal"],
] as const

test("every /api route is 401 without the token or with a wrong one", async () => {
  env = setup()
  for (const [method, path] of routes) {
    expect((await env.app.request(path, { method })).status).toBe(401)
    expect((await env.app.request(path, { method, headers: { authorization: "Bearer nope" } })).status).toBe(401)
    expect((await env.app.request(path, { method, headers: { authorization: APP_TOKEN } })).status).toBe(401) // no "Bearer "
  }
  expect(env.medivy.writes).toEqual([]) // nothing reached Medivy
})

test("with the token the API answers", async () => {
  env = setup()
  expect((await env.get("/api/invoices")).status).toBe(200)
})

test("the intake CLI path does not need the token", async () => {
  env = setup()
  const report = await runIntake(env.db, env.clients.intake, OUTLET_ID, CSV) // no HTTP, no APP_TOKEN
  expect(report.created).toHaveLength(2)
})

test("without a token (appToken null) the API is open, but only when started that way", async () => {
  env = setup()
  const open = createApp({ db: env.db, clients: env.clients, outletId: OUTLET_ID, appToken: null })
  expect((await open.request("/api/invoices")).status).toBe(200)
})

test("loadConfig does not need APP_TOKEN (CLIs), the server does unless ALLOW_INSECURE_DEV=1", () => {
  const base = { MEDIVY_API_URL: "http://x", MEDIVY_INTAKE_API_KEY: "a", MEDIVY_FINANCE_API_KEY: "b", MEDIVY_OUTLET_ID: "o" }
  expect(() => requireAppToken(loadConfig(base))).toThrow("APP_TOKEN")
  expect(requireAppToken(loadConfig({ ...base, ALLOW_INSECURE_DEV: "1" }))).toBeNull()
  expect(requireAppToken(loadConfig({ ...base, APP_TOKEN: "s3cret" }))).toBe("s3cret")
})
