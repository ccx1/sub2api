<template>
  <BaseDialog :show="show" :title="t('lottery.user.purchaseTitle')" width="normal" :z-index="90" :close-on-escape="!busy" :close-on-click-outside="!busy" :show-close-button="!busy" @close="close">
    <div class="space-y-4">
      <p class="text-sm text-[var(--text-muted)]" data-test="purchase-balance">{{ t('lottery.user.purchaseBalance', { amount: money(balance) }) }}</p>
      <div class="grid max-h-80 grid-cols-2 gap-3 overflow-y-auto sm:grid-cols-3" role="group" :aria-label="t('lottery.user.purchaseQuantity')">
        <button v-for="option in options" :key="option.id" type="button" class="btn min-w-0 flex-col gap-1 px-2 py-3" :class="selected?.id === option.id ? 'btn-primary' : 'btn-secondary'" :data-test="`purchase-option-${option.id}`" :aria-pressed="selected?.id === option.id" :disabled="busy || uncertain" @click="selectedID = option.id">
          <span>{{ t('lottery.user.purchaseCount', { count: option.count }) }}</span><small class="text-xs font-normal">{{ formatCreditValue(money(option.cost)) }}</small>
        </button>
      </div>
      <p v-if="!options.length" class="text-sm text-[var(--text-muted)]">{{ t('lottery.user.purchaseEmpty') }}</p>
      <p v-if="selected" class="text-base font-medium" data-test="purchase-total">{{ t('lottery.user.purchaseTotal', { count: selected.count, amount: money(selected.cost) }) }}</p>
      <p class="text-xs leading-relaxed text-[var(--text-muted)]">{{ t('lottery.user.purchaseHint') }}</p>
      <p v-if="!uncertain && !enabled" class="text-sm text-[var(--text-muted)]">{{ t('lottery.user.purchaseDisabled') }}</p>
      <p v-else-if="!uncertain && insufficient" role="alert" class="text-sm text-red-500" data-test="purchase-insufficient">{{ t('lottery.user.purchaseInsufficient') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-500">{{ error }}</p>
      <p v-if="uncertain" class="text-sm text-[var(--text-muted)]">{{ t('lottery.user.purchaseUnknown') }}</p>
    </div>
    <template #footer><div class="flex flex-wrap justify-end gap-3">
      <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('lottery.user.close') }}</button>
      <button class="btn btn-primary" data-test="purchase-confirm" :disabled="busy || !selected || (!uncertain && (!enabled || insufficient))" @click="confirm">{{ t(busy ? 'lottery.user.purchaseSubmitting' : uncertain ? 'lottery.user.purchaseRetry' : 'lottery.user.purchaseConfirm') }}</button>
    </div></template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { formatCreditValue } from '@/utils/creditDisplay'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from './LotteryDialog.vue'
import type { BalancePurchaseOption } from '@/features/lottery/types'
import { canAffordBalance, formatBalance as money } from '@/features/lottery/money'
const props = defineProps<{ show: boolean; options: BalancePurchaseOption[]; balance: number; enabled: boolean; busy: boolean; error: string; uncertain: boolean; initialOptionId?: string }>()
const emit = defineEmits<{ close: []; confirm: [option: BalancePurchaseOption] }>()
const { t } = useI18n()
const selectedID = ref(props.initialOptionId || props.options[0]?.id || '')
const selected = computed(() => props.options.find(option => option.id === selectedID.value))
const insufficient = computed(() => !selected.value || !canAffordBalance(props.balance, selected.value.cost))
watch(() => [props.show, props.initialOptionId, props.options] as const, ([show]) => {
  if (show && !props.options.some(option => option.id === selectedID.value)) selectedID.value = props.initialOptionId || props.options[0]?.id || ''
  else if (show && props.initialOptionId) selectedID.value = props.initialOptionId
}, { immediate: true })
function close() { if (!props.busy) emit('close') }
function confirm() { if (selected.value) emit('confirm', { ...selected.value }) }
</script>
