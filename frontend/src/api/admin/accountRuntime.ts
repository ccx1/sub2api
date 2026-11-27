import { apiClient } from '../client'

export interface AccountRuntimeObservation {
  account_id: number
  status: 'unknown' | 'stale' | 'ready'
  source: 'process_local_scheduler_ewma'
  samples: number
  ttft_samples: number
  observed_at: string | null
  ttft_observed_at: string | null
  error_rate_ewma: number | null
  first_token_ms: number | null
}

export async function getAccountRuntimeObservations(ids: number[], signal?: AbortSignal) {
  const { data } = await apiClient.post<Record<number, AccountRuntimeObservation>>('/admin/accounts/runtime-observations', { account_ids: ids }, { signal })
  return data
}
