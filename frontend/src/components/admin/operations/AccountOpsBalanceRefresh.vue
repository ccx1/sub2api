<template>
  <div v-if="eligible" class="mt-2 space-y-1 text-xs">
    <p class="font-mono" data-testid="cn-balance-current">#{{ account.account_id }} {{ account.account_name }} · {{ currentValue }}</p>
    <p v-if="account.probe_enabled === false" class="text-gray-500">{{ t('accountOps.collectionDisabled') }}</p>
    <p v-if="hasHistoricalBalance" class="text-gray-500" data-testid="cn-balance-history">
      {{ t('accountOps.lastKnownBalance', { balance: account.last_known_balance!.toFixed(2), unit: account.unit }) }}
    </p>
    <button type="button" :data-testid="`cn-balance-refresh-${account.account_id}`" class="max-w-72 truncate text-primary-600 hover:underline disabled:opacity-50"
      :disabled="pending || disabled" :title="`#${account.account_id} ${account.account_name}`" @click="refresh">
      {{ t(pending ? 'common.loading' : 'accountOps.refreshCNBalance', { name: account.account_name }) }}
    </button>
    <p v-if="feedback" role="status" class="text-amber-700 dark:text-amber-400">{{ feedback }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { refreshAccountOpsBalance, type AccountOpsThresholdAccount } from '@/api/admin/accountOps'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ account: AccountOpsThresholdAccount; disabled?: boolean }>()
const emit = defineEmits<{ updated: [] }>()
const { t } = useI18n()
const pending = ref(false), feedback = ref('')
const eligible = computed(() => props.account.type === 'apikey' && ['deepseek', 'kimi'].includes(props.account.platform))
const hasHistoricalBalance = computed(() => props.account.balance_status !== 'ok' && typeof props.account.last_known_balance === 'number' && Number.isFinite(props.account.last_known_balance))
const currentValue = computed(() => props.account.balance_status === 'ok' && typeof props.account.balance === 'number' && Number.isFinite(props.account.balance)
  ? `${props.account.balance.toFixed(2)} ${props.account.unit}` : t(`accountOps.observations.${props.account.balance_status}`))
let sequence = 0, alive = true
watch(() => [props.account.account_id, props.account.platform, props.account.type], () => {
  sequence++
  pending.value = false
  feedback.value = ''
})
onBeforeUnmount(() => { alive = false; sequence++ })

async function refresh() {
  if (!eligible.value || pending.value || props.disabled) return
  const current = ++sequence, id = props.account.account_id
  pending.value = true
  feedback.value = ''
  try {
    const result = await refreshAccountOpsBalance(id)
    if (!alive || current !== sequence) return
    if (result.account_id !== id || result.balance_status !== 'ok') {
      feedback.value = t(result.account_id === id && result.balance_status === 'unsupported'
        ? 'accountOps.balanceUnsupportedHint' : 'accountOps.balanceRefreshFailed')
    }
  } catch (error) {
    if (alive && current === sequence) feedback.value = extractApiErrorMessage(error, t('accountOps.balanceRefreshFailed'))
  } finally {
    if (alive && current === sequence) {
      pending.value = false
      // POST 只确认采集状态；余额必须由父页面重新读取保存快照。
      emit('updated')
    }
  }
}
</script>
