import { createHash, timingSafeEqual } from "node:crypto"
import type { MiddlewareHandler } from "hono"

const digest = (s: string) => createHash("sha256").update(s).digest()

/**
 * PLACEHOLDER auth: one shared secret, `Authorization: Bearer <APP_TOKEN>`.
 * Replace it with your real login/SSO and per-user roles (who may approve, who may
 * post journals). Hashing both sides first makes the compare constant-time for any length.
 */
export function requireToken(token: string | null): MiddlewareHandler {
  return async (c, next) => {
    if (token === null) return next() // ALLOW_INSECURE_DEV=1
    const given = /^Bearer (.+)$/.exec(c.req.header("authorization") ?? "")?.[1] ?? ""
    if (!timingSafeEqual(digest(given), digest(token))) {
      return c.json({ error: { code: "unauthorized", message: "Missing or wrong app token" } }, 401)
    }
    return next()
  }
}
