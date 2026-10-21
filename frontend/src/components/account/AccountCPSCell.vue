<template>
  <div v-if="supportsOpenAICPS(account)" class="flex min-w-[7rem] flex-col gap-1.5">
    <div class="flex items-center gap-2">
      <Toggle :model-value="account.extra?.openai_cps_enabled === true" :disabled="busy" :aria-label="t('admin.accounts.openai.cpsMode')" data-testid="account-cps-mode" @update:model-value="emit('update', openAICPSPatch($event))" />
      <span class="text-xs text-gray-500 dark:text-gray-400">CPS</span>
    </div>
    <div class="flex items-center gap-2">
      <Toggle :model-value="account.extra?.openai_cps_ticket_enabled === true" :disabled="busy || account.extra?.openai_cps_enabled !== true" :aria-label="t('admin.accounts.openai.cpsTicketEnabled')" data-testid="account-cps-ticket" @update:model-value="emit('update', openAICPSPatch(undefined, $event))" />
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.openai.cpsTicketShort') }}</span>
    </div>
  </div>
  <span v-else class="text-gray-400">-</span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AccountListItem } from '@/types'
import Toggle from '@/components/common/Toggle.vue'
import { openAICPSPatch, supportsOpenAICPS, type OpenAICPSPatch } from '@/utils/openaiCPS'

defineProps<{ account: AccountListItem; busy?: boolean }>()
const emit = defineEmits<{ update: [patch: OpenAICPSPatch] }>()
const { t } = useI18n()
</script>
