<template>
  <section class="prize-carousel card" :data-rows="rows" :data-columns="columns" :style="{ '--carousel-mobile-height': rows === 2 ? '320px' : '436px' }" @mouseenter="hovered = true" @mouseleave="hovered = false" @focusin="focused = true" @focusout="focusOut">
    <header class="carousel-header">
      <h2 class="text-sm font-semibold">{{ t('lottery.user.prizePool') }}</h2>
      <button type="button" class="text-xs text-[var(--primary)] underline" data-test="prize-pool-view-all" @click="$emit('viewAll')">{{ t('lottery.user.viewPrizePool') }}</button>
    </header>
    <div v-if="prizes.length" class="carousel-viewport" role="region" :aria-label="t('lottery.user.prizePool')" tabindex="0" @keydown.left.prevent="move(-1)" @keydown.right.prevent="move(1)">
      <div class="carousel-track" :class="{ 'reduce-motion': reduced }" :style="{ transform: `translateX(-${currentPage * 100}%)` }">
        <div v-for="(page, index) in pages" :key="index" class="carousel-page" :style="gridStyle" :data-prize-page="index + 1" :aria-hidden="index !== currentPage ? 'true' : undefined" :inert="index !== currentPage ? true : undefined">
          <article v-for="prize in page" :key="prize.id" class="carousel-prize" :data-prize-id="prize.id">
            <div class="prize-heading"><span class="prize-mark" aria-hidden="true">{{ marks[prize.type] }}</span><strong class="prize-name" :title="prize.name">{{ prize.name }}</strong></div>
            <p class="prize-description">{{ description(prize) }}</p>
            <div class="prize-meta">
              <p v-if="prize.display_probability != null" class="truncate text-[var(--primary)]" data-test="prize-display-probability">{{ t('lottery.user.displayProbability', { value: prize.display_probability }) }}</p>
              <p v-if="prize.type !== 'none'" class="truncate text-[var(--text-soft)]">{{ stockText(prize) }}</p>
            </div>
          </article>
        </div>
      </div>
    </div>
    <p v-else class="carousel-empty text-sm text-[var(--text-soft)]" data-test="prize-pool-empty">{{ t('lottery.user.prizePoolEmpty') }}</p>
    <footer v-if="pages.length" class="carousel-footer">
      <button type="button" class="carousel-control" :aria-label="t('lottery.user.previousPrizes')" :disabled="pages.length < 2" data-test="prizes-previous" @click="move(-1)">‹</button>
      <p class="text-xs text-[var(--text-muted)]" :aria-live="canRun ? 'off' : 'polite'" data-test="prize-page-status">{{ t('lottery.user.prizePage', { page: currentPage + 1, pages: pages.length }) }}</p>
      <button type="button" class="carousel-control" :aria-label="t('lottery.user.nextPrizes')" :disabled="pages.length < 2" data-test="prizes-next" @click="move(1)">›</button>
      <button v-if="pages.length > 1" type="button" class="carousel-control ml-auto" :aria-label="t(paused ? 'lottery.user.resumePrizes' : 'lottery.user.pausePrizes')" :aria-pressed="paused" data-test="prizes-pause" @click="paused = !paused">{{ paused ? '▶' : 'Ⅱ' }}</button>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { creditSymbol } from '@/utils/creditDisplay'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PublicPrize } from '@/features/lottery/types'
import { fragmentPrizeText } from '@/features/lottery/fragmentText'
const props = defineProps<{ prizes: PublicPrize[]; rows: 2 | 3; suspended?: boolean }>()
defineEmits<{ viewAll: [] }>()
const { t } = useI18n()
const wide = ref(false), reduced = ref(false), hidden = ref(false), mounted = ref(false)
const currentPage = ref(0), paused = ref(false), hovered = ref(false), focused = ref(false)
const columns = computed(() => wide.value ? 3 : 2)
const pageSize = computed(() => columns.value * props.rows)
const pages = computed(() => Array.from({ length: Math.ceil(props.prizes.length / pageSize.value) },
  (_, index) => props.prizes.slice(index * pageSize.value, (index + 1) * pageSize.value)))
const gridStyle = computed(() => ({ gridTemplateColumns: `repeat(${columns.value}, minmax(0, 1fr))`, gridTemplateRows: `repeat(${props.rows}, minmax(0, 1fr))` }))
const canRun = computed(() => mounted.value && pages.value.length > 1 && !props.suspended && !paused.value && !hovered.value && !focused.value && !hidden.value && !reduced.value)
const marks = computed(() => ({ balance: creditSymbol(), subscription: '◈', coupon: '▤', fragment: '✦', custom: '◇', none: '✧' }))
let timer = 0, viewportQuery: MediaQueryList | null = null, motionQuery: MediaQueryList | null = null
function stop() { window.clearInterval(timer); timer = 0 }
function schedule() { stop(); if (canRun.value) timer = window.setInterval(() => move(1), 6000) }
function move(direction: -1 | 1) {
  const count = pages.value.length
  if (count < 2) return
  currentPage.value = (currentPage.value + direction + count) % count
}
function focusOut(event: FocusEvent) { if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) focused.value = false }
function visibilityChanged() { hidden.value = document.visibilityState === 'hidden' }
function viewportChanged() { wide.value = Boolean(viewportQuery?.matches) }
function motionChanged() { reduced.value = Boolean(motionQuery?.matches) }
function description(prize: PublicPrize) {
  if (prize.type === 'balance') return t('lottery.user.balancePrize', { amount: prize.amount })
  if (prize.type === 'subscription') return t('lottery.user.subscriptionPrize', { group: prize.group_name, days: prize.days })
  if (prize.type === 'coupon') return t('lottery.user.couponPrize', { name: prize.coupon_name || prize.name })
  if (prize.type === 'fragment') return fragmentPrizeText(prize, t)
  return prize.type === 'custom' ? prize.description : t('lottery.status.none')
}
function stockText(prize: PublicPrize) {
  if (prize.stock === null) return t('lottery.user.unlimitedStock')
  return prize.stock === 0 ? t('lottery.user.exhausted') : t('lottery.user.remainingStock', { count: prize.stock })
}
watch(canRun, schedule)
watch([() => props.prizes, () => props.prizes.map(prize => prize.id).join(','), pageSize], () => { currentPage.value = 0; schedule() })
onMounted(() => {
  viewportQuery = window.matchMedia('(min-width: 640px)'); motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)')
  viewportChanged(); motionChanged(); visibilityChanged()
  viewportQuery.addEventListener('change', viewportChanged); motionQuery.addEventListener('change', motionChanged)
  document.addEventListener('visibilitychange', visibilityChanged); mounted.value = true; schedule()
})
onUnmounted(() => {
  mounted.value = false; stop()
  viewportQuery?.removeEventListener('change', viewportChanged); motionQuery?.removeEventListener('change', motionChanged)
  document.removeEventListener('visibilitychange', visibilityChanged)
})
</script>

<style scoped>
.prize-carousel{display:flex;height:var(--carousel-mobile-height);min-width:0;min-height:var(--carousel-mobile-height);flex-shrink:0;flex-direction:column;overflow:hidden;padding:16px;gap:10px}
.carousel-header{display:flex;flex-shrink:0;align-items:center;justify-content:space-between;gap:10px}
.carousel-header h2{min-width:0}.carousel-header button{flex-shrink:0}
.carousel-viewport{flex:1;min-height:0;min-width:0;overflow:hidden;border-radius:8px}
.carousel-viewport:focus-visible{outline:2px solid var(--primary);outline-offset:2px}
.carousel-track{display:flex;height:100%;transition:transform .35s ease;will-change:transform}
.carousel-track.reduce-motion{transition:none}
.carousel-page{display:grid;flex:0 0 100%;width:100%;height:100%;min-width:0;min-height:0;gap:8px;padding:1px}
.carousel-prize{display:flex;min-width:0;min-height:0;flex-direction:column;gap:4px;overflow:hidden;border:1px solid var(--border);border-radius:8px;background:var(--surface-elevated);padding:8px;overflow-wrap:anywhere}
.prize-heading{display:flex;min-width:0;align-items:center;gap:6px;flex-shrink:0}.prize-mark{display:grid;place-items:center;flex-shrink:0;width:22px;height:22px;color:var(--primary);background:var(--primary-soft);border-radius:6px;font-size:14px}
.prize-name,.prize-description{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;min-width:0;line-height:1.3}
.prize-name{font-size:12px;font-weight:500;max-height:2.6em}.prize-description{font-size:11px;color:var(--text-muted);max-height:2.6em;flex-shrink:0}
.prize-meta{display:flex;justify-content:space-between;gap:5px;margin-top:auto;min-width:0;font-size:10px;line-height:1.4;flex-shrink:0}.prize-meta p{min-width:0}
.carousel-footer{display:flex;flex-shrink:0;align-items:center;gap:8px}.carousel-control{display:grid;place-items:center;flex-shrink:0;min-width:26px;height:26px;color:var(--text-muted);border-radius:5px}.carousel-control:hover{background:var(--surface-subtle)}.carousel-control:disabled{opacity:.35}
.carousel-empty{display:grid;flex:1;min-height:0;place-items:center;padding:20px;text-align:center}
@media(min-width:1024px){.prize-carousel{height:100%;min-height:0}}
@media(prefers-reduced-motion:reduce){.carousel-track{transition:none}}
</style>
