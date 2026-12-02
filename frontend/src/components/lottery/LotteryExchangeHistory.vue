<template>
  <BaseDialog :show="show" :title="t('lottery.user.exchangeHistory')" width="wide" :z-index="60" :close-on-click-outside="true" @close="$emit('close')">
    <p v-if="error" role="alert" class="mb-3 text-sm text-red-500">{{ error }}</p>
    <button class="btn btn-secondary btn-sm mb-3" :disabled="loading" @click="load(page)">{{ t('lottery.user.refresh') }}</button>
    <div class="overflow-x-auto"><table class="w-full min-w-[420px] text-left text-sm"><thead><tr>
      <th>{{ t('lottery.user.exchangeTime') }}</th><th>{{ t('lottery.user.exchangeCost') }}</th><th>{{ t('lottery.user.exchangeReward') }}</th><th>{{ t('lottery.user.status') }}</th>
    </tr></thead><tbody><tr v-for="item in items" :key="item.id" :data-exchange-id="item.id"><td>{{ formatDateTime(item.created_at) }}</td><td>−{{ exchangeSourceText(item, t) }}</td><td>{{ exchangeRewardText(item, t) }}</td><td>{{ t(`lottery.status.${item.status}`) }}</td></tr></tbody></table></div>
    <p v-if="!items.length" class="py-8 text-center text-[var(--text-soft)]">{{ t(loading ? 'lottery.user.loading' : 'lottery.user.noRecords') }}</p>
    <Pagination v-if="total" :page="page" :total="total" :page-size="pageSize" @update:page="load" @update:page-size="changeSize" />
  </BaseDialog>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from './LotteryDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import lotteryAPI from '@/api/lottery'
import { formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { ExchangeRecord } from '@/features/lottery/types'
import { exchangeRewardText, exchangeSourceText } from '@/features/lottery/fragmentText'
const props = defineProps<{ show: boolean }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
const items = ref<ExchangeRecord[]>([]), page = ref(1), total = ref(0), pageSize = ref(20), loading = ref(false), error = ref('')
let request = 0
async function load(target = 1) {
  const own = ++request; loading.value = true; error.value = ''
  try {
    const data = await lotteryAPI.getExchanges({ page: target, page_size: pageSize.value })
    if (own === request) { items.value = data.items; page.value = data.page; total.value = data.total }
  } catch (cause) { if (own === request) error.value = extractApiErrorMessage(cause) }
  finally { if (own === request) loading.value = false }
}
function changeSize(size: number) { pageSize.value = size; void load(1) }
watch(() => props.show, show => { if (show) void load(1) })
onUnmounted(() => { request++ })
</script>

<style scoped>
th,td{padding:12px 8px;border-bottom:1px solid var(--border);color:var(--text-muted)}th{font-weight:500;color:var(--text-soft)}
</style>
