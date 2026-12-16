<template>
  <div class="dot-number" :title="value">
    <span :class="drawing ? 'sr-only' : 'numeric-fallback'">{{ value }}</span>
    <svg
      v-if="drawing"
      :viewBox="'0 0 ' + drawing.width + ' 8'"
      :style="{ width: drawing.width * 0.185 + 'em' }"
      aria-hidden="true"
    >
      <circle
        v-for="(point, index) in drawing.points"
        :key="index"
        :cx="point[0]"
        :cy="point[1]"
        r=".375"
      />
    </svg>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ value: string }>()
// 每行五位，控制真实数值的点阵字形。非拉丁货币单位保留原始文本。
const glyphs: Record<string, number[]> = {
  '0': [14, 17, 19, 21, 25, 17, 14],
  '1': [4, 12, 4, 4, 4, 4, 14],
  '2': [14, 17, 1, 2, 4, 8, 31],
  '3': [30, 1, 1, 14, 1, 1, 30],
  '4': [2, 6, 10, 18, 31, 2, 2],
  '5': [31, 16, 16, 30, 1, 1, 30],
  '6': [14, 16, 16, 30, 17, 17, 14],
  '7': [31, 1, 2, 4, 8, 8, 8],
  '8': [14, 17, 17, 14, 17, 17, 14],
  '9': [14, 17, 17, 15, 1, 1, 14],
  K: [17, 18, 20, 24, 20, 18, 17],
  M: [17, 27, 21, 21, 17, 17, 17],
  B: [30, 17, 17, 30, 17, 17, 30],
  $: [4, 15, 20, 14, 5, 30, 4],
  '-': [0, 0, 0, 14, 0, 0, 0],
  '.': [0, 0, 0, 0, 0, 0, 1],
  ',': [0, 0, 0, 0, 0, 1, 1, 2]
}
const drawing = computed(() => {
  const points: number[][] = []
  let cursor = 1
  for (const ch of props.value) {
    const rows = glyphs[ch]
    if (!rows) return null
    const narrow = ch === '.' || ch === ','
    rows.forEach((bits, y) => {
      for (let x = 0; x < 5; x++) {
        if (bits & (16 >> x)) points.push([cursor + x - (narrow ? 3 : 0), y + 0.5])
      }
    })
    cursor += narrow ? 3 : 6.5
  }
  return { width: cursor, points }
})
</script>

<style scoped>
.dot-number {
  display: grid;
  place-items: center;
  width: 100%;
  min-width: 0;
  margin: 16px 0;
  font-size: clamp(29px, 3vw, 54px);
  color: white;
  filter: drop-shadow(0 2px 5px #13233726);
  font-variant-numeric: tabular-nums;
}
.dot-number svg {
  max-width: 97%;
  max-height: 1.48em;
  fill: currentColor;
}
.numeric-fallback {
  font-size: clamp(21px, 7cqi, 44px);
  font-weight: 700;
  overflow-wrap: anywhere;
  text-align: center;
}
</style>
