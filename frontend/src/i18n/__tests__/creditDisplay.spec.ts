import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { i18n, loadLocaleMessages } from '@/i18n'
import { setCreditDisplayAudience, setCreditDisplayLocale, setCreditDisplaySettings } from '@/utils/creditDisplay'

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayAudience('user'); i18n.global.locale.value = 'en'; setCreditDisplayLocale('en') })

describe('credit display translations', () => {
  it('renames balance headings using the configured unit, including scope and custom names', async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    setCreditDisplayLocale('zh')
    const currentKeys = ['payment.currentBalance', 'redeem.currentBalance', 'admin.users.currentBalance']
    for (const key of currentKeys) expect(i18n.global.t(key)).toBe('当前余额')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'users' })
    for (const key of currentKeys) expect(i18n.global.t(key)).toBe('当前💎')
    expect(i18n.global.t('payment.creditedBalance')).toBe('到账💎')
    expect(i18n.global.t('lottery.user.purchaseBalance', { amount: '12.50' })).toBe('当前💎：💎12.50')
    expect(i18n.global.t('keyUsage.walletBalance')).toBe('钱包💎')
    expect(i18n.global.t('admin.usage.billingTypeBalance')).toBe('钱包💎')
    expect(i18n.global.t('payment.admin.userBalance')).toBe('用户💎')
    expect(i18n.global.t('dashboard.balance')).toBe('💎')
    expect(i18n.global.t('profile.accountBalance')).toBe('账户💎')
    expect(i18n.global.t('common.availableBalance')).toBe('可用💎')
    expect(i18n.global.t('common.frozenBalance')).toBe('冻结💎')
    expect(i18n.global.t('common.totalBalance')).toBe('总💎')
    expect(i18n.global.t('redeem.newBalance')).toBe('新💎')
    setCreditDisplaySettings({ mode: 'points', scope: 'users' })
    for (const key of currentKeys) expect(i18n.global.t(key)).toBe('当前积分')
    setCreditDisplaySettings({ mode: 'custom', scope: 'users', name: '星光', symbol: '★', position: 'suffix' })
    for (const key of currentKeys) expect(i18n.global.t(key)).toBe('当前星光')
    expect(i18n.global.t('profile.balanceNotify.title')).toBe('星光不足提醒')
    setCreditDisplayAudience('admin')
    for (const key of currentKeys) expect(i18n.global.t(key)).toBe('当前余额')
    expect(i18n.global.t('common.balance')).toBe('余额')
    expect(i18n.global.t('common.frozenBalance')).toBe('冻结金额')
    expect(i18n.global.t('admin.usage.billingTypeBalance')).toBe('钱包余额')
    expect(i18n.global.t('payment.admin.userBalance')).toBe('用户余额')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'all' })
    expect(i18n.global.t('admin.users.currentBalance')).toBe('当前💎')
    await loadLocaleMessages('en')
    i18n.global.locale.value = 'en'
    setCreditDisplayLocale('en')
    expect(i18n.global.t('payment.currentBalance')).toBe('Current 💎')
  })
  it('uses USD on admin pages for user-only scope and follows all-page scope', async () => {
    await loadLocaleMessages('en')
    i18n.global.locale.value = 'en'
    setCreditDisplayLocale('en')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'users' })
    setCreditDisplayAudience('admin')
    expect(i18n.global.t('keys.quotaAmount')).toBe('Quota Amount (USD)')
    expect(i18n.global.t('creditDisplay.amount', { amount: '1.25' })).toBe('$1.25')
    setCreditDisplayAudience('user')
    expect(i18n.global.t('keys.quotaAmount')).toBe('Quota Amount (Diamonds)')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'all' })
    setCreditDisplayAudience('admin')
    expect(i18n.global.t('creditDisplay.amount', { amount: '1.25' })).toBe('💎1.25')
  })
  it('switches loaded labels and interpolated amounts including suffixes', async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    setCreditDisplayLocale('zh')
    setCreditDisplaySettings({ mode: 'diamond' })
    await nextTick()
    expect(i18n.global.t('keys.quotaAmount')).toBe('额度金额 (钻石)')
    expect(i18n.global.t('sharedPool.transferredSuccess', { amount: '3.2500' })).toBe('已转入站内余额：💎3.2500')
    expect(i18n.global.t('lottery.user.balancePrize', { amount: '0.00000001' })).toBe('💎0.00000001 余额')
    setCreditDisplaySettings({ mode: 'custom', name: '星光', symbol: '★', position: 'suffix' })
    await nextTick()
    expect(i18n.global.t('sharedPool.transferredSuccess', { amount: '3.2500' })).toBe('已转入站内余额：3.2500 ★')
    expect(i18n.global.t('keys.quotaAmount')).toBe('额度金额 (星光)')
    await loadLocaleMessages('en')
    i18n.global.locale.value = 'en'
    setCreditDisplayLocale('en')
    setCreditDisplaySettings({ mode: 'points' })
    expect(i18n.global.t('keys.quotaAmount')).toBe('Quota Amount (Points)')
  })
})
