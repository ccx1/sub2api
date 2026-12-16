import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AxiosAdapter, InternalAxiosRequestConfig } from 'axios'
import { apiClient } from '@/api/client'
import PelicanQuestionBankDialog from '../PelicanQuestionBankDialog.vue'
import type { PelicanQuestionBank } from '@/api/admin/pelicanQuestionBank'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const originalAdapter = apiClient.defaults.adapter
let bank: PelicanQuestionBank
let requests: InternalAxiosRequestConfig[]
let conflict: boolean

function open() {
  return mount(PelicanQuestionBankDialog, { global: { stubs: { BaseDialog: {
    props: ['show'], template: '<div><slot /><slot name="footer" /></div>'
  } } } })
}

beforeEach(() => {
  requests = []
  conflict = false
  bank = { revision: 1, questions: [{ id: 'one', prompt: 'draw two wheels', criteria: ['moving wheels'] }] }
  const adapter: AxiosAdapter = async config => {
    requests.push(config)
    expect(config.url).toBe('/admin/accounts/pelican-question-bank')
    if (config.method === 'put') {
      const input = JSON.parse(config.data)
      if (conflict || input.revision !== bank.revision) return {
        data: { code: 409, reason: 'PELICAN_BANK_CONFLICT', message: 'changed' }, status: 200, statusText: 'OK', headers: {}, config
      }
      bank = { revision: bank.revision + 1, questions: input.questions.map((q: { id: string }) => ({ ...q, id: q.id || 'server-issued' })) }
    }
    return { data: { code: 0, data: structuredClone(bank) }, status: 200, statusText: 'OK', headers: {}, config }
  }
  apiClient.defaults.adapter = adapter
})

afterEach(() => { apiClient.defaults.adapter = originalAdapter })

describe('administrator pelican question bank', () => {
  it('loads through the real API adapter and saves one immutable revision', async () => {
    const wrapper = open()
    await flushPromises()
    expect(wrapper.findAll('[data-test="bank-entry"]')).toHaveLength(1)
    expect(wrapper.get('[data-test="bank-delete"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="bank-add"]').trigger('click')
    await wrapper.get('[data-test="bank-prompt"]').setValue('new SVG drawing')
    await wrapper.get('[data-test="bank-criteria"]').setValue(' first \n\nsecond ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(requests.map(r => r.method)).toEqual(['get', 'put'])
    expect(JSON.parse(requests[1]!.data)).toEqual({ revision: 1, questions: [
      { id: 'one', prompt: 'draw two wheels', criteria: ['moving wheels'] },
      { id: '', prompt: 'new SVG drawing', criteria: ['first', 'second'] }
    ] })
    expect(bank.revision).toBe(2)
    expect(wrapper.findAll('[data-test="bank-entry"]')).toHaveLength(2)
    expect(wrapper.text()).toContain('new SVG drawing')
  })

  it('keeps a conflicting draft until explicit reload and prevents repeat publication', async () => {
    const wrapper = open()
    await flushPromises()
    await wrapper.get('[data-test="bank-edit"]').trigger('click')
    await wrapper.get('[data-test="bank-prompt"]').setValue('unsaved draft')
    conflict = true
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('pelicanQuestionBank.conflict')
    expect((wrapper.get('[data-test="bank-prompt"]').element as HTMLTextAreaElement).value).toBe('unsaved draft')
    await wrapper.get('form').trigger('submit')
    expect(requests.filter(r => r.method === 'put')).toHaveLength(1)
    bank = { revision: 9, questions: [{ id: 'new', prompt: 'another administrator edit', criteria: [] }] }
    await wrapper.get('[data-test="bank-reload"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.text()).toContain('another administrator edit')
  })

  it('requires delete confirmation and preserves the last question', async () => {
    bank.questions.push({ id: 'two', prompt: 'second drawing', criteria: [] })
    const wrapper = open()
    await flushPromises()
    await wrapper.findAll('[data-test="bank-delete"]')[0]!.trigger('click')
    expect(requests).toHaveLength(1)
    await wrapper.get('[data-test="bank-confirm-delete"]').trigger('click')
    await flushPromises()
    expect(bank.questions.map(q => q.id)).toEqual(['two'])
    expect(wrapper.get('[data-test="bank-delete"]').attributes('disabled')).toBeDefined()
  })

  it('does not clear the form or publish twice while a save is pending', async () => {
    const wrapper = open()
    await flushPromises()
    await wrapper.get('[data-test="bank-edit"]').trigger('click')
    let finish!: () => void
    const adapter = apiClient.defaults.adapter as AxiosAdapter
    apiClient.defaults.adapter = async config => {
      await new Promise<void>(resolve => { finish = resolve })
      return adapter(config)
    }
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="bank-save"]').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    finish()
    await flushPromises()
    expect(requests.filter(r => r.method === 'put')).toHaveLength(1)
  })
})
