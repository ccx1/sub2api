<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.adjust')" :close-on-escape="!busy" :show-close-button="!busy" @close="!busy && emit('close')">
    <form id="exclusive-adjust" class="space-y-4" @submit.prevent="submit">
      <p class="text-sm">{{ t('sharedPool.exclusive.selectedCount', { count: pendingIds.length }) }}</p><p class="input-hint">{{ t('sharedPool.exclusive.adjustHint') }}</p>
      <fieldset :disabled="busy" class="space-y-4">
        <label class="block"><span class="input-label">{{ t('sharedPool.exclusive.adjustment') }}</span><select v-model="operation" class="input"><option v-for="item in operations" :key="item" :value="item">{{ t(`sharedPool.exclusive.${item}`) }}</option></select></label>
        <label v-if="operation === 'setMax' || operation === 'addTimes'" class="block"><span class="input-label">{{ t('sharedPool.exclusive.value') }}</span><input v-model.number="value" type="number" :min="operation === 'setMax' ? 1 : -1000" max="1000" required class="input" /></label>
        <template v-if="operation === 'editSpecs' && code">
          <label class="block"><span class="input-label">{{ t('sharedPool.exclusive.validityDays') }}</span><input v-model.number="days" type="number" min="1" required class="input" /></label>
          <label class="flex items-center gap-2"><input v-model="withProxy" type="checkbox" />{{ t('sharedPool.exclusive.withProxy') }}</label>
          <p class="input-label">{{ t('sharedPool.exclusive.tiers') }}</p><p class="input-hint">{{ t('sharedPool.exclusive.allTiers') }}</p><div class="flex flex-wrap gap-3"><label v-for="tier in subscriptionTierOptions[code.platform]" :key="tier.value" class="flex items-center gap-2 text-sm"><input v-model="tiers" type="checkbox" :value="tier.value" />{{ tier.label }}</label></div>
        </template>
        <label class="block"><span class="input-label">{{ t('sharedPool.exclusive.reason') }}</span><textarea v-model="reason" required maxlength="500" class="input" rows="3" /></label>
      </fieldset>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    </form>
    <template #footer><button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button><button type="submit" form="exclusive-adjust" class="btn btn-primary" :disabled="busy || !reason.trim()">{{ t('common.save') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { exclusiveAdminAPI, type ExclusiveCode, type ExclusiveCodeAdjustment } from '@/api/admin/exclusive'
import { subscriptionTierOptions } from './settlementPolicy'
const props = defineProps<{ ids: number[]; code?: ExclusiveCode }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const operation = ref('setMax'), value = ref(props.code?.max_activations || 1), reason = ref(''), error = ref(''), busy = ref(false)
const days = ref(props.code?.validity_days || 30), withProxy = ref(props.code?.with_proxy ?? true), tiers = ref([...(props.code?.tiers || [])])
const pendingIds = ref([...props.ids])
const operations = computed(() => ['setMax', 'addTimes', 'voidRemaining', 'clearBinding', 'disable', 'enable', ...(props.code?.status === 'unused' ? ['editSpecs'] : [])])
async function submit() {
  if (busy.value || !reason.value.trim()) return
  const input: ExclusiveCodeAdjustment = { reason: reason.value.trim() }
  if (operation.value === 'setMax') input.max_activations = value.value
  if (operation.value === 'addTimes') input.delta = value.value
  if (operation.value === 'voidRemaining') input.void_remaining = true
  if (operation.value === 'clearBinding') input.clear_binding = true
  if (['enable', 'disable'].includes(operation.value)) input.disabled = operation.value === 'disable'
  if (operation.value === 'editSpecs') Object.assign(input, { tiers: tiers.value, validity_days: days.value, with_proxy: withProxy.value })
  busy.value = true; error.value = ''
  try {
    if (props.code) await exclusiveAdminAPI.adjust(props.code.id, input)
    else {
      const result = await exclusiveAdminAPI.batch(pendingIds.value, input)
      const results = new Map(result.items.map(item => [item.id, item]))
      pendingIds.value = pendingIds.value.filter(id => !results.has(id) || results.get(id)?.error)
      if (pendingIds.value.length) { error.value = t('sharedPool.exclusive.failedItems', { items: pendingIds.value.map(id => `#${id}: ${results.get(id)?.error || t('sharedPool.actionFailed')}`).join('; ') }); return }
    }
    emit('saved')
  } catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
</script>
