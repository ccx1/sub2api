<template>
  <AppLayout>
    <div class="lottery-page space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div><p class="text-xs uppercase tracking-[.25em] text-[var(--primary)]">iCode</p><h1 class="mt-1 text-2xl font-semibold">{{ state?.config.title || t('lottery.user.title') }}</h1><p class="mt-2 text-sm text-[var(--text-muted)]">{{ t('lottery.user.subtitle') }}</p></div>
        <div class="flex items-center gap-4"><button class="text-sm text-[var(--primary)] underline" data-test="lottery-history" @click="showHistory = true">{{ t('lottery.user.history') }}</button><button class="btn btn-secondary btn-sm" :disabled="loading || busy" @click="reload">{{ t('lottery.user.refresh') }}</button></div>
      </header>
      <div v-if="error" role="alert" class="card border-red-500/30 p-4 text-sm">
        <p class="text-red-500">{{ error }}</p><p v-if="uncertain || pendingDraw || pendingExchange || pendingPurchase" class="mt-2 text-[var(--text-muted)]">{{ t(pendingPurchase ? 'lottery.user.purchaseUnknown' : 'lottery.user.unknownResult') }}</p>
        <button v-if="pendingDraw" class="btn btn-primary mt-3" :disabled="busy" data-test="lottery-draw-retry" @click="draw(pendingDraw.count)">{{ t('lottery.user.retry') }}</button>
        <button v-if="pendingExchange" class="btn btn-primary mt-3" :disabled="busy" @click="retryExchange">{{ t('lottery.user.retryExchange') }}</button>
        <button v-if="pendingPurchase" class="btn btn-primary mt-3" :disabled="busy" data-test="lottery-purchase-retry" @click="openPurchase">{{ t('lottery.user.purchaseRetry') }}</button>
      </div>
      <div v-else-if="pendingDraw || pendingExchange || pendingPurchase" class="card p-4 text-sm">
        <p>{{ t(pendingPurchase ? 'lottery.user.purchaseUnknown' : 'lottery.user.unknownResult') }}</p><button class="btn btn-primary mt-3" :disabled="busy" @click="retryPending">{{ t('lottery.user.retry') }}</button>
      </div>
      <p v-if="loading && !state" class="py-12 text-center text-[var(--text-soft)]">{{ t('lottery.user.loading') }}</p>
      <template v-if="state">
        <div v-if="!campaignOpen" class="card p-4 text-sm text-[var(--text-muted)]" data-test="lottery-campaign-status">{{ t(`lottery.user.${campaignStatus}`) }}</div>
        <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <div v-for="stat in statistics" :key="stat.label" class="card p-4"><p class="text-xs text-[var(--text-soft)]">{{ stat.label }}</p><p class="mt-2 text-2xl font-semibold text-[var(--primary)]">{{ stat.value }}</p></div>
        </div>
        <LotteryTicker :items="winners" :suspended="modalOpen" />
        <p v-if="state.config.starts_at || state.config.ends_at" class="text-xs text-[var(--text-soft)]">{{ t('lottery.user.campaignTime') }}: {{ state.config.starts_at ? formatDateTime(state.config.starts_at) : '—' }} — {{ state.config.ends_at ? formatDateTime(state.config.ends_at) : '—' }}</p>
        <div class="lottery-play-area">
          <section class="lottery-machine-card card overflow-hidden p-5 text-center">
            <LotteryMachine ref="machine" :animate="animate" />
            <div class="mt-3 flex shrink-0 gap-3">
              <button class="btn min-h-14 flex-1" :class="available > 10 ? 'btn-secondary' : 'btn-primary'" data-test="lottery-draw" :disabled="!canDraw(1)" @click="draw(1)">{{ t(busy ? 'lottery.user.drawing' : 'lottery.user.draw') }}</button>
              <button v-if="available > 10" class="btn btn-primary min-h-14 flex-1 flex-col gap-0.5" data-test="lottery-ten" :disabled="!canDraw(10)" @click="draw(10)"><strong>{{ t('lottery.user.drawTen') }}</strong><small class="text-xs font-normal">{{ t('lottery.user.tenCost') }}</small></button>
            </div>
            <div class="mt-4 flex shrink-0 flex-wrap items-center justify-center gap-4 text-xs text-[var(--text-muted)]"><label class="flex items-center gap-2"><input v-model="animate" type="checkbox" />{{ t('lottery.user.animation') }}</label><button :disabled="locked || demonstrating" class="text-[var(--primary)] underline disabled:opacity-50" @click="demo">{{ t('lottery.user.demo') }}</button></div>
            <button v-if="state.config.balance_purchase?.enabled" class="btn btn-secondary mt-3 shrink-0" data-test="lottery-purchase" :disabled="!canPurchase" @click="openPurchase">{{ t('lottery.user.purchaseTitle') }}</button>
            <p v-if="demonstrating" class="mt-2 text-xs text-[var(--text-soft)]">{{ t('lottery.user.demoNotice') }}</p>
          </section>
          <div class="lottery-sidebar" data-test="lottery-sidebar" :data-prize-rows="prizeRows">
            <section class="lottery-recharge card p-5" data-test="lottery-recharge"><p class="text-sm text-[var(--text-muted)]">{{ t('lottery.user.threshold', { amount: state.config.threshold_cny }) }}</p><p class="mt-3 font-medium">{{ t('lottery.user.nextChance', { amount: state.account.next_chance_cny }) }}</p><div class="mt-3 h-2 overflow-hidden rounded-full bg-[var(--surface-strong)]" role="progressbar" :aria-label="t('lottery.user.recharge')" :aria-valuenow="rechargeProgress" aria-valuemin="0" aria-valuemax="100"><div class="h-full bg-[var(--primary)]" :style="{ width: `${rechargeProgress}%` }" /></div><p v-if="state.account.pending_recharge_orders" class="mt-2 text-xs text-[var(--text-soft)]">{{ t('lottery.user.pendingOrders', { count: state.account.pending_recharge_orders }) }}</p></section>
            <LotteryInvitationPanel v-if="invitationEnabled" compact :account="state.account" :config="state.config" />
            <LotteryPrizeCarousel class="lottery-prizes" :style="{ gridRow: `span ${prizeRows}` }" :rows="prizeRows" :prizes="state.config.prizes" :suspended="modalOpen" @view-all="showPrizes = true" />
          </div>
        </div>
        <LotteryFragmentsPanel :account="state.account" :config="state.config" :disabled="locked || demonstrating" @exchange="openExchange" @history="showExchanges = true" />
        <section v-if="state.config.rules" class="card p-5"><h2 class="mb-3 text-sm font-semibold">{{ t('lottery.user.rules') }}</h2><p class="whitespace-pre-wrap text-sm leading-relaxed text-[var(--text-muted)]">{{ state.config.rules }}</p></section>
      </template>
      <LotteryHistoryDialog :show="showHistory" :refresh-token="result?.id || ''" @close="showHistory = false" />
      <LotteryResultDialog :show="showResult" :batch="result" :can-repeat="canRepeat" @close="showResult = false" @repeat="repeat" />
      <LotteryExchangeDialog :show="showExchange" :rule="exchangeRule" :busy="busy" :error="error" :uncertain="Boolean(pendingExchange)" @close="showExchange = false" @confirm="confirmExchange" />
      <LotteryExchangeHistory :show="showExchanges" @close="showExchanges = false" />
      <LotteryPrizePoolDialog :show="showPrizes" :prizes="state?.config.prizes || []" @close="showPrizes = false" />
      <LotteryPurchaseDialog :show="showPurchase" :options="purchaseChoices" :balance="balance" :enabled="Boolean(campaignOpen && state?.config.balance_purchase?.enabled)" :busy="busy" :error="error" :uncertain="Boolean(pendingPurchase)" :initial-option-id="pendingPurchase?.option_id || (pendingPurchase ? 'legacy-request' : undefined)" @close="showPurchase = false" @confirm="confirmPurchase" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LotteryMachine from '@/components/lottery/LotteryMachine.vue'
import LotteryTicker from '@/components/lottery/LotteryTicker.vue'
import LotteryPrizePoolDialog from '@/components/lottery/LotteryPrizePoolDialog.vue'
import LotteryPrizeCarousel from '@/components/lottery/LotteryPrizeCarousel.vue'
import LotteryHistoryDialog from '@/components/lottery/LotteryHistoryDialog.vue'
import LotteryResultDialog from '@/components/lottery/LotteryResultDialog.vue'
import LotteryFragmentsPanel from '@/components/lottery/LotteryFragmentsPanel.vue'
import LotteryExchangeDialog from '@/components/lottery/LotteryExchangeDialog.vue'
import LotteryExchangeHistory from '@/components/lottery/LotteryExchangeHistory.vue'
import LotteryPurchaseDialog from '@/components/lottery/LotteryPurchaseDialog.vue'
import LotteryInvitationPanel from '@/components/lottery/LotteryInvitationPanel.vue'
import { useLottery } from '@/features/lottery/useLottery'
import type { BalancePurchaseOption } from '@/features/lottery/types'
import { purchaseOptions } from '@/features/lottery/money'
import { useCampaignWindow } from '@/features/lottery/useCampaignWindow'
import { useAppStore } from '@/stores/app'
import { formatDateTime } from '@/utils/format'
import { exchangeRewardType, fragmentRuleOptions, fragmentWallets, type FragmentExchangePreview } from '@/features/lottery/fragmentModels'

const { t } = useI18n(), app = useAppStore(), flow = useLottery()
const { state, winners, loading, busy, locked, error, uncertain, pendingDraw, pendingExchange, pendingPurchase, balance, result } = flow
const { status: campaignStatus, open: campaignOpen } = useCampaignWindow(state)
const showHistory = ref(false), showResult = ref(false), showExchange = ref(false), showExchanges = ref(false), demonstrating = ref(false)
const showPrizes = ref(false)
const showPurchase = ref(false), purchaseVersion = ref(0), purchaseChoices = ref<BalancePurchaseOption[]>([])
const animate = ref(!window.matchMedia('(prefers-reduced-motion: reduce)').matches)
const machine = ref<InstanceType<typeof LotteryMachine>>()
const exchangeRule = ref<FragmentExchangePreview | null>(null)
const available = computed(() => state.value?.account.available_chances || 0)
const modalOpen = computed(() => showHistory.value || showResult.value || showExchange.value || showExchanges.value || showPurchase.value || showPrizes.value)
const invitationEnabled = computed(() => Boolean(state.value?.config.invitation?.enabled))
const prizeRows = computed<2 | 3>(() => invitationEnabled.value ? 2 : 3)
const canPurchase = computed(() => campaignOpen.value && !locked.value && !demonstrating.value && !showResult.value)
const rechargeProgress = computed(() => state.value && state.value.config.threshold_cny > 0 ? Math.min(100, state.value.account.recharge_progress_cny / state.value.config.threshold_cny * 100) : 0)
const canRepeat = computed(() => Boolean(result.value && campaignOpen.value && !locked.value && available.value >= result.value.count && (result.value.count === 1 || available.value > 10)))
const statistics = computed(() => state.value ? [
  { label: t('lottery.user.recharge'), value: `¥${state.value.account.effective_recharge_cny.toFixed(2)}` },
  { label: t('lottery.user.available'), value: state.value.account.available_chances },
  { label: t('lottery.user.used'), value: state.value.account.used_chances },
  { label: t('lottery.user.fragments'), value: Array.isArray(state.value.account.fragment_wallets) || Array.isArray(state.value.config.fragment_types)
    ? t('lottery.user.typedWalletCount', { count: fragmentWallets(state.value.account, state.value.config, t('lottery.user.defaultFragmentName')).length })
    : state.value.account.fragments }
] : [])
let alive = true
function canDraw(count: 1 | 10) { return Boolean(campaignOpen.value && !locked.value && !demonstrating.value && !showResult.value && available.value >= count && (count === 1 || available.value > 10)) }
function draw(count: 1 | 10) { if (pendingDraw.value || canDraw(count)) void flow.draw(count) }
function repeat() { if (!canRepeat.value || !result.value) return; const count = result.value.count as 1 | 10; showResult.value = false; void flow.draw(count) }
async function reload() { if (!pendingDraw.value && !pendingExchange.value && !pendingPurchase.value) error.value = ''; await Promise.all([flow.load(), flow.refreshWinners().catch(() => {}), flow.refreshBalance()]) }
async function demo() { if (locked.value || demonstrating.value) return; demonstrating.value = true; await machine.value?.play(true); demonstrating.value = false }
function openExchange(rule: FragmentExchangePreview) {
  if (locked.value || demonstrating.value || !state.value) return
  const option = fragmentRuleOptions(state.value.account, state.value.config, t('lottery.user.defaultFragmentName'))
    .find(item => item.preview.id === rule.id && item.preview.version === rule.version)
  if (!option?.available) return
  exchangeRule.value = { ...option.preview }; showExchange.value = true
}
function retryExchange() {
  const pending = pendingExchange.value
  const legacy = !pending?.rule_id && state.value ? { ...state.value.config.fragment_rule, version: pending?.rule || state.value.config.fragment_rule.version } : null
  exchangeRule.value = pending?.preview || legacy
  showExchange.value = true
}
function retryPending() { if (pendingDraw.value) draw(pendingDraw.value.count); else if (pendingPurchase.value) openPurchase(); else retryExchange() }
function openPurchase() {
  if (busy.value || (!pendingPurchase.value && !canPurchase.value)) return
  const config = state.value?.config, pending = pendingPurchase.value
  purchaseVersion.value = pending?.config_version || config?.version || 0
  purchaseChoices.value = pending ? [{ id: pending.option_id || 'legacy-request', count: pending.count, cost: pending.cost }]
    : purchaseOptions(config?.balance_purchase).map(option => ({ ...option }))
  if (purchaseVersion.value) { showPurchase.value = true; void flow.refreshBalance() }
}
async function confirmPurchase(option: BalancePurchaseOption) {
  if (!purchaseVersion.value || busy.value) return
  if (await flow.purchaseChances(option.count, { config_version: purchaseVersion.value, option_id: option.id, cost: option.cost })) {
    showPurchase.value = false
    app.showSuccess(t('lottery.user.purchaseSuccess', { count: flow.lastPurchase.value?.count || option.count }))
  } else if (!pendingPurchase.value) {
    await flow.load()
    const config = state.value?.config
    if (config) { purchaseVersion.value = config.version; purchaseChoices.value = purchaseOptions(config.balance_purchase).map(item => ({ ...item })) }
  }
}
async function confirmExchange() {
  if (!exchangeRule.value || busy.value) return
  const preview = exchangeRule.value
  if (await flow.exchange(preview.version, preview.id, preview)) {
    showExchange.value = false
    const record = flow.lastExchange.value
    const key = record?.status === 'pending' ? 'fragmentExchangePending'
      : (record?.reward_type || exchangeRewardType(preview)) === 'fragment' ? 'successFragmentExchange' : 'successExchange'
    app.showSuccess(t(`lottery.user.${key}`))
  }
}
watch(result, async batch => {
  if (!batch) return
  await nextTick(); await machine.value?.play()
  if (!alive) return
  flow.finishDraw(); showResult.value = true
  void flow.load()
})
onMounted(() => { void reload() })
onUnmounted(() => { alive = false })
</script>

<style scoped>
.lottery-page{max-width:1440px;margin:auto;color:var(--text)}
.lottery-page :deep(button:focus-visible){outline:2px solid var(--primary);outline-offset:3px}
.lottery-page input[type=checkbox]{accent-color:var(--primary)}
.lottery-play-area{display:grid;min-width:0;gap:1.25rem}
.lottery-sidebar{display:flex;min-width:0;flex-direction:column;gap:1rem}
.lottery-recharge{min-width:0;min-height:0;display:flex;flex-direction:column;justify-content:center}
@media(min-width:1024px){
  .lottery-play-area{grid-template-columns:minmax(280px,.9fr) minmax(0,1.3fr);height:clamp(40rem,calc(100dvh - 18rem),50rem)}
  .lottery-machine-card{display:flex;min-width:0;min-height:0;flex-direction:column}
  .lottery-machine-card :deep(.lottery-machine-panel){flex:1;min-height:0}
  .lottery-sidebar{display:grid;min-height:0;grid-template-rows:repeat(4,minmax(0,1fr))}
  .lottery-recharge{overflow-y:auto}
  .lottery-prizes{min-height:0}
}
</style>
