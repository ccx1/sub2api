import { apiClient } from '@/api/client'

export interface TicketAccountCoverage {
  started_at: string
  updated_at: string
  ready_seconds: number
  missing_seconds: number
  percent: number | null
}

export interface TicketCoverage {
  accounts: Record<string, TicketAccountCoverage>
  account_count: number
  average_percent: number | null
  sample_interval_seconds: number
}

export async function getTicketCoverage(signal?: AbortSignal): Promise<TicketCoverage> {
  const { data } = await apiClient.get<TicketCoverage>('/admin/accounts/codex-ticket-coverage', { signal })
  return data
}
