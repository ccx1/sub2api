<template>
  <div v-if="account.execution_mode === 'vm2api'" class="mt-2 space-y-1 break-words text-xs" data-testid="shared-vm-status">
    <p data-testid="shared-hosting-provider">{{ t('vm2api.external') }}<template v-if="account.vm2api"> · {{ t(externalHostingProviderKey(account.vm2api.provider)) }}</template></p>
    <p class="text-primary-600 dark:text-primary-400">{{ t('sharedPool.exclusive.status') }}：{{ t(statusKey) }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SharedAccount } from '@/api/sharedPool'
import { externalHostingProviderKey } from '@/utils/externalHosting'

const props = defineProps<{ account: SharedAccount }>()
const { t } = useI18n()
const state = computed(() => props.account.vm2api?.observed_state || props.account.vm2api_state || 'pending')
const statusKey = computed(() => {
  if (state.value === 'ready') return 'sharedPool.exclusive.hostingReady'
  if (state.value === 'stopped' || state.value === 'deleted') return 'sharedPool.exclusive.hostingStopped'
  if (state.value === 'error') return 'sharedPool.exclusive.hostingError'
  if (state.value === 'pending') return 'sharedPool.exclusive.hostingPending'
  return 'sharedPool.exclusive.hostingSyncing'
})
</script>
