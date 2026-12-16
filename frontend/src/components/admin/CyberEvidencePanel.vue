<template>
  <section class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-600" data-test="cyber-evidence">
    <h3 class="font-semibold">{{ t('admin.riskControl.evidence.title') }}</h3>
    <p class="text-sm text-gray-500">{{ t('admin.riskControl.evidence.scope') }}</p>
    <p class="text-sm text-amber-700 dark:text-amber-300">{{ t('admin.riskControl.evidence.score') }}</p>
    <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('admin.riskControl.evidence.load') }}</button>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="record">
      <p class="break-all text-sm">UID {{ record.user_id ?? '-' }} · {{ record.request_id || '-' }} · {{ record.occurred_at }}</p>
      <p class="text-sm">{{ t('admin.riskControl.evidence.state') }}: {{ statusText(record.status) }}</p>
      <p v-if="!record.payload" class="text-sm">{{ t('admin.riskControl.evidence.noHistory') }}</p>
      <template v-else>
        <p class="break-words text-sm">{{ record.payload.redaction_version }} · {{ record.payload.source }} · HTTP {{ record.payload.upstream_http_status ?? '-' }} · {{ record.payload.original_bytes }} bytes · {{ t(record.payload.complete && !record.payload.truncated ? 'admin.riskControl.evidence.complete' : 'admin.riskControl.evidence.truncated') }}</p>
        <p class="text-sm">{{ t('admin.riskControl.evidence.expires') }}: {{ record.expires_at || '-' }}</p>
        <h4 class="font-medium">{{ t('admin.riskControl.evidence.input') }}</h4>
        <pre class="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-950 p-4 text-sm text-gray-100">{{ formattedInput }}</pre>
        <h4 class="font-medium">{{ t('admin.riskControl.evidence.reason') }}</h4>
        <pre class="max-h-40 overflow-auto whitespace-pre-wrap break-words text-sm">{{ record.payload.upstream_reason || '-' }}</pre>
        <p class="text-xs text-gray-500">{{ t('admin.riskControl.evidence.redaction') }}</p>
      </template>
      <div v-if="record.payload" class="flex flex-wrap gap-2">
        <button v-if="record.payload" type="button" class="btn btn-secondary" :disabled="busy" @click="download">{{ t('admin.riskControl.evidence.export') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="confirming = true">{{ t('admin.riskControl.evidence.delete') }}</button>
      </div>
      <div v-if="confirming" class="space-y-2" role="group">
        <p>{{ t('admin.riskControl.evidence.confirmDelete') }}</p>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="confirming = false">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-danger" :disabled="busy" @click="remove">{{ t('common.delete') }}</button>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { deleteEvidence, exportEvidence, getEvidence, type CyberEvidence } from '@/api/admin/cyberEvidence'
const props = defineProps<{ logId: number }>()
const emit = defineEmits<{ deleted: [] }>()
const { t, te } = useI18n()
const record = ref<CyberEvidence | null>(null)
const busy = ref(false)
const error = ref('')
const confirming = ref(false)
let generation = 0
function clearRecord() {
  generation++
  busy.value = false
  confirming.value = false
  record.value = null
  error.value = ''
}
watch(() => props.logId, clearRecord, { flush: 'sync' })
onBeforeUnmount(clearRecord)
const formattedInput = computed(() => {
  const text = record.value?.payload?.input || ''
  try { return JSON.stringify(JSON.parse(text), null, 2) } catch { return text }
})
function statusText(state: string) {
  const key = `admin.riskControl.evidence.status.${state}`
  return te(key) ? t(key) : t('admin.riskControl.evidence.status.unavailable')
}
async function perform<T>(request: (id: number) => Promise<T>, apply: (value: T, id: number) => void) {
  if (busy.value) return
  const token = generation
  const id = props.logId
  busy.value = true
  error.value = ''
  try {
    const value = await request(id)
    if (token === generation) apply(value, id)
  } catch {
    if (token === generation) error.value = t('admin.riskControl.evidence.failed')
  } finally {
    if (token === generation) busy.value = false
  }
}
function load() {
  if (busy.value) return
  confirming.value = false
  record.value = null
  return perform(getEvidence, (value, id) => {
    if (value.log_id !== id) throw new Error('Unexpected log ID')
    record.value = value
  })
}
function download() {
  return perform(exportEvidence, (blob, id) => {
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `cyber-evidence-${id}.json`
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  })
}
function remove() {
  if (!confirming.value) return
  return perform(deleteEvidence, () => {
    if (record.value) record.value = { ...record.value, status: 'deleted', payload: undefined }
    confirming.value = false
    emit('deleted')
  })
}
</script>
