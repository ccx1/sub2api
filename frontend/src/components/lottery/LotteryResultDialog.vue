<template>
  <BaseDialog :show="show" :title="t(batch?.count === 10 ? 'lottery.user.batchResult' : 'lottery.user.result')" width="extra-wide"
    :z-index="80" :close-on-click-outside="true" @close="$emit('close')">
    <div v-if="batch" class="py-3">
      <ol class="grid gap-3" :class="batch.count === 10 ? 'grid-cols-2 sm:grid-cols-5' : 'grid-cols-1'">
        <li v-for="record in batch.results" :key="record.id" class="result-prize" :data-record-id="record.id" :data-prize-type="record.prize.type">
          <span class="text-xs text-[var(--text-soft)]">#{{ record.id }}</span>
          <span v-if="record.prize.guarantee_mode" data-testid="guaranteed-result" class="ml-2 text-xs text-[var(--primary)]">{{ t('lottery.user.guaranteed') }}</span>
          <h3 class="my-3 text-lg font-semibold text-[var(--primary)]">{{ record.prize.name }}</h3>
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
      </ol>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-3">
        <button class="btn btn-secondary" @click="$emit('close')">{{ t('lottery.user.close') }}</button>
        <button class="btn btn-primary" :disabled="!canRepeat" data-test="lottery-repeat" @click="$emit('repeat')">
          {{ t(batch?.count === 10 ? 'lottery.user.againTen' : 'lottery.user.again') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import BaseDialog from './LotteryDialog.vue'
import type { DrawBatch } from '@/features/lottery/types'
import { fragmentPrizeText } from '@/features/lottery/fragmentText'
defineProps<{ show: boolean; batch: DrawBatch | null; canRepeat: boolean }>()
defineEmits<{ close: []; repeat: [] }>()
const { t } = useI18n()
</script>

<style scoped>
.result-prize{border:1px solid var(--border);border-radius:10px;padding:20px 12px;text-align:center;background:var(--surface-elevated);overflow-wrap:anywhere;min-width:0}
</style>
