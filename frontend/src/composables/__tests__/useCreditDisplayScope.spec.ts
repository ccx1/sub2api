import { afterEach, describe, expect, it } from 'vitest'
import { computed, defineComponent, h, nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useCreditDisplayScope } from '../useCreditDisplayScope'
import { creditDisplayAudienceForPath, creditUnitLabel, formatCreditValue, getConfiguredCreditDisplaySettings, setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'
import Icon from '@/components/icons/Icon.vue'

afterEach(() => { setCreditDisplayAudience('user'); setCreditDisplaySettings() })

async function mountPage(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] })
  await router.push(path)
  await router.isReady()
  const view = defineComponent({
    setup() {
      useCreditDisplayScope()
      const amount = computed(() => formatCreditValue('12.2500'))
      return () => h('div', [h('span', { 'data-testid': 'balance' }, amount.value), h('span', creditUnitLabel()), h(Icon, { name: 'credit' })])
    },
  })
  return { wrapper: mount(view, { global: { plugins: [router] } }), router }
}

describe('credit display page scope', () => {
  it('starts on the right unit and switches by page, independently of the login role', async () => {
    setCreditDisplaySettings({ mode: 'diamond', scope: 'users' })
    const { wrapper, router } = await mountPage('/admin/orders')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('$12.2500')
    const dollarIcon = wrapper.get('path').attributes('d')
    await router.push('/purchase')
    await nextTick()
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('💎12.2500')
    expect(wrapper.get('path').attributes('d')).not.toBe(dollarIcon)
    await router.push('/admin/dashboard')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('$12.2500')
    expect(wrapper.get('path').attributes('d')).toBe(dollarIcon)
    setCreditDisplaySettings({ mode: 'diamond', scope: 'all' })
    await nextTick()
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('💎12.2500')
    await router.push('/dashboard')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('💎12.2500')
    wrapper.unmount()
  })

  it('applies asynchronously loaded old settings in admin pages, preserves raw config and previews it explicitly', async () => {
    const { wrapper, router } = await mountPage('/admin/accounts')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('$12.2500')
    setCreditDisplaySettings({ mode: 'custom', name: 'Stars', symbol: '★', position: 'suffix' })
    await nextTick()
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('$12.2500')
    expect(getConfiguredCreditDisplaySettings().scope).toBe('users')
    expect(formatCreditValue('12.2500', getConfiguredCreditDisplaySettings())).toBe('12.2500 ★')
    await router.push('/usage')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('12.2500 ★')
    await router.push('/admin')
    expect(wrapper.get('[data-testid="balance"]').text()).toBe('$12.2500')
    wrapper.unmount()
  })

  it('recognizes only the admin route boundary', () => {
    expect(creditDisplayAudienceForPath('/admin')).toBe('admin')
    expect(creditDisplayAudienceForPath('/admin/dashboard')).toBe('admin')
    expect(creditDisplayAudienceForPath('/administrator')).toBe('user')
    expect(creditDisplayAudienceForPath('/login')).toBe('user')
  })
})
