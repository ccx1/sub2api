import { afterEach, describe, expect, it } from 'vitest'
import { computed } from 'vue'
import { creditBalanceLabel, defaultCreditDisplaySettings, formatCreditAmount, formatCreditValue, creditUnitLabel, creditPrefix, creditSuffix, creditSymbol, getConfiguredCreditDisplaySettings, getCreditDisplaySettings, isValidCreditDisplaySettings, normalizeCreditDisplaySettings, setCreditDisplayAudience, setCreditDisplayLocale, setCreditDisplaySettings } from '../creditDisplay'
import { formatCurrency } from '../format'
import { formatPaymentAmount } from '@/components/payment/currency'
import { formatPlazaPrice } from '../plazaCurrency'

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayLocale('en'); setCreditDisplayAudience('user') })

describe('site credit display', () => {
  it('uses unit names for balance labels and keeps amounts as separately formatted values', () => {
    setCreditDisplayLocale('zh')
    expect(creditBalanceLabel('current')).toBe('当前余额')
    setCreditDisplaySettings({ mode: 'diamond' })
    expect(creditBalanceLabel('current')).toBe('当前💎')
    setCreditDisplaySettings({ mode: 'points' })
    expect(creditBalanceLabel('current')).toBe('当前积分')
    setCreditDisplaySettings({ mode: 'custom', name: '星光', symbol: '★', position: 'suffix' })
    expect(creditBalanceLabel('current')).toBe('当前星光')
    expect(formatCreditValue('12.50')).toBe('12.50 ★')
    setCreditDisplayAudience('admin')
    expect(creditBalanceLabel('current')).toBe('当前余额')
    expect(creditBalanceLabel('current', getConfiguredCreditDisplaySettings())).toBe('当前星光')
  })
  it('defaults legacy configurations to user pages and validates the chosen scope', () => {
    expect(normalizeCreditDisplaySettings({ mode: 'diamond' }).scope).toBe('users')
    expect(isValidCreditDisplaySettings({ ...defaultCreditDisplaySettings(), scope: 'admins' as never })).toBe(false)
    expect(normalizeCreditDisplaySettings({ mode: 'diamond', scope: 'admins' as never }).mode).toBe('usd')
  })

  it('keeps user-only scope out of admin formatting, translations and model prices', () => {
    setCreditDisplaySettings({ mode: 'diamond', scope: 'users' })
    const amount = computed(() => formatCreditValue('10.0000'))
    expect(amount.value).toBe('💎10.0000')
    setCreditDisplayAudience('admin')
    expect(amount.value).toBe('$10.0000')
    expect(formatCreditAmount(10)).toBe('$10.00')
    expect(formatCurrency(10)).toBe('$10.00')
    expect(creditUnitLabel()).toBe('USD')
    expect(creditSymbol()).toBe('$')
    expect(creditPrefix()).toBe('$')
    expect(creditSuffix()).toBe('')
    expect(getCreditDisplaySettings().mode).toBe('usd')
    expect(getConfiguredCreditDisplaySettings()).toMatchObject({ mode: 'diamond', scope: 'users' })
    expect(formatCreditValue('10.00', getConfiguredCreditDisplaySettings())).toBe('💎10.00')
    expect(formatPlazaPrice(3, 1, 'credit')).toBe('$3.00')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'all' })
    expect(amount.value).toBe('💎10.0000')
    expect(formatPlazaPrice(3, 1, 'credit')).toBe('💎3.00')
    expect(formatPlazaPrice(3, 1, 'usd')).toBe('$3.00')
  })

  it('uses the same scope rule for custom suffixes and keeps cash currencies unchanged', () => {
    setCreditDisplaySettings({ mode: 'custom', name: 'Stars', symbol: '★', position: 'suffix', scope: 'users' })
    expect(formatCreditValue('-0.00000001')).toBe('-0.00000001 ★')
    setCreditDisplayAudience('admin')
    expect(formatCreditValue('-0.00000001')).toBe('-$0.00000001')
    setCreditDisplaySettings({ ...getConfiguredCreditDisplaySettings(), scope: 'all' })
    expect(formatCreditValue('-0.00000001')).toBe('-0.00000001 ★')
    expect(formatCurrency(10, 'USD')).toContain('$10.00')
    expect(formatPaymentAmount(10, 'CNY')).toContain('10.00')
  })

  it('keeps old responses and explicit payment currencies compatible', () => {
    setCreditDisplaySettings(undefined)
    expect(formatCreditAmount(10)).toBe('$10.00')
    expect(normalizeCreditDisplaySettings({ mode: '__proto__' as never })).toEqual(defaultCreditDisplaySettings())
    expect(normalizeCreditDisplaySettings({ mode: 'custom', name: '\nName', symbol: '*', position: 'prefix' }).mode).toBe('usd')
    setCreditDisplaySettings({ mode: 'diamond' })
    expect(formatCurrency(10)).toBe('💎10.00')
    expect(formatCurrency(10, 'USD')).toContain('$10.00')
    expect(formatPaymentAmount(10, 'CNY')).toContain('10.00')
    expect(formatPaymentAmount(10, 'USD')).toContain('$10.00')
  })

  it('updates rendered values reactively without changing amounts or precision', () => {
    const amount = computed(() => formatCreditValue('-0.00000001'))
    expect(amount.value).toBe('-$0.00000001')
    setCreditDisplaySettings({ mode: 'diamond' })
    expect(amount.value).toBe('-💎0.00000001')
    expect(formatCreditAmount(0.00000001)).toBe('💎0.00000001')
    setCreditDisplaySettings({ mode: 'custom', name: 'Stars', symbol: '★', position: 'suffix' })
    expect(amount.value).toBe('-0.00000001 ★')
    expect(formatCreditValue('+12.5000')).toBe('+12.5000 ★')
    expect(formatCreditAmount(null)).toBe('0.00 ★')
  })

  it('localizes points while preserving custom names', () => {
    setCreditDisplaySettings({ mode: 'points' })
    setCreditDisplayLocale('zh')
    expect(formatCreditAmount(10)).toBe('10.00 积分')
    setCreditDisplayLocale('en')
    expect(formatCreditAmount(10)).toBe('10.00 Points')
    expect(creditUnitLabel()).toBe('Points')
  })

  it('separates customer credit prices from official currency conversion', () => {
    const display = { usdToCny: 7, settings: { wallet_currency: 'USD' as const, wallet_unit_value: 2, customer_currency: 'CNY' as const, official_currency: 'CNY' as const, official_platform_currencies: {}, official_model_currencies: {} } }
    setCreditDisplaySettings({ mode: 'diamond' })
    expect(formatPlazaPrice(3, 1, 'credit', display)).toBe('💎3.00')
    expect(formatPlazaPrice(3, 1, 'usd', display, 'CNY')).toBe('¥21.00')
    expect(formatPlazaPrice(3, 1, 'usd')).toBe('$3.00')
  })
})
