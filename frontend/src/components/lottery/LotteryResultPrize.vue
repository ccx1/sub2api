<template>
  <li class="result-prize" :class="{ 'result-prize--grand': grand }" :data-record-id="record.id" :data-prize-type="record.prize.type">
    <strong v-if="grand" class="grand-label">{{ t('lottery.user.grandPrize') }}</strong>
    <span class="text-xs text-[var(--text-soft)]">#{{ record.id }}</span>
    <span v-if="record.prize.guarantee_mode" data-testid="guaranteed-result" class="ml-2 text-xs text-[var(--primary)]">{{ t('lottery.user.guaranteed') }}</span>
    <h3 class="my-3 text-lg font-semibold text-[var(--primary)]">{{ record.prize.name }}</h3>
    <p v-if="record.prize.type === 'balance'" class="mb-2 text-sm text-[var(--text-muted)]">{{ t('lottery.user.balancePrize', { amount: record.prize.amount }) }}</p>
    <p v-if="record.prize.type === 'subscription'" class="mb-2 text-sm text-[var(--text-muted)]">{{ t('lottery.user.subscriptionPrize', { group: record.prize.group_name, days: record.prize.days }) }}</p>
    <p v-if="record.prize.type === 'fragment'" class="mb-2 text-sm text-[var(--text-muted)]">{{ fragmentPrizeText(record.prize, t) }}</p>
    <p v-if="record.prize.type === 'coupon'" class="mb-2 text-sm text-[var(--text-muted)]">{{ t('lottery.user.couponPrize', { name: record.prize.coupon_name || record.prize.name }) }}</p>
    <p class="text-sm" :class="record.status === 'pending' ? 'text-amber-500' : 'text-[var(--text-muted)]'">{{ t(`lottery.status.${record.status}`) }}</p>
    <p v-if="record.prize.type === 'custom'" class="mt-2 text-xs text-[var(--text-muted)]">{{ record.prize.description }}</p>
    <div v-if="record.prize.type === 'coupon' && record.status === 'fulfilled'" data-testid="coupon-delivered" class="mt-2 space-y-2 text-xs text-[var(--text-muted)]">
    <p>{{ t('lottery.user.couponDelivered') }}</p>
    <RouterLink to="/coupons" class="text-[var(--primary)] underline" @click="$emit('close')">{{ t('lottery.user.myCoupons') }}</RouterLink>
    </div>
    <p v-if="record.error" class="mt-2 text-xs text-[var(--text-soft)]">{{ record.error }}</p>
  </li>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import type { DrawRecord } from '@/features/lottery/types'
import { fragmentPrizeText } from '@/features/lottery/fragmentText'

defineProps<{ record: DrawRecord; grand: boolean }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
</script>

<style scoped>
.result-prize {
  min-width: 0;
  padding: 20px 12px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--surface-elevated);
  text-align: center;
  overflow-wrap: anywhere;
}
.result-prize--grand {
  --award-ink: #79500d;
  grid-column: 1 / -1;
  border-color: #bd9646;
  background: linear-gradient(115deg, #fff9e8, #fff4d5);
  padding: 24px 16px;
}
.dark .result-prize--grand {
  --award-ink: #e4c378;
  background: linear-gradient(115deg, #29251d, #342d20);
  border-color: #826c41;
}
.result-prize--grand h3 {
  color: var(--award-ink);
  font-size: 1.35rem;
}
.grand-label {
  display: block;
  color: var(--award-ink);
  margin-bottom: 6px;
  font-size: 0.875rem;
}
@media (prefers-reduced-motion: reduce) {
  .result-prize--grand { transition: none; }
}
</style>
