import type { ApiProblem } from "../shared/types"

/** A typed API error: the stable `code`, what to do about it, and the request id for support. */
export function ProblemBanner({ problem }: { problem: ApiProblem }) {
  return (
    <div className="problem" role="alert">
      <strong>
        <code>{problem.code}</code>
      </strong>
      <p>{problem.hint ?? problem.message}</p>
      {problem.requestId && <small>Medivy request id: {problem.requestId}</small>}
    </div>
  )
}
