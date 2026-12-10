<template>
  <section class="card p-5" data-testid="oauth-pool-policy">
    <div class="flex flex-wrap justify-between gap-3"><div><h2 class="font-semibold">{{ t('oauthOps.poolTitle') }}</h2><p class="input-hint">{{ t('oauthOps.poolHint') }}</p></div><button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('common.refresh') }}</button></div>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600">{{ error }}</p>
    <p v-if="!config && loading" class="mt-4 text-sm">{{ t('common.loading') }}</p>
    <form v-if="config" class="mt-4 space-y-4" @submit.prevent="save">
      <fieldset :disabled="busy || blocked" class="space-y-4">
        <div class="flex flex-wrap gap-5"><label class="flex items-center gap-2 text-sm"><input v-model="config.enabled" type="checkbox" />{{ t('common.enabled') }}</label><label class="flex items-center gap-2 text-sm"><input v-model="config.observe_only" type="checkbox" />{{ t('oauthOps.observeOnly') }}</label></div>
        <div class="grid gap-3 sm:grid-cols-3"><label v-for="key in idKeys" :key="key" class="text-xs">{{ t(`oauthOps.${key}`) }}<input v-model="ids[key]" class="input mt-1" :data-testid="`pool-${key}`" :placeholder="t('oauthOps.idsHint')" /></label></div>
        <p class="input-hint">{{ t('oauthOps.sourceHint') }}</p>
        <div class="flex flex-wrap gap-5"><label class="flex items-center gap-2 text-sm"><input v-model="config.capacity_enabled" type="checkbox" />{{ t('oauthOps.capacity_enabled') }}</label><label class="flex items-center gap-2 text-sm"><input v-model="config.metric_enabled" type="checkbox" />{{ t('oauthOps.metric_enabled') }}</label></div>
        <div class="grid gap-3 sm:grid-cols-3">
          <label class="text-xs">{{ t('oauthOps.combination') }}<select v-model="config.combination" class="input mt-1"><option value="any">{{ t('oauthOps.any') }}</option><option value="all">{{ t('oauthOps.all') }}</option></select></label>
          <label class="text-xs">{{ t('oauthOps.capacity_mode') }}<select v-model="config.capacity_mode" class="input mt-1"><option value="available">{{ t('oauthOps.available') }}</option><option value="quota">{{ t('oauthOps.quota') }}</option></select></label>
          <label class="text-xs">{{ t('oauthOps.recovery_action') }}<select v-model="config.recovery_action" class="input mt-1"><option v-for="action in ['keep','disable','pause']" :key="action" :value="action">{{ t(`oauthOps.${action}`) }}</option></select></label>
          <label v-for="field in numbers" :key="field.key" class="text-xs">{{ t(`oauthOps.${field.key}`) }}<input v-model.number="config[field.key]" class="input mt-1" type="number" required :min="field.min" :max="field.max" :step="field.key === 'metric_threshold' ? 'any' : 1" /></label>
          <label class="text-xs">{{ t('oauthOps.timezone') }}<input v-model.trim="config.timezone" class="input mt-1" required /></label>
        </div>
        <p v-if="!valid" class="text-sm text-amber-700">{{ t('oauthOps.invalid') }}</p>
        <button type="submit" class="btn btn-primary" :disabled="!valid">{{ t(busy ? 'common.saving' : 'common.save') }}</button>
      </fieldset>
    </form>
    <dl v-if="state" class="mt-5 grid gap-2 border-t border-gray-200 pt-4 text-xs dark:border-dark-600 sm:grid-cols-3" data-testid="pool-observation">
      <div><dt class="text-gray-500">{{ t('oauthOps.phase') }}</dt><dd>{{ t(`oauthOps.phases.${state.phase}`, state.phase) }}</dd></div>
      <div v-for="key in observationKeys" :key="key"><dt class="text-gray-500">{{ t(`oauthOps.${key}`) }}</dt><dd>{{ state.observation[key] ?? '—' }}</dd></div>
      <div><dt class="text-gray-500">{{ t('oauthOps.observedAt') }}</dt><dd>{{ state.observation.at }}</dd></div>
    </dl>
    <p class="input-hint mt-3">{{ t('oauthOps.ownershipHint') }}</p>
  </section>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { oauthOpsPoliciesAPI, parsePolicyIDs, validPolicyTimezone, type OAuthPoolPolicy, type OAuthPoolState } from '@/api/admin/oauthOpsPolicies'
import { extractApiErrorMessage } from '@/utils/apiError'
const { t } = useI18n()
const config = ref<OAuthPoolPolicy>(), state = ref<OAuthPoolState>(), error = ref(''), loading = ref(false), saving = ref(false), blocked = ref(false)
const busy = computed(() => loading.value || saving.value)
const idKeys = ['source_account_ids', 'source_group_ids', 'target_account_ids'] as const
const ids = reactive({ source_account_ids: '', source_group_ids: '', target_account_ids: '' })
const numbers = [
  { key: 'available_threshold', min: 0, max: 9999 }, { key: 'recovery_available', min: 1, max: 10000 },
  { key: 'minimum_samples', min: 1, max: 10000000 }, { key: 'metric_threshold', min: 0, max: 100 },
  { key: 'window_seconds', min: 30, max: 86400 }, { key: 'trigger_seconds', min: 0, max: 86400 },
  { key: 'recovery_seconds', min: 0, max: 86400 }, { key: 'pause_minutes', min: 1, max: 43200 },
  { key: 'cooldown_seconds', min: 0, max: 86400 }
] as const
const observationKeys = ['total', 'available', 'exhausted', 'unknown', 'metric', 'samples'] as const
const valid = computed(() => {
  const c = config.value
  return !!c && idKeys.every(key => parsePolicyIDs(ids[key]) !== undefined) && (!c.enabled || !!parsePolicyIDs(ids.target_account_ids)?.length) &&
    (c.capacity_enabled || c.metric_enabled) && c.recovery_available > c.available_threshold && validPolicyTimezone(c.timezone) &&
    numbers.every(f => Number.isFinite(c[f.key]) && c[f.key] >= f.min && c[f.key] <= f.max && (f.key === 'metric_threshold' || Number.isInteger(c[f.key])))
})
let alive = true, controller: AbortController | undefined
async function load() {
  if (busy.value) return
  loading.value = true; error.value = ''; controller = new AbortController()
  try {
    const response = await oauthOpsPoliciesAPI.pool(controller.signal)
    if (!alive) return
    config.value = response.config; state.value = response.state; blocked.value = false
    for (const key of idKeys) ids[key] = (response.config[key] ?? []).join(', ')
  } catch (failure) { if (alive) error.value = extractApiErrorMessage(failure, t('oauthOps.failed')) }
  finally { if (alive) loading.value = false }
}
async function save() {
  if (!config.value || busy.value || blocked.value || !valid.value) return
  saving.value = true; error.value = ''
  try {
    const payload = { ...config.value }
    for (const key of idKeys) payload[key] = parsePolicyIDs(ids[key])!
    const response = await oauthOpsPoliciesAPI.savePool(payload)
    if (alive) config.value = response.config
  } catch (failure) { if (alive) { blocked.value = true; error.value = extractApiErrorMessage(failure, t('oauthOps.failed')) } }
  finally { if (alive) saving.value = false }
}
onMounted(load)
onBeforeUnmount(() => { alive = false; controller?.abort() })
</script>
