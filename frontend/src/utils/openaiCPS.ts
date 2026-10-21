import type { Account } from '@/types'

type CPSAccount = Pick<Account, 'platform' | 'type' | 'parent_account_id' | 'credentials' | 'credentials_status'>
export type OpenAICPSPatch = { openai_cps_enabled?: boolean; openai_cps_ticket_enabled?: boolean }

export function supportsOpenAICPS(account: CPSAccount | null | undefined): boolean {
  if (!account || account.platform !== 'openai' || !['oauth', 'setup-token'].includes(account.type) || account.parent_account_id != null) return false
  const credentials = account.credentials
  if (!credentials && !account.credentials_status) return false
  if (['auth_mode', 'openai_auth_mode'].some(key =>
    account.credentials_status?.[`has_${key}`] === true && typeof credentials?.[key] !== 'string'
  )) return false
  return ![credentials?.auth_mode, credentials?.openai_auth_mode].some(mode =>
    typeof mode === 'string' && ['agentidentity', 'personalaccesstoken', 'personal_access_token'].includes(mode.trim().toLowerCase())
  )
}

export function openAICPSPatch(enabled?: boolean, ticketEnabled?: boolean): OpenAICPSPatch {
  return {
    ...(enabled === undefined ? {} : { openai_cps_enabled: enabled }),
    ...(ticketEnabled === undefined ? {} : { openai_cps_ticket_enabled: ticketEnabled })
  }
}
