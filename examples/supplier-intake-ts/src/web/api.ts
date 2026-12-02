import type { ApiProblem } from "../shared/types"

/** An error answer of the local API: `{ error: ApiProblem }`. */
export class ProblemError extends Error {
  constructor(readonly problem: ApiProblem) {
    super(problem.message)
  }
}

// The app token lives in memory only (never localStorage): a reload asks again.
let token = ""
export const setToken = (t: string) => { token = t }

export async function api<T>(path: string, method: "GET" | "POST" = "GET"): Promise<T> {
  const res = await fetch(path, { method, headers: { authorization: `Bearer ${token}` } })
  const body = await res.json().catch(() => null)
  if (!res.ok) throw new ProblemError(body?.error ?? { code: "http_error", message: `HTTP ${res.status}` })
  return body.data as T
}
