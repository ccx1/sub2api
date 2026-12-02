<template>
  <div class="space-y-3 border-t border-[var(--border)] pt-5">
    <div><h3 class="text-sm font-medium">{{ t('lottery.admin.guaranteeTitle') }}</h3><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.guaranteeHint') }}</p></div>
    <label class="flex items-center gap-2 text-sm"><input v-model="guarantee.enabled" data-testid="guarantee-enabled" type="checkbox" class="h-4 w-4 accent-[var(--primary)]">{{ t('lottery.admin.guaranteeEnabled') }}</label>
    <fieldset :disabled="!guarantee.enabled" class="min-w-0 space-y-4">
      <div class="grid min-w-0 gap-4 md:grid-cols-2">
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.guaranteeMode') }}<select v-model="guarantee.mode" data-testid="guarantee-mode" class="input"><option value="interval">{{ t('lottery.admin.guaranteeInterval') }}</option><option value="miss">{{ t('lottery.admin.guaranteeMiss') }}</option></select></label>
        <label class="min-w-0 space-y-2 text-sm">{{ t('lottery.admin.guaranteeThreshold') }}<input v-model.number="guarantee.threshold" data-testid="guarantee-threshold" type="number" min="1" max="1000000" step="1" class="input"></label>
      </div>
      <p class="text-sm text-[var(--text-soft)]">{{ t(guarantee.mode === 'miss' ? 'lottery.admin.guaranteeMissHint' : 'lottery.admin.guaranteeIntervalHint') }}</p>
      <fieldset class="min-w-0 space-y-2">
        <legend class="mb-2 text-sm font-medium">{{ t('lottery.admin.guaranteePrizes') }}</legend>
        <div class="grid max-h-64 min-w-0 gap-3 overflow-y-auto md:grid-cols-2">
          <label v-for="prize in candidates" :key="prize.id" class="flex min-w-0 items-start gap-2 text-sm">
            <input v-model="guarantee.prize_ids" :value="prize.id" :data-testid="`guarantee-prize-${prize.id}`" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--primary)]">
            <span class="min-w-0 break-words">{{ prize.name }}<span v-if="!eligible(prize)" class="ml-1 text-[var(--warning)]">{{ t('lottery.admin.guaranteeUnavailable') }}</span></span>
          </label>
          <label v-for="id in missingIDs" :key="id" class="flex min-w-0 items-start gap-2 text-sm text-[var(--warning)]"><input v-model="guarantee.prize_ids" :value="id" :data-testid="`guarantee-prize-${id}`" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--primary)]"><span class="min-w-0 break-words">{{ id }} · {{ t('lottery.admin.guaranteeUnavailable') }}</span></label>
        </div>
        <p v-if="!candidates.length && !missingIDs.length" data-testid="guarantee-empty" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.guaranteeEmpty') }}</p>
      </fieldset>
    </fieldset>
    <p class="text-xs text-[var(--text-soft)]">{{ t('lottery.admin.guaranteeProgressHint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Config, Prize } from '@/features/lottery/types'
import { hydrateGuarantee } from './form'
const config = defineModel<Config>({ required: true })
const { t } = useI18n()
hydrateGuarantee(config.value)
const guarantee = computed(() => config.value.guarantee!)
const eligible = (prize: Prize) => prize.enabled && !prize.display_only && prize.type !== 'none'
const candidates = computed(() => config.value.prizes.filter(prize => eligible(prize) || guarantee.value.prize_ids.includes(prize.id)))
const missingIDs = computed(() => guarantee.value.prize_ids.filter(id => !config.value.prizes.some(prize => prize.id === id)))
</script>
