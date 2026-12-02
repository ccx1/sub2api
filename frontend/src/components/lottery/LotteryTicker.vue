<template>
  <div v-if="items.length" class="lottery-ticker" @mouseenter="hovered = true" @mouseleave="hovered = false"
    @focusin="focused = true" @focusout="onFocusOut">
    <Icon name="bell" size="sm" class="shrink-0 text-[var(--primary)]" aria-hidden="true" />
    <div ref="viewport" class="ticker-window">
      <ol ref="track" class="ticker-track" :style="{ transform: `translateX(${offset}px)` }" :aria-label="t('lottery.user.winnerFeed')">
        <li v-for="(item, index) in ordered" :key="`${item.id}-${index}`" class="ticker-item" :aria-hidden="index >= items.length ? 'true' : undefined">
          <time :datetime="item.drawn_at">{{ formatDateTime(item.drawn_at) }}</time><span>{{ item.masked_account }}</span><strong>{{ item.prize_name }}</strong>
        </li>
      </ol>
    </div>
    <button type="button" :aria-label="t(paused ? 'lottery.user.resume' : 'lottery.user.pause')" :aria-pressed="paused" @click="paused = !paused">{{ paused ? '▶' : 'Ⅱ' }}</button>
    <button type="button" :aria-label="t('lottery.user.nextWinner')" @click="next">›</button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import type { Winner } from '@/features/lottery/types'

const props = defineProps<{ items: Winner[]; suspended: boolean }>()
const { t } = useI18n()
const viewport = ref<HTMLElement>(), track = ref<HTMLElement>()
const offset = ref(0), head = ref(0), paused = ref(false), hovered = ref(false), focused = ref(false)
const hidden = ref(false), reduced = ref(false)
const repetitions = ref(3)
const ordered = computed(() => {
  if (!props.items.length) return []
  const list = props.items.map((_, index) => props.items[(head.value + index) % props.items.length])
  return Array.from({ length: repetitions.value }, () => list).flat()
})
const canRun = computed(() => props.items.length > 0 && !props.suspended && !paused.value && !hovered.value && !focused.value && !hidden.value && !reduced.value)
let frame = 0, last = 0, motion: MediaQueryList | null = null, observer: ResizeObserver | null = null
function stop() { cancelAnimationFrame(frame); frame = 0; last = 0 }
function width() { const first = track.value?.firstElementChild; return first?.getBoundingClientRect().width || (first?.textContent?.length || 40) * 7 + 24 }
function tick(timestamp: number) {
  frame = 0
  if (!canRun.value) return
  offset.value -= (last ? Math.min((timestamp - last) / 1000, .08) : 0) * 48; last = timestamp
  const firstWidth = width()
  if (offset.value <= -firstWidth) { offset.value += firstWidth; head.value = (head.value + 1) % props.items.length }
  frame = requestAnimationFrame(tick)
}
function schedule() { stop(); if (canRun.value) frame = requestAnimationFrame(tick) }
function next() { head.value = (head.value + 1) % props.items.length; offset.value = 0; schedule() }
function onFocusOut(event: FocusEvent) { if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node)) focused.value = false }
function visibility() { hidden.value = document.visibilityState === 'hidden' }
function motionChanged() { reduced.value = Boolean(motion?.matches); if (reduced.value) offset.value = 0 }
function resize() { repetitions.value = Math.max(2, Math.ceil((viewport.value?.clientWidth || 760) / (width() * Math.max(1, props.items.length))) + 2) }
watch(canRun, schedule)
watch(() => props.items.map(item => item.id).join(','), () => { head.value = 0; offset.value = 0; void nextTick(resize); schedule() })
onMounted(() => {
  visibility(); motion = window.matchMedia('(prefers-reduced-motion: reduce)'); motionChanged()
  document.addEventListener('visibilitychange', visibility); motion.addEventListener('change', motionChanged); schedule()
  observer = new ResizeObserver(resize); if (viewport.value) observer.observe(viewport.value); resize()
})
onUnmounted(() => { stop(); observer?.disconnect(); document.removeEventListener('visibilitychange', visibility); motion?.removeEventListener('change', motionChanged) })
</script>

<style scoped>
.lottery-ticker{display:flex;gap:10px;align-items:center;padding:9px 12px;border:1px solid var(--border);background:var(--surface-elevated);border-radius:8px}.ticker-window{overflow:hidden;min-width:0;flex:1}.ticker-track{display:flex;width:max-content;gap:0;list-style:none;margin:0;padding:0;will-change:transform}.ticker-item{display:inline-flex;align-items:center;flex-shrink:0;white-space:nowrap;gap:12px;padding-right:24px;font-size:12px}.ticker-item time{color:var(--text-soft);font-size:11px}.ticker-item span{color:var(--text-muted)}.ticker-item strong{font-weight:500;color:var(--primary)}button{width:24px;flex-shrink:0;color:var(--text-muted)}
</style>
