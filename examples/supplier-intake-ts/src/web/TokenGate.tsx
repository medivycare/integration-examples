import { useState, type ReactNode } from "react"
import { setToken } from "./api"

/**
 * Placeholder for real sign-in: asks for APP_TOKEN and keeps it in memory.
 * (Not checked here: a wrong token shows up as a 401 banner on the first request.)
 */
export function TokenGate({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false)
  if (ready) return children
  return (
    <form className="card" onSubmit={(e) => { e.preventDefault(); setToken(new FormData(e.currentTarget).get("token") as string); setReady(true) }}>
      <label>App token (APP_TOKEN) <input name="token" type="password" autoFocus required /></label>{" "}
      <button>Continue</button>
    </form>
  )
}
