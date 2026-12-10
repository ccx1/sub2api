import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from '../locales/en'
import zh from '../locales/zh'

describe('pool guard and image failure translations', () => {
  it.each(['zh', 'en'])('resolves every runtime field and failure label in %s', locale => {
    const i18n = createI18n({ legacy: false, locale, messages: { en, zh } })
    const keys = ['title', 'threshold_percent', 'window_minutes', 'min_samples', 'hint', 'preserveHint', 'invalid'].map(key => `admin.accounts.poolErrorGuard.${key}`)
    keys.push('usage.imageSafetyRejected', 'usage.imageGenerationFailed', 'ranxiManagement.videoCreatePath', 'ranxiManagement.videoCreatePathHint')
    for (const key of keys) expect(i18n.global.t(key)).not.toBe(key)
  })
})
