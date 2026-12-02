<template>
  <section class="card" data-testid="credit-display-settings">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 id="settings-section-credit-display" tabindex="-1" class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.creditDisplay.title') }}</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.creditDisplay.description') }}</p>
    </div>
    <div class="space-y-5 p-6">
      <label class="block max-w-sm text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('admin.settings.creditDisplay.unit') }}
        <select v-model="local.mode" class="input mt-2" data-testid="credit-display-mode" @change="changeMode">
          <option value="usd">{{ t('admin.settings.creditDisplay.usd') }}</option>
          <option value="diamond">{{ t('admin.settings.creditDisplay.diamond') }}</option>
          <option value="points">{{ t('admin.settings.creditDisplay.points') }}</option>
          <option value="custom">{{ t('admin.settings.creditDisplay.custom') }}</option>
        </select>
      </label>
      <label class="block max-w-sm text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('admin.settings.creditDisplay.scope') }}
        <select v-model="local.scope" class="input mt-2" data-testid="credit-display-scope" @change="publish">
          <option value="users">{{ t('admin.settings.creditDisplay.scopeUsers') }}</option>
          <option value="all">{{ t('admin.settings.creditDisplay.scopeAll') }}</option>
        </select>
      </label>
      <div v-if="local.mode === 'custom'" class="grid gap-4 sm:grid-cols-3">
        <label class="text-sm text-gray-700 dark:text-gray-300">{{ t('admin.settings.creditDisplay.name') }}
          <input v-model="local.name" class="input mt-2" maxlength="32" required data-testid="credit-display-name" @input="publish" />
        </label>
        <label class="text-sm text-gray-700 dark:text-gray-300">{{ t('admin.settings.creditDisplay.symbol') }}
          <input v-model="local.symbol" class="input mt-2" maxlength="16" required data-testid="credit-display-symbol" @input="publish" />
        </label>
        <label class="text-sm text-gray-700 dark:text-gray-300">{{ t('admin.settings.creditDisplay.position') }}
          <select v-model="local.position" class="input mt-2" data-testid="credit-display-position" @change="publish">
            <option value="prefix">{{ t('admin.settings.creditDisplay.prefix') }}</option>
            <option value="suffix">{{ t('admin.settings.creditDisplay.suffix') }}</option>
          </select>
        </label>
      </div>
      <p v-if="!valid" role="alert" class="text-sm text-red-600">{{ t('admin.settings.creditDisplay.invalid') }}</p>
      <div class="rounded-lg bg-gray-50 p-4 dark:bg-dark-800" aria-live="polite">
        <p class="mb-3 text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.settings.creditDisplay.preview') }}</p>
        <dl class="grid gap-3 text-sm sm:grid-cols-3">
          <div><dt class="text-gray-500">{{ creditBalanceLabel('balance', local) }}</dt><dd class="mt-1 break-all font-mono text-gray-900 dark:text-white" data-testid="credit-display-preview-balance">{{ preview('100.00') }}</dd></div>
          <div><dt class="text-gray-500">{{ t('admin.settings.creditDisplay.consumption') }}</dt><dd class="mt-1 break-all font-mono text-gray-900 dark:text-white">{{ preview('0.0032') }}</dd></div>
          <div><dt class="text-gray-500">{{ t('admin.settings.creditDisplay.quota') }}</dt><dd class="mt-1 break-all font-mono text-gray-900 dark:text-white">{{ preview('200.00') }}</dd></div>
        </dl>
        <p class="mt-3 border-t border-gray-200 pt-3 text-sm text-gray-500 dark:border-dark-700">
          {{ t('admin.settings.creditDisplay.adminPreview') }}:
          <span class="break-all font-mono text-gray-900 dark:text-white" data-testid="credit-display-preview-admin">{{ formatCreditValue('100.00', local.scope === 'all' ? local : defaultCreditDisplaySettings()) }}</span>
        </p>
      </div>
      <p class="text-xs leading-6 text-gray-500 dark:text-gray-400">{{ t('admin.settings.creditDisplay.hint') }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CreditDisplaySettings } from '@/types/creditDisplay'
import { creditBalanceLabel, defaultCreditDisplaySettings, formatCreditValue, isValidCreditDisplaySettings, normalizeCreditDisplaySettings } from '@/utils/creditDisplay'

const props = defineProps<{ modelValue?: CreditDisplaySettings }>()
const emit = defineEmits<{ 'update:modelValue': [value: CreditDisplaySettings] }>()
const { t } = useI18n()
const local = ref(defaultCreditDisplaySettings())
const valid = computed(() => isValidCreditDisplaySettings(local.value))
watch(() => props.modelValue, value => {
  local.value = { ...defaultCreditDisplaySettings(), ...value, scope: value?.scope ?? 'users' }
}, { immediate: true })
const preview = (value: string) => formatCreditValue(value, local.value)

function publish() {
  emit('update:modelValue', { ...local.value })
}

function changeMode() {
  if (local.value.mode === 'custom') {
    local.value = { ...local.value, name: '', symbol: '', position: 'prefix' }
  } else {
    local.value = normalizeCreditDisplaySettings(local.value)
  }
  publish()
}
</script>
