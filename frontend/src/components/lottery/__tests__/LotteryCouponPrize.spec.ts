import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import LotteryPrizeGrid from '../LotteryPrizeGrid.vue'
import LotteryPrizeCarousel from '../LotteryPrizeCarousel.vue'
import LotteryResultDialog from '../LotteryResultDialog.vue'
import type { DrawBatch, PublicPrize } from '@/features/lottery/types'
import zhLottery from '@/i18n/locales/zh/lottery'
import enLottery from '@/i18n/locales/en/lottery'
import zhCoupon from '@/i18n/locales/zh/coupon'
import enCoupon from '@/i18n/locales/en/coupon'

enableAutoUnmount(afterEach)
vi.mock('@/api/lottery', () => ({ default: { getRecords: vi.fn() } }))
const prize: PublicPrize = { id: 'coupon-prize', name: '惊喜奖励', type: 'coupon', amount: 0,
  group_id: null, group_name: '', days: 0, fragment_count: 0, description: '', stock: null,
  coupon_template_id: 7, coupon_name: '充值满减券' }
const global = (locale = 'zh') => ({ plugins: [createI18n({ legacy: false, locale,
  messages: { zh: { lottery: zhLottery, coupon: zhCoupon }, en: { lottery: enLottery, coupon: enCoupon } } })],
stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } })
const batch = (status: 'pending' | 'fulfilled'): DrawBatch => ({ id: 'batch', count: 1, replayed: false,
  account: {} as DrawBatch['account'], results: [{ id: 1, batch_id: 'batch', masked_account: 'u***', drawn_at: '2026-12-10T00:00:00Z',
    prize, won: true, status, config_version: 2 }] })

describe('lottery coupon presentation', () => {
  it.each(['zh', 'en'])('resolves coupon reward and issuance source labels in %s', locale => {
    const grid = mount(LotteryPrizeGrid, { props: { prizes: [prize] }, global: global(locale) })
    expect(grid.text()).toContain(locale === 'zh' ? '充值满减券 · 1 张' : '充值满减券 · 1 coupon')
    expect(grid.text()).not.toContain('lottery.user.couponPrize')
    const result = mount(LotteryResultDialog, { props: { show: true, batch: batch('fulfilled'), canRepeat: false }, global: global(locale) })
    expect(result.get('[data-testid="coupon-delivered"]').text()).toContain(locale === 'zh' ? '优惠券已存入账户' : 'The coupon is in your account')
    expect(result.get('[data-testid="coupon-delivered"] a').attributes('href')).toBe('/coupons')
    const messages = locale === 'zh' ? zhCoupon : enCoupon
    expect(messages.sources.lottery).toBe(locale === 'zh' ? '抽奖获得' : 'Lucky draw')
  })

  it('shows the named coupon in the carousel and does not claim a pending reward has arrived', () => {
    const carousel = mount(LotteryPrizeCarousel, { props: { prizes: [prize], rows: 2 }, global: global() })
    expect(carousel.text()).toContain('充值满减券 · 1 张')
    const result = mount(LotteryResultDialog, { props: { show: true, batch: batch('pending'), canRepeat: false }, global: global() })
    expect(result.text()).toContain('待发放')
    expect(result.find('[data-testid="coupon-delivered"]').exists()).toBe(false)
    expect(result.text()).not.toContain('已存入账户')
  })
})
