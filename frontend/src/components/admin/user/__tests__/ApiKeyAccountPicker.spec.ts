import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import ApiKeyAccountPicker from '../ApiKeyAccountPicker.vue'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, values?: { id?: number }) => values?.id ? `${key}:${values.id}` : key }) }))

const originalAdapter = apiClient.defaults.adapter
let requests: InternalAxiosRequestConfig[] = []
enableAutoUnmount(afterEach)
beforeEach(() => { requests = []; localStorage.setItem('auth_token', 'synthetic-admin') })
afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.clear() })

function reply(config: InternalAxiosRequestConfig, ids: number[], total = ids.length): AxiosResponse {
  expect(config.method).toBe('get')
  expect(config.url).toBe('/admin/accounts')
  requests.push(config)
  return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: {
    items: ids.map(id => ({ id, name: `account-${id}`, platform: 'openai', status: 'active' })), total,
    page: config.params.page, page_size: config.params.page_size
  } } }
}

function open(ids: number[] = []) {
  const wrapper = mount(ApiKeyAccountPicker, { props: { modelValue: ids,
    'onUpdate:modelValue': (value: number[]) => { void wrapper.setProps({ modelValue: value }) }
  } })
  return wrapper
}

describe('account picker through the real accounts client', () => {
  it('loads explicit server pages and keeps selections across pages and searches', async () => {
    apiClient.defaults.adapter = async config => reply(config, config.params.search ? [91] : config.params.page === 1 ? [1, 2] : [21, 22], config.params.search ? 1 : 41)
    const wrapper = open([999])
    expect(requests).toHaveLength(0)
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    expect(requests[0].params).toMatchObject({ page: 1, page_size: 20, search: '', lite: 'true' })
    expect(requests[0].headers.get('Authorization')).toBe('Bearer synthetic-admin')
    await wrapper.get('[data-account-id="1"]').setValue(true)
    await wrapper.get('[data-test="account-next"]').trigger('click')
    await flushPromises()
    expect(requests[1].params.page).toBe(2)
    await wrapper.get('[data-account-id="21"]').setValue(true)
    expect(wrapper.props('modelValue')).toEqual([999, 1, 21])
    await wrapper.get('[data-test="account-prev"]').trigger('click')
    await flushPromises()
    expect((wrapper.get('[data-account-id="1"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('[data-test="account-next"]').trigger('click')
    await flushPromises()
    expect(requests.at(-1)?.params.page).toBe(2)
    await wrapper.get('[data-test="account-search"]').setValue('find-me')
    await flushPromises()
    expect(requests.at(-1)?.params).toMatchObject({ page: 1, page_size: 20, search: 'find-me', lite: 'true' })
    expect(wrapper.props('modelValue')).toEqual([999, 1, 21])
    await wrapper.get('button[aria-label="apiKeyAccountPolicy.remove:999"]').trigger('click')
    expect(wrapper.props('modelValue')).toEqual([1, 21])
    expect(wrapper.text()).not.toContain('#999')
  })

  it('does not prune a saved account missing from a page and enforces the 200-account limit', async () => {
    apiClient.defaults.adapter = async config => reply(config, [1, 201])
    const wrapper = open(Array.from({ length: 200 }, (_, index) => index + 1))
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.props('modelValue')).toHaveLength(200)
    expect(wrapper.get('[data-account-id="201"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-account-id="1"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-account-id="1"]').setValue(false)
    expect(wrapper.get('[data-account-id="201"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-account-id="201"]').setValue(true)
    expect(wrapper.props('modelValue')).toHaveLength(200)
    expect(wrapper.props('modelValue')).toContain(201)
    expect(wrapper.props('modelValue')).toContain(200)
    await wrapper.setProps({ disabled: true })
    await wrapper.get('button[aria-label="apiKeyAccountPolicy.remove:201"]').trigger('click')
    expect(wrapper.props('modelValue')).toContain(201)
  })

  it('renders an empty result without pruning a saved deleted account', async () => {
    apiClient.defaults.adapter = async config => reply(config, [], 0)
    const wrapper = open([77])
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('apiKeyAccountPolicy.empty')
    expect(wrapper.props('modelValue')).toEqual([77])
    expect(wrapper.get('[data-test="account-prev"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="account-next"]').attributes('disabled')).toBeDefined()
  })

  it('ignores an old search response and aborts the replaced request', async () => {
    let finish!: () => void
    apiClient.defaults.adapter = async config => {
      if (!config.params.search) await new Promise<void>(resolve => { finish = resolve })
      return reply(config, config.params.search ? [9] : [1])
    }
    const wrapper = open()
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="account-search"]').setValue('new')
    await flushPromises()
    expect(wrapper.find('[data-account-id="9"]').exists()).toBe(true)
    finish()
    await flushPromises()
    const old = requests.find(request => !request.params.search)!
    expect(old.signal?.aborted).toBe(true)
    expect(wrapper.find('[data-account-id="1"]').exists()).toBe(false)
    expect(wrapper.find('[data-account-id="9"]').exists()).toBe(true)
  })

  it.each(['http', 'business'])('keeps saved IDs and exposes a %s failure with retry', async failure => {
    let reject = true
    apiClient.defaults.adapter = async config => {
      const response = reply(config, [1])
      if (!reject) return response
      response.data = { code: 409, message: 'fixture account lookup rejected' }
      if (failure === 'http') {
        response.status = 500
        throw new AxiosError('lookup failed', 'ERR_BAD_RESPONSE', config, undefined, response)
      }
      return response
    }
    const wrapper = open([77])
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('fixture account lookup rejected')
    expect(wrapper.props('modelValue')).toEqual([77])
    expect(wrapper.find('[data-account-id="1"]').exists()).toBe(false)
    reject = false
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.find('[data-account-id="1"]').exists()).toBe(true)
    expect(wrapper.props('modelValue')).toEqual([77])
  })

  it('aborts a pending load and ignores it after unmount', async () => {
    let finish!: () => void
    let pending!: InternalAxiosRequestConfig
    apiClient.defaults.adapter = async config => {
      pending = config
      await new Promise<void>(resolve => { finish = resolve })
      return reply(config, [1])
    }
    const wrapper = open([77])
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    wrapper.unmount()
    expect(pending.signal?.aborted).toBe(true)
    finish()
    await flushPromises()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
})
