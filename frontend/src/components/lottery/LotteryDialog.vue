<template>
  <BaseDialog v-bind="$attrs" :show="show" :title="title" :content-class="[selector, contentClass].filter(Boolean).join(' ')" @close="$emit('close')">
    <slot /><template v-if="$slots.footer" #footer><slot name="footer" /></template>
  </BaseDialog>
</template>

<script lang="ts">
let sequence = 0
const stack = new Set<string>()
</script>

<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
const props = defineProps<{ show: boolean; title: string; contentClass?: string }>()
defineEmits<{ close: [] }>()
defineOptions({ inheritAttrs: false })
const selector = `lottery-dialog-${++sequence}`
function focusTrap(event: KeyboardEvent) {
  const open = [...stack]
  if (event.key !== 'Tab' || !props.show || open[open.length - 1] !== selector) return
  const panel = document.querySelector<HTMLElement>(`.${selector}`)
  const controls = [...(panel?.querySelectorAll<HTMLElement>('button:not([disabled]),input:not([disabled]),select:not([disabled]),a[href],[tabindex="0"]') || [])]
    .filter(element => !element.closest('[hidden]'))
  const first = controls[0], last = controls[controls.length - 1], active = document.activeElement
  if (!first || !last) return
  if (event.shiftKey && (active === first || !panel?.contains(active))) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && (active === last || !panel?.contains(active))) { event.preventDefault(); first.focus() }
}
watch(() => props.show, async value => {
  if (value) { stack.add(selector); await nextTick() }
  else stack.delete(selector)
}, { immediate: true })
onMounted(() => document.addEventListener('keydown', focusTrap))
onUnmounted(() => { stack.delete(selector); document.removeEventListener('keydown', focusTrap) })
</script>
