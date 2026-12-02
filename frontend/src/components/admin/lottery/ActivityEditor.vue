<template>
  <section class="card space-y-5 p-5">
    <div><h2 class="text-base font-medium">{{ t('lottery.admin.activityTitle') }}</h2><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.activityHint') }}</p></div>
    <label class="flex items-center gap-2 text-sm"><input v-model="config.enabled" data-testid="activity-enabled" type="checkbox" class="h-4 w-4 accent-[var(--primary)]">{{ t('lottery.admin.enabled') }}</label>
    <div class="grid gap-5 md:grid-cols-2">
      <label class="space-y-2 text-sm">{{ t('lottery.admin.title') }}<input v-model="config.title" data-testid="activity-title" maxlength="100" class="input"></label>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.threshold') }}<input v-model.number="config.threshold_cny" data-testid="activity-threshold" type="number" min="0.01" step="0.01" :disabled="config.rules_locked" class="input"></label>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.basis') }}<select v-model="config.recharge_basis" data-testid="activity-basis" :disabled="config.rules_locked" class="input"><option value="lifetime">{{ t('lottery.admin.lifetime') }}</option><option value="period">{{ t('lottery.admin.period') }}</option></select></label>
      <div class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.qualificationHint') }}</div>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.startsAt') }}<input :value="toBeijingInput(config.starts_at)" data-testid="activity-start" type="datetime-local" :disabled="config.rules_locked" class="input" @input="setDate('starts_at', $event)"></label>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.endsAt') }}<input :value="toBeijingInput(config.ends_at)" data-testid="activity-end" type="datetime-local" :disabled="config.rules_locked" class="input" @input="setDate('ends_at', $event)"></label>
    </div>
    <p v-if="config.rules_locked" class="rounded-md border border-[var(--border)] bg-[var(--surface-subtle)] p-3 text-sm text-[var(--text-muted)]">{{ t('lottery.admin.rulesLocked') }}</p>
    <GuaranteeEditor v-model="config" />
    <div class="space-y-3 border-t border-[var(--border)] pt-5">
      <div><h3 class="text-sm font-medium">{{ t('lottery.admin.invitationTitle') }}</h3><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.invitationHint') }}</p></div>
      <label class="flex items-center gap-2 text-sm"><input v-model="invitation.enabled" data-testid="invitation-enabled" type="checkbox" class="h-4 w-4 accent-[var(--primary)]">{{ t('lottery.admin.invitationEnabled') }}</label>
      <div class="grid min-w-0 gap-4 md:grid-cols-3">
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.invitationRequired') }}<input v-model.number="invitation.required_invitees" data-testid="invitation-required" type="number" :min="invitation.enabled ? 1 : 0" max="10000" step="1" class="input"></label>
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.invitationReward') }}<input v-model.number="invitation.reward_chances" data-testid="invitation-reward" type="number" :min="invitation.enabled ? 1 : 0" max="10000" step="1" class="input"></label>
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.invitationMinRecharge') }}<input v-model.number="invitation.min_recharge_cny" data-testid="invitation-min-recharge" type="number" :min="invitation.enabled ? 0.01 : 0" max="1000000000000" step="0.01" class="input"></label>
      </div>
    </div>
    <div class="space-y-3 border-t border-[var(--border)] pt-5">
      <div><h3 class="text-sm font-medium">{{ t('lottery.admin.purchaseTitle') }}</h3><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.purchaseHint') }}</p></div>
      <label class="flex items-center gap-2 text-sm"><input v-model="purchaseEnabled" data-testid="purchase-enabled" type="checkbox" class="h-4 w-4 accent-[var(--primary)]">{{ t('lottery.admin.purchaseEnabled') }}</label>
      <div class="flex flex-wrap items-center justify-between gap-3"><h4 class="text-sm font-medium">{{ t('lottery.admin.purchaseOptions') }}</h4><button type="button" class="btn btn-secondary btn-sm" data-testid="purchase-add" :disabled="purchaseOptions.length >= 100" @click="addPurchaseOption">{{ t('lottery.admin.purchaseAdd') }}</button></div>
      <div v-for="option in purchaseOptions" :key="option.id" :data-testid="`purchase-option-${option.id}`" class="grid min-w-0 gap-3 border-b border-[var(--border)] pb-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end">
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.purchaseCount') }}<input v-model.number="option.count" :data-testid="`purchase-count-${option.id}`" type="number" min="1" max="10000" step="1" class="input"></label>
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.purchaseCost') }}<input v-model.number="option.cost" :data-testid="`purchase-cost-${option.id}`" type="number" min="0" max="10000000000" step="0.00000001" class="input"></label>
        <button type="button" class="btn btn-ghost btn-sm justify-self-end" :data-testid="`purchase-remove-${option.id}`" @click="removePurchaseOption(option.id)">{{ t('lottery.admin.purchaseRemove') }}</button>
      </div>
      <p v-if="!purchaseOptions.length" data-testid="purchase-empty" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.purchaseEmpty') }}</p>
      <p class="text-xs text-[var(--text-soft)]">{{ t('lottery.admin.purchaseBundles') }}</p>
    </div>
    <label class="block space-y-2 text-sm">{{ t('lottery.admin.rules') }}<textarea v-model="config.rules" data-testid="activity-rules" rows="5" maxlength="20000" class="input"></textarea></label>
    <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.historyHint') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Config } from '@/features/lottery/types'
import GuaranteeEditor from './GuaranteeEditor.vue'
import { toBeijingInput, fromBeijingInput, hydrateBalancePurchase, hydrateInvitation } from './form'
const config = defineModel<Config>({ required: true })
const { t } = useI18n()
hydrateBalancePurchase(config.value)
hydrateInvitation(config.value)
const invitation = computed(() => config.value.invitation!)
const purchaseEnabled = computed({
  get: () => config.value.balance_purchase?.enabled ?? false,
  set: enabled => { config.value.balance_purchase = { unit_price: 0, ...config.value.balance_purchase, enabled } }
})
const purchaseOptions = computed(() => config.value.balance_purchase?.options ?? [])
function addPurchaseOption() {
  if (purchaseOptions.value.length < 100) purchaseOptions.value.push({ id: crypto.randomUUID(), count: 1, cost: 0 })
}
function removePurchaseOption(id: string) {
  config.value.balance_purchase!.options = purchaseOptions.value.filter(option => option.id !== id)
}
function setDate(field: 'starts_at' | 'ends_at', event: Event) {
  config.value[field] = fromBeijingInput((event.target as HTMLInputElement).value)
}
</script>
