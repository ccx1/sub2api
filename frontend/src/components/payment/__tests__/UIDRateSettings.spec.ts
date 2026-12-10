import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import UIDRateSettings from '@/components/payment/UIDRateSettings.vue'

const { getUIDRates, saveUIDRate, syncUIDRate, getChainRates, saveChainRate, syncChainRate } = vi.hoisted(() => ({
  getUIDRates: vi.fn(),
  saveUIDRate: vi.fn(),
  syncUIDRate: vi.fn(),
  getChainRates: vi.fn(),
  saveChainRate: vi.fn(),
  syncChainRate: vi.fn(),
}))

vi.mock('@/api/admin/payment', () => ({
  adminPaymentAPI: { getUIDRates, saveUIDRate, syncUIDRate, getChainRates, saveChainRate, syncChainRate },
}))

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

vi.mock('@/components/common/NewFeatureBadge.vue', () => ({ default: { template: '<span />' } }))

function policy(overrides: Record<string, unknown> = {}) {
  return {
    currency: 'CNY', source: 'manual', fixed_rate: '', adjustment: '0', trade_type: 'SELL',
    base_rate: '', effective_rate: '', quoted_at: '', error: '', ...overrides,
  }
}

function mountSettings() {
  return mount(UIDRateSettings, { props: { userId: 1 } })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: Error) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

describe('UID payment rate settings', () => {
  beforeEach(() => {
    getUIDRates.mockReset().mockResolvedValue({ data: { policies: [policy()] } })
    saveUIDRate.mockReset().mockResolvedValue({ data: { saved: true } })
    syncUIDRate.mockReset().mockResolvedValue({ data: { policies: [policy({
      source: 'coingecko', adjustment: '-0.05', base_rate: '7.20', effective_rate: '7.15',
      quoted_at: '2026-12-10T00:00:00Z',
    })] } })
    getChainRates.mockReset().mockResolvedValue({ data: { policies: [] } })
    saveChainRate.mockReset().mockResolvedValue({ data: { saved: true } })
    syncChainRate.mockReset().mockResolvedValue({ data: { policies: [] } })
  })

  afterEach(() => vi.restoreAllMocks())

  it('loads and saves a precise manual rate through the UID-specific API', async () => {
    getUIDRates.mockResolvedValueOnce({ data: { policies: [policy({ fixed_rate: '7.123456789012', effective_rate: '7.123456789012' })] } })
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(getUIDRates).toHaveBeenCalledOnce()
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('7.123456789012')
    await wrapper.get('[data-testid="uid-rate-fixed"]').setValue('7.123456789012')
    await wrapper.get('[data-testid="uid-rate-save"]').trigger('click')
    await flushPromises()

    expect(saveUIDRate).toHaveBeenCalledWith({
      currency: 'CNY', source: 'manual', fixed_rate: '7.123456789012', adjustment: '0', trade_type: 'SELL',
    })
    expect(getUIDRates).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('requires saving an automatic source policy before syncing and sends only the selected currency', async () => {
    getUIDRates
      .mockResolvedValueOnce({ data: { policies: [policy()] } })
      .mockResolvedValueOnce({ data: { policies: [policy({ source: 'coingecko', adjustment: '-0.05' })] } })
      .mockResolvedValueOnce({ data: { policies: [policy({
        source: 'coingecko', adjustment: '-0.05', base_rate: '7.20', effective_rate: '7.15',
        quoted_at: '2026-12-10T00:00:00Z',
      })] } })
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    const sync = wrapper.get('[data-testid="uid-rate-sync"]')
    expect((sync.element as HTMLButtonElement).disabled).toBe(true)

    await wrapper.get('[data-testid="uid-rate-source"]').setValue('coingecko')
    await wrapper.get('[data-testid="uid-rate-adjustment"]').setValue('-0.05')
    expect((sync.element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.get('[data-testid="uid-rate-save"]').trigger('click')
    await flushPromises()
    expect(saveUIDRate).toHaveBeenCalledWith({
      currency: 'CNY', source: 'coingecko', fixed_rate: '', adjustment: '-0.05', trade_type: 'SELL',
    })
    expect((sync.element as HTMLButtonElement).disabled).toBe(false)

    await wrapper.get('[data-testid="uid-rate-sync"]').trigger('click')
    await flushPromises()
    expect(syncUIDRate).toHaveBeenCalledWith('CNY')
    expect(wrapper.text()).toContain('7.15')
    wrapper.unmount()
  })

  it('rejects invalid manual values locally and surfaces load failures', async () => {
    getUIDRates.mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('uidPayment.rateError')
    expect(saveUIDRate).not.toHaveBeenCalled()
    wrapper.unmount()

    getUIDRates.mockResolvedValueOnce({ data: { policies: [policy()] } })
    const second = mountSettings()
    await second.get('button').trigger('click')
    await flushPromises()
    await second.get('[data-testid="uid-rate-fixed"]').setValue('1e3')
    await second.get('[data-testid="uid-rate-save"]').trigger('click')
    expect(second.text()).toContain('uidPayment.invalidRate')
    expect(saveUIDRate).not.toHaveBeenCalled()
    second.unmount()
  })

  it('keeps chain policies independent and leaves unconfigured fiat rates empty', async () => {
    getUIDRates.mockResolvedValue({ data: { policies: [policy({ crypto: 'USDT', fixed_rate: '7', effective_rate: '7' })] } })
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('7')

    await wrapper.get('[data-testid="rate-mode"]').setValue('chain')
    await flushPromises()
    expect(getChainRates).toHaveBeenCalledWith('USDT')
    expect(wrapper.text()).toContain('uidPayment.unconfigured')
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('')
    await wrapper.get('[data-testid="uid-rate-currency"]').setValue('USD')
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('')

    await wrapper.get('[data-testid="uid-rate-fixed"]').setValue('0.999999999999')
    getChainRates.mockResolvedValueOnce({ data: { policies: [policy({ crypto: 'USDT', currency: 'USD', fixed_rate: '0.999999999999', effective_rate: '0.999999999999' })] } })
    await wrapper.get('[data-testid="uid-rate-save"]').trigger('click')
    await flushPromises()
    expect(saveChainRate).toHaveBeenCalledWith({
      crypto: 'USDT', currency: 'USD', source: 'manual', fixed_rate: '0.999999999999', adjustment: '0', trade_type: 'SELL',
    })
    expect(saveUIDRate).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="rate-crypto"]').setValue('ETH')
    await flushPromises()
    await wrapper.get('[data-testid="rate-mode"]').setValue('uid')
    await flushPromises()
    await wrapper.get('[data-testid="uid-rate-currency"]').setValue('CNY')
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('7')
    wrapper.unmount()
  })

  it('supports all six chain assets and offers Binance C2C only for USDT', async () => {
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="rate-mode"]').setValue('chain')
    await flushPromises()
    expect(wrapper.get('[data-testid="rate-crypto"]').findAll('option').map(option => option.text()))
      .toEqual(['USDT', 'USDC', 'TRX', 'ETH', 'BNB', 'TON'])
    expect(wrapper.find('option[value="binance_c2c"]').exists()).toBe(true)

    for (const asset of ['USDC', 'TRX', 'ETH', 'BNB', 'TON']) {
      await wrapper.get('[data-testid="rate-crypto"]').setValue(asset)
      await flushPromises()
      expect(getChainRates).toHaveBeenLastCalledWith(asset)
      expect(wrapper.find('option[value="binance_c2c"]').exists()).toBe(false)
    }
    wrapper.unmount()
  })

  it('saves automatic chain policies before syncing and locks selection during a write', async () => {
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="rate-mode"]').setValue('chain')
    await flushPromises()
    await wrapper.get('[data-testid="rate-crypto"]').setValue('ETH')
    await flushPromises()
    await wrapper.get('[data-testid="uid-rate-source"]').setValue('coingecko')
    await wrapper.get('[data-testid="uid-rate-adjustment"]').setValue('-0.05')
    expect((wrapper.get('[data-testid="uid-rate-sync"]').element as HTMLButtonElement).disabled).toBe(true)
    const pending = deferred<{ data: { saved: boolean } }>()
    saveChainRate.mockReturnValueOnce(pending.promise)
    getChainRates.mockResolvedValueOnce({ data: { policies: [policy({ crypto: 'ETH', source: 'coingecko', adjustment: '-0.05' })] } })
    await wrapper.get('[data-testid="uid-rate-save"]').trigger('click')
    expect((wrapper.get('[data-testid="rate-mode"]').element as HTMLSelectElement).disabled).toBe(true)
    expect((wrapper.get('[data-testid="rate-crypto"]').element as HTMLSelectElement).disabled).toBe(true)
    await wrapper.get('[data-testid="uid-rate-save"]').trigger('click')
    expect(saveChainRate).toHaveBeenCalledOnce()
    pending.resolve({ data: { saved: true } })
    await flushPromises()
    expect((wrapper.get('[data-testid="uid-rate-sync"]').element as HTMLButtonElement).disabled).toBe(false)
    syncChainRate.mockResolvedValueOnce({ data: { policies: [policy({ crypto: 'ETH', source: 'coingecko', adjustment: '-0.05', base_rate: '2500', effective_rate: '2499.95' })] } })
    await wrapper.get('[data-testid="uid-rate-sync"]').trigger('click')
    await flushPromises()
    expect(syncChainRate).toHaveBeenCalledWith('ETH', 'CNY')
    expect(syncUIDRate).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('2499.95')
    wrapper.unmount()
  })

  it('discards stale loads and serializes the next request for the latest selection', async () => {
    const pending = deferred<{ data: { policies: ReturnType<typeof policy>[] } }>()
    getUIDRates.mockReturnValueOnce(pending.promise)
    getChainRates.mockResolvedValueOnce({ data: { policies: [policy({ crypto: 'ETH', fixed_rate: '2500', effective_rate: '2500' })] } })
    const wrapper = mountSettings()
    await wrapper.get('button').trigger('click')
    await wrapper.get('[data-testid="rate-mode"]').setValue('chain')
    await wrapper.get('[data-testid="rate-crypto"]').setValue('ETH')
    expect(getChainRates).not.toHaveBeenCalled()
    pending.resolve({ data: { policies: [policy({ fixed_rate: '7', effective_rate: '7' })] } })
    await flushPromises()
    expect(getChainRates).toHaveBeenCalledOnce()
    expect(getChainRates).toHaveBeenCalledWith('ETH')
    expect((wrapper.get('[data-testid="uid-rate-fixed"]').element as HTMLInputElement).value).toBe('2500')

    const late = deferred<{ data: { policies: ReturnType<typeof policy>[] } }>()
    getChainRates.mockReturnValueOnce(late.promise)
    await wrapper.get('[data-testid="rate-crypto"]').setValue('USDC')
    wrapper.unmount()
    const requestsBeforeResolution = getChainRates.mock.calls.length
    late.resolve({ data: { policies: [policy({ crypto: 'USDC', fixed_rate: '1' })] } })
    await flushPromises()
    expect(getChainRates).toHaveBeenCalledTimes(requestsBeforeResolution)
  })
})
