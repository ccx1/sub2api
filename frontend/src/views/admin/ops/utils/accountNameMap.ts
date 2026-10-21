import { accountsAPI } from '@/api/admin/accounts'
import { useAuthStore } from '@/stores/auth'

// 运维监控请求明细只带 account_id，账号名由前端用 lite 账号列表建映射；
// 缓存绑定当前登录会话，短期复用分页结果，避免切换身份后复用旧账号名。
const ACCOUNT_NAME_PAGE_SIZE = 1000
const ACCOUNT_NAME_CACHE_TTL_MS = 60_000
const ACCOUNT_NAME_MAX_PAGES = 1000

interface AccountNameCache {
  sessionKey: string
  expiresAt: number
  names?: Map<number, string>
  pending?: Promise<Map<number, string>>
}

let accountNameCache: AccountNameCache | null = null

function currentSessionKey(): string | null {
  const auth = useAuthStore()
  return auth.token && auth.user?.id ? `${auth.user.id}:${auth.user.role}:${auth.token}` : null
}

function assertCurrentSession(cache: AccountNameCache): void {
  if (cache !== accountNameCache || cache.sessionKey !== currentSessionKey()) {
    throw new Error('Account name request belongs to an expired session')
  }
}

async function loadAccountNames(cache: AccountNameCache): Promise<Map<number, string>> {
  const map = new Map<number, string>()
  for (let page = 1; page <= ACCOUNT_NAME_MAX_PAGES; page++) {
    assertCurrentSession(cache)
    const res = await accountsAPI.list(page, ACCOUNT_NAME_PAGE_SIZE, {
      lite: '1',
      include_scheduler_score: '0'
    })
    assertCurrentSession(cache)
    const total = res.total
    if (!Number.isFinite(total) || total < 0) throw new Error('Invalid account list total')
    const items = res.items || []
    const previousSize = map.size
    for (const item of items) map.set(item.id, item.name)
    if (map.size >= total) return map
    if (map.size === previousSize) throw new Error('Account pagination stopped before completion')
  }
  throw new Error('Account pagination exceeded the page limit')
}

export async function getAccountNameMap(force = false): Promise<Map<number, string>> {
  const sessionKey = currentSessionKey()
  if (!sessionKey) {
    accountNameCache = null
    return new Map()
  }
  if (accountNameCache?.sessionKey !== sessionKey) {
    accountNameCache = { sessionKey, expiresAt: 0 }
  }
  const cache = accountNameCache!
  if (!force && cache.names && cache.expiresAt > Date.now()) return cache.names
  const pending = cache.pending ?? (cache.pending = loadAccountNames(cache))
  try {
    const names = await pending
    assertCurrentSession(cache)
    cache.names = names
    cache.expiresAt = Date.now() + ACCOUNT_NAME_CACHE_TTL_MS
    return names
  } finally {
    if (cache.pending === pending) cache.pending = undefined
  }
}

export function resetAccountNameCacheForTests() {
  accountNameCache = null
}
