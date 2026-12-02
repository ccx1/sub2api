<template>
  <div class="space-y-5">
    <section class="card space-y-5 p-5">
      <div><h2 class="text-base font-medium">{{ t('lottery.admin.grantTitle') }}</h2><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.grantHint') }}</p></div>
      <div class="flex flex-wrap gap-3"><input v-model="search" data-testid="grant-search" :disabled="!!pending" class="input min-w-40 flex-1" :placeholder="t('lottery.admin.searchUsers')" :aria-label="t('lottery.admin.searchUsers')" @keyup.enter="searchUsers"><button class="btn btn-secondary" data-testid="grant-search-submit" :disabled="searching || !!pending" @click="searchUsers">{{ t('lottery.common.search') }}</button></div>
      <p v-if="searchError" role="alert" class="text-sm text-[var(--danger)]">{{ searchError }}</p>
      <div v-if="users.length" class="divide-y divide-[var(--border)] rounded-md border border-[var(--border)]"><label v-for="user in users" :key="user.id" class="flex items-center gap-3 p-3 text-sm"><input v-model="selectedId" :value="user.id" :disabled="!!pending" type="radio" name="lottery-grant-user" :data-testid="`grant-user-${user.id}`"><span>#{{ user.id }} · {{ user.email }} <span class="text-[var(--text-soft)]">{{ user.username }}</span></span></label></div>
      <p v-else-if="searched && !searching" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.noUsers') }}</p>
      <Pagination v-if="userTotal > 10" :page="userPage" :page-size="10" :total="userTotal" :show-page-size-selector="false" @update:page="loadPage" />
      <form class="grid gap-4 md:grid-cols-2" data-testid="grant-form" @submit.prevent="submit"><label class="space-y-2 text-sm">{{ t('lottery.admin.grantCount') }}<input v-model.number="count" :disabled="!!pending" data-testid="grant-count" type="number" min="1" max="10000" step="1" class="input"></label><label class="space-y-2 text-sm">{{ t('lottery.admin.reason') }}<input v-model="reason" :disabled="!!pending" data-testid="grant-reason" maxlength="200" class="input"></label><div class="flex flex-wrap items-center gap-3 md:col-span-2"><button type="submit" data-testid="grant-submit" :disabled="submitting" class="btn btn-primary">{{ t(pending ? 'lottery.admin.retryGrant' : 'lottery.admin.grantSubmit') }}</button><span v-if="selectedId" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.selectedUser', { id: selectedId }) }}</span></div></form>
      <p v-if="error" role="alert" class="text-sm text-[var(--danger)]">{{ error }}</p><p v-if="pending" class="text-sm text-[var(--warning)]">{{ t('lottery.admin.grantPending') }}</p>
    </section>
    <RecordPanel ref="records" kind="grants" />
  </div>
</template>

<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminUser } from '@/types'
import type { GrantRequest } from '@/features/lottery/types'
import usersAPI from '@/api/admin/users'
import adminLotteryAPI from '@/api/admin/lottery'
import Pagination from '@/components/common/Pagination.vue'
import RecordPanel from './RecordPanel.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorCode, extractApiErrorMessage as getErrorMessage } from '@/utils/apiError'
const { t } = useI18n(), app = useAppStore()
const search = ref(''), users = ref<AdminUser[]>([]), searching = ref(false), searched = ref(false), searchError = ref('')
const userPage = ref(1), userTotal = ref(0), selectedId = ref<number | null>(null)
const count = ref(1), reason = ref(''), error = ref(''), submitting = ref(false)
const pending = ref<{ request: GrantRequest; key: string } | null>(null)
const records = ref<InstanceType<typeof RecordPanel> | null>(null)
let generation = 0, activeSearch = ''
async function loadPage(page: number) {
  if (pending.value) return
  const request = ++generation; userPage.value = page; searching.value = true; searchError.value = ''; searched.value = true
  try { const result = await usersAPI.list(page, 10, { search: activeSearch, status: 'active' }); if (request === generation) { users.value = result.items; userTotal.value = result.total } }
  catch (err) { if (request === generation) { users.value = []; userTotal.value = 0; searchError.value = getErrorMessage(err, t('lottery.common.failed')); app.showError(searchError.value) } }
  finally { if (request === generation) searching.value = false }
}
function searchUsers() { selectedId.value = null; activeSearch = search.value.trim(); return loadPage(1) }
function isDefinitiveRejection(err: unknown) {
  const code = extractApiErrorCode(err) ?? ''
  const status = err && typeof err === 'object' ? Number((err as { status?: number }).status ?? 0) : 0
  if (status >= 500 || /CONCURRENT|IDEMPOTENCY/.test(code)) return false
  return /^(?:LOTTERY_)?(?:INVALID|USER_NOT_FOUND|NOT_FOUND|CONFLICT)$/.test(code)
}
async function submit() {
  if (submitting.value) return
  if (!pending.value) {
    if (!selectedId.value || !users.value.some(user => user.id === selectedId.value)) { error.value = t('lottery.admin.errors.userRequired'); return }
    if (!Number.isSafeInteger(count.value) || count.value < 1 || count.value > 10000 || !reason.value.trim() || [...reason.value.trim()].length > 200) { error.value = t('lottery.admin.errors.grantInvalid'); return }
    pending.value = { request: { user_id: selectedId.value, count: count.value, reason: reason.value.trim() }, key: crypto.randomUUID() }
  }
  submitting.value = true; error.value = ''
  try { await adminLotteryAPI.grant(pending.value.request, pending.value.key); pending.value = null; reason.value = ''; count.value = 1; app.showSuccess(t('lottery.admin.grantSuccess')); await records.value?.reload() }
  catch (err) { if (isDefinitiveRejection(err)) pending.value = null; error.value = getErrorMessage(err, t('lottery.common.failed')); app.showError(error.value) }
  finally { submitting.value = false }
}
onUnmounted(() => { generation++ })
</script>
