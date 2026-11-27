<template>
  <section class="space-y-2 border-b border-gray-200 pb-4 dark:border-dark-600">
    <h3 class="input-label">{{ t('ranxiManagement.importScheduling') }}</h3>
    <p class="input-hint">{{ t('ranxiManagement.importSchedulingHint') }}</p>
    <div class="overflow-x-auto">
      <table class="w-full min-w-[480px] text-sm">
        <thead><tr><th /><th>{{ t('ranxiManagement.jsonImport') }}</th><th>{{ t('ranxiManagement.twoFALogin') }}</th></tr></thead>
        <tbody><tr v-for="platform in platforms" :key="platform">
          <th class="py-2 text-left font-normal">{{ platform }}</th>
          <td v-for="key in keys" :key="key" class="text-center"><input type="checkbox" :checked="model[key]?.[platform] !== false" :disabled="disabled" :aria-label="`${platform} ${t(key === keys[0] ? 'ranxiManagement.jsonImport' : 'ranxiManagement.twoFALogin')}`" :data-testid="`${key}-${platform}`" @change="setChoice(key, platform, $event)" /></td>
        </tr></tbody>
      </table>
    </div>
  </section>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AccountImportSettings } from '@/api/admin/accountImportSettings'
defineProps<{ disabled?: boolean }>()
const model = defineModel<AccountImportSettings>({ required: true })
const { t } = useI18n()
const platforms = ['openai', 'anthropic', 'gemini', 'antigravity', 'grok']
const keys = ['json_import_auto_schedule', 'two_fa_login_auto_schedule'] as const
function setChoice(key: typeof keys[number], platform: string, event: Event) {
  model.value[key] = { ...model.value[key], [platform]: (event.target as HTMLInputElement).checked }
}
</script>
