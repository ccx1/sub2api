<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.activate')" :show-close-button="!busy" :close-on-escape="!busy" @close="!busy && emit('close')">
    <form class="space-y-4" @submit.prevent="previewCode">
      <p class="font-medium break-words">{{ account.name }}</p>
      <label class="block"><span class="input-label">{{ t('sharedPool.exclusive.code') }}</span><input v-model="code" required autocomplete="off" class="input font-mono" :disabled="busy" data-test="exclusive-code" @input="preview = null" /></label>
      <button class="btn btn-secondary" :disabled="busy || !code.trim()">{{ t('sharedPool.exclusive.preview') }}</button>
    </form>
    <div v-if="preview" class="mt-4 space-y-3 text-sm" data-test="exclusive-preview">
      <dl class="grid grid-cols-2 gap-3">
        <div><dt class="text-gray-500">{{ t('sharedPool.platform') }}</dt><dd>{{ preview.platform }}</dd></div>
        <div><dt class="text-gray-500">{{ t('sharedPool.exclusive.tiers') }}</dt><dd>{{ preview.tiers?.join(', ') || t('sharedPool.exclusive.allTiers') }}</dd></div>
        <div><dt class="text-gray-500">{{ t('sharedPool.exclusive.remaining') }}</dt><dd>{{ preview.remaining_activations }}</dd></div>
        <div><dt class="text-gray-500">{{ t('sharedPool.proxy') }}</dt><dd>{{ t(withPlatformProxy ? 'sharedPool.exclusive.withProxy' : 'sharedPool.exclusive.withoutProxy') }}</dd></div>
      </dl>
      <p class="rounded-lg bg-cyan-50 p-3 dark:bg-cyan-950/30">{{ preview.service_expires_at ? t('sharedPool.exclusive.sharedExpiry', { date: formatDateTime(preview.service_expires_at) }) : t('sharedPool.exclusive.firstStart', { days: preview.validity_days }) }}</p>
      <p>{{ t('sharedPool.exclusive.noRenewal') }}</p><p>{{ t('sharedPool.exclusive.qualityHint') }}</p>
      <p v-if="!withPlatformProxy && !account.has_custom_proxy" class="text-amber-600">{{ t('sharedPool.exclusive.proxyRequired') }}</p>
      <label class="flex items-start gap-2"><input v-model="accepted" type="checkbox" :disabled="busy" data-test="exclusive-accept" /><span>{{ t('sharedPool.exclusive.terms') }}</span></label>
    </div>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600">{{ error }}</p>
    <template #footer><button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button><button class="btn btn-primary" :disabled="busy || !preview || !accepted || preview.remaining_activations < 1 || !['active', 'unused'].includes(preview.status)" data-test="exclusive-redeem" @click="activate">{{ t(busy ? 'common.saving' : 'sharedPool.exclusive.confirm') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { sharedPoolAPI, type SharedAccount } from '@/api/sharedPool'
import type { ExclusiveCode } from '@/api/admin/exclusive'
import { formatDateTime } from '@/utils/format'
const props = defineProps<{ account: SharedAccount }>()
const emit = defineEmits<{ close: []; activated: [warning?: string] }>()
const { t } = useI18n()
const code = ref(''), preview = ref<ExclusiveCode | null>(null), accepted = ref(false), busy = ref(false), error = ref('')
const withPlatformProxy = computed(() => props.account.execution_mode === 'vm2api' || preview.value?.with_proxy === true)
let operationCode = '', operationKey = ''
async function previewCode() {
  if (busy.value || !code.value.trim()) return
  busy.value = true; error.value = ''; preview.value = null; accepted.value = false
  try { preview.value = await sharedPoolAPI.exclusivePreview(code.value.trim()) }
  catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
async function activate() {
  if (busy.value || !preview.value || !accepted.value) return
  busy.value = true; error.value = ''
  const currentCode = code.value.trim()
  if (operationCode !== currentCode) { operationCode = currentCode; operationKey = `exclusive-${crypto.randomUUID()}` }
  try { const result = await sharedPoolAPI.exclusiveRedeem(props.account.id, currentCode, operationKey); emit('activated', result.warning) }
  catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
</script>
