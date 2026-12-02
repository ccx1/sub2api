<template>
  <div class="min-w-0 space-y-3 rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-700" data-testid="vm-account-status">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="font-medium">{{ t('vm2api.status') }}</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-sm btn-secondary" :disabled="busy" data-testid="vm-status-refresh" @click="load">{{ t('vm2api.refreshStatus') }}</button>
        <button type="button" class="btn btn-sm btn-secondary" :disabled="busy" data-testid="vm-status-reconcile" @click="reconcile">{{ t('vm2api.retry') }}</button>
      </div>
    </div>
    <p v-if="loading" role="status" class="text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
    <dl class="grid min-w-0 gap-x-6 gap-y-2 sm:grid-cols-2">
      <div v-if="status"><dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('vm2api.provider') }}</dt><dd data-testid="hosting-status-provider" class="mt-1">{{ t(externalHostingProviderKey(status.provider)) }}</dd></div>
      <div><dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('vm2api.accountState') }}</dt><dd data-testid="vm-observed-state" class="mt-1 break-words">{{ translated('accountStates', accountState) }}</dd></div>
      <div><dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('vm2api.syncState') }}</dt><dd class="mt-1"><span data-testid="vm-sync-state" class="badge" :class="syncBadge">{{ translated('syncStates', syncState) }}</span></dd></div>
      <div v-if="status?.remote_account_id || status?.vm_id"><dt class="text-xs text-gray-500 dark:text-gray-400">{{ t(status?.provider === 'cps' ? 'vm2api.remoteAccountId' : 'vm2api.vmId') }}</dt><dd data-testid="hosting-resource-id" class="mt-1 break-all font-mono text-xs">{{ status?.provider === 'cps' ? status.remote_account_id || status.vm_id : status?.vm_id }}</dd></div>
      <div v-if="status?.last_sync_at"><dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('vm2api.lastSyncAt') }}</dt><dd class="mt-1"><time :datetime="status.last_sync_at">{{ dateText(status.last_sync_at) }}</time></dd></div>
    </dl>
    <div v-if="recentReason" data-testid="vm-sync-reason" class="space-y-1 break-words" :class="reasonClass" :role="recovered ? 'status' : 'alert'">
      <p class="font-medium">{{ t(recovered ? 'vm2api.recoveredError' : 'vm2api.recentReason') }}</p>
      <p v-if="status?.sync_error?.code" data-testid="vm-error-code">
        {{ translated('syncCodes', status.sync_error.code) }}<span v-if="status.sync_error.http_status"> · HTTP {{ status.sync_error.http_status }}</span>
      </p>
      <p>{{ recentReason }}</p>
      <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        <p v-if="status?.sync_error?.stage">{{ t('vm2api.failedStage') }}: {{ translated('syncStages', status.sync_error.stage) }}</p>
        <p v-if="status?.sync_error?.occurred_at">{{ t('vm2api.occurredAt') }}: <time :datetime="status.sync_error.occurred_at">{{ dateText(status.sync_error.occurred_at) }}</time></p>
        <p v-if="!recovered && status?.sync_error?.next_retry_at" data-testid="vm-next-retry">{{ t('vm2api.nextRetryAt') }}: <time :datetime="status.sync_error.next_retry_at">{{ dateText(status.sync_error.next_retry_at) }}</time></p>
        <p v-if="!recovered && status?.attempts">{{ t('vm2api.syncAttempts') }}: {{ status.attempts }}</p>
      </div>
    </div>
    <p v-if="loadError" role="alert" data-testid="vm-status-load-error" class="break-words text-red-600 dark:text-red-400">{{ t('vm2api.statusLoadFailed', { message: loadError }) }}</p>
    <p v-if="queueError" role="alert" data-testid="vm-status-queue-error" class="break-words text-red-600 dark:text-red-400">{{ t('vm2api.syncQueueFailed', { message: queueError }) }}</p>
    <p v-if="queued" role="status" data-testid="vm-status-queued" class="text-gray-600 dark:text-gray-300">{{ t('vm2api.syncQueued') }}</p>
  </div>
</template>
<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { vm2apiAPI, type VM2APIStatus } from '@/api/admin/vm2api'
import { formatDateTime } from '@/utils/format'
import { externalHostingProviderKey } from '@/utils/externalHosting'

const props = defineProps<{ accountId: number }>()
const { t, te } = useI18n()
const status = ref<VM2APIStatus | null>(null)
const loading = ref(false), queueing = ref(false), queued = ref(false)
const loadError = ref(''), queueError = ref('')
const busy = computed(() => loading.value || queueing.value)
let requestVersion = 0

const accountState = computed(() => status.value?.observed_state || status.value?.state || 'pending')
const syncState = computed(() => {
  if (queued.value) return 'pending'
  if (status.value?.sync_status) return status.value.sync_status
  if (accountState.value === 'ready') return 'ok'
  return status.value?.last_error ? 'blocked' : 'pending'
})
const recovered = computed(() => status.value?.sync_error?.recovered || status.value?.sync_status === 'ok' || (!status.value?.sync_status && accountState.value === 'ready'))
const recentReason = computed(() => status.value?.sync_error?.message || status.value?.last_error || '')
const warning = computed(() => syncState.value === 'retrying' || status.value?.sync_error?.retryable || status.value?.sync_error?.http_status === 429)
const syncBadge = computed(() => ({ ok: 'badge-success', pending: 'badge-gray', retrying: 'badge-warning', blocked: 'badge-danger' })[syncState.value])
const reasonClass = computed(() => recovered.value ? 'text-gray-500 dark:text-gray-400' : warning.value ? 'text-amber-700 dark:text-amber-400' : 'text-red-600 dark:text-red-400')
const dateText = (value: string) => formatDateTime(value) || '—'
const errorText = (cause: unknown) => (cause as { message?: string })?.message || t('vm2api.requestFailed')
function translated(group: string, value: string) {
  if (group === 'syncStages' && value === 'inspect_vm' && status.value?.provider === 'cps') return t('vm2api.cpsInspectAccount')
  const key = `vm2api.${group}.${value}`
  return te?.(key) ? t(key) : value
}
const isCurrent = (version: number, accountId: number) => version === requestVersion && accountId === props.accountId

async function load() {
  if (busy.value) return
  const version = ++requestVersion, accountId = props.accountId
  loading.value = true; loadError.value = ''; queued.value = false
  try {
    const result = await vm2apiAPI.status(accountId)
    if (isCurrent(version, accountId)) status.value = result
  } catch (cause) {
    if (isCurrent(version, accountId)) loadError.value = errorText(cause)
  } finally {
    if (isCurrent(version, accountId)) loading.value = false
  }
}
async function reconcile() {
  if (busy.value) return
  const version = ++requestVersion, accountId = props.accountId
  queueing.value = true; queueError.value = ''; queued.value = false
  try {
    await vm2apiAPI.reconcile(accountId)
    if (isCurrent(version, accountId)) queued.value = true
  } catch (cause) {
    if (isCurrent(version, accountId)) queueError.value = errorText(cause)
  } finally {
    if (isCurrent(version, accountId)) queueing.value = false
  }
}
watch(() => props.accountId, () => {
  requestVersion++
  status.value = null; loading.value = false; queueing.value = false
  queued.value = false; loadError.value = ''; queueError.value = ''
  void load()
}, { immediate: true })
onUnmounted(() => { requestVersion++ })
</script>
