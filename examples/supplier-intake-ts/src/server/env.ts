export interface Config {
  apiUrl: string
  intakeKey: string
  financeKey: string
  outletId: string
  databasePath: string
  port: number
}

const REQUIRED = ["MEDIVY_API_URL", "MEDIVY_INTAKE_API_KEY", "MEDIVY_FINANCE_API_KEY", "MEDIVY_OUTLET_ID"] as const

export function loadConfig(env: Record<string, string | undefined> = process.env): Config {
  const missing = REQUIRED.filter((name) => !env[name])
  if (missing.length) throw new Error(`Missing ${missing.join(", ")}. Copy .env.example to .env and fill it in.`)
  return {
    apiUrl: env.MEDIVY_API_URL!,
    intakeKey: env.MEDIVY_INTAKE_API_KEY!,
    financeKey: env.MEDIVY_FINANCE_API_KEY!,
    outletId: env.MEDIVY_OUTLET_ID!,
    databasePath: env.DATABASE_PATH ?? "./intake.db",
    port: Number(env.PORT ?? 3000),
  }
}
