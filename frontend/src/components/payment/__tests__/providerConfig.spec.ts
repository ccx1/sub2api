import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import enUIDPayment from '@/i18n/locales/en/uidPayment'
import zhUIDPayment from '@/i18n/locales/zh/uidPayment'
import {
  PAYMENT_CURRENCY_OPTIONS,
  PROVIDER_CONFIG_FIELDS,
  isBuiltInAlipayMethod,
  isBuiltInWxpayMethod,
  parseEasyPayCustomMethods,
  serializeEasyPayCustomMethods,
} from '@/components/payment/providerConfig'

function findField(providerKey: string, key: string) {
  const fields = PROVIDER_CONFIG_FIELDS[providerKey] || []
  return fields.find(field => field.key === key)
}

describe('PROVIDER_CONFIG_FIELDS.wxpay', () => {
  it('keeps admin form validation aligned with backend-required credentials', () => {
    expect(findField('wxpay', 'publicKeyId')?.optional).toBeFalsy()
    expect(findField('wxpay', 'certSerial')?.optional).toBeFalsy()
  })

  it('only keeps the simplified visible credential set in the admin form', () => {
    expect(findField('wxpay', 'mpAppId')).toBeUndefined()
    expect(findField('wxpay', 'h5AppName')).toBeUndefined()
    expect(findField('wxpay', 'h5AppUrl')).toBeUndefined()
  })
})

describe('PROVIDER_CONFIG_FIELDS.airwallex', () => {
  it('adds currency config with CNY as the default', () => {
    const currency = findField('airwallex', 'currency')

    expect(currency?.defaultValue).toBe('CNY')
    expect(currency?.hintKey).toBe('admin.settings.payment.field_paymentCurrencyHint')
    expect(currency?.options).toBe(PAYMENT_CURRENCY_OPTIONS)
  })

  it('marks accountId as optional and explains when it can be left blank', () => {
    const accountId = findField('airwallex', 'accountId')

    expect(accountId?.optional).toBe(true)
    expect(accountId?.clearable).toBe(true)
    expect(accountId?.hintKey).toBe('admin.settings.payment.field_accountIdHint')
  })

  it('explains that apiBase must match the Airwallex key environment', () => {
    expect(findField('airwallex', 'apiBase')?.hintKey).toBe('admin.settings.payment.field_airwallexApiBaseHint')
  })
})

describe('PROVIDER_CONFIG_FIELDS.stripe', () => {
  it('adds currency config with CNY as the default', () => {
    const currency = findField('stripe', 'currency')

    expect(currency?.defaultValue).toBe('CNY')
    expect(currency?.hintKey).toBe('admin.settings.payment.field_paymentCurrencyHint')
    expect(currency?.options).toBe(PAYMENT_CURRENCY_OPTIONS)
  })
})

describe('UID payment provider config', () => {
  it('keeps Binance and OKX credentials required while making only documented fields optional', () => {
    for (const provider of ['binance_pay', 'okx_pay']) {
      expect(findField(provider, 'apiKey')?.sensitive).toBe(true)
      expect(findField(provider, 'secretKey')?.sensitive).toBe(true)
      expect(findField(provider, 'receiverId')?.optional).toBeFalsy()
      expect(findField(provider, 'proxyUrl')).toMatchObject({ sensitive: true, optional: true, clearable: true })
      expect(findField(provider, 'currency')?.defaultValue).toBe('CNY')
    }
    expect(findField('binance_pay', 'receiveLink')?.optional).toBe(true)
    expect(findField('okx_pay', 'passphrase')?.sensitive).toBe(true)
  })
})

describe('BEpusdt exchange rate mode', () => {
  it('defaults to gateway rates and provides an explicit local mode', () => {
    const field = findField('bepusdt', 'rateMode')
    expect(field).toMatchObject({
      defaultValue: 'gateway', sensitive: false, hintKey: 'uidPayment.chainRateModeHint',
    })
    expect(field?.options).toEqual([
      { value: 'gateway', label: 'uidPayment.chainRateGateway' },
      { value: 'local', label: 'uidPayment.chainRateLocal' },
    ])
  })

  it.each(['zh', 'en'])('resolves dynamic mode and hint keys with the real %s translator', locale => {
    const messages = { zh: { uidPayment: zhUIDPayment }, en: { uidPayment: enUIDPayment } }
    const translator = createI18n({ legacy: false, locale, messages }).global
    const field = findField('bepusdt', 'rateMode')!
    for (const key of ['uidPayment.chainRateMode', field.hintKey!, ...field.options!.map(option => option.label)]) {
      expect(translator.te(key)).toBe(true)
      expect(translator.t(key)).not.toBe(key)
    }
    const hint = translator.t('uidPayment.chainRateHint', { crypto: 'ETH' })
    expect(hint).toContain('ETH')
    expect(hint).not.toContain('{crypto}')
    expect(translator.t(field.hintKey!)).toContain('exchange_rate')
  })
})

describe('EasyPay custom methods config', () => {
  it('parses customMethods from the JSON string stored in provider config', () => {
    expect(parseEasyPayCustomMethods(
      '[{"type":"ldc","upstreamType":"epay","displayName":"LDC"},{"type":"usdt_trc20","upstreamType":"usdt","displayName":"USDT-TRC20"}]',
    )).toEqual([
      { type: 'ldc', upstreamType: 'epay', displayName: 'LDC' },
      { type: 'usdt_trc20', upstreamType: 'usdt', displayName: 'USDT-TRC20' },
    ])
  })

  it('serializes non-empty custom methods into the config string format', () => {
    expect(serializeEasyPayCustomMethods([
      { type: 'ldc', upstreamType: 'epay', displayName: 'LDC' },
      { type: '  ', upstreamType: 'ignored', displayName: 'Ignored' },
      { type: 'usdt_trc20', upstreamType: 'usdt', displayName: '' },
    ])).toBe('[{"type":"ldc","upstreamType":"epay","displayName":"LDC"},{"type":"usdt_trc20","upstreamType":"usdt","displayName":""}]')
  })

  it('returns an empty string for invalid or empty custom methods', () => {
    expect(parseEasyPayCustomMethods('not-json')).toEqual([])
    expect(serializeEasyPayCustomMethods([{ type: '', upstreamType: 'epay', displayName: 'LDC' }])).toBe('')
  })
})

describe('built-in payment method helpers', () => {
  it('only treats exact built-in aliases as Alipay or WeChat Pay', () => {
    expect(isBuiltInAlipayMethod('alipay')).toBe(true)
    expect(isBuiltInAlipayMethod('alipay_direct')).toBe(true)
    expect(isBuiltInAlipayMethod('card_alipay')).toBe(false)

    expect(isBuiltInWxpayMethod('wxpay')).toBe(true)
    expect(isBuiltInWxpayMethod('wxpay_direct')).toBe(true)
    expect(isBuiltInWxpayMethod('card_wxpay')).toBe(false)
  })
})
