<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.revoke')" :close-on-escape="!busy" :show-close-button="!busy" @close="!busy && emit('close')">
    <form id="exclusive-revoke" class="space-y-4" @submit.prevent="submit"><p class="break-words font-medium">{{ account.name }}</p><p class="text-sm text-amber-600">{{ t('sharedPool.exclusive.revokeHint') }}</p><label class="block"><span class="input-label">{{ t('sharedPool.exclusive.reason') }}</span><textarea v-model="reason" required maxlength="500" class="input" rows="3" :disabled="busy" /></label><p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p></form>
    <template #footer><button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button><button type="submit" form="exclusive-revoke" class="btn btn-primary" :disabled="busy || !reason.trim()">{{ t('common.confirm') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { exclusiveAdminAPI } from '@/api/admin/exclusive'
import type { SharedAccount } from '@/api/sharedPool'
const props = defineProps<{ account: SharedAccount }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const reason = ref(''), error = ref(''), busy = ref(false)
async function submit() { if (busy.value || !reason.value.trim() || !props.account.exclusive?.event_id) return; busy.value = true; error.value = ''; try { await exclusiveAdminAPI.revoke(props.account.exclusive.event_id, reason.value.trim()); emit('saved') } catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') } finally { busy.value = false } }
</script>
