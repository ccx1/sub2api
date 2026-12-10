import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import ProxiesView from '../ProxiesView.vue'

const { listProxies, getAllWithCount, listGroups } = vi.hoisted(() => ({
  listGroups: vi.fn(),
  listProxies: vi.fn(),
  getAllWithCount: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: { proxies: { list: listProxies, getAllWithCount, listGroups } }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

const mountView = () => shallowMount(ProxiesView, {
  global: {
    stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      TablePageLayout: {
        template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
      },
      DataTable: {
        props: ['data'],
        template: '<div data-test="rows">{{ data.map(row => row.name).join(",") }}</div>'
      },
      Pagination: {
        props: ['page'],
        emits: ['update:page'],
        template: '<button data-test="page" @click="$emit(\'update:page\', 2)">{{ page }}</button>'
      },
      Select: {
        props: ['modelValue', 'options', 'placeholder'],
        emits: ['update:modelValue', 'change'],
        template: `<select :data-filter="placeholder" :value="modelValue"
          @change="$emit('update:modelValue', options.find(option => String(option.value) === $event.target.value)?.value); $emit('change', options.find(option => String(option.value) === $event.target.value)?.value)">
          <option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option>
        </select>`
      }
    }
  }
})

let wrapper: ReturnType<typeof mountView>

beforeEach(() => {
  vi.clearAllMocks()
  getAllWithCount.mockResolvedValue([])
  listGroups.mockResolvedValue([{ id: 7, name: 'Hong Kong', proxy_count: 2, active_proxy_count: 1 }])
  listProxies.mockResolvedValue({ items: [], total: 100, pages: 5 })
})

afterEach(() => wrapper?.unmount())

describe('proxy list filter pagination', () => {
  it.each(['7', '0', ''])('filters the full server result by group %s and resets pagination', async (group) => {
    wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="page"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="proxy-group-filter"] select').setValue(group)
    await flushPromises()
    expect(listProxies.mock.lastCall?.[0]).toBe(1)
    expect(listProxies.mock.lastCall?.[2].group_id).toBe(group === '' ? undefined : Number(group))
  })

  it.each([
    ['protocol', 'admin.proxies.allProtocols', 'socks5', ''],
    ['protocol', 'admin.proxies.allProtocols', '', 'http'],
    ['status', 'admin.proxies.allStatus', 'expired', ''],
    ['status', 'admin.proxies.allStatus', '', 'active']
  ])('starts at page one when changing %s through %s to "%s"', async (field, placeholder, value, initial) => {
    wrapper = mountView()
    await flushPromises()
    const filter = wrapper.get(`select[data-filter="${placeholder}"]`)
    if (initial) {
      await filter.setValue(initial)
      await flushPromises()
    }
    await wrapper.get('[data-test="page"]').trigger('click')
    await flushPromises()
    expect(listProxies.mock.lastCall?.[0]).toBe(2)
    const [, pageSize, previousFilters] = listProxies.mock.lastCall!
    listProxies.mockImplementation(async (page) => ({
      items: page === 1 ? [{ id: 1, name: 'matching-proxy' }] : [],
      total: 1,
      pages: 1
    }))

    await filter.setValue(value)
    await flushPromises()

    expect(listProxies).toHaveBeenLastCalledWith(
      1, pageSize, { ...previousFilters, [field]: value || undefined },
      { signal: expect.any(AbortSignal) }
    )
    expect(wrapper.get('[data-test="page"]').text()).toBe('1')
    expect(wrapper.get('[data-test="rows"]').text()).toBe('matching-proxy')
  })

  it('keeps the current page when refreshing the same filter', async () => {
    wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="page"]').trigger('click')
    await flushPromises()

    await wrapper.get('button[title="common.refresh"]').trigger('click')
    await flushPromises()

    expect(listProxies.mock.lastCall?.[0]).toBe(2)
    expect(wrapper.get('[data-test="page"]').text()).toBe('2')
  })

  it('resets to page one and passes trimmed search query when searching by IP', async () => {
    vi.useFakeTimers()
    try {
      wrapper = mountView()
      await flushPromises()
      await wrapper.get('[data-test="page"]').trigger('click')
      await flushPromises()
      expect(listProxies.mock.lastCall?.[0]).toBe(2)

      listProxies.mockResolvedValueOnce({
        items: [{ id: 10, name: 'ip-matched-proxy' }],
        total: 1,
        pages: 1
      })

      const searchInput = wrapper.get('input[placeholder="admin.proxies.searchProxies"]')
      await searchInput.setValue('  192.168.1.10  ')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()

      expect(listProxies).toHaveBeenLastCalledWith(
        1,
        expect.any(Number),
        expect.objectContaining({ search: '192.168.1.10' }),
        { signal: expect.any(AbortSignal) }
      )
      expect(wrapper.get('[data-test="page"]').text()).toBe('1')
      expect(wrapper.get('[data-test="rows"]').text()).toBe('ip-matched-proxy')

      await searchInput.setValue('   ')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()

      expect(listProxies).toHaveBeenLastCalledWith(
        1,
        expect.any(Number),
        expect.objectContaining({ search: undefined }),
        { signal: expect.any(AbortSignal) }
      )
    } finally {
      vi.useRealTimers()
    }
  })
})
