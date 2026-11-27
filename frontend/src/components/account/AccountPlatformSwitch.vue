<template>
  <section v-if="eligible" class="space-y-2 rounded border border-gray-200 p-3 dark:border-dark-600">
    <button v-if="!opened" type="button" class="btn btn-secondary btn-sm" :disabled="disabled" @click="opened = true">{{ t('ranxiManagement.platformSwitch') }}</button>
    <template v-else>
      <p class="input-hint">{{ t('ranxiManagement.platformSwitchHint') }}</p>
      <label class="block"><span class="input-label">{{ t('ranxiManagement.targetPlatform') }}</span><select v-model="target" class="input" :disabled="busy" data-testid="account-platform-target"><option v-for="item in options" :key="item.value" :value="item.value">{{ item.label }}</option></select></label>
      <p class="input-hint">{{ t('ranxiManagement.platformSwitchGroups') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <div class="flex gap-2"><button type="button" class="btn btn-primary btn-sm" :disabled="busy || !target || target === account.platform" @click="save">{{ t('ranxiManagement.platformSwitchConfirm') }}</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="opened = false">{{ t('common.cancel') }}</button></div>
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { CONCRETE_PLATFORM_OPTIONS } from '@/constants/platforms'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account, AccountPlatform } from '@/types'
const props = defineProps<{account: Account; disabled?: boolean}>()
const emit = defineEmits<{ updated: [account: Account] }>()
const { t } = useI18n()
const opened = ref(false), busy = ref(false), error = ref(''), target = ref<AccountPlatform>(props.account.platform)
const eligible = computed(() => !props.account.parent_account_id && props.account.extra?.execution_mode !== 'vm2api' && (props.account.type === 'apikey' || props.account.type === 'service_account' && ['gemini', 'anthropic'].includes(props.account.platform)))
const options = computed(() => CONCRETE_PLATFORM_OPTIONS.filter(item => item.value !== 'antigravity' && (props.account.type === 'apikey' || ['gemini', 'anthropic'].includes(item.value))))
watch(() => props.account.id, () => { opened.value = false; target.value = props.account.platform; error.value = '' })
async function save() {
  if (busy.value || !eligible.value || target.value === props.account.platform) return
  busy.value = true; error.value = ''
  try { emit('updated', await adminAPI.accounts.update(props.account.id, { platform: target.value })) }
  catch (failure) { error.value = extractApiErrorMessage(failure, t('common.error')) }
  finally { busy.value = false }
}
</script>
