<template>
  <BaseDialog :show="show" :title="title" width="extra-wide"
    :z-index="80" :close-on-click-outside="true" @close="$emit('close')">
    <div v-if="batch" class="py-3">
      <p v-if="batch.count === 10 && grandCount" class="mb-3 text-sm font-semibold text-[var(--text)]">
        {{ t('lottery.user.grandPrizeCount', { count: grandCount }) }}
      </p>
      <ol class="grid gap-3" :class="batch.count === 10 ? 'grid-cols-2 sm:grid-cols-5' : 'grid-cols-1'">
        <LotteryResultPrize v-for="item in orderedResults" :key="item.record.id"
          :record="item.record" :grand="item.grand" @close="$emit('close')" />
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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DrawBatch } from '@/features/lottery/types'
import BaseDialog from './LotteryDialog.vue'
import LotteryResultPrize from './LotteryResultPrize.vue'

const props = defineProps<{ show: boolean; batch: DrawBatch | null; canRepeat: boolean }>()
defineEmits<{ close: []; repeat: [] }>()
const { t } = useI18n()

const orderedResults = computed(() => (props.batch?.results ?? [])
  .map(record => ({ record, grand: record.won === true && record.prize.type !== 'none' && record.prize.is_grand_prize === true }))
  .sort((a, b) => Number(b.grand) - Number(a.grand)))
const grandCount = computed(() => orderedResults.value.filter(item => item.grand).length)
const title = computed(() => {
  if (props.batch?.count === 10) return t('lottery.user.batchResult')
  return t(grandCount.value ? 'lottery.user.grandPrizeResult' : 'lottery.user.result')
})
</script>
