import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import BillingView from '../BillingView.vue'

const settings = reactive({ payment_enabled: true, payment_balance_disabled: false })
const route = reactive({ query: { tab: 'redeem', source: 'dashboard' }, hash: '#history' })
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: settings }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 9 } }) }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../UserOrdersView.vue', () => ({ default: { props: ['embedded'], template: '<span data-view="orders"/>' } }))
vi.mock('../RedeemView.vue', () => ({ default: { props: ['embedded'], template: '<span data-view="redeem"/>' } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot/></main>' } }))

describe('billing and redemption', () => {
  it('keeps redemption addressable, switches to orders, and falls back when payment closes', async () => {
    const page = mount(BillingView, { global: { stubs: { RouterLink: { name: 'RouterLink', props: ['to'], template: '<a><slot/></a>' } } } })
    await flushPromises()
    expect(page.get('[data-view="redeem"]').exists()).toBe(true)
    expect(page.findAllComponents({ name: 'RouterLink' }).some(link => link.props('to')?.hash === '#history')).toBe(true)
    route.query.tab = 'orders'
    await flushPromises()
    expect(page.get('[data-view="orders"]').exists()).toBe(true)
    settings.payment_enabled = false
    await flushPromises()
    expect(page.get('[data-view="redeem"]').exists()).toBe(true)
    page.unmount()
  })
})
