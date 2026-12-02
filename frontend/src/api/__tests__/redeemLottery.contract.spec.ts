import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { createI18n } from 'vue-i18n'
import apiClient from '@/api/client'
import adminRedeemAPI from '@/api/admin/redeem'
import redeemAPI from '@/api/redeem'
import zhDashboard from '@/i18n/locales/zh/dashboard'
import enDashboard from '@/i18n/locales/en/dashboard'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))

const originalAdapter = apiClient.defaults.adapter

describe('draw chance code contracts through the real HTTP client', () => {
  beforeEach(() => { localStorage.setItem('auth_token', 'isolated-redeem-test') })
  afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.removeItem('auth_token') })

  it.each([1, 10000])('generates a %i-chance code, redeems once, and reads its history', async count => {
    const requests: InternalAxiosRequestConfig[] = []
    let used = false
    let awardedChances = 0
    const code = { id: 6, code: 'DRAW-CHANCES-CODE', type: 'lottery_chances', value: count, status: 'unused' }
    apiClient.defaults.adapter = async config => {
      requests.push(config)
      let data: unknown
      if (config.url === '/admin/redeem-codes/generate' && config.method === 'post') {
        expect(JSON.parse(config.data)).toEqual({ count: 1, type: 'lottery_chances', value: count, expires_in_days: 7 })
        data = [code]
      } else if (config.url === '/redeem' && config.method === 'post') {
        expect(JSON.parse(config.data)).toEqual({ code: code.code })
        if (used) {
          throw new AxiosError('already used', 'ERR_BAD_REQUEST', config, undefined, {
            data: { code: 409, reason: 'REDEEM_CODE_USED', message: 'Code already used' },
            status: 409, statusText: 'Conflict', headers: {}, config
          })
        }
        used = true
        awardedChances += count
        data = { message: 'Redeemed', type: 'lottery_chances', value: count }
      } else if (config.url === '/redeem/history' && config.method === 'get') {
        expect(config.params).toMatchObject({ page: 1, page_size: 20 })
        data = { items: [{ ...code, status: 'used', used_at: '2026-11-27T00:00:00Z' }], total: 1, page: 1, page_size: 20, pages: 1 }
      } else {
        throw new Error(`Unexpected request: ${config.method} ${config.url}`)
      }
      return { data: { code: 0, data }, status: 200, statusText: 'OK', headers: {}, config }
    }

    expect((await adminRedeemAPI.generate(1, 'lottery_chances', count, undefined, undefined, 7))[0]).toMatchObject(code)
    expect(await redeemAPI.redeem(code.code)).toEqual({ message: 'Redeemed', type: 'lottery_chances', value: count })
    expect((await redeemAPI.getHistory(1, 20)).items[0]).toMatchObject({ type: 'lottery_chances', value: count, status: 'used' })
    await expect(redeemAPI.redeem(code.code)).rejects.toMatchObject({ status: 409, reason: 'REDEEM_CODE_USED' })
    expect(awardedChances).toBe(count)
    expect(requests).toHaveLength(4)
    for (const request of requests) expect(request.headers.get('Authorization')).toBe('Bearer isolated-redeem-test')
  })

  it.each([
    ['zh', zhDashboard, '已获得 7 次抽奖机会', '7 次'],
    ['en', enDashboard, 'Received 7 draw chances', '7 chances']
  ] as const)('renders the actual %s count translations', (locale, messages, success, count) => {
    const i18n = createI18n({ legacy: false, locale, messages: { [locale]: messages } })
    expect(i18n.global.t('redeem.lotteryChancesAdded', { count: 7 })).toBe(success)
    expect(i18n.global.t('redeem.drawChanceCount', { count: 7 })).toBe(count)
  })
})
