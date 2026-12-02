import { MedivyClient, type MedivyClientOptions } from "@medivy/sdk"
import type { Config } from "./env"

/**
 * Two keys, two clients: least privilege.
 *   intake  : purchase:read, purchase:write, catalog:read. Cannot journal.
 *   finance : purchase:read, accounting:write. Cannot create or receive.
 * Medivy answers 403 `insufficient_scope` when a client steps outside its scopes.
 */
export interface MedivyClients {
  intake: MedivyClient
  finance: MedivyClient
}

export function createClients(config: Pick<Config, "apiUrl" | "intakeKey" | "financeKey">, options: MedivyClientOptions = {}): MedivyClients {
  const shared = { baseUrl: config.apiUrl, userAgent: "supplier-intake-example", ...options }
  return {
    intake: new MedivyClient({ ...shared, apiKey: config.intakeKey }),
    finance: new MedivyClient({ ...shared, apiKey: config.financeKey }),
  }
}
