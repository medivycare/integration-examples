import { isApiError, MedivyApiError } from "@medivy/sdk"

/**
 * Where one logical write keeps its Idempotency-Key. The key lives in YOUR
 * storage: if the process dies after Medivy did the work but before you saw the
 * answer, the retry must be able to find the same key.
 */
export interface KeyStore {
  load(): string | null
  save(key: string): void
  clear(): void
}

/**
 * A 4xx is a FINAL answer, and Medivy stores it for 24 h under that key: sending
 * the same key again would replay the refusal even after you fixed its cause
 * (reopened the period, added the posting rule). So a refusal forgets the key and
 * the next attempt gets a new one. Not final: 5xx and connection errors (the
 * key is released or never claimed), 429, and 409 `idempotency_in_progress`.
 */
function isFinalRefusal(e: unknown): boolean {
  if (!(e instanceof MedivyApiError)) return false
  if (e.status === 429 || isApiError(e, "idempotency_in_progress")) return false
  return e.status >= 400 && e.status < 500
}

/** Generate-once, store-before-call, re-send-on-retry. */
export async function withStoredKey<T>(store: KeyStore, call: (idempotencyKey: string) => Promise<T>): Promise<T> {
  let key = store.load()
  if (!key) {
    key = crypto.randomUUID()
    store.save(key) // BEFORE the call
  }
  try {
    return await call(key)
  } catch (e) {
    if (isFinalRefusal(e)) store.clear()
    throw e
  }
}
