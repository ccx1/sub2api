<template>
  <section class="card space-y-5 p-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-sm font-semibold">{{ t('lottery.user.fragmentWallets') }}</h2>
      <div class="flex items-center gap-4"><span class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.exchanged', { amount: account.exchanged_balance }) }}</span>
        <button class="text-xs text-[var(--primary)] underline" @click="$emit('history')">{{ t('lottery.user.exchangeHistory') }}</button>
      </div>
    </header>
    <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <article v-for="wallet in wallets" :key="wallet.fragment_id" :data-fragment-wallet="wallet.fragment_id" class="rounded-lg border border-[var(--border)] bg-[var(--surface-elevated)] p-4">
        <h3 class="break-words text-sm text-[var(--text-muted)]">{{ wallet.fragment_name }}</h3>
        <p class="my-1 text-3xl font-semibold text-[var(--primary)]">{{ wallet.balance }}</p>
        <p v-if="!wallet.enabled" class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.fragmentTypeDisabled') }}</p>
      </article>
    </div>
    <div class="space-y-3">
      <article v-for="option in options" :key="option.key" :data-fragment-rule="option.key" class="flex flex-wrap items-center gap-4 rounded-lg border border-[var(--border)] p-4">
        <div class="min-w-0 flex-1">
          <h3 v-if="option.preview.name" class="text-sm font-medium">{{ option.preview.name }}</h3>
          <p class="text-sm text-[var(--text-muted)]">{{ fragmentRuleText(option.preview, t) }}</p>
          <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--surface-strong)]" role="progressbar" :aria-valuenow="progress(option)" aria-valuemin="0" aria-valuemax="100" :aria-label="option.preview.name || t('lottery.user.fragments')">
            <div class="h-full bg-[var(--primary)] transition-[width]" :style="{ width: `${progress(option)}%` }" />
          </div>
          <p v-if="!option.preview.enabled" class="mt-1 text-xs text-[var(--text-soft)]">{{ t('lottery.user.exchangeDisabled') }}</p>
        </div>
        <button class="btn btn-primary shrink-0" data-test="lottery-exchange-open" :data-exchange-rule="option.key" :disabled="disabled || !option.available" @click="$emit('exchange', option.preview)">
          {{ t(option.preview.id ? 'lottery.user.exchangeAction' : 'lottery.user.exchange') }}
        </button>
      </article>
      <p v-if="!options.length" class="text-sm text-[var(--text-soft)]">{{ t('lottery.user.noExchangeRules') }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountSummary, PublicConfig } from '@/features/lottery/types'
import { fragmentRuleOptions, fragmentWallets, type FragmentExchangePreview, type FragmentRuleOption } from '@/features/lottery/fragmentModels'
import { fragmentRuleText } from '@/features/lottery/fragmentText'
const props = defineProps<{ account: AccountSummary; config: PublicConfig; disabled: boolean }>()
defineEmits<{ exchange: [rule: FragmentExchangePreview]; history: [] }>()
const { t } = useI18n()
const wallets = computed(() => fragmentWallets(props.account, props.config, t('lottery.user.defaultFragmentName')))
const options = computed(() => fragmentRuleOptions(props.account, props.config, t('lottery.user.defaultFragmentName')))
function progress(option: FragmentRuleOption) { return option.preview.required > 0 ? Math.min(100, (option.source?.balance || 0) / option.preview.required * 100) : 0 }
</script>
