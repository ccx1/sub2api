<template>
  <div class="min-w-0 space-y-2" data-testid="account-execution-settings">
    <label class="block"><span class="input-label">{{ t('vm2api.executionMode') }}</span>
      <select v-model="mode" class="input" :disabled="disabled" data-testid="execution-mode">
        <option v-if="allowInherit" value="inherit">{{ t('vm2api.inherit') }}</option>
        <option value="local">{{ t('vm2api.local') }}</option>
        <option value="vm2api">{{ t('vm2api.external') }}</option>
      </select>
    </label>
    <template v-if="selection.mode === 'vm2api'">
      <label class="block"><span class="input-label">{{ t('vm2api.connection') }}</span>
        <select v-model="connectionId" class="input" :disabled="disabled || loading || !!loadError || !featureEnabled" data-testid="execution-connection">
          <option value="">{{ t('vm2api.selectConnection') }}</option>
          <option v-if="selection.connectionId && !eligibleConnections.some(item => item.id === selection.connectionId)" :value="selection.connectionId" disabled>{{ selection.connectionId }} · {{ t('vm2api.unavailable') }}</option>
          <option v-for="item in eligibleConnections" :key="item.id" :value="item.id">{{ item.name }} · {{ t(externalHostingProviderKey(item.provider)) }}</option>
        </select>
      </label>
      <p class="input-hint">{{ t('vm2api.exclusiveHint') }}</p>
      <div v-if="!loading && !featureEnabled && !loadError" class="space-y-2">
        <p class="input-hint" role="status">{{ t('vm2api.featureDisabled') }}</p>
        <button type="button" class="btn btn-secondary" :disabled="disabled" @click="load">{{ t('common.refresh') }}</button>
      </div>
      <p v-else-if="!loading && !eligibleConnections.length && !loadError" class="input-hint">{{ t('vm2api.emptyConnections') }}</p>
      <p v-if="!loading && !loadError && featureEnabled && selection.connectionId && !eligibleConnections.some(item => item.id === selection.connectionId)" role="alert" class="input-hint text-amber-700 dark:text-amber-400">{{ t('vm2api.connectionUnavailable') }}</p>
      <div v-if="loadError" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-600"><span>{{ loadError }}</span><button type="button" class="btn btn-secondary" :disabled="loading || disabled" @click="load">{{ t('common.tryAgain') }}</button></div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { VM2APIConnectionOption } from '@/api/admin/vm2api'
import type { AccountExecutionSelection } from '@/utils/accountExecution'
import { getVM2APIFeatureSettings } from '@/api/admin/vm2apiFeature'
import { externalHostingProviderKey, supportsHostingConnection } from '@/utils/externalHosting'
const props = defineProps<{ disabled?: boolean; allowInherit?: boolean; shared?: boolean; platforms?: string[]; accountTypes?: string[]; credentials?: Record<string, unknown> | null }>()
const selection = defineModel<AccountExecutionSelection>({ required: true })
const mode = computed({ get: () => selection.value.mode, set: value => { selection.value = { ...selection.value, mode: value } } })
const connectionId = computed({ get: () => selection.value.connectionId, set: value => { selection.value = { ...selection.value, connectionId: value } } })
const { t } = useI18n()
const connections = ref<VM2APIConnectionOption[]>([])
const eligibleConnections = computed(() => connections.value.filter(connection => supportsHostingConnection(connection, props)))
const loading = ref(false)
const loadError = ref('')
const featureEnabled = ref(true)
let loadVersion = 0
async function load() {
  const version = ++loadVersion
  loading.value = true; loadError.value = ''
  try {
    const { vm2apiAPI } = await import('@/api/admin/vm2api')
    if (props.shared) {
      const items = await vm2apiAPI.sharedConnections()
      if (version === loadVersion) connections.value = items
    } else {
      const [settings, items] = await Promise.all([getVM2APIFeatureSettings(), vm2apiAPI.connections()])
      if (version !== loadVersion) return
      featureEnabled.value = settings.enabled
      connections.value = settings.enabled ? items.filter(item => item.enabled) : []
    }
  }
  catch (cause) { if (version === loadVersion) { connections.value = []; loadError.value = (cause as Error).message || t('vm2api.loadFailed') } }
  finally { if (version === loadVersion) loading.value = false }
}
watch(() => [selection.value.mode, props.shared] as const, ([mode]) => {
  loadVersion++
  loading.value = false
  if (mode === 'vm2api') void load()
}, { immediate: true })
onUnmounted(() => { loadVersion++ })
</script>
