<template>
  <div class="space-y-4 rounded-md border border-[var(--border)] p-4" :data-testid="`fragment-rule-${rule.id}`">
    <div class="flex flex-wrap items-center justify-between gap-3"><label class="min-w-40 flex-1 space-y-2 text-sm">{{ t('lottery.admin.exchangeRuleName') }}<input v-model="rule.name" :data-testid="`exchange-name-${rule.id}`" maxlength="100" class="input"></label><label class="flex items-center gap-2 text-sm"><input v-model="rule.enabled" type="checkbox" :data-testid="index === 0 ? 'exchange-enabled' : `exchange-enabled-${rule.id}`">{{ t('lottery.admin.exchangeEnabled') }}</label><button type="button" class="btn btn-ghost btn-sm" :data-testid="`exchange-remove-${rule.id}`" @click="emit('remove')">{{ t('lottery.common.remove') }}</button></div>
    <div class="grid gap-4 md:grid-cols-2">
      <label class="space-y-2 text-sm">{{ t('lottery.admin.sourceFragment') }}<select v-model="rule.source_fragment_id" :data-testid="`exchange-source-${rule.id}`" class="input"><option value="">{{ t('lottery.admin.chooseFragmentType') }}</option><option v-if="!types.some(type => type.id === rule.source_fragment_id) && rule.source_fragment_id" :value="rule.source_fragment_id" disabled>{{ rule.source_fragment_id }} · {{ t('lottery.admin.missingFragmentType') }}</option><option v-for="type in types" :key="type.id" :value="type.id" :disabled="!type.enabled">{{ type.name || type.id }}{{ type.enabled ? '' : ` · ${t('lottery.admin.prizeDisabled')}` }}</option></select></label>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.requiredFragments') }}<input v-model.number="rule.required" :data-testid="index === 0 ? 'exchange-required' : `exchange-required-${rule.id}`" class="input" type="number" min="1" max="1000000" step="1"></label>
      <label class="space-y-2 text-sm">{{ t('lottery.admin.exchangeRewardType') }}<select :value="rule.reward_type" :data-testid="`exchange-reward-${rule.id}`" class="input" @change="changeReward"><option value="balance">{{ t('lottery.prizeTypes.balance') }}</option><option value="fragment">{{ t('lottery.prizeTypes.fragment') }}</option></select></label>
      <label v-if="rule.reward_type === 'balance'" class="space-y-2 text-sm">{{ t('lottery.admin.exchangeBalance') }}<input v-model.number="rule.balance" :data-testid="index === 0 ? 'exchange-balance' : `exchange-balance-${rule.id}`" class="input" type="number" min="0.00000001" max="100000000" step="0.00000001"></label>
      <template v-else><label class="space-y-2 text-sm">{{ t('lottery.admin.targetFragment') }}<select v-model="rule.target_fragment_id" :data-testid="`exchange-target-${rule.id}`" class="input"><option :value="null">{{ t('lottery.admin.chooseFragmentType') }}</option><option v-if="rule.target_fragment_id && !types.some(type => type.id === rule.target_fragment_id)" :value="rule.target_fragment_id" disabled>{{ rule.target_fragment_id }} · {{ t('lottery.admin.missingFragmentType') }}</option><option v-for="type in types" :key="type.id" :value="type.id" :disabled="!type.enabled || type.id === rule.source_fragment_id">{{ type.name || type.id }}{{ type.enabled ? '' : ` · ${t('lottery.admin.prizeDisabled')}` }}</option></select></label><label class="space-y-2 text-sm">{{ t('lottery.admin.targetFragmentCount') }}<input v-model.number="rule.target_fragment_count" :data-testid="`exchange-target-count-${rule.id}`" class="input" type="number" min="1" max="1000000" step="1"></label></template>
    </div>
    <p class="text-sm text-[var(--text-muted)]" :data-testid="`exchange-summary-${rule.id}`">{{ summary }}</p>
    <p class="text-xs text-[var(--text-soft)]">{{ t('lottery.admin.fragmentVersion', { version: rule.version }) }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { FragmentExchangeRule, FragmentType } from '@/features/lottery/types'
const props = defineProps<{ types: FragmentType[]; index: number }>()
const rule = defineModel<FragmentExchangeRule>({ required: true })
const emit = defineEmits<{ remove: [] }>()
const { t } = useI18n()
const name = (id: string | null) => props.types.find(type => type.id === id)?.name || id || t('lottery.admin.chooseFragmentType')
const summary = computed(() => rule.value.reward_type === 'balance'
  ? t('lottery.user.fragmentRuleBalance', { required: rule.value.required, source: name(rule.value.source_fragment_id), balance: rule.value.balance })
  : t('lottery.user.fragmentRuleFragments', { required: rule.value.required, source: name(rule.value.source_fragment_id), count: rule.value.target_fragment_count, target: name(rule.value.target_fragment_id) }))
function changeReward(event: Event) {
  rule.value.reward_type = (event.target as HTMLSelectElement).value as 'balance' | 'fragment'
  if (rule.value.reward_type === 'fragment') { rule.value.balance = 0; rule.value.target_fragment_id = null; rule.value.target_fragment_count = 1 }
  else { rule.value.balance = 1; rule.value.target_fragment_id = null; rule.value.target_fragment_count = 0 }
}
</script>
