import { useState } from "react"
import type { ApiProblem } from "../shared/types"
import { ProblemError } from "./api"

/** Runs one button action; keeps its error as a typed problem and the busy flag. */
export function useAction() {
  const [busy, setBusy] = useState<string | null>(null)
  const [problem, setProblem] = useState<ApiProblem | null>(null)
  async function run<T>(id: string, fn: () => Promise<T>): Promise<T | undefined> {
    setBusy(id)
    setProblem(null)
    try {
      return await fn()
    } catch (e) {
      setProblem(e instanceof ProblemError ? e.problem : { code: "network_error", message: String(e) })
    } finally {
      setBusy(null)
    }
  }
  return { busy, problem, run }
}
