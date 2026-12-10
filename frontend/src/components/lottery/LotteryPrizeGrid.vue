<template>
  <section class="prize-panel">
    <p v-if="!prizes.length" class="py-8 text-center text-sm text-[var(--text-soft)]">{{ t('lottery.user.prizePoolEmpty') }}</p>
    <div v-else class="prize-grid" role="region" :aria-label="t('lottery.user.prize')" tabindex="0">
      <article v-for="prize in prizes" :key="prize.id" class="prize-item" :data-prize-id="prize.id">
        <span class="prize-mark" aria-hidden="true">{{ marks[prize.type] }}</span>
        <strong class="prize-name">{{ prize.name }}</strong>
        <p class="prize-description">{{ description(prize) }}</p>
        <div class="prize-meta">
          <p v-if="prize.display_probability != null" class="text-xs text-[var(--primary)]" data-test="prize-display-probability">{{ t('lottery.user.displayProbability', { value: prize.display_probability }) }}</p>
          <p v-if="prize.type !== 'none'" class="text-xs text-[var(--text-soft)]">
            {{ prize.stock === null ? t('lottery.user.unlimitedStock') : prize.stock === 0 ? t('lottery.user.exhausted') : t('lottery.user.remainingStock', { count: prize.stock }) }}
          </p>
        </div>
      </article>
    </div>
  </section>
</template>

<script setup lang="ts">
import { creditSymbol } from '@/utils/creditDisplay'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PublicPrize } from '@/features/lottery/types'
import { fragmentPrizeText } from '@/features/lottery/fragmentText'
defineProps<{ prizes: PublicPrize[] }>()
const { t } = useI18n()
const marks = computed(() => ({ balance: creditSymbol(), subscription: '◈', coupon: '▤', fragment: '✦', custom: '◇', none: '✧' }))
function description(prize: PublicPrize) {
  if (prize.type === 'balance') return t('lottery.user.balancePrize', { amount: prize.amount })
  if (prize.type === 'subscription') return t('lottery.user.subscriptionPrize', { group: prize.group_name, days: prize.days })
  if (prize.type === 'coupon') return t('lottery.user.couponPrize', { name: prize.coupon_name || prize.name })
  if (prize.type === 'fragment') return fragmentPrizeText(prize, t)
  return prize.type === 'custom' ? prize.description : t('lottery.status.none')
}
</script>

<style scoped>
.prize-panel{min-width:0;color:var(--text)}
.prize-grid{display:grid;grid-template-columns:minmax(0,1fr);gap:12px;min-width:0;align-content:start}
.prize-grid:focus-visible{outline:2px solid var(--primary);outline-offset:3px}
.prize-item{display:flex;min-width:0;flex-direction:column;gap:8px;border:1px solid var(--border);border-radius:8px;background:var(--surface-elevated);padding:18px 16px;text-align:center;overflow-wrap:anywhere}
.prize-mark{display:grid;place-items:center;flex-shrink:0;width:36px;height:36px;border:1px solid var(--border);border-radius:50%;color:var(--primary);background:var(--primary-soft);margin:0 auto 4px;font-size:20px}
.prize-name{font-size:14px;font-weight:500;line-height:1.5}
.prize-description{white-space:pre-wrap;font-size:12px;line-height:1.65;color:var(--text-muted)}
.prize-meta{display:grid;gap:4px;margin-top:auto;padding-top:4px}
@media(min-width:480px){.prize-grid{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(min-width:1024px){.prize-grid{grid-template-columns:repeat(3,minmax(0,1fr))}}
</style>
