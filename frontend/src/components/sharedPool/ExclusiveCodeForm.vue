<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.generate')" :close-on-escape="!busy" :show-close-button="!busy" @close="!busy && emit('close')">
    <form id="exclusive-generate" class="space-y-4" @submit.prevent="submit">
      <fieldset :disabled="busy" class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <label><span class="input-label">{{ t('sharedPool.platform') }}</span><select v-model="form.platform" class="input" @change="form.tiers = []"><option v-for="platform in platforms" :key="platform">{{ platform }}</option></select></label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.count') }}</span><input v-model.number="form.count" type="number" min="1" max="100" required class="input" /></label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.maxActivations') }}</span><input v-model.number="form.max_activations" type="number" min="1" max="1000" required class="input" /></label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.validityDays') }}</span><input v-model.number="form.validity_days" type="number" min="1" required class="input" /></label>
        <div class="sm:col-span-2"><p class="input-label">{{ t('sharedPool.exclusive.tiers') }}</p><p class="input-hint">{{ t('sharedPool.exclusive.allTiers') }}</p><div class="flex flex-wrap gap-3"><label v-for="tier in subscriptionTierOptions[form.platform]" :key="tier.value" class="flex items-center gap-2 text-sm"><input v-model="form.tiers" type="checkbox" :value="tier.value" />{{ tier.label }}</label></div></div>
        <label class="flex items-center gap-2"><input v-model="form.with_proxy" type="checkbox" />{{ t('sharedPool.exclusive.withProxy') }}</label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.deadline') }}</span><input v-model="deadline" type="datetime-local" class="input" /></label>
        <label class="sm:col-span-2"><span class="input-label">{{ t('sharedPool.exclusive.notes') }}</span><input v-model="form.notes" maxlength="500" class="input" /></label>
      </fieldset>
      <p class="input-hint">{{ t('sharedPool.exclusive.firstStart', { days: form.validity_days }) }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    </form>
    <template #footer><button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button><button type="submit" form="exclusive-generate" class="btn btn-primary" :disabled="busy">{{ t(busy ? 'common.saving' : 'sharedPool.exclusive.generate') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { exclusiveAdminAPI, type ExclusiveCode, type ExclusiveGenerateInput } from '@/api/admin/exclusive'
import { subscriptionTierOptions } from './settlementPolicy'
const emit = defineEmits<{ close: []; saved: [codes: ExclusiveCode[]] }>()
const { t } = useI18n()
const platforms = ['openai', 'anthropic', 'gemini', 'antigravity'] as const
const form = reactive<ExclusiveGenerateInput>({ count: 1, platform: 'openai', tiers: [], max_activations: 1, validity_days: 30, with_proxy: true, expires_at: null, notes: '' })
const busy = ref(false), error = ref(''), deadline = ref('')
async function submit() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { emit('saved', await exclusiveAdminAPI.generate({ ...form, expires_at: deadline.value ? new Date(deadline.value).toISOString() : null })) }
  catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
</script>
