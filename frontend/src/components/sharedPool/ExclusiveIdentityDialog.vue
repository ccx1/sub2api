<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.identity')" :close-on-escape="!busy" :show-close-button="!busy" @close="!busy && emit('close')">
    <form id="exclusive-identity" class="space-y-4" @submit.prevent="submit">
      <p class="font-medium break-words">{{ account.name }} · {{ account.platform }}</p><p class="input-hint">{{ t('sharedPool.exclusive.identityHint') }}</p>
      <fieldset :disabled="busy || entitlementActive" class="space-y-4"><label v-for="key in identityFields" :key="key" class="block"><span class="input-label">{{ key }}</span><input v-model="fields[key]" :type="key === 'email' ? 'email' : 'text'" required class="input" maxlength="256" autocomplete="off" :data-test="`identity-${key}`" /></label><label class="block"><span class="input-label">{{ t('sharedPool.exclusive.reason') }}</span><textarea v-model="reason" rows="3" class="input" required maxlength="500" /></label></fieldset>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    </form>
    <template #footer><button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button><button type="submit" form="exclusive-identity" class="btn btn-primary" :disabled="busy || entitlementActive || !valid">{{ t('common.save') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { exclusiveAdminAPI } from '@/api/admin/exclusive'
import type { SharedAccount } from '@/api/sharedPool'
import { exclusiveEntitlementActive } from './exclusiveState'
const props = defineProps<{ account: SharedAccount }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const fields = reactive<Record<string, string>>({}), reason = ref(''), busy = ref(false), error = ref('')
const entitlementActive = computed(() => exclusiveEntitlementActive(props.account.exclusive))
const identityFields = computed(() => props.account.platform === 'openai' ? ['chatgpt_account_id', 'chatgpt_user_id'] : props.account.platform === 'anthropic' ? ['account_uuid', 'org_uuid'] : ['email', 'project_id'])
const valid = computed(() => reason.value.trim() && identityFields.value.every(key => fields[key]?.trim()))
async function submit() {
  if (busy.value || !valid.value || entitlementActive.value) return
  busy.value = true; error.value = ''
  const input = Object.fromEntries(identityFields.value.filter(key => fields[key]?.trim()).map(key => [key, fields[key].trim()]))
  try { await exclusiveAdminAPI.identity(props.account.id, input, reason.value.trim()); emit('saved') }
  catch (e) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { busy.value = false }
}
</script>
