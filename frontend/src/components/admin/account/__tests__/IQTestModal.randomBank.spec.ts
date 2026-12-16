import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AxiosAdapter, InternalAxiosRequestConfig } from 'axios'
import { apiClient } from '@/api/client'
import IQTestModal from '../IQTestModal.vue'
import type { Account } from '@/types'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/accounts', async importOriginal => ({ ...(await importOriginal<typeof import('@/api/admin/accounts')>()), getAvailableModels: vi.fn().mockResolvedValue([]), getModelReasoning: vi.fn().mockResolvedValue({ supported_reasoning_levels: ['medium'], default_reasoning_level: 'medium' }) }))
enableAutoUnmount(afterEach)

const originalAdapter = apiClient.defaults.adapter
const question = { id: 'question-id', version: 'svg-motion-admin-v3', round_id: 'manual:00000000000000000000000000000000', source: 'admin:svg-motion', prompt: 'draw shared SVG wheels', criteria: ['two moving wheels'] }
const issued = { question_kind: 'pelican', prompt_mode: 'random', prompt: question.prompt, pelican_question: question, actual_prompt: `${question.prompt}\n\n只输出 HTML` }
let issuedRequests: InternalAxiosRequestConfig[]

function stream() {
  return new Response(`data: ${JSON.stringify({ type: 'content', text: '<html><svg></svg></html>' })}\n\ndata: ${JSON.stringify({ type: 'test_complete', success: true })}\n\n`, { headers: { 'Content-Type': 'text/event-stream' } })
}
function open() {
  return mount(IQTestModal, { props: { show: true, account: { id: 42, name: 'synthetic account', platform: 'openai', type: 'oauth', status: 'active' } as Account }, global: { stubs: {
    BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' }, Input: true, TextArea: true, Select: true, Icon: true, ScheduledTestsPanel: true, PelicanRecordsDashboard: true
  } } })
}

beforeEach(() => {
  localStorage.clear()
  localStorage.setItem('auth_token', 'synthetic-jwt')
  issuedRequests = []
  apiClient.defaults.adapter = async config => {
    issuedRequests.push(config)
    expect(config.method).toBe('get')
    expect(config.url).toBe('/admin/accounts/pelican-question')
    return { data: { code: 0, data: structuredClone(issued) }, status: 200, statusText: 'OK', headers: {}, config }
  }
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => stream()))
})
afterEach(() => { apiClient.defaults.adapter = originalAdapter; vi.unstubAllGlobals() })

describe('manual random SVG question chain', () => {
  it('issues one server question and reuses its exact identity for parallel real stream clients', async () => {
    const wrapper = open()
    await flushPromises()
    const vm = wrapper.vm as unknown as { selectQuestion(v: string): void; selectPromptMode(v: string): void; parallelCount: number; startTest(): Promise<void> }
    vm.selectQuestion('pelican')
    vm.selectPromptMode('random')
    vm.parallelCount = 2
    await vm.startTest()
    await flushPromises()
    expect(issuedRequests).toHaveLength(1)
    expect(issuedRequests[0]!.headers.Authorization).toBe('Bearer synthetic-jwt')
    const requests = vi.mocked(fetch).mock.calls
    expect(requests).toHaveLength(2)
    for (const [url, request] of requests) {
      expect(url).toContain('/admin/accounts/42/pelican-test')
      expect(JSON.parse(request!.body as string)).toMatchObject({ model_id: 'gpt-6-astra', prompt: issued.actual_prompt, pelican_question: question, reasoning_effort: 'medium' })
    }
    expect(wrapper.findAll('iframe')).toHaveLength(2)
    const records = JSON.parse(localStorage.getItem('sub2api-pelican-test:42')!)
    expect(records[0]).toMatchObject({ promptMode: 'random', pelicanQuestion: question })
    expect(records[0].runs.every((run: { pelicanQuestion: unknown }) => JSON.stringify(run.pelicanQuestion) === JSON.stringify(question))).toBe(true)
  })

  it('does not forward an unissued question when the bank API fails', async () => {
    apiClient.defaults.adapter = async config => ({ data: { code: 503, message: 'bank unavailable' }, status: 200, statusText: 'OK', headers: {}, config })
    const wrapper = open()
    const vm = wrapper.vm as unknown as { selectQuestion(v: string): void; selectPromptMode(v: string): void; startTest(): Promise<void> }
    vm.selectQuestion('pelican'); vm.selectPromptMode('random')
    await vm.startTest()
    expect(fetch).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('bank unavailable')
    expect(localStorage.getItem('sub2api-pelican-test:42')).toBeNull()
  })

  it('discards a late signed question after account switching or close', async () => {
    let finish!: (value: Awaited<ReturnType<AxiosAdapter>>) => void
    let config!: InternalAxiosRequestConfig
    apiClient.defaults.adapter = request => { config = request; return new Promise(resolve => { finish = resolve }) }
    const wrapper = open()
    const vm = wrapper.vm as unknown as { selectQuestion(v: string): void; selectPromptMode(v: string): void; startTest(): Promise<void> }
    vm.selectQuestion('pelican'); vm.selectPromptMode('random')
    const pending = vm.startTest()
    await flushPromises()
    await wrapper.setProps({ account: { id: 43, name: 'second synthetic account', platform: 'openai' } as Account })
    finish({ data: { code: 0, data: issued }, status: 200, statusText: 'OK', headers: {}, config })
    await pending
    expect(fetch).not.toHaveBeenCalled()
    expect(localStorage.getItem('sub2api-pelican-test:43')).toBeNull()
  })
})
