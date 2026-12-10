import { afterEach, describe, expect, it } from 'vitest'
import { i18n, loadLocaleMessages } from '@/i18n'

describe('upstream update dynamic locale keys', () => {
  const initialLocale = i18n.global.locale.value

  afterEach(() => {
    i18n.global.locale.value = initialLocale
  })

  it.each(['en', 'zh'] as const)('resolves CC Switch options and quota status in %s', async (locale) => {
    await loadLocaleMessages(locale)
    i18n.global.locale.value = locale
    const keys = [
      ...['codexHttp', 'codexWebSocket', 'claudeCode', 'geminiCli'].flatMap((option) => [
        `keys.ccsClientSelect.${option}`, `keys.ccsClientSelect.${option}Desc`
      ]),
      'keys.ccsClientSelect.transportTitle',
      'admin.users.sortAllMatchingUsers',
      'admin.accounts.accessTokenExpired',
      'admin.accounts.usageAuthenticationFailed'
      , 'auth.qq.signIn', 'auth.qqCallbackPageTitle', 'admin.settings.qqConnect.title', 'profile.authBindings.providers.qq',
      'mediaGeneration.title', 'admin.accounts.grokSkipServerErrorPause.title', 'oauthOps.poolTitle', 'oauthOps.proxyTitle',
      'admin.accounts.anthropic.rawPayloadTitle', 'admin.accounts.anthropic.rawPayloadHint',
      ...['watching', 'waiting_trigger', 'waiting_recovery', 'unknown', 'disabled'].map(value => `oauthOps.phases.${value}`),
      ...['complete', 'partial', 'insufficient', 'not_model'].map(value => `modelTrace.status.${value}`),
      ...['disabled', 'inconclusive', 'blocked', 'clear'].map(value => `admin.accounts.costGuard.states.${value}`),
      ...['all', 'assigned', 'unassigned', 'unknown'].map(value => `errorInsights.sections.${value}`)
    ]
    for (const key of keys) {
      expect(i18n.global.te(key, locale), key).toBe(true)
      expect(i18n.global.t(key), key).not.toBe(key)
    }
  })
})
