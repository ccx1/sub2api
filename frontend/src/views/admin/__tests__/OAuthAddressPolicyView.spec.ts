import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import OAuthAddressPolicyView from '../OAuthAddressPolicyView.vue'
import type { OAuthAddressEndpoint } from '@/api/admin/oauthAddressPolicy'
import zh from '@/i18n/locales/zh/oauthAddressPolicy'
import en from '@/i18n/locales/en/oauthAddressPolicy'

const mocks = vi.hoisted(() => ({ load: vi.fn(), save: vi.fn() }))
vi.mock('@/api/admin/oauthAddressPolicy', () => ({ getOAuthAddressPolicy: mocks.load, saveOAuthAddressPolicy: mocks.save }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

function fixtures(): OAuthAddressEndpoint[] {
  return [
    { key: 'openai.responses', platform: 'openai', default_url: 'https://chatgpt.com/backend-api/codex/responses', current_url: 'https://current.example/codex/responses?source=panel', configured: true, history: [{ url: 'https://old.example/custom/responses', used_at: '2026-12-05T08:00:00Z' }] },
    { key: 'anthropic.messages', platform: 'anthropic', default_url: 'https://api.anthropic.com/v1/messages?beta=true', current_url: 'https://api.anthropic.com/v1/messages?beta=true', configured: false, history: [] },
    { key: 'gemini.ai_studio.generate', platform: 'gemini', default_url: 'https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent', current_url: 'https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent', configured: false, history: [] },
  ]
}

let page: VueWrapper | undefined
const field = (key: string) => page!.get<HTMLInputElement>(`[data-testid="url-${key}"]`)
const form = (key: string) => page!.get(`[data-testid="form-${key}"]`)

async function render() {
  page = mount(OAuthAddressPolicyView, {
    global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { oauthAddressPolicy: zh } } })] },
  })
  await flushPromises()
  return page
}

beforeEach(() => {
  vi.clearAllMocks()
  mocks.load.mockImplementation(async () => ({ endpoints: fixtures() }))
  mocks.save.mockImplementation(async ({ key, url }) => {
    const endpoint = fixtures().find(value => value.key === key)!
    return { ...endpoint, current_url: url || endpoint.default_url, configured: !!url }
  })
})
afterEach(() => { page?.unmount(); page = undefined })

describe('OAuth address policy editor', () => {
  it('displays current URLs by platform and resolves operation/model translations', async () => {
    const view = await render()
    expect(field('openai.responses').element.value).toBe(fixtures()[0]!.current_url)
    expect(field('anthropic.messages').element.value).toBe(fixtures()[1]!.current_url)
    expect(view.text()).toContain('OpenAI / Codex')
    expect(view.text()).toContain('Responses 请求')
    expect(view.text()).toContain('{model} 占位符')
    expect(view.text()).not.toContain('oauthAddressPolicy.')
    expect(view.findAll('form')).toHaveLength(3)
  })

  it('saves only the edited key and complete URL, preserving other platforms', async () => {
    const view = await render()
    const url = 'https://replacement.example/proxy/responses?route=eu&mode=full'
    await field('openai.responses').setValue(`  ${url}  `)
    await form('openai.responses').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledTimes(1)
    expect(mocks.save).toHaveBeenCalledWith({ key: 'openai.responses', url })
    expect(view.get('[data-testid="current-openai.responses"]').text()).toBe(url)
    expect(view.find('[data-testid="saved-openai.responses"]').exists()).toBe(true)
    expect(field('anthropic.messages').element.value).toBe(fixtures()[1]!.current_url)
  })

  it('uses a historical address as a draft and applies it only after saving', async () => {
    const view = await render()
    await view.get('[data-testid="history-openai.responses-0"]').trigger('click')
    expect(field('openai.responses').element.value).toBe(fixtures()[0]!.history[0]!.url)
    expect(view.get('[data-testid="current-openai.responses"]').text()).toBe(fixtures()[0]!.current_url)
    expect(mocks.save).not.toHaveBeenCalled()
    await form('openai.responses').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith({ key: 'openai.responses', url: fixtures()[0]!.history[0]!.url })
  })

  it('shows only server-provided history after save and reload', async () => {
    const saved = { ...fixtures()[0]!, current_url: 'https://saved.example/responses', history: [{ url: fixtures()[0]!.current_url, used_at: '2026-12-05T09:00:00Z' }] }
    mocks.save.mockResolvedValueOnce(saved)
    await render()
    await field('openai.responses').setValue(saved.current_url)
    await form('openai.responses').trigger('submit')
    await flushPromises()
    expect(page!.get('[data-testid="history-openai.responses"]').text()).toContain(saved.history[0]!.url)
    page!.unmount()
    mocks.load.mockResolvedValueOnce({ endpoints: [saved] })
    await render()
    expect(field('openai.responses').element.value).toBe(saved.current_url)
    expect(page!.get('[data-testid="history-openai.responses"]').text()).toContain(saved.history[0]!.url)
  })

  it('retains current URL and draft after failed save without a success message', async () => {
    mocks.save.mockRejectedValueOnce(new Error('保存暂不可用'))
    const view = await render()
    await field('openai.responses').setValue('https://unsaved.example/responses')
    await form('openai.responses').trigger('submit')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toBe('保存暂不可用')
    expect(view.get('[data-testid="current-openai.responses"]').text()).toBe(fixtures()[0]!.current_url)
    expect(field('openai.responses').element.value).toBe('https://unsaved.example/responses')
    expect(view.find('[data-testid="saved-openai.responses"]').exists()).toBe(false)
  })

  it('prevents duplicate saves and editing the pending row', async () => {
    let finish!: (endpoint: OAuthAddressEndpoint) => void
    mocks.save.mockReturnValueOnce(new Promise<OAuthAddressEndpoint>(resolve => { finish = resolve }))
    const view = await render()
    await field('openai.responses').setValue('https://pending.example/responses')
    await form('openai.responses').trigger('submit')
    await form('openai.responses').trigger('submit')
    expect(mocks.save).toHaveBeenCalledTimes(1)
    expect(field('openai.responses').element.disabled).toBe(true)
    expect(view.get<HTMLButtonElement>('[data-testid="history-openai.responses-0"]').element.disabled).toBe(true)
    finish({ ...fixtures()[0]!, current_url: 'https://pending.example/responses' })
    await flushPromises()
    expect(field('openai.responses').element.disabled).toBe(false)
  })

  it('restores the default as a draft and clears the override only on save', async () => {
    const view = await render()
    await view.get('[data-testid="reset-openai.responses"]').trigger('click')
    expect(field('openai.responses').element.value).toBe(fixtures()[0]!.default_url)
    expect(mocks.save).not.toHaveBeenCalled()
    await form('openai.responses').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith({ key: 'openai.responses', url: '' })
    expect(view.get('[data-testid="current-openai.responses"]').text()).toBe(fixtures()[0]!.default_url)
    expect(view.text()).toContain('默认路由')
  })

  it('provides retry without saveable forms after a failed load', async () => {
    mocks.load.mockRejectedValueOnce(new Error('读取失败'))
    const view = await render()
    expect(view.get('[role="alert"]').text()).toBe('读取失败')
    expect(view.findAll('form')).toHaveLength(0)
    await view.get('[data-testid="retry-load"]').trigger('click')
    await flushPromises()
    expect(view.findAll('form')).toHaveLength(3)
    expect(mocks.load).toHaveBeenCalledTimes(2)
  })

  it.each(['example.com/responses', 'file:///tmp/responses', 'https://user:password@example.com/responses', 'https://example.com/responses#fragment'])('rejects an invalid full URL: %s', async url => {
    await render()
    await field('openai.responses').setValue(url)
    await form('openai.responses').trigger('submit')
    expect(mocks.save).not.toHaveBeenCalled()
    expect(page!.get('[role="alert"]').text()).toContain('HTTP 或 HTTPS')
  })

  it('requires the model placeholder without altering a full template URL', async () => {
    await render()
    await field('gemini.ai_studio.generate').setValue('https://gemini.example/models/gemini:generateContent')
    await form('gemini.ai_studio.generate').trigger('submit')
    expect(mocks.save).not.toHaveBeenCalled()
    expect(page!.get('[role="alert"]').text()).toContain('{model}')
    const url = 'https://gemini.example/prefix/models/{model}:generateContent?mode=custom'
    await field('gemini.ai_studio.generate').setValue(url)
    await form('gemini.ai_studio.generate').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith({ key: 'gemini.ai_studio.generate', url })
  })
})

describe('OAuth address policy dynamic locale keys', () => {
  it.each(['zh', 'en'])('resolves every supported endpoint label in %s', language => {
    const messages = { zh: { oauthAddressPolicy: zh }, en: { oauthAddressPolicy: en } }
    const translator = createI18n({ legacy: false, locale: language, messages }).global
    const keys = ['anthropic.messages', 'anthropic.count_tokens', 'openai.responses', 'gemini.code_assist.stream', 'gemini.ai_studio.generate', 'gemini.ai_studio.stream', 'gemini.ai_studio.count_tokens', 'antigravity.stream', 'grok.responses', 'grok.chat_completions']
    for (const key of keys) {
      const path = `oauthAddressPolicy.operations.${key.replace(/\./g, '_')}`
      expect(translator.t(path)).not.toBe(path)
      const platform = `oauthAddressPolicy.platforms.${key.split('.')[0]}`
      expect(translator.t(platform)).not.toBe(platform)
    }
  })
})
