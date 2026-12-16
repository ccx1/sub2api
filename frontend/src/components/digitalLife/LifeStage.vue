<template>
  <div
    class="life-stage"
    :class="{ 'life-mirror': login }"
  >
    <div ref="stage" class="life-image-plane" @pointermove="move" @pointerleave="target.a = 0">
    <img
      :src="background"
      alt=""
      width="1672"
      height="941"
      fetchpriority="high"
      draggable="false"
    />
    <canvas ref="canvas" aria-hidden="true"></canvas>
    <template v-if="!login">
      <button
        v-for="(model, i) in visibleModels"
        :key="model.id"
        type="button"
        :style="position(i)"
        class="life-node"
        :data-model="model.id"
        :aria-label="model.name"
        :aria-pressed="active === i"
        :title="model.name"
        @click="emit('select', i)"
        @pointerenter="hover = i"
        @pointerleave="hover = -1"
      >
        <PlatformIcon :platform="model.id" size="lg" />
      </button>
    </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount, watch } from 'vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import night from '@/assets/digital-life/life-dark.webp'
import day from '@/assets/digital-life/life-light.webp'
import mobileNight from '@/assets/digital-life/life-dark-mobile.webp'
import mobileDay from '@/assets/digital-life/life-light-mobile.webp'
import { lifeModels } from './useLifeTheme'
import { heads, nodesMobile } from './fibres'
import { paintLife } from './scene'

const props = withDefaults(
  defineProps<{
    dark: boolean
    paused: boolean
    login?: boolean
    active?: number
  }>(),
  { login: false, active: -1 }
)
const emit = defineEmits<{ select: [index: number] }>()
const stage = ref<HTMLDivElement>()
const canvas = ref<HTMLCanvasElement>()
const compact = window.matchMedia?.('(max-width: 760px)')
const mobile = ref(Boolean(compact?.matches))
const background = computed(() => {
  if (mobile.value) return props.dark ? mobileNight : mobileDay
  return props.dark ? night : day
})
const hover = ref(-1)
const visibleModels = computed(() => (mobile.value ? lifeModels.slice(0, 4) : lifeModels))
const pointer = { x: 0, y: 0, a: 0 }
const target = { ...pointer }
let ctx: CanvasRenderingContext2D | null = null
let raf = 0
let last = 0
let time = 0
let wakeTime = -1
let visible = true
let resize: ResizeObserver | undefined
let intersection: IntersectionObserver | undefined
let finish: (() => void) | undefined

function position(index: number) {
  const [x, y] = (mobile.value ? nodesMobile : heads)[index]
  return { left: x / 16.72 + '%', top: y / 9.41 + '%' }
}

function move(e: PointerEvent) {
  if (!stage.value || props.paused || e.pointerType === 'touch') return
  const box = stage.value.getBoundingClientRect()
  if (!box.width || !box.height) return
  // 登录页主视觉和 Canvas 同步等比裁切，鼠标坐标需补偿被裁掉的部分。
  const scale = Math.max(box.width / 1672, box.height / 941)
  const dx = props.login ? (1672 * scale - box.width) * 0.3 : 0
  const dy = props.login ? (941 * scale - box.height) * 0.35 : 0
  target.x = (e.clientX - box.left + dx) / scale
  target.y = (e.clientY - box.top + dy) / scale
  target.a = 1
}

function draw() {
  if (!ctx) return
  for (const key of ['x', 'y', 'a'] as const) pointer[key] += (target[key] - pointer[key]) * 0.2
  paintLife(ctx, {
    pointer,
    mobile: mobile.value,
    login: props.login,
    dark: props.dark,
    t: time,
    active: hover.value >= 0 ? hover.value : props.active,
    awake: wakeTime < 0 ? -1 : (performance.now() - wakeTime) / 300
  })
}

function tick(now: number) {
  if (now - last >= 32) {
    time += Math.min(0.06, (now - last) / 1000)
    last = now
    draw()
  }
  raf = requestAnimationFrame(tick)
}

function refresh() {
  if (raf) cancelAnimationFrame(raf)
  raf = 0
  if (!visible || document.hidden || props.paused || !ctx) {
    finish?.()
    return
  }
  last = performance.now()
  raf = requestAnimationFrame(tick)
}

function fit() {
  mobile.value = Boolean(compact?.matches)
  const el = canvas.value
  if (!el?.clientWidth || !el.clientHeight) {
    ctx = null
    refresh()
    return
  }
  ctx = el.getContext('2d')
  if (!ctx) return
  el.width = Math.min(1920, Math.round(el.clientWidth * Math.min(window.devicePixelRatio || 1, 1.5)))
  el.height = Math.round((el.width * 941) / 1672)
  draw()
  refresh()
}

// 动画只在可见并启用动效时短暂播放。隐藏、暂停、销毁均立即释放跳转。
function awaken() {
  if (!raf || !ctx || props.paused || !visible || document.hidden) return
  finish?.()
  wakeTime = performance.now()
  return new Promise<void>((resolve) => {
    const id = window.setTimeout(() => finish?.(), 880)
    finish = () => {
      window.clearTimeout(id)
      finish = undefined
      resolve()
    }
  })
}
defineExpose({ awaken })

watch(() => props.paused, refresh)
watch(() => [props.dark, props.active], draw)
onMounted(() => {
  const el = stage.value
  if (!el) return
  if (typeof ResizeObserver !== 'undefined') {
    resize = new ResizeObserver(fit)
    resize.observe(el)
  }
  if (typeof IntersectionObserver !== 'undefined') {
    intersection = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      refresh()
    })
    intersection.observe(el)
  }
  document.addEventListener('visibilitychange', refresh)
  compact?.addEventListener?.('change', fit)
  window.addEventListener('resize', fit)
  fit()
})
onBeforeUnmount(() => {
  finish?.()
  if (raf) cancelAnimationFrame(raf)
  ctx = null
  resize?.disconnect()
  intersection?.disconnect()
  compact?.removeEventListener?.('change', fit)
  document.removeEventListener('visibilitychange', refresh)
  window.removeEventListener('resize', fit)
})
</script>

<style scoped>
.life-stage {
  position: absolute;
  inset: 0 0 auto;
  width: 100%;
  aspect-ratio: 1672/941;
  mask-image: linear-gradient(black 70%, transparent 100%);
}
.life-image-plane {
  position: absolute;
  inset: 0;
}
@media (min-width: 761px) {
  .life-stage:not(.life-mirror) {
    inset: 0;
    height: 100%;
    aspect-ratio: auto;
    container-type: size;
    mask-image: none;
  }
  /* 六个节点、光流和人物共享坐标系，最下方节点始终高于模型栏。 */
  .life-stage:not(.life-mirror) .life-image-plane {
    inset: max(-4%, calc(50% - 28.14vw)) 0 auto auto;
    width: min(100%, 210cqh);
    aspect-ratio: 1672 / 941;
  }
  .life-stage:not(.life-mirror) :is(img, canvas) {
    mask-image: linear-gradient(to right,transparent,#000 29%), linear-gradient(transparent,#000 14%,#000 63%,transparent 94%);
    mask-composite: intersect;
  }
}
.life-mirror {
  inset: 0;
  height: 100%;
  aspect-ratio: auto;
  mask-image: none;
}
.life-mirror::after {
  content: '';
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, var(--life-bg) 0%, transparent 14%, transparent 56%, color-mix(in srgb, var(--life-bg) 65%, transparent) 73%, var(--life-bg) 100%);
  pointer-events: none;
}
.life-stage :is(canvas, img) {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
}
.life-mirror :is(canvas, img) {
  object-fit: cover;
  object-position: 30% 35%;
}
.life-mirror img {
  /* 仅底图镜像，Canvas 内部已经镜像绘制。 */
  object-position: 70% 35%;
  transform: scaleX(-1);
}
.life-node {
  display: grid;
  place-items: center;
  position: absolute;
  translate: -50% -50%;
  width: clamp(36px, 3.45vw, 65px);
  aspect-ratio: 1;
  border-radius: 50%;
  border: 1px solid rgb(180 235 255 / 0.84);
  color: #effaff;
  background: rgb(3 20 47 / 0.89);
  box-shadow:
    0 0 0 5px rgb(143 228 255 / 0.25),
    0 0 28px #47d4ff50;
}
.life-node :deep(svg) {
  width: 56%;
  height: 56%;
}
.life-node:is(:hover, :focus-visible, [aria-pressed='true']) {
  outline: 2px solid #9dfaff;
  outline-offset: 4px;
  box-shadow: 0 0 28px #46dbff;
}
@media (max-width: 760px) {
  .life-stage {
    width: 187.21%;
    left: -74.19%;
    top: 8.6vw;
    mask-image: linear-gradient(transparent, black 14%, black 80%, transparent);
  }
  .life-node {
    width: clamp(31px, 8.3vw, 48px);
  }
}
</style>
