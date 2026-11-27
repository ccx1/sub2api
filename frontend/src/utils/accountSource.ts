export type AccountSource = 'exclusive' | 'shared' | 'platform'

export function getAccountSource(extra?: Record<string, unknown> | null): AccountSource {
  const exclusive = extra?.exclusive_mode === true || extra?.exclusive_mode === 'true'
  if (exclusive) return 'exclusive'
  return extra?.shared_pool_owner_id != null ? 'shared' : 'platform'
}
