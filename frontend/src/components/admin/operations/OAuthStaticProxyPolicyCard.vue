<template>
  <section id="oauth-static-proxy" class="card p-5" data-testid="oauth-static-proxy-policy">
    <div class="flex flex-wrap justify-between gap-3"><div><h2 class="font-semibold">{{ t('oauthOps.proxyTitle') }}</h2><p class="input-hint">{{ t('oauthOps.proxyHint') }}</p></div><button class="btn btn-secondary" :disabled="busy" type="button" @click="load">{{ t('common.refresh') }}</button></div>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600">{{ error }}</p><p v-if="!config && loading" class="mt-4 text-sm">{{ t('common.loading') }}</p>
    <form v-if="config" class="mt-4" @submit.prevent="save"><fieldset :disabled="busy || blocked" class="space-y-4">
      <div class="flex flex-wrap gap-5"><label class="flex items-center gap-2 text-sm"><input v-model="config.enabled" type="checkbox" />{{ t('common.enabled') }}</label><label class="flex items-center gap-2 text-sm"><input v-model="config.apply_to_new" type="checkbox" />{{ t('oauthOps.apply_to_new') }}</label></div>
      <div class="flex flex-wrap gap-4"><label v-for="platform in platforms" :key="platform" class="flex items-center gap-2 text-sm"><input v-model="config.platforms" type="checkbox" :value="platform" />{{ platform }}</label></div>
      <div class="grid gap-3 sm:grid-cols-3"><label v-for="key in idKeys" :key="key" class="text-xs">{{ t(`oauthOps.${key}`) }}<input v-model="ids[key]" class="input mt-1" :data-testid="`proxy-${key}`" :placeholder="t('oauthOps.idsHint')" /></label>
        <label class="text-xs">{{ t('oauthOps.daily_limit') }}<input v-model.number="config.daily_limit" class="input mt-1" type="number" min="1" max="10000" step="1" required /></label><label class="text-xs">{{ t('oauthOps.timezone') }}<input v-model.trim="config.timezone" class="input mt-1" required /></label></div>
      <p class="input-hint">{{ t('oauthOps.proxyEligibility') }}</p><p v-if="!valid" class="text-sm text-amber-700">{{ t('oauthOps.invalid') }}</p>
      <button class="btn btn-primary" type="submit" :disabled="!valid">{{ t(busy ? 'common.saving' : 'common.save') }}</button>
    </fieldset></form>
    <div v-if="pool.length" class="mt-5 overflow-x-auto"><table class="w-full text-left text-xs"><thead><tr><th class="p-2">ID</th><th class="p-2">{{ t('oauthOps.proxyHost') }}</th><th class="p-2">{{ t('oauthOps.used_today') }}</th><th class="p-2">{{ t('oauthOps.eligible') }}</th></tr></thead><tbody><tr v-for="entry in pool" :key="entry.id" class="border-t border-gray-100 dark:border-dark-700"><td class="p-2">{{ entry.id }}</td><td class="break-all p-2">{{ entry.host }}</td><td class="p-2">{{ entry.used_today }}</td><td class="p-2">{{ t(entry.eligible ? 'common.yes' : 'common.no') }}</td></tr></tbody></table></div>
    <p v-else-if="config" class="input-hint mt-4">{{ t('oauthOps.emptyPool') }}</p>
  </section>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { oauthOpsPoliciesAPI, parsePolicyIDs, validPolicyTimezone, type OAuthStaticProxyPolicy, type OAuthStaticProxyEntry } from '@/api/admin/oauthOpsPolicies'
import { extractApiErrorMessage } from '@/utils/apiError'
const { t } = useI18n()
const config = ref<OAuthStaticProxyPolicy>(), pool = ref<OAuthStaticProxyEntry[]>([]), error = ref(''), loading = ref(false), saving = ref(false), blocked = ref(false)
const platforms = ['openai', 'anthropic', 'gemini', 'antigravity', 'grok']
const idKeys = ['group_ids', 'account_ids', 'proxy_ids'] as const
const ids = reactive({ group_ids: '', account_ids: '', proxy_ids: '' })
const busy = computed(() => loading.value || saving.value)
const valid = computed(() => !!config.value && idKeys.every(key => parsePolicyIDs(ids[key]) !== undefined) &&
  (!config.value.enabled || !!parsePolicyIDs(ids.proxy_ids)?.length) && config.value.platforms.length > 0 &&
  Number.isInteger(config.value.daily_limit) && config.value.daily_limit >= 1 && config.value.daily_limit <= 10000 && validPolicyTimezone(config.value.timezone))
let alive = true, controller: AbortController | undefined
async function load() {
  if (busy.value) return
  loading.value = true; error.value = ''; controller = new AbortController()
  try {
    const response = await oauthOpsPoliciesAPI.proxy(controller.signal)
    if (!alive) return
    config.value = response.config; pool.value = response.pool ?? []; blocked.value = false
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
    const response = await oauthOpsPoliciesAPI.saveProxy(payload)
    if (alive) config.value = response.config
  } catch (failure) { if (alive) { blocked.value = true; error.value = extractApiErrorMessage(failure, t('oauthOps.failed')) } }
  finally { if (alive) saving.value = false }
}
onMounted(load)
onBeforeUnmount(() => { alive = false; controller?.abort() })
</script>
