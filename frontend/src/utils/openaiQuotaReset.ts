const pending = new Map<number, string>()
const storageKey = (id: number) => `openai-quota-reset:${id}`

export function pendingQuotaResetKey(id: number): string | undefined {
  if (pending.has(id)) return pending.get(id)
  try {
    const key = sessionStorage.getItem(storageKey(id))
    if (key) { pending.set(id, key); return key }
  } catch { /* 存储不可用时保留当前页面内的幂等标识。 */ }
  return undefined
}

export function beginQuotaReset(id: number): string {
  const existing = pendingQuotaResetKey(id)
  if (existing) return existing
  const key = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`
  pending.set(id, key)
  try { sessionStorage.setItem(storageKey(id), key) } catch { /* 同上。 */ }
  return key
}

export function finishQuotaReset(id: number): void {
  pending.delete(id)
  try { sessionStorage.removeItem(storageKey(id)) } catch { /* 同上。 */ }
}

export function quotaResetUnconfirmed(error: unknown): boolean {
  const value = error as { status?: number; reason?: string; code?: string }
  return !value?.status || value.status >= 500 || value.reason === 'OPENAI_QUOTA_RESET_UNCONFIRMED'
    || value.reason === 'IDEMPOTENCY_IN_PROGRESS'
}
