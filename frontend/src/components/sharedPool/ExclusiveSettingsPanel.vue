<template>
  <form class="max-w-4xl space-y-5" data-test="exclusive-settings" @submit.prevent="save">
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <fieldset v-else :disabled="busy || !loaded" class="space-y-5">
      <div class="flex items-start justify-between gap-3"><div><h2 class="font-semibold">{{ t('sharedPool.exclusive.enabled') }}</h2><p class="input-hint">{{ t('sharedPool.exclusive.pendingHint') }}</p></div><Toggle v-model="enabled" :aria-label="t('sharedPool.exclusive.enabled')" :disabled="busy || !loaded" data-test="exclusive-settings-enabled" /></div>
      <div><h3 class="font-medium">{{ t('sharedPool.exclusive.rules') }}</h3><p class="input-hint">{{ t('sharedPool.exclusive.ruleHint') }}</p></div>
      <div v-for="(row, index) in rules" :key="row.key" class="grid grid-cols-1 items-end gap-3 border-b border-gray-200 pb-4 dark:border-dark-700 sm:grid-cols-[1fr_1fr_1fr_auto]">
        <label><span class="input-label">{{ t('sharedPool.platform') }}</span><select v-model="row.platform" class="input" @change="row.tier = '*' "><option v-for="platform in platforms" :key="platform">{{ platform }}</option></select></label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.tiers') }}</span><select v-model="row.tier" class="input"><option value="*">{{ t('sharedPool.exclusive.defaultTier') }}</option><option v-for="tier in subscriptionTierOptions[row.platform]" :key="tier.value" :value="tier.value">{{ tier.label }}</option></select></label>
        <label><span class="input-label">{{ t('sharedPool.exclusive.ruleId') }}</span><input v-model.number="row.ruleID" type="number" min="1" step="1" required class="input" :data-test="`quality-rule-${index}`" /></label>
        <button type="button" class="btn btn-secondary" @click="rules.splice(index, 1)">{{ t('common.remove') }}</button>
      </div>
      <div class="flex flex-wrap gap-3"><button type="button" class="btn btn-secondary" @click="addRule">{{ t('sharedPool.exclusive.addRule') }}</button><button class="btn btn-primary" :disabled="busy">{{ t(busy ? 'common.saving' : 'common.save') }}</button></div>
    </fieldset>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p><p v-if="saved" role="status" class="text-sm text-emerald-600">{{ t('sharedPool.exclusive.saved') }}</p>
    <button v-if="!loading && !loaded" type="button" class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
  </form>
</template>
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { exclusiveAdminAPI, type ExclusiveSettings } from '@/api/admin/exclusive'
import type { SharedPlatform } from '@/api/sharedPool'
import { subscriptionTierOptions } from './settlementPolicy'
const { t } = useI18n()
const platforms: SharedPlatform[] = ['openai', 'anthropic', 'gemini', 'antigravity']
const enabled = ref(false), loading = ref(false), loaded = ref(false), busy = ref(false), saved = ref(false), error = ref('')
const rules = ref<Array<{ key: number; platform: SharedPlatform; tier: string; ruleID: number | '' }>>([])
let rowKey = 0
function addRule() { rules.value.push({ key: ++rowKey, platform: 'openai', tier: '*', ruleID: '' }); saved.value = false }
async function load() {
  loading.value = true; error.value = ''
  try { const value = await exclusiveAdminAPI.settings(); enabled.value = value.enabled; rules.value = Object.entries(value.quality_rule_ids || {}).flatMap(([platform, tiers]) => Object.entries(tiers).map(([tier, ruleID]) => ({ key: ++rowKey, platform: platform as SharedPlatform, tier, ruleID }))); loaded.value = true }
  catch (e) { error.value = (e as Error).message || t('sharedPool.loadFailed') }
  finally { loading.value = false }
}
async function save() {
  if (busy.value || !loaded.value) return
  const quality_rule_ids: ExclusiveSettings['quality_rule_ids'] = {}
  for (const row of rules.value) {
    if (!Number.isSafeInteger(row.ruleID) || Number(row.ruleID) < 1 || quality_rule_ids[row.platform]?.[row.tier] !== undefined) { error.value = t('sharedPool.exclusive.invalidRules'); return }
    const platformRules = (quality_rule_ids[row.platform] ??= {})
    platformRules[row.tier] = Number(row.ruleID)
  }
  busy.value = true; saved.value = false; error.value = ''
  try { await exclusiveAdminAPI.saveSettings({ enabled: enabled.value, quality_rule_ids }); saved.value = true }
  catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
onMounted(load)
</script>
