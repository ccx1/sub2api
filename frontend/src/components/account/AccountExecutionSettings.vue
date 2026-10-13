<template>
  <div class="min-w-0 space-y-2" data-testid="account-execution-settings">
    <label class="block"><span class="input-label">{{ t('vm2api.executionMode') }}</span>
      <select v-model="mode" class="input" :disabled="disabled" data-testid="execution-mode">
        <option v-if="allowInherit" value="inherit">{{ t('vm2api.inherit') }}</option>
        <option value="local">{{ t('vm2api.local') }}</option>
        <option value="vm2api">{{ t('vm2api.vm') }}</option>
      </select>
    </label>
    <template v-if="selection.mode === 'vm2api'">
      <label class="block"><span class="input-label">{{ t('vm2api.connection') }}</span>
        <select v-model="connectionId" class="input" :disabled="disabled || loading" data-testid="execution-connection">
          <option value="">{{ t('vm2api.selectConnection') }}</option>
          <option v-if="selection.connectionId && !connections.some(item => item.id === selection.connectionId)" :value="selection.connectionId">{{ selection.connectionId }} · {{ t('vm2api.unavailable') }}</option>
          <option v-for="item in connections" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <p class="input-hint">{{ t('vm2api.exclusiveHint') }}</p>
      <p v-if="!loading && !connections.length && !loadError" class="input-hint">{{ t('vm2api.emptyConnections') }}</p>
      <div v-if="loadError" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-600"><span>{{ loadError }}</span><button type="button" class="btn btn-secondary" :disabled="loading || disabled" @click="load">{{ t('common.tryAgain') }}</button></div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { VM2APIConnectionOption } from '@/api/admin/vm2api'
import type { AccountExecutionSelection } from '@/utils/accountExecution'
const props = defineProps<{ disabled?: boolean; allowInherit?: boolean; shared?: boolean }>()
const selection = defineModel<AccountExecutionSelection>({ required: true })
const mode = computed({ get: () => selection.value.mode, set: value => { selection.value = { ...selection.value, mode: value } } })
const connectionId = computed({ get: () => selection.value.connectionId, set: value => { selection.value = { ...selection.value, connectionId: value } } })
const { t } = useI18n()
const connections = ref<VM2APIConnectionOption[]>([])
const loading = ref(false)
const loadError = ref('')
async function load() {
  loading.value = true; loadError.value = ''
  try {
    const { vm2apiAPI } = await import('@/api/admin/vm2api')
    connections.value = props.shared ? await vm2apiAPI.sharedConnections() : (await vm2apiAPI.connections()).filter(item => item.enabled)
  }
  catch (cause) { loadError.value = (cause as Error).message || t('vm2api.loadFailed') }
  finally { loading.value = false }
}
watch(() => selection.value.mode, mode => { if (mode === 'vm2api') void load() }, { immediate: true })
</script>
