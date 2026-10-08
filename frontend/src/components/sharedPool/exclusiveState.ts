import type { SharedExclusiveState } from '@/api/sharedPool'

export function exclusiveEntitlementActive(state?: SharedExclusiveState | null, now = Date.now()): boolean {
  if (!state?.selected || state.revoked_at) return false
  // 兼容旧响应将分组停用混入 active 的情况；权益锁定以到期和撤销为准。
  const expires = state.expires_at ? Date.parse(state.expires_at) : NaN
  return Number.isFinite(expires) ? expires > now : state.active
}

export function exclusiveStatusKey(state: SharedExclusiveState): string {
  if (state.revoked_at) return 'sharedPool.exclusive.revoked'
  if (exclusiveEntitlementActive(state)) return 'sharedPool.exclusive.active'
  if (state.expires_at && Date.parse(state.expires_at) <= Date.now()) return 'sharedPool.exclusive.expired'
  return 'sharedPool.exclusive.pending'
}
