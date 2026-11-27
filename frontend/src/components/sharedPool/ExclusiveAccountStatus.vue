<template>
  <div v-if="account.exclusive?.selected" class="my-3 space-y-2 text-xs" data-test="exclusive-status">
    <p class="font-medium text-cyan-700 dark:text-cyan-300">{{ t('sharedPool.exclusive.ownerAccess') }}</p>
    <p v-if="entitlementActive && account.exclusive.private_group_active === false" class="text-amber-600" data-test="exclusive-group-unavailable">{{ t('sharedPool.exclusive.groupUnavailable') }}</p>
    <p v-else-if="entitlementActive && account.exclusive.usable === false" class="text-amber-600">{{ t('sharedPool.exclusive.temporarilyUnavailable') }}</p>
    <p v-if="account.exclusive.expires_at">{{ t('sharedPool.exclusive.expiry') }}: {{ formatDateTime(account.exclusive.expires_at) }}</p>
    <p v-if="expiring" class="text-amber-600">{{ t('sharedPool.exclusive.expiring') }}</p>
    <p>{{ t(withPlatformProxy ? 'sharedPool.exclusive.withProxy' : 'sharedPool.exclusive.withoutProxy') }}</p>
    <p v-if="entitlementActive && !withPlatformProxy && !account.has_custom_proxy" class="text-amber-600">{{ t('sharedPool.exclusive.proxyRequired') }}</p>
    <p v-if="account.exclusive.identity_required" class="text-amber-600">{{ t('sharedPool.exclusive.identityRequired') }}</p>
    <template v-if="admin">
      <p>{{ t('sharedPool.exclusive.quality') }}: {{ qualityLabel }}</p>
      <p>{{ t(account.exclusive.borrow_ready ? 'sharedPool.exclusive.borrowReady' : 'sharedPool.exclusive.borrowNotReady') }}</p>
      <p class="text-gray-500 dark:text-gray-400">{{ t('sharedPool.exclusive.qualityHint') }}</p>
    </template>
    <p v-if="account.exclusive.revoked_at" class="text-amber-600">{{ t('sharedPool.exclusive.revoked') }} · {{ formatDateTime(account.exclusive.revoked_at) }} · {{ account.exclusive.revoke_reason }}</p>
    <a v-if="!admin && entitlementActive && account.exclusive.group_id" class="inline-block text-primary-600 underline" href="/keys">{{ t('sharedPool.exclusive.useKey') }}</a>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTime } from '@/utils/format'
import type { SharedAccount } from '@/api/sharedPool'
import { exclusiveEntitlementActive } from './exclusiveState'
const props = defineProps<{ account: SharedAccount; admin?: boolean }>()
const { t, te } = useI18n()
const withPlatformProxy = computed(() => props.account.execution_mode === 'vm2api' || props.account.exclusive?.with_proxy === true)
const entitlementActive = computed(() => exclusiveEntitlementActive(props.account.exclusive))
const expiring = computed(() => { const remaining = Date.parse(props.account.exclusive?.expires_at || '') - Date.now(); return entitlementActive.value && remaining > 0 && remaining <= 3 * 86400000 })
const qualityLabel = computed(() => { const key = `sharedPool.exclusive.qualityStates.${props.account.exclusive?.quality_status || 'unknown'}`; return te(key) ? t(key) : props.account.exclusive?.quality_status })
</script>
