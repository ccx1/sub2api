<template>
  <section class="space-y-2 rounded border border-gray-200 p-3 dark:border-dark-600">
    <p class="input-hint">{{ t('ranxiManagement.syncWhitelistHint') }}</p>
    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="btn btn-secondary btn-sm" :disabled="disabled || running || !accountIds.length" @click="start(accountIds)">{{ t('ranxiManagement.syncWhitelist') }}</button>
      <button v-if="running" type="button" class="btn btn-secondary btn-sm" @click="stopped = true">{{ t('ranxiManagement.stopQueue') }}</button>
      <button v-if="failed.length && !running" type="button" class="btn btn-secondary btn-sm" :disabled="disabled" @click="start(failed)">{{ t('ranxiManagement.retryFailed') }}</button>
      <span v-if="total" role="status" class="text-xs">{{ t('ranxiManagement.syncCompleted', { done, total, failed: failed.length }) }}</span>
    </div>
    <p v-for="error in errors" :key="error.id" class="text-xs text-red-600">#{{ error.id }} {{ error.message }}</p>
  </section>
</template>
<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { syncUpstreamModels } from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ accountIds: number[]; disabled?: boolean }>()
const emit = defineEmits<{ completed: [] }>()
const { t } = useI18n()
const running = ref(false), stopped = ref(false), done = ref(0), total = ref(0)
const failed = ref<number[]>([]), errors = ref<{id: number; message: string}[]>([])
let version = 0
watch(() => props.accountIds.join(','), () => { version++; stopped.value = true; running.value = false; failed.value = []; errors.value = []; total.value = 0 })
onUnmounted(() => { version++; stopped.value = true })
async function start(ids: number[]) {
  if (running.value || props.disabled) return
  const own = ++version, queue = [...new Set(ids)]
  running.value = true; stopped.value = false; done.value = 0; total.value = queue.length; failed.value = []; errors.value = []
  for (const id of queue) {
    if (own !== version || stopped.value) break
    try { await syncUpstreamModels(id, { apply: true, whitelist_only: true }) }
    catch (error) {
      if (own !== version) return
      failed.value.push(id); errors.value.push({id, message: extractApiErrorMessage(error, t('ranxiManagement.syncFailed'))})
    }
    if (own !== version) return
    done.value++
  }
  if (own === version) { running.value = false; emit('completed') }
}
</script>
