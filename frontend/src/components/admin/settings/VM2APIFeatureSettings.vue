<template>
  <section class="card" data-testid="vm-feature-settings">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('vm2api.featureTitle') }}</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('vm2api.featureDescription') }}</p>
    </div>
    <div class="space-y-4 p-6">
      <p v-if="loading" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
      <div v-else-if="loaded" class="flex items-start justify-between gap-4">
        <div class="min-w-0">
          <span id="vm-feature-enabled" class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('vm2api.featureTitle') }}</span>
          <p class="input-hint">{{ t('vm2api.featureDescription') }}</p>
        </div>
        <Toggle v-model="enabled" :disabled="saving" aria-labelledby="vm-feature-enabled" data-testid="vm-feature-toggle" />
      </div>
      <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="message" role="status" class="text-sm text-green-600 dark:text-green-400">{{ message }}</p>
      <div class="flex flex-wrap items-center gap-3">
        <button v-if="loaded" type="button" class="btn btn-primary" data-testid="vm-feature-save" :disabled="loading || saving || enabled === savedEnabled" @click="save">{{ t(saving ? 'common.saving' : 'common.save') }}</button>
        <button v-else-if="!loading" type="button" class="btn btn-secondary" @click="load">{{ t('common.tryAgain') }}</button>
        <RouterLink to="/admin/vm-management" class="text-sm text-primary-600 hover:underline dark:text-primary-400">{{ t('vm2api.managementTitle') }} →</RouterLink>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Toggle from '@/components/common/Toggle.vue'
import { useVM2APIFeatureStore } from '@/stores/vm2apiFeature'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const vm2apiFeatureStore = useVM2APIFeatureStore()
const enabled = ref(false), savedEnabled = ref(false)
const loaded = ref(false), loading = ref(false), saving = ref(false)
const error = ref(''), message = ref('')
let active = true

async function load() {
  if (loading.value || saving.value) return
  loading.value = true
  error.value = ''
  try {
    const settings = await vm2apiFeatureStore.fetch(true)
    if (!active) return
    enabled.value = savedEnabled.value = settings.enabled
    loaded.value = true
  } catch (cause) {
    if (active) error.value = extractApiErrorMessage(cause, t('vm2api.loadFailed'))
  } finally {
    if (active) loading.value = false
  }
}

async function save() {
  if (!loaded.value || loading.value || saving.value || enabled.value === savedEnabled.value) return
  saving.value = true
  error.value = message.value = ''
  try {
    const settings = await vm2apiFeatureStore.save({ enabled: enabled.value })
    if (!active) return
    enabled.value = savedEnabled.value = settings.enabled
    message.value = t('vm2api.featureSaved')
  } catch (cause) {
    if (active) error.value = extractApiErrorMessage(cause, t('common.error'))
  } finally {
    if (active) saving.value = false
  }
}

onMounted(load)
onUnmounted(() => { active = false })
</script>
