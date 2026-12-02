<template>
  <section v-if="visible" class="card p-5" :class="compact ? 'invitation-compact' : 'space-y-4'" :data-compact="compact" data-test="lottery-invitation">
    <header class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0 flex-1">
        <h2 class="text-sm font-semibold">{{ t('lottery.user.invitationTitle') }}</h2>
        <p v-if="rule?.enabled" class="invitation-rule mt-2 text-sm leading-relaxed text-[var(--text-muted)]" :title="t('lottery.user.invitationRule', { count: rule.required_invitees, amount: rule.min_recharge_cny, chances: rule.reward_chances })" data-test="invitation-rule">{{ t('lottery.user.invitationRule', { count: rule.required_invitees, amount: rule.min_recharge_cny, chances: rule.reward_chances }) }}</p>
        <p v-else class="mt-2 text-sm text-[var(--text-muted)]">{{ t('lottery.user.invitationPaused') }}</p>
      </div>
      <button type="button" class="btn btn-secondary shrink-0" :class="{ 'btn-sm': compact }" data-test="invitation-copy" :disabled="copying" @click="copyInvitation">{{ t(copying ? 'lottery.user.invitationCopying' : 'lottery.user.invitationCopy') }}</button>
    </header>
    <div v-if="!compact" class="grid grid-cols-2 gap-4 sm:grid-cols-4">
      <div><p class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.invitationQualified') }}</p><p class="mt-1 text-xl font-semibold" data-test="invitation-qualified">{{ summary?.qualified_invitees || 0 }}</p></div>
      <div><p class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.invitationRewarded') }}</p><p class="mt-1 text-xl font-semibold" data-test="invitation-rewarded">{{ summary?.rewarded_invitees || 0 }}</p></div>
      <div><p class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.invitationPending') }}</p><p class="mt-1 text-xl font-semibold" data-test="invitation-pending">{{ summary?.pending_invitees || 0 }}</p></div>
      <div><p class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.invitationEarned') }}</p><p class="mt-1 text-xl font-semibold text-[var(--primary)]" data-test="invitation-earned">{{ summary?.earned_chances || 0 }}</p></div>
    </div>
    <div v-if="rule?.enabled" class="invitation-progress">
      <div class="h-2 overflow-hidden rounded-full bg-[var(--surface-strong)]" role="progressbar" :aria-label="t('lottery.user.invitationProgress')" :aria-valuenow="progress" aria-valuemin="0" aria-valuemax="100"><div class="h-full bg-[var(--primary)]" :style="{ width: `${progress}%` }" /></div>
      <div class="mt-2 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-[var(--text-muted)]"><p data-test="invitation-next">{{ t('lottery.user.invitationNext', { count: summary?.next_invitees ?? rule.required_invitees }) }}</p><p v-if="compact" data-test="invitation-earned">{{ t('lottery.user.invitationEarnedCount', { count: summary?.earned_chances || 0 }) }}</p></div>
    </div>
    <p v-if="!compact" class="text-xs leading-relaxed text-[var(--text-soft)]">{{ t('lottery.user.invitationHint') }}</p>
    <p v-if="error" class="text-sm text-red-500" role="alert" data-test="invitation-error">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import userAPI from '@/api/user'
import { useClipboard } from '@/composables/useClipboard'
import type { AccountSummary, PublicConfig } from '@/features/lottery/types'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = withDefaults(defineProps<{ config: PublicConfig; account: AccountSummary; compact?: boolean }>(), { compact: false })
const { t } = useI18n(), { copyToClipboard } = useClipboard()
const copying = ref(false), error = ref('')
const rule = computed(() => props.config.invitation), summary = computed(() => props.account.invitation)
const visible = computed(() => Boolean(rule.value?.enabled || summary.value?.earned_chances))
const progress = computed(() => rule.value && rule.value.required_invitees > 0
  ? Math.max(0, Math.min(100, (summary.value?.pending_invitees || 0) / rule.value.required_invitees * 100)) : 0)
async function copyInvitation() {
  if (copying.value) return
  copying.value = true; error.value = ''
  try {
    const detail = await userAPI.getAffiliateDetail()
    if (typeof detail.aff_code !== 'string' || !detail.aff_code.trim()) { error.value = t('lottery.user.invitationCodeUnavailable'); return }
    const link = `${window.location.origin}/register?aff=${encodeURIComponent(detail.aff_code)}`
    if (!await copyToClipboard(link, t('affiliate.linkCopied'))) error.value = t('common.copyFailed')
  } catch (cause) { error.value = extractApiErrorMessage(cause, t('lottery.user.invitationLinkFailed')) }
  finally { copying.value = false }
}
</script>

<style scoped>
.invitation-compact{display:flex;min-width:0;min-height:0;flex-direction:column;justify-content:center;gap:10px;padding:16px 20px}
.invitation-compact .invitation-rule{margin-top:4px;font-size:12px;line-height:1.5;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden}
.invitation-compact [role=alert]{max-height:2.5rem;overflow-y:auto;font-size:12px}
.invitation-progress{min-width:0}
@media(min-width:1024px){.invitation-compact{overflow-y:auto}}
</style>
