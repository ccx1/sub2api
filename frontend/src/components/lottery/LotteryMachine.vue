<template>
  <div class="lottery-machine-panel">
    <div ref="host" class="lottery-machine" :aria-label="t('lottery.user.title')" role="img">
      <canvas ref="canvas" width="840" height="1060" :class="{ invisible: mode === 'ready' }" aria-hidden="true" />
    </div>
    <p v-if="mode !== 'ready'" class="text-xs text-[var(--text-soft)]" aria-live="polite">
      {{ t(mode === 'loading' ? 'lottery.user.machineLoading' : 'lottery.user.machineFallback') }}
    </p>
    <button v-if="playing" type="button" class="mt-2 text-sm text-[var(--primary)] underline" @click="finish">
      {{ t('lottery.user.skip') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { createCanvasScene } from '@/features/lottery/canvasScene'
import { createMachineRenderer, type MachineRenderer } from '@/features/lottery/machineRenderer'

const props = defineProps<{ animate: boolean }>()
const { t } = useI18n()
const host = ref<HTMLElement>(), canvas = ref<HTMLCanvasElement>()
const mode = ref<'loading' | 'ready' | 'fallback'>('loading'), playing = ref(false)
const engine = createCanvasScene()
let scene = engine.makeScene(), context: CanvasRenderingContext2D | null = null
let renderer: MachineRenderer | null = null, theme = 'dark', elapsed = 0
let frame = 0, timer = 0, lastTime = 0, resolvePlay: (() => void) | null = null
let observer: MutationObserver | null = null

function paint(time: number) {
  engine.setTheme(theme)
  if (context) engine.render(context, scene, Math.min(time, 3.84), '', false)
  renderer?.snapshot(time, theme)
}

function finish() {
  window.cancelAnimationFrame(frame); window.clearTimeout(timer)
  frame = 0; timer = 0; playing.value = false; elapsed = 5.25; paint(elapsed)
  const resolve = resolvePlay; resolvePlay = null; resolve?.()
}

function tick(timestamp: number) {
  if (!playing.value) return
  const delta = lastTime ? Math.min((timestamp - lastTime) / 1000, .06) : 0
  lastTime = timestamp; elapsed += delta
  for (let i = 0; i < 5; i++) engine.step(scene, delta / 5, elapsed > .4 && elapsed < 2.55, elapsed)
  paint(elapsed); frame = window.requestAnimationFrame(tick)
}

function play(force = false): Promise<void> {
  if (playing.value) return Promise.resolve()
  scene = engine.makeScene(); elapsed = 0; lastTime = 0; renderer?.reset(); paint(0)
  if (!props.animate && !force) { paint(5.25); return Promise.resolve() }
  playing.value = true
  return new Promise(resolve => {
    resolvePlay = resolve; frame = requestAnimationFrame(tick); timer = window.setTimeout(finish, 3850)
  })
}

watch(() => props.animate, enabled => { if (!enabled && playing.value) finish() })
onMounted(() => {
  try { context = canvas.value?.getContext('2d') || null } catch { context = null }
  context?.scale(2, 2)
  const updateTheme = () => { theme = document.documentElement.classList.contains('dark') ? 'dark' : 'light'; paint(elapsed) }
  updateTheme()
  observer = new MutationObserver(updateTheme); observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
  if (host.value) renderer = createMachineRenderer(host.value, value => { mode.value = value })
  paint(0)
})
onUnmounted(() => { window.cancelAnimationFrame(frame); window.clearTimeout(timer); observer?.disconnect(); renderer?.dispose(); resolvePlay?.(); resolvePlay = null })
defineExpose({ play, finish })
</script>

<style scoped>
.lottery-machine-panel{text-align:center;min-width:0}
.lottery-machine{position:relative;width:min(100%,360px);aspect-ratio:420/530;margin:auto;isolation:isolate}
.lottery-machine canvas{position:absolute;inset:0;width:100%;height:100%;display:block;object-fit:contain}
.lottery-machine :deep(.lottery-webgl){position:absolute;inset:0;width:100%!important;height:100%!important;object-fit:contain;touch-action:pan-y}
.invisible{visibility:hidden}
@media(min-width:1024px){
  .lottery-machine-panel{display:flex;height:100%;min-height:0;flex-direction:column}
  .lottery-machine-panel>p,.lottery-machine-panel>button{flex-shrink:0}
  .lottery-machine{flex:1;min-height:0;width:100%;aspect-ratio:auto}
}
</style>
