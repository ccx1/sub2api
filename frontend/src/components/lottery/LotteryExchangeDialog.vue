<template>
  <BaseDialog :show="show" :title="t('lottery.user.exchangeTitle')" width="normal" :z-index="90" :close-on-escape="!busy" :close-on-click-outside="!busy" :show-close-button="!busy" @close="close">
    <p v-if="rule" class="text-base text-[var(--text)]" data-test="lottery-exchange-summary">{{ fragmentRuleText(rule, t, true) }}</p>
    <p v-if="error" role="alert" class="mt-4 text-sm text-red-500">{{ error }}</p>
    <p v-if="uncertain" class="mt-3 text-sm text-[var(--text-muted)]">{{ t('lottery.user.unknownResult') }}</p>
    <template #footer><div class="flex justify-end gap-3">
      <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('lottery.user.close') }}</button>
      <button class="btn btn-primary" data-test="lottery-exchange-confirm" :disabled="busy || !rule" @click="$emit('confirm')">{{ t(uncertain ? 'lottery.user.retryExchange' : 'lottery.user.exchangeConfirm') }}</button>
    </div></template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BaseDialog from './LotteryDialog.vue'
import type { FragmentExchangePreview } from '@/features/lottery/fragmentModels'
import { fragmentRuleText } from '@/features/lottery/fragmentText'
const props = defineProps<{ show: boolean; rule: FragmentExchangePreview | null; busy: boolean; error: string; uncertain: boolean }>()
const emit = defineEmits<{ close: []; confirm: [] }>()
const { t } = useI18n()
function close() { if (!props.busy) emit('close') }
</script>
