<template>
  <BaseDialog :show="true" :title="t('sharedPool.exclusive.details')" width="wide" :close-on-escape="!busy" :show-close-button="!busy" @close="!busy && emit('close')">
    <p v-if="error" role="alert" class="mb-3 text-sm text-red-600">{{ error }}</p>
    <p v-if="loading">{{ t('common.loading') }}</p>
    <div v-else class="space-y-3">
      <p v-if="!items.length" class="py-8 text-center text-gray-500">{{ t('sharedPool.exclusive.noItems') }}</p>
      <article v-for="item in items" :key="item.id" class="rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-600">
        <div class="flex flex-wrap items-center justify-between gap-2"><span>{{ t('sharedPool.exclusive.accountId') }} #{{ item.account_id }} · {{ t('sharedPool.exclusive.ownerId') }} #{{ item.owner_user_id }}</span><span>{{ t(`sharedPool.exclusive.statuses.${item.status}`) }}</span></div>
        <p class="mt-2 text-xs text-gray-500">{{ formatDateTime(item.activated_at) }} → {{ formatDateTime(item.expires_at) }}</p>
        <p v-if="item.revoke_reason" class="mt-2 break-words text-xs">{{ item.revoke_reason }}</p>
        <button v-if="item.status === 'active' && Date.parse(item.expires_at) > Date.now()" class="btn btn-secondary btn-sm mt-2" :disabled="busy" @click="revoking = item.id; reason = ''">{{ t('sharedPool.exclusive.revoke') }}</button>
        <form v-if="revoking === item.id" class="mt-3 space-y-2" @submit.prevent="revoke"><p class="text-xs text-amber-600">{{ t('sharedPool.exclusive.revokeHint') }}</p><textarea v-model="reason" class="input" rows="2" required :aria-label="t('sharedPool.exclusive.reason')" :disabled="busy" /><button class="btn btn-primary btn-sm" :disabled="busy || !reason.trim()">{{ t('common.confirm') }}</button><button type="button" class="btn btn-secondary btn-sm ml-2" :disabled="busy" @click="revoking = null">{{ t('common.cancel') }}</button></form>
      </article>
      <Pagination v-if="total > 20" :page="page" :page-size="20" :total="total" :show-page-size-selector="false" @update:page="changePage" />
    </div>
  </BaseDialog>
</template>
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import { exclusiveAdminAPI, type ExclusiveActivation } from '@/api/admin/exclusive'
import { formatDateTime } from '@/utils/format'
const props = defineProps<{ codeId: number }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { t } = useI18n()
const items = ref<ExclusiveActivation[]>([]), page = ref(1), total = ref(0), loading = ref(false), busy = ref(false), error = ref('')
const revoking = ref<number | null>(null), reason = ref('')
async function load() { loading.value = true; error.value = ''; try { const result = await exclusiveAdminAPI.activations(props.codeId, page.value); items.value = result.items || []; total.value = result.total } catch (e) { error.value = (e as Error).message } finally { loading.value = false } }
function changePage(value: number) { if (loading.value || busy.value) return; page.value = value; revoking.value = null; void load() }
async function revoke() { if (busy.value || !revoking.value || !reason.value.trim()) return; busy.value = true; error.value = ''; try { await exclusiveAdminAPI.revoke(revoking.value, reason.value.trim()); revoking.value = null; emit('changed'); await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false } }
onMounted(load)
</script>
