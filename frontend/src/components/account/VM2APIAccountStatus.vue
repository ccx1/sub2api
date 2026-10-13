<template>
  <div class="space-y-2 rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-700">
    <p class="font-medium">{{ t('vm2api.status') }}</p>
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <template v-else><p>{{ t('vm2api.vmId') }}: {{ status?.vm_id || '—' }}</p><p>{{ t('vm2api.state') }}: {{ status?.observed_state || status?.state || t('vm2api.noStatus') }}</p></template>
    <p v-if="status?.last_error || error" role="alert" class="break-words text-red-600">{{ status?.last_error || error }}</p>
    <button type="button" class="btn btn-secondary" :disabled="loading" @click="reconcile">{{ t('vm2api.retry') }}</button>
  </div>
</template>
<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { vm2apiAPI, type VM2APIStatus } from '@/api/admin/vm2api'
const props = defineProps<{ accountId: number }>()
const { t } = useI18n()
const status = ref<VM2APIStatus>(), loading = ref(false), error = ref('')
async function load() {
  loading.value = true; error.value = ''
  try { status.value = await vm2apiAPI.status(props.accountId) }
  catch (cause) { error.value = (cause as Error).message }
  finally { loading.value = false }
}
async function reconcile() {
  loading.value = true; error.value = ''
  try { await vm2apiAPI.reconcile(props.accountId); status.value = await vm2apiAPI.status(props.accountId) }
  catch (cause) { error.value = (cause as Error).message }
  finally { loading.value = false }
}
watch(() => props.accountId, load, { immediate: true })
</script>
