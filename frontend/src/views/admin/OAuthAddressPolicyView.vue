<template>
  <AppLayout>
    <div class="mx-auto min-w-0 max-w-6xl space-y-6">
      <header>
        <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('oauthAddressPolicy.title') }}</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('oauthAddressPolicy.description') }}</p>
      </header>

      <div class="space-y-1 text-sm leading-6 text-gray-500 dark:text-gray-400" role="note">
        <p>{{ t('oauthAddressPolicy.scopeHint') }}</p>
        <p>{{ t('oauthAddressPolicy.defaultHint') }}</p>
        <p>{{ t('oauthAddressPolicy.websocketHint') }}</p>
        <p>{{ t('oauthAddressPolicy.cookieHint') }}</p>
      </div>

      <p v-if="loading" role="status" class="py-10 text-center text-sm text-gray-500">{{ t('oauthAddressPolicy.loading') }}</p>
      <div v-else-if="loadError" class="card flex flex-wrap items-center justify-between gap-3 p-5">
        <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ loadError }}</p>
        <button type="button" class="btn btn-secondary" data-testid="retry-load" @click="load">{{ t('oauthAddressPolicy.retry') }}</button>
      </div>
      <p v-else-if="!endpoints.length" class="py-10 text-center text-sm text-gray-500">{{ t('oauthAddressPolicy.empty') }}</p>
      <section v-for="group in groups" v-else :key="group.platform" class="card min-w-0 overflow-hidden" :aria-labelledby="`platform-${group.platform}`">
        <h2 :id="`platform-${group.platform}`" class="border-b border-gray-200 px-5 py-4 text-lg font-semibold text-gray-900 dark:border-gray-700 dark:text-white">
          {{ t(`oauthAddressPolicy.platforms.${group.platform}`) }}
        </h2>
        <div class="divide-y divide-gray-200 dark:divide-gray-700">
          <form v-for="endpoint in group.endpoints" :key="endpoint.key" class="min-w-0 space-y-3 p-5" :data-testid="`form-${endpoint.key}`" @submit.prevent="save(endpoint)">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="font-medium text-gray-900 dark:text-white">{{ t(`oauthAddressPolicy.operations.${endpoint.key.replace(/\./g, '_')}`) }}</h3>
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ t(endpoint.configured ? 'oauthAddressPolicy.configured' : 'oauthAddressPolicy.builtIn') }}</span>
            </div>
            <p class="break-all text-xs leading-5 text-gray-500 dark:text-gray-400">
              {{ t('oauthAddressPolicy.current') }}: <span :data-testid="`current-${endpoint.key}`">{{ endpoint.current_url }}</span>
            </p>
            <label class="block min-w-0 space-y-1">
              <span class="input-label">{{ t('oauthAddressPolicy.fullAddress') }}</span>
              <input v-model="endpoint.draft" type="text" inputmode="url" autocomplete="off" spellcheck="false" class="input w-full min-w-0 font-mono text-sm" :data-testid="`url-${endpoint.key}`" :disabled="endpoint.saving" :aria-invalid="!!endpoint.error" @input="edit(endpoint)" />
            </label>
            <p v-if="endpoint.key.startsWith('gemini.ai_studio.')" class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('oauthAddressPolicy.modelHint', { model: '{model}' }) }}</p>
            <div class="flex flex-wrap items-center gap-2">
              <button type="submit" class="btn btn-primary" :disabled="endpoint.saving || !changed(endpoint)" :data-testid="`save-${endpoint.key}`">{{ t(endpoint.saving ? 'oauthAddressPolicy.saving' : 'oauthAddressPolicy.save') }}</button>
              <button type="button" class="btn btn-secondary" :disabled="endpoint.saving" :data-testid="`reset-${endpoint.key}`" @click="reset(endpoint)">{{ t('oauthAddressPolicy.reset') }}</button>
              <span v-if="endpoint.restoreDefault" class="text-xs text-gray-500 dark:text-gray-400">{{ t('oauthAddressPolicy.pendingReset') }}</span>
              <span v-if="endpoint.saved" role="status" class="text-sm text-emerald-600 dark:text-emerald-400" :data-testid="`saved-${endpoint.key}`">{{ t('oauthAddressPolicy.saved') }}</span>
            </div>
            <p v-if="endpoint.error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ endpoint.error }}</p>
            <details class="min-w-0">
              <summary class="cursor-pointer text-sm text-gray-600 dark:text-gray-300">{{ t('oauthAddressPolicy.history') }} ({{ endpoint.history.length }})</summary>
              <ul v-if="endpoint.history.length" class="mt-2 max-h-64 space-y-2 overflow-y-auto" :data-testid="`history-${endpoint.key}`">
                <li v-for="(history, index) in endpoint.history" :key="`${history.url}-${history.used_at}`" class="flex min-w-0 flex-wrap items-start justify-between gap-2 rounded-lg bg-gray-50 p-3 dark:bg-gray-800/50">
                  <div class="min-w-0 flex-1 basis-60">
                    <p class="break-all font-mono text-xs leading-5 text-gray-700 dark:text-gray-300">{{ history.url }}</p>
                    <time v-if="history.used_at" :datetime="history.used_at" class="mt-1 block text-xs text-gray-500 dark:text-gray-400">{{ formatTime(history.used_at) }}</time>
                  </div>
                  <button type="button" class="btn btn-secondary shrink-0 text-xs" :disabled="endpoint.saving" :data-testid="`history-${endpoint.key}-${index}`" @click="useHistory(endpoint, history.url)">{{ t('oauthAddressPolicy.useHistory') }}</button>
                </li>
              </ul>
              <p v-else class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('oauthAddressPolicy.emptyHistory') }}</p>
            </details>
          </form>
        </div>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getOAuthAddressPolicy, saveOAuthAddressPolicy, type OAuthAddressEndpoint } from '@/api/admin/oauthAddressPolicy'

interface EditableEndpoint extends OAuthAddressEndpoint {
  draft: string
  restoreDefault: boolean
  saving: boolean
  saved: boolean
  error: string
}

const { t, locale } = useI18n()
const loading = ref(true)
const loadError = ref('')
const endpoints = ref<EditableEndpoint[]>([])
let loadVersion = 0
let disposed = false

const groups = computed(() => {
  const platforms = [...new Set(endpoints.value.map(endpoint => endpoint.platform))]
  return platforms.map(platform => ({ platform, endpoints: endpoints.value.filter(endpoint => endpoint.platform === platform) }))
})

function editable(endpoint: OAuthAddressEndpoint): EditableEndpoint {
  return { ...endpoint, draft: endpoint.current_url, restoreDefault: false, saving: false, saved: false, error: '' }
}

function errorMessage(error: unknown, fallback: string): string {
  return error && typeof error === 'object' && 'message' in error && typeof error.message === 'string'
    ? error.message : t(fallback)
}

async function load() {
  const version = ++loadVersion
  loading.value = true
  loadError.value = ''
  try {
    const policy = await getOAuthAddressPolicy()
    if (disposed || version !== loadVersion) return
    endpoints.value = policy.endpoints.map(editable)
  } catch (error) {
    if (disposed || version !== loadVersion) return
    endpoints.value = []
    loadError.value = errorMessage(error, 'oauthAddressPolicy.loadFailed')
  } finally {
    if (!disposed && version === loadVersion) loading.value = false
  }
}

function changed(endpoint: EditableEndpoint): boolean {
  return endpoint.restoreDefault ? endpoint.configured : endpoint.draft.trim() !== endpoint.current_url
}

function edit(endpoint: EditableEndpoint) {
  endpoint.restoreDefault = false
  endpoint.saved = false
  endpoint.error = ''
}

function reset(endpoint: EditableEndpoint) {
  edit(endpoint)
  endpoint.draft = endpoint.default_url
  endpoint.restoreDefault = true
}

function useHistory(endpoint: EditableEndpoint, url: string) {
  edit(endpoint)
  endpoint.draft = url
}

function validate(endpoint: EditableEndpoint): string {
  if (endpoint.restoreDefault) return ''
  try {
    const url = new URL(endpoint.draft.trim().replace(/\{model\}/g, 'model'))
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.hash) throw new Error()
  } catch {
    return t('oauthAddressPolicy.invalidAddress')
  }
  if (endpoint.key.startsWith('gemini.ai_studio.') && !endpoint.draft.includes('{model}')) {
    return t('oauthAddressPolicy.requiredModel', { model: '{model}' })
  }
  return ''
}

async function save(endpoint: EditableEndpoint) {
  if (endpoint.saving || !changed(endpoint)) return
  endpoint.saved = false
  endpoint.error = validate(endpoint)
  if (endpoint.error) return
  endpoint.saving = true
  try {
    const updated = await saveOAuthAddressPolicy({ key: endpoint.key, url: endpoint.restoreDefault ? '' : endpoint.draft.trim() })
    if (!disposed) Object.assign(endpoint, editable(updated), { saved: true })
  } catch (error) {
    if (!disposed) endpoint.error = errorMessage(error, 'oauthAddressPolicy.saveFailed')
  } finally {
    endpoint.saving = false
  }
}

function formatTime(value: string): string {
  const time = new Date(value)
  return Number.isNaN(time.getTime()) ? value : time.toLocaleString(locale.value)
}

onMounted(load)
onBeforeUnmount(() => { disposed = true; loadVersion++ })
</script>
