<template>
  <BaseDialog :show="show" :title="t('lottery.user.history')" width="extra-wide" :z-index="60" :close-on-click-outside="true" @close="$emit('close')">
    <div class="mb-4 flex flex-wrap items-center gap-3">
      <label class="flex items-center gap-2 text-sm"><input v-model="winsOnly" type="checkbox" @change="load(1)" />{{ t('lottery.user.winsOnly') }}</label>
      <button class="btn btn-secondary btn-sm ml-auto" :disabled="loading" @click="load(page)">{{ t('lottery.user.refresh') }}</button>
    </div>
    <p v-if="error" role="alert" class="mb-3 text-sm text-red-500">{{ error }}</p>
    <div class="overflow-x-auto">
      <table class="w-full min-w-[520px] text-left text-sm">
        <thead><tr><th>{{ t('lottery.user.drawnAt') }}</th><th>{{ t('lottery.user.recordId') }}</th><th>{{ t('lottery.user.prize') }}</th><th>{{ t('lottery.user.status') }}</th></tr></thead>
        <tbody><tr v-for="record in records" :key="record.id"><td>{{ formatDateTime(record.drawn_at) }}</td><td>#{{ record.id }}</td><td>{{ record.prize.name }}<span v-if="record.prize.guarantee_mode" data-testid="guaranteed-history" class="ml-2 text-xs text-[var(--primary)]">{{ t('lottery.user.guaranteed') }}</span><p v-if="record.prize.type === 'fragment'" class="mt-1 text-xs text-[var(--text-soft)]">{{ fragmentPrizeText(record.prize, t) }}</p><p v-if="record.prize.type === 'coupon'" class="mt-1 text-xs text-[var(--text-soft)]">{{ t('lottery.user.couponPrize', { name: record.prize.coupon_name || record.prize.name }) }}</p><RouterLink v-if="record.prize.type === 'coupon' && record.status === 'fulfilled'" to="/coupons" class="mt-1 block text-xs text-[var(--primary)] underline" @click="$emit('close')">{{ t('lottery.user.myCoupons') }}</RouterLink></td><td>{{ t(`lottery.status.${record.status}`) }}</td></tr></tbody>
      </table>
      <p v-if="!records.length" class="py-10 text-center text-sm text-[var(--text-soft)]">{{ t(loading ? 'lottery.user.loading' : 'lottery.user.noRecords') }}</p>
    </div>
    <Pagination v-if="total > 0" :page="page" :total="total" :page-size="pageSize" @update:page="load" @update:page-size="changeSize" />
  </BaseDialog>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import BaseDialog from './LotteryDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import lotteryAPI from '@/api/lottery'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { DrawRecord } from '@/features/lottery/types'
import { fragmentPrizeText } from '@/features/lottery/fragmentText'
const props = defineProps<{ show: boolean; refreshToken: string }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
const records = ref<DrawRecord[]>([]), loading = ref(false), error = ref(''), winsOnly = ref(false)
const page = ref(1), pageSize = ref(20), total = ref(0)
let request = 0
async function load(target = 1) {
  const own = ++request; loading.value = true; error.value = ''
  try {
    const data = await lotteryAPI.getRecords({ page: target, page_size: pageSize.value, wins_only: winsOnly.value })
    if (own !== request) return
    records.value = data.items; total.value = data.total; page.value = data.page
  } catch (cause) { if (own === request) error.value = extractApiErrorMessage(cause) }
  finally { if (own === request) loading.value = false }
}
function changeSize(size: number) { pageSize.value = size; void load(1) }
watch(() => [props.show, props.refreshToken], () => { if (props.show) void load(1) })
onUnmounted(() => { request++ })
</script>

<style scoped>
th{padding:10px;color:var(--text-soft);font-weight:500;border-bottom:1px solid var(--border)}td{padding:12px 10px;border-bottom:1px solid var(--border);color:var(--text-muted)}
</style>
