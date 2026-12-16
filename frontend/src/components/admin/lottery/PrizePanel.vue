<template>
  <section class="card overflow-hidden">
    <div class="flex flex-wrap items-center justify-between gap-3 p-5"><div><h2 class="text-base font-medium">{{ t('lottery.admin.prizesTitle') }}</h2><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.prizesHint') }}</p></div><button class="btn btn-primary" data-testid="prize-add" @click="editing = newPrize()">{{ t('lottery.admin.addPrize') }}</button></div>
    <div class="mx-5 mb-4 flex flex-wrap gap-4 text-sm"><span :class="total === 100 ? 'text-[var(--success)]' : 'text-[var(--warning)]'">{{ t('lottery.admin.probabilitySum', { value: total.toFixed(2) }) }}</span><span class="text-[var(--text-soft)]">{{ t('lottery.admin.pendingLocal') }}</span></div>
    <p class="mx-5 mb-4 text-xs text-[var(--text-soft)]">{{ t('lottery.admin.prizeOrderHint') }}</p>
    <div class="overflow-x-auto">
      <table class="w-full min-w-[800px] text-left text-sm">
        <thead class="bg-[var(--surface-subtle)] text-[var(--text-soft)]"><tr><th class="px-5 py-3">{{ t('lottery.admin.prizeName') }}</th><th class="p-3">{{ t('lottery.admin.prizeType') }}</th><th class="p-3">{{ t('lottery.admin.probability') }}</th><th class="p-3">{{ t('lottery.admin.stock') }}</th><th class="p-3">{{ t('lottery.common.status') }}</th><th class="p-3">{{ t('lottery.admin.prizeOrder') }}</th><th class="p-3">{{ t('lottery.common.actions') }}</th></tr></thead>
        <tbody>
          <tr v-for="(prize, index) in config.prizes" :key="prize.id" :data-testid="`prize-row-${prize.id}`" class="border-t border-[var(--border)]">
            <td class="max-w-52 px-5 py-4"><div class="flex items-center gap-2">
              <span class="truncate">{{ prize.name }}</span>
              <span v-if="prize.type !== 'none' && prize.is_grand_prize === true" class="shrink-0 rounded bg-amber-100 px-1.5 py-0.5 text-xs text-amber-800 dark:bg-amber-900/40 dark:text-amber-200">{{ t('lottery.user.grandPrize') }}</span>
            </div></td><td class="p-3">{{ t(`lottery.prizeTypes.${prize.type}`) }}</td><td class="p-3 tabular-nums"><span :data-testid="`prize-actual-probability-${prize.id}`">{{ prize.probability }}%</span><span v-if="prize.display_probability != null" :data-testid="`prize-display-probability-${prize.id}`" class="mt-1 block text-xs text-[var(--text-soft)]">{{ t('lottery.admin.displayProbability') }}: {{ prize.display_probability }}%</span></td><td class="p-3">{{ prize.stock ?? t('lottery.common.unlimited') }}</td>
            <td class="p-3" :data-testid="`prize-status-${prize.id}`">{{ t(statusKey(prize)) }}</td>
            <td class="p-3"><div class="flex gap-2">
              <button type="button" class="btn btn-secondary btn-sm" :data-testid="`prize-up-${prize.id}`" :aria-label="t('lottery.admin.movePrizeUp', { name: prize.name })" :disabled="index === 0" @click="move(index, -1)">{{ t('lottery.admin.moveUp') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" :data-testid="`prize-down-${prize.id}`" :aria-label="t('lottery.admin.movePrizeDown', { name: prize.name })" :disabled="index === config.prizes.length - 1" @click="move(index, 1)">{{ t('lottery.admin.moveDown') }}</button>
            </div></td>
            <td class="p-3"><div class="flex gap-2"><button class="btn btn-secondary btn-sm" :data-testid="`prize-edit-${prize.id}`" @click="editing = { ...prize }">{{ t('lottery.common.edit') }}</button><button class="btn btn-ghost btn-sm" :data-testid="`prize-remove-${prize.id}`" @click="remove(prize.id)">{{ t('lottery.common.remove') }}</button></div></td>
          </tr>
          <tr v-if="!config.prizes.length"><td colspan="7" class="p-8 text-center text-[var(--text-soft)]">{{ t('lottery.admin.noPrizes') }}</td></tr>
        </tbody>
      </table>
    </div>
    <PrizeDialog :prize="editing" :groups="groups" :fragment-types="fragmentTypes(config)" @save="save" @close="editing = null" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import type { Config, Prize } from '@/features/lottery/types'
import PrizeDialog from './PrizeDialog.vue'
import { newPrize, probabilityTotal } from './form'
import { fragmentTypes } from './fragmentForm'
const config = defineModel<Config>({ required: true })
defineProps<{ groups: AdminGroup[] }>()
const { t } = useI18n()
const editing = ref<Prize | null>(null)
const total = computed(() => probabilityTotal(config.value.prizes))
function save(prize: Prize) {
  const index = config.value.prizes.findIndex(item => item.id === prize.id)
  if (index < 0) config.value.prizes.push(prize)
  else config.value.prizes[index] = prize
  editing.value = null
}
function remove(id: string) { config.value.prizes = config.value.prizes.filter(prize => prize.id !== id) }
function move(index: number, direction: -1 | 1) {
  const target = index + direction, prizes = config.value.prizes
  if (target < 0 || target >= prizes.length) return
  const moved = prizes[index]; prizes[index] = prizes[target]; prizes[target] = moved
}
function statusKey(prize: Prize) {
  if (!prize.enabled) return 'lottery.admin.prizeDisabled'
  if (prize.display_only) return 'lottery.admin.displayOnly'
  return prize.hide_from_pool ? 'lottery.admin.hideFromPool' : 'lottery.admin.prizeVisible'
}
</script>
