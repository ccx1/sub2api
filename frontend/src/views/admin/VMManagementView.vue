<template>
  <AppLayout>
    <div class="min-w-0 space-y-6">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('vm2api.managementTitle') }}</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('vm2api.managementDescription') }}</p>
        </div>
        <div class="flex shrink-0 flex-wrap gap-2">
          <button type="button" class="btn btn-secondary" :disabled="locked" data-testid="vm-refresh" @click="load">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            {{ t('common.refresh') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="locked || !loaded" data-testid="vm-add" @click="edit(null)">
            <Icon name="plus" size="sm" />
            {{ t('vm2api.addConnection') }}
          </button>
        </div>
      </div>

      <div v-if="loadError" role="alert" class="flex flex-wrap items-center gap-3 rounded-lg border border-red-200 p-4 text-sm text-red-600 dark:border-red-900 dark:text-red-400">
        <span class="min-w-0 break-words">{{ loadError }}</span>
        <button type="button" class="btn btn-secondary" :disabled="locked" data-testid="vm-retry" @click="load">{{ t('common.tryAgain') }}</button>
      </div>
      <p v-if="actionError" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ actionError }}</p>
      <p v-if="message" role="status" class="break-words text-sm text-green-700 dark:text-green-400">{{ message }}</p>

      <div v-if="loading" role="status" class="py-16 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</div>
      <div v-else-if="loaded && !connections.length" data-testid="vm-empty" class="card border-dashed px-6 py-12 text-center">
        <p class="font-medium text-gray-900 dark:text-white">{{ t('vm2api.noConnections') }}</p>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ t('vm2api.noConnectionsHint') }}</p>
      </div>
      <div v-else-if="connections.length" class="table-container max-w-full overflow-x-auto">
        <table class="min-w-[900px] w-full text-sm">
          <thead>
            <tr class="border-b border-gray-100 text-left text-gray-500 dark:border-dark-700 dark:text-gray-400">
              <th class="px-4 py-3">{{ t('vm2api.name') }}</th>
              <th class="px-4 py-3">{{ t('vm2api.provider') }}</th>
              <th class="px-4 py-3">{{ t('vm2api.address') }}</th>
              <th class="px-4 py-3">{{ t('vm2api.tenant') }}</th>
              <th class="px-4 py-3">{{ t('vm2api.runtime') }}</th>
              <th class="whitespace-nowrap px-4 py-3">{{ t('common.status') }}</th>
              <th class="px-4 py-3">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in connections" :key="item.id" :data-testid="`vm-row-${item.id}`" class="border-b border-gray-100 last:border-b-0 dark:border-dark-700">
              <td class="max-w-48 break-words px-4 py-3 font-medium text-gray-900 dark:text-white">{{ item.name || item.id }}</td>
              <td class="whitespace-nowrap px-4 py-3" data-testid="hosting-provider-label">{{ t(externalHostingProviderKey(item.provider)) }}</td>
              <td class="max-w-64 break-all px-4 py-3 font-mono text-xs">{{ item.base_url }}</td>
              <td class="max-w-40 break-all px-4 py-3">{{ externalHostingProvider(item.provider) === 'vm2api' ? item.tenant_user_id : '—' }}</td>
              <td class="whitespace-nowrap px-4 py-3">{{ externalHostingProvider(item.provider) === 'vm2api' ? item.runtime_type === 'docker' ? 'Docker' : item.runtime_type.toUpperCase() : '—' }}</td>
              <td class="px-4 py-3"><span class="badge whitespace-nowrap" :class="item.enabled ? 'badge-success' : 'badge-gray'">{{ t(item.enabled ? 'common.enabled' : 'common.disabled') }}</span></td>
              <td class="px-4 py-3">
                <div class="flex flex-wrap gap-2">
                  <button type="button" class="btn btn-sm btn-secondary whitespace-nowrap" :disabled="locked" :data-testid="`vm-edit-${item.id}`" @click="edit(item)">{{ t('common.edit') }}</button>
                  <button type="button" class="btn btn-sm btn-secondary whitespace-nowrap" :disabled="locked" :data-testid="`vm-toggle-${item.id}`" @click="toggle(item)">{{ t(item.enabled ? 'vm2api.disable' : 'vm2api.enable') }}</button>
                  <button type="button" class="btn btn-sm btn-secondary whitespace-nowrap" :disabled="locked" :data-testid="`vm-test-${item.id}`" @click="test(item)">{{ t(testingId === item.id ? 'vm2api.testRunning' : 'vm2api.test') }}</button>
                  <button type="button" class="btn btn-sm btn-danger whitespace-nowrap" :disabled="locked" :data-testid="`vm-delete-${item.id}`" @click="requestDelete(item)">{{ t('common.delete') }}</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <VMConnectionDialog :show="showEditor" :connection="editing" @close="showEditor = false" @saved="saved" />
    <BaseDialog :show="!!deleting" :title="t('vm2api.deleteTitle')" width="narrow" :close-on-escape="!busy" :show-close-button="!busy" @close="cancelDelete">
      <div class="space-y-3">
        <p class="break-words text-sm text-gray-700 dark:text-gray-200">{{ t('vm2api.deleteConfirm', { name: deleting?.name || deleting?.id }) }}</p>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('vm2api.deleteHint') }}</p>
        <p v-if="deleteError" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ deleteError }}</p>
      </div>
      <template #footer>
        <div class="flex flex-wrap justify-end gap-3">
          <button type="button" class="btn btn-secondary" :disabled="busy" data-testid="vm-delete-cancel" @click="cancelDelete">{{ t('common.cancel') }}</button>
          <button type="button" class="btn btn-danger" :disabled="busy" data-testid="vm-delete-confirm" @click="confirmDelete">{{ t(busy ? 'vm2api.deleting' : 'common.delete') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import VMConnectionDialog from '@/components/admin/vm2api/VMConnectionDialog.vue'
import { vm2apiAPI, type VM2APIConnection } from '@/api/admin/vm2api'
import { externalHostingProvider, externalHostingProviderKey } from '@/utils/externalHosting'

const { t } = useI18n()
const connections = ref<VM2APIConnection[]>([])
const loading = ref(false), loaded = ref(false), busy = ref(false)
const loadError = ref(''), actionError = ref(''), message = ref(''), deleteError = ref('')
const showEditor = ref(false), editing = ref<VM2APIConnection | null>(null)
const deleting = ref<VM2APIConnection | null>(null), testingId = ref('')
const locked = computed(() => loading.value || busy.value || showEditor.value || !!deleting.value)
const errorText = (cause: unknown, fallback: string) => (cause as Error)?.message || t(fallback)

async function load() {
  if (locked.value) return
  loading.value = true
  loadError.value = ''
  try {
    connections.value = (await vm2apiAPI.connections()) || []
    loaded.value = true
  } catch (cause) {
    loadError.value = errorText(cause, 'vm2api.loadFailed')
  } finally {
    loading.value = false
  }
}

function edit(connection: VM2APIConnection | null) {
  if (locked.value) return
  editing.value = connection
  showEditor.value = true
  actionError.value = ''; message.value = ''
}

function upsert(connection: VM2APIConnection) {
  const index = connections.value.findIndex(item => item.id === connection.id)
  if (index < 0) connections.value.push(connection)
  else connections.value[index] = connection
}

function saved(connection: VM2APIConnection) {
  upsert(connection)
  showEditor.value = false
  editing.value = null
  message.value = t('vm2api.saved')
}

async function toggle(connection: VM2APIConnection) {
  if (locked.value) return
  busy.value = true; actionError.value = ''; message.value = ''
  try {
    const { management_key: _secret, ...payload } = connection
    upsert(await vm2apiAPI.saveConnection({ ...payload, enabled: !connection.enabled }))
    message.value = t('vm2api.saved')
  } catch (cause) {
    actionError.value = errorText(cause, 'vm2api.saveFailed')
  } finally {
    busy.value = false
  }
}

async function test(connection: VM2APIConnection) {
  if (locked.value) return
  busy.value = true; testingId.value = connection.id
  actionError.value = ''; message.value = ''
  try {
    await vm2apiAPI.testConnection(connection.id)
    message.value = `${connection.name || connection.id}: ${t('vm2api.testPassed')}`
  } catch (cause) {
    actionError.value = errorText(cause, 'vm2api.testFailed')
  } finally {
    busy.value = false; testingId.value = ''
  }
}

function requestDelete(connection: VM2APIConnection) {
  if (locked.value) return
  deleting.value = connection
  deleteError.value = ''; actionError.value = ''; message.value = ''
}

function cancelDelete() {
  if (!busy.value) deleting.value = null
}

async function confirmDelete() {
  if (!deleting.value || busy.value) return
  const id = deleting.value.id
  busy.value = true; deleteError.value = ''
  try {
    const result = await vm2apiAPI.deleteConnection(id)
    if (!result.deleted) throw new Error(t('vm2api.deleteFailed'))
    connections.value = connections.value.filter(item => item.id !== id)
    deleting.value = null
    message.value = t('vm2api.deleted')
  } catch (cause) {
    deleteError.value = errorText(cause, 'vm2api.deleteFailed')
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
