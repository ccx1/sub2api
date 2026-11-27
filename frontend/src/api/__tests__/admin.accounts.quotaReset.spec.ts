import { expect, it, vi } from 'vitest'

const { post } = vi.hoisted(() => ({ post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { post } }))
import { resetOpenAIQuota } from '@/api/admin/accounts'

it('passes the confirmation ID without changing the reset response', async () => {
  const result = { code: 'ok', windows_reset: 2, cache_refreshed: false, account_state_recovered: true }
  post.mockResolvedValue({ data: result })
  expect(await resetOpenAIQuota(42, 'same-confirmation')).toEqual(result)
  expect(post).toHaveBeenCalledWith('/admin/openai/accounts/42/reset-quota', undefined, {
    timeout: 90_000, headers: { 'Idempotency-Key': 'same-confirmation' }
  })
})
