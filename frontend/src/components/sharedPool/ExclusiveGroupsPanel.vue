<template>
  <section class="space-y-4" data-test="exclusive-groups-panel">
    <p class="text-sm text-gray-500">{{ t('sharedPool.exclusive.privateGroupHint') }}</p>
    <form class="flex max-w-lg gap-3" @submit.prevent="searchGroups"><input v-model="search" class="input min-w-0 flex-1" :aria-label="t('common.search')" :placeholder="t('sharedPool.exclusive.ownerId')" /><button class="btn btn-secondary" :disabled="loading">{{ t('common.search') }}</button></form>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <div v-else class="table-container overflow-x-auto"><table class="w-full min-w-[600px] text-left text-sm"><thead><tr class="border-b dark:border-dark-600"><th v-for="label in ['groups', 'platform', 'owner', 'status']" :key="label" class="p-3">{{ t(label === 'status' ? 'common.status' : `sharedPool.${label}`) }}</th><th class="p-3">{{ t('common.actions') }}</th></tr></thead>
      <tbody><tr v-for="group in groups" :key="group.id" class="border-b dark:border-dark-700"><td class="p-3">{{ group.name }}<p class="text-xs text-cyan-600">{{ t('sharedPool.exclusive.ownerAccess') }}</p></td><td class="p-3">{{ group.platform }}</td><td class="p-3">#{{ group.exclusive_owner_user_id }}</td><td class="p-3"><div class="flex flex-wrap gap-2 text-xs"><label><input type="checkbox" :checked="group.allow_image_generation" @change="updateCapability(group, 'allow_image_generation', $event)" /> {{ t('sharedPool.exclusive.image') }}</label><label><input type="checkbox" :checked="group.allow_batch_image_generation" @change="updateCapability(group, 'allow_batch_image_generation', $event)" /> {{ t('sharedPool.exclusive.batchImage') }}</label><label><input type="checkbox" :checked="group.allow_live" @change="updateCapability(group, 'allow_live', $event)" /> Live</label></div><p class="mt-1">{{ t(group.status === 'active' ? 'common.active' : 'common.inactive') }}</p></td><td class="p-3"><button class="btn btn-secondary btn-sm" :disabled="busy !== null" @click="toggle(group)">{{ t(group.status === 'active' ? 'sharedPool.exclusive.pauseGroup' : 'sharedPool.exclusive.resumeGroup') }}</button></td></tr><tr v-if="!groups.length"><td colspan="5" class="p-8 text-center text-gray-500">{{ t('sharedPool.exclusive.noItems') }}</td></tr></tbody>
    </table></div>
    <Pagination v-if="total > 20" :page="page" :page-size="20" :total="total" :show-page-size-selector="false" @update:page="changePage" />
  </section>
</template>
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Pagination from '@/components/common/Pagination.vue'
import { exclusiveAdminAPI } from '@/api/admin/exclusive'
import { update as updateGroup } from '@/api/admin/groups'
import type { AdminGroup } from '@/types'
const { t } = useI18n()
const groups = ref<AdminGroup[]>([]), page = ref(1), total = ref(0), search = ref(''), appliedSearch = ref(''), loading = ref(false), error = ref(''), busy = ref<number | null>(null)
let revision = 0
async function load() { const request = ++revision; loading.value = true; error.value = ''; try { const result = await exclusiveAdminAPI.privateGroups(page.value, appliedSearch.value); if (request === revision) { groups.value = result.items || []; total.value = result.total } } catch (e) { if (request === revision) error.value = (e as Error).message } finally { if (request === revision) loading.value = false } }
function searchGroups() { if (loading.value) return; appliedSearch.value = search.value.trim(); page.value = 1; void load() }
function changePage(value: number) { if (loading.value || busy.value !== null) return; page.value = value; void load() }
async function toggle(group: AdminGroup) { if (busy.value !== null) return; busy.value = group.id; error.value = ''; try { await exclusiveAdminAPI.setGroupStatus(group.id, group.status === 'active' ? 'inactive' : 'active'); await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = null } }
async function updateCapability(group: AdminGroup, field: 'allow_image_generation' | 'allow_batch_image_generation' | 'allow_live', event: Event) {
  if (busy.value !== null) return
  const value = (event.target as HTMLInputElement).checked
  busy.value = group.id; error.value = ''
  try { await updateGroup(group.id, { [field]: value }); await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = null }
}
onMounted(load)
onBeforeUnmount(() => revision++)
</script>
