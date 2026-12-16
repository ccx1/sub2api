import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { readFileSync } from 'node:fs'
import { compileStyle, parse } from 'vue/compiler-sfc'
import LotteryResultDialog from '../LotteryResultDialog.vue'
import LotteryResultPrize from '../LotteryResultPrize.vue'
import type { DrawRecord, DrawBatch } from '@/features/lottery/types'
import zh from '@/i18n/locales/zh/lottery'
import en from '@/i18n/locales/en/lottery'

enableAutoUnmount(afterEach)

function record(id: number, grand?: boolean): DrawRecord {
  return {
    id, batch_id: 'sample', drawn_at: '', config_version: 1, masked_account: '', won: true, status: 'fulfilled',
    prize: { id: String(id), name: 'Prize ' + id, type: 'custom', amount: 0, days: 0,
      group_id: null, group_name: '', fragment_count: 0, description: 'Reward details',
      ...(grand === undefined ? {} : { is_grand_prize: grand }) }
  }
}

function render(rows: DrawRecord[], locale = 'zh') {
  const batch: DrawBatch = { id: 'sample', count: rows.length, results: rows, replayed: true,
    account: {} as DrawBatch['account'] }
  return mount(LotteryResultDialog, { props: { show: true, batch, canRepeat: false },
    global: { plugins: [createI18n({ legacy: false, locale, messages: { zh: { lottery: zh }, en: { lottery: en } } })],
      stubs: { BaseDialog: { props: ['title'], template: '<div><h2>{{ title }}</h2><slot/><slot name="footer"/></div>' },
        RouterLink: { template: '<a><slot/></a>' } } } })
}

describe('grand prize results', () => {
  it('defaults an incomplete legacy result to an ordinary boolean marker', () => {
    const legacy = record(19, true)
    delete (legacy as Partial<DrawRecord>).won
    const w = render([legacy])
    expect(w.findComponent(LotteryResultPrize).props('grand')).toBe(false)
    expect(w.find('.result-prize--grand').exists()).toBe(false)
  })

  it.each(['zh', 'en'] as const)('shows the localized single grand prize in %s', locale => {
    const w = render([record(9, true)], locale)
    const messages = locale === 'zh' ? zh : en
    expect(w.get('h2').text()).toBe(messages.user.grandPrizeResult)
    expect(w.get('.result-prize--grand').text()).toContain(messages.user.grandPrize)
    expect(w.get('[data-test="lottery-repeat"]').attributes('disabled')).toBeDefined()
  })

  it('keeps every record and preserves order within both groups', () => {
    const rows = Array.from({ length: 10 }, (_, i) => record(i + 1, [2, 7].includes(i + 1)))
    const w = render(rows)
    expect(w.findAll('[data-record-id]').map(el => Number(el.attributes('data-record-id'))))
      .toEqual([2, 7, 1, 3, 4, 5, 6, 8, 9, 10])
    expect(w.text()).toContain('本次抽中 2 个大奖')
    expect(rows[0].id).toBe(1)
  })

  it('treats historical, nonwinning, and none records as ordinary', () => {
    const none = record(3, true)
    none.prize.type = 'none'
    const missed = record(4, true)
    missed.won = false
    expect(render([record(1), record(2, false), none, missed]).find('.result-prize--grand').exists()).toBe(false)
  })

  it('preserves a pending coupon, guarantee and issuance error on a grand prize', () => {
    const row = record(7, true)
    row.status = 'pending'
    row.prize.type = 'coupon'
    row.prize.guarantee_mode = 'miss'
    row.error = 'Synthetic issuance error'
    const w = render([row])
    expect(w.get('[data-testid="guaranteed-result"]').text()).toBe(zh.user.guaranteed)
    expect(w.text()).toContain(zh.status.pending)
    expect(w.text()).toContain(row.error)
    expect(w.find('[data-testid="coupon-delivered"]').exists()).toBe(false)
  })

  it('scopes the dark gold theme to the winning card', () => {
    const filename = 'src/components/lottery/LotteryResultPrize.vue'
    const source = readFileSync(filename, 'utf8')
    const style = parse(source).descriptor.styles.find(block => block.scoped)
    expect(style).toBeDefined()
    const css = compileStyle({ source: style!.content, filename, id: 'data-v-test', scoped: true })
    expect(css.errors).toEqual([])
    expect(css.code).toMatch(/\.dark\s+\.result-prize--grand\[data-v-test\]/)
    expect(css.code).not.toMatch(/(?:^|\})\s*\.dark\s*\{/)
  })
})
