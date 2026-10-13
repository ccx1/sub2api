<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accounts.dataImportTitle')"
    width="normal"
    close-on-click-outside
    @close="handleClose"
  >
    <form id="import-data-form" class="space-y-4" @submit.prevent="handleImport()">
      <AccountExecutionSettings v-model="execution" allow-inherit :disabled="importing" />
      <div v-if="authStore.isObserver" class="space-y-2">
        <GroupSelector v-model="groupIDs" :groups="groups" />
        <p class="input-hint">{{ t('admin.users.observerImportHint') }}</p>
      </div>
      <div class="text-sm text-gray-600 dark:text-dark-300">
        {{ t('admin.accounts.dataImportHint') }}
      </div>
      <div
        class="rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-600 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-400"
      >
        {{ t('admin.accounts.dataImportWarning') }}
      </div>

      <div>
        <label class="input-label">{{ t('admin.accounts.dataImportFile') }}</label>
        <div
          class="flex items-center justify-between gap-3 rounded-lg border border-dashed px-4 py-3 transition-colors"
          :class="dragActive
            ? 'border-primary-400 bg-primary-50/70 dark:border-primary-500 dark:bg-primary-900/20'
            : 'border-gray-300 bg-gray-50 dark:border-dark-600 dark:bg-dark-800'"
          @dragenter.prevent="handleDragEnter"
          @dragover.prevent
          @dragleave.prevent="handleDragLeave"
          @drop.prevent="handleDrop"
        >
          <div class="min-w-0">
            <div class="truncate text-sm text-gray-700 dark:text-dark-200" :title="fileListTitle">
              {{ selectedFilesLabel || t('admin.accounts.dataImportSelectFile') }}
            </div>
            <div class="text-xs text-gray-500 dark:text-dark-400">
              JSON (.json)
              <span v-if="files.length > 1"> · {{ fileListTitle }}</span>
            </div>
          </div>
          <button type="button" class="btn btn-secondary shrink-0" @click="openFilePicker">
            {{ t('common.chooseFile') }}
          </button>
        </div>
        <input
          ref="fileInput"
          type="file"
          class="hidden"
          accept="application/json,.json"
          multiple
          @change="handleFileChange"
        />
      </div>

      <div>
        <label class="input-label">{{ t('admin.accounts.dataImportJsonText') }}</label>
        <textarea
          v-model="jsonText"
          rows="8"
          class="input font-mono text-xs"
          :placeholder="dataImportJsonPlaceholder"
        ></textarea>
      </div>

      <div v-if="authStore.isAdmin" class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-700">
        <p class="text-xs text-gray-600 dark:text-dark-300">{{ t('admin.accountImportSettings.importHint') }}</p>
        <button type="button" class="text-sm text-primary-600 underline dark:text-primary-400" :disabled="importing" data-testid="open-import-settings" @click="emit('settings')">
          {{ t('admin.accountImportSettings.title') }}
        </button>
      </div>

      <div
        v-if="result"
        class="space-y-2 rounded-xl border border-gray-200 p-4 dark:border-dark-700"
      >
        <div class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t('admin.accounts.dataImportResult') }}
        </div>
        <div class="text-sm text-gray-700 dark:text-dark-300">
          {{ t('admin.accounts.dataImportResultSummary', result) }}
        </div>

        <div v-if="errorItems.length" class="mt-2">
          <div class="text-sm font-medium text-red-600 dark:text-red-400">
            {{ t('admin.accounts.dataImportErrors') }}
          </div>
          <div
            class="mt-2 max-h-48 overflow-auto rounded-lg bg-gray-50 p-3 font-mono text-xs dark:bg-dark-800"
          >
            <div v-for="(item, idx) in errorItems" :key="idx" class="whitespace-pre-wrap">
              {{ item.kind }} {{ item.name || item.proxy_key || '-' }} — {{ item.message }}
            </div>
          </div>
        </div>
      </div>
    </form>

    <template #footer>
      <div class="flex flex-wrap justify-end gap-3">
        <button class="btn btn-secondary" type="button" :disabled="importing" @click="handleClose">
          {{ t('common.cancel') }}
        </button>
        <button
          class="btn btn-primary"
          type="submit"
          form="import-data-form"
          :disabled="importing"
        >
          {{ importing && !editAfterImport ? t('admin.accounts.dataImporting') : t('admin.accounts.dataImportButton') }}
        </button>
        <button
          class="btn btn-primary"
          type="button"
          :disabled="importing"
          @click="handleImport(true)"
        >
          {{ importing && editAfterImport ? t('admin.accounts.dataImporting') : t('admin.accounts.dataImportAndEdit') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import AccountExecutionSettings from '@/components/account/AccountExecutionSettings.vue'
import { applyImportExecution, executionSelectionError, readAccountExecution } from '@/utils/accountExecution'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import GroupSelector from '@/components/common/GroupSelector.vue'
import type {
  AdminDataImportError,
  AdminDataImportResult,
  AdminDataPayload,
  CreateAccountRequest,
  Group
} from '@/types'

interface Props {
  show: boolean
  settingsOpen?: boolean
}

interface Emits {
  (e: 'close'): void
  (e: 'imported'): void
  (e: 'imported-and-edit', accountIds: number[]): void
  (e: 'settings'): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const groupIDs = ref<number[]>([])
const groups = ref<Group[]>([])
watch(() => props.show, async (show) => {
  if (show && authStore.isObserver) {
    groups.value = await adminAPI.groups.getAllIncludingInactive().catch(() => [])
    groupIDs.value = groupIDs.value.filter(id => groups.value.some(group => group.id === id))
  }
})

const execution = ref(readAccountExecution(undefined, true))
const importing = ref(false)
const editAfterImport = ref(false)
const jsonText = ref('')
const files = ref<File[]>([])
const dragDepth = ref(0)
const dragActive = computed(() => dragDepth.value > 0)
const hasCreatedData = ref(false)
const result = ref<AdminDataImportResult | null>(null)

const ACCOUNT_IMPORT_JSON_EXAMPLE = '[{ "name": "...", "platform": "...", "type": "...", "credentials": {...} }]'

const fileInput = ref<HTMLInputElement | null>(null)
const dataImportJsonPlaceholder = computed(
  () => `${t('admin.accounts.dataImportJsonPlaceholder')}\n${ACCOUNT_IMPORT_JSON_EXAMPLE}`
)
const selectedFilesLabel = computed(() => {
  if (files.value.length === 0) return ''
  if (files.value.length === 1) return files.value[0]?.name || ''
  return t('admin.accounts.selectedCount', { count: files.value.length })
})
const fileListTitle = computed(() => files.value.map((item) => item.name).join(', '))

const errorItems = computed(() => result.value?.errors || [])

watch(
  () => props.show,
  (open) => {
    if (open) {
      execution.value = readAccountExecution(undefined, true)
      jsonText.value = ''
      files.value = []
      dragDepth.value = 0
      hasCreatedData.value = false
      result.value = null
      if (fileInput.value) {
        fileInput.value.value = ''
      }
    }
  }
)

const openFilePicker = () => {
  fileInput.value?.click()
}

const handleFileChange = (event: Event) => {
  const target = event.target as HTMLInputElement
  setSelectedFiles(target.files)
  target.value = ''
}

const handleClose = () => {
  if (importing.value || props.settingsOpen) return
  if (hasCreatedData.value) {
    hasCreatedData.value = false
    emit('imported')
  }
  emit('close')
}

const isJsonFile = (sourceFile: File) => {
  const name = sourceFile.name.toLowerCase()
  return name.endsWith('.json') || sourceFile.type === 'application/json'
}

const setSelectedFiles = (sourceFiles: FileList | File[] | null | undefined) => {
  if (importing.value) return
  const incoming = Array.from(sourceFiles || [])
  const picked = incoming.filter(isJsonFile)
  if (!picked.length) {
    appStore.showError(t('admin.accounts.dataImportSelectFile'))
    return
  }
  if (picked.length < incoming.length) {
    appStore.showWarning(
      t('admin.accounts.dataImportIgnoredFiles', { count: incoming.length - picked.length })
    )
  }
  files.value = picked
  result.value = null
}

const handleDragEnter = () => {
  if (importing.value) return
  dragDepth.value += 1
}

const handleDragLeave = () => {
  dragDepth.value = Math.max(0, dragDepth.value - 1)
}

const handleDrop = (event: DragEvent) => {
  dragDepth.value = 0
  if (importing.value) return
  setSelectedFiles(event.dataTransfer?.files)
}

const readFileAsText = async (sourceFile: File): Promise<string> => {
  if (typeof sourceFile.text === 'function') {
    return sourceFile.text()
  }

  if (typeof sourceFile.arrayBuffer === 'function') {
    const buffer = await sourceFile.arrayBuffer()
    return new TextDecoder().decode(buffer)
  }

  return await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result ?? ''))
    reader.onerror = () => reject(reader.error || new Error('Failed to read file'))
    reader.readAsText(sourceFile)
  })
}

const SUPPORTED_DATA_TYPES = ['sub2api-data', 'sub2api-bundle']
const SUPPORTED_DATA_VERSION = 1

// Keep per-file validation aligned with the backend data header checks.
const isValidDataPayload = (payload: unknown): payload is AdminDataPayload => {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return false
  const candidate = payload as Record<string, unknown>
  if (
    candidate.type !== undefined &&
    candidate.type !== '' &&
    !SUPPORTED_DATA_TYPES.includes(candidate.type as string)
  ) {
    return false
  }
  if (
    candidate.version !== undefined &&
    candidate.version !== 0 &&
    candidate.version !== SUPPORTED_DATA_VERSION
  ) {
    return false
  }
  return Array.isArray(candidate.proxies) && Array.isArray(candidate.accounts)
}

const isAccountArrayPayload = (payload: unknown): payload is CreateAccountRequest[] => {
  return Array.isArray(payload)
}

const hasAccountsArrayOnly = (
  payload: unknown
): payload is { accounts: CreateAccountRequest[] } => {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return false
  const candidate = payload as Record<string, unknown>
  return Array.isArray(candidate.accounts) && !Array.isArray(candidate.proxies)
}

const toBatchImportResult = (res: {
  success: number
  failed: number
  results: Array<{ success: boolean; id?: number; name?: string; account?: { id: number; name?: string }; error?: string }>
}): AdminDataImportResult => {
  const errors: AdminDataImportError[] = res.results
    .filter((item) => !item.success)
    .map((item) => ({
      kind: 'account',
      name: item.name ?? item.account?.name,
      message: item.error || t('admin.accounts.dataImportFailed')
    }))

  return {
    proxy_created: 0,
    proxy_reused: 0,
    proxy_failed: 0,
    account_created: res.success,
    account_failed: res.failed,
    account_ids: res.results.flatMap(item => {
      const id = item.id ?? item.account?.id
      return item.success && id !== undefined ? [id] : []
    }),
    errors
  }
}

const mergeDataPayloads = (payloads: AdminDataPayload[]): AdminDataPayload => {
  const [firstPayload] = payloads
  if (payloads.length === 1 && firstPayload) return firstPayload

  return {
    type: payloads.find((item) => typeof item.type === 'string')?.type,
    version: payloads.find((item) => typeof item.version === 'number')?.version,
    exported_at: new Date().toISOString(),
    proxies: payloads.flatMap((item) => item.proxies),
    accounts: payloads.flatMap((item) => item.accounts),
    skipped_shadows: payloads.reduce((sum, item) => {
      const count = Number(item.skipped_shadows || 0)
      return Number.isFinite(count) ? sum + count : sum
    }, 0)
  }
}

const importParsedPayload = async (payload: unknown): Promise<AdminDataImportResult> => {
  if (isAccountArrayPayload(payload)) {
    return toBatchImportResult(await adminAPI.accounts.batchCreate(withObserverGroups(payload), { use_import_defaults: true }))
  }
  if (hasAccountsArrayOnly(payload)) {
    return toBatchImportResult(await adminAPI.accounts.batchCreate(withObserverGroups(payload.accounts), { use_import_defaults: true }))
  }
  return adminAPI.accounts.importData({
    data: withImportExecution(payload as AdminDataPayload),
    ...(authStore.isObserver ? { group_ids: groupIDs.value } : {}),
    skip_default_group_bind: true,
    use_import_defaults: true
  })
}

const withObserverGroups = (accounts: CreateAccountRequest[]): CreateAccountRequest[] =>
  accounts.map(account => applyImportExecution(authStore.isObserver ? { ...account, group_ids: [...groupIDs.value] } : account, execution.value))

const withImportExecution = (payload: AdminDataPayload): AdminDataPayload => ({
  ...payload, accounts: payload.accounts.map(account => applyImportExecution(account, execution.value))
})

const importTextPayload = async (): Promise<AdminDataImportResult | null> => {
  let parsed: unknown
  try {
    parsed = JSON.parse(jsonText.value.trim())
  } catch {
    appStore.showError(t('admin.accounts.dataImportParseFailed'))
    return null
  }
  return importParsedPayload(parsed)
}

const importSelectedFiles = async (): Promise<AdminDataImportResult | null> => {
  const dataPayloads: AdminDataPayload[] = []
  for (const sourceFile of files.value) {
    let parsed: unknown
    try {
      parsed = JSON.parse(await readFileAsText(sourceFile))
    } catch {
      appStore.showError(
        t('admin.accounts.dataImportParseFailedFile', { name: sourceFile.name })
      )
      return null
    }
    if (!isValidDataPayload(parsed)) {
      appStore.showError(t('admin.accounts.dataImportInvalidFile', { name: sourceFile.name }))
      return null
    }
    dataPayloads.push(parsed)
  }
  const dataPayload = mergeDataPayloads(dataPayloads)

  return adminAPI.accounts.importData({
    data: withImportExecution(dataPayload),
    ...(authStore.isObserver ? { group_ids: groupIDs.value } : {}),
    skip_default_group_bind: true,
    use_import_defaults: true
  })
}

const handleImport = async (editAfter = false) => {
  if (importing.value) return
  const executionError = executionSelectionError(execution.value)
  if (executionError) { appStore.showError(t(executionError)); return }
  const directText = jsonText.value.trim()
  if (!directText && files.value.length === 0) {
    appStore.showError(t('admin.accounts.dataImportSelectFile'))
    return
  }
  if (authStore.isObserver && !groupIDs.value.length) {
    appStore.showError(t('admin.users.observerImportHint'))
    return
  }

  importing.value = true
  editAfterImport.value = editAfter
  try {
    const res = directText ? await importTextPayload() : await importSelectedFiles()
    if (!res) return
    result.value = res

    const msgParams: Record<string, unknown> = {
      account_created: res.account_created,
      account_failed: res.account_failed,
      proxy_created: res.proxy_created,
      proxy_reused: res.proxy_reused,
      proxy_failed: res.proxy_failed,
    }
    if (res.account_failed > 0 || res.proxy_failed > 0) {
      // 部分成功也创建了数据;弹窗关闭时通过 imported 通知父组件刷新列表
      if (res.account_created > 0 || res.proxy_created > 0) {
        hasCreatedData.value = true
      }
      appStore.showError(t('admin.accounts.dataImportCompletedWithErrors', msgParams))
    } else {
      appStore.showSuccess(t('admin.accounts.dataImportSuccess', msgParams))
      if (!editAfter) emit('imported')
    }
    if (editAfter && res.account_created > 0) {
      const accountIds = [...new Set(res.account_ids ?? [])]
        .filter(id => Number.isSafeInteger(id) && id > 0)
      if (accountIds.length !== res.account_created) {
        hasCreatedData.value = true
        appStore.showError(t('admin.accounts.dataImportEditUnavailable'))
        return
      }
      hasCreatedData.value = false
      emit('imported-and-edit', accountIds)
    } else if (editAfter && res.proxy_created > 0) {
      hasCreatedData.value = true
    }
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.accounts.dataImportFailed'))
  } finally {
    importing.value = false
  }
}
</script>
