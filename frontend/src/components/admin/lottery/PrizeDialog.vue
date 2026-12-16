<template>
  <BaseDialog :show="!!model" :title="t('lottery.admin.editPrize')" width="wide" @close="emit('close')">
    <form v-if="model" class="space-y-5" data-testid="prize-form" @submit.prevent="submit">
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="space-y-2 text-sm">{{ t('lottery.admin.prizeName') }}<input v-model="model.name" data-testid="prize-name" maxlength="100" class="input"></label>
        <label class="space-y-2 text-sm">{{ t('lottery.admin.prizeType') }}<select :value="model.type" data-testid="prize-type" class="input" @change="changeType"><option v-for="type in prizeTypes" :key="type" :value="type">{{ t(`lottery.prizeTypes.${type}`) }}</option></select></label>
        <label v-if="model.type === 'balance'" class="space-y-2 text-sm">{{ t('lottery.admin.rewardBalance') }}<input v-model.number="model.amount" data-testid="prize-amount" type="number" min="0.00000001" step="0.00000001" max="100000000" class="input"></label>
        <template v-if="model.type === 'subscription'">
          <label class="space-y-2 text-sm">{{ t('lottery.admin.subscriptionGroup') }}<select :value="model.group_id ?? ''" data-testid="prize-group" class="input" @change="changeGroup"><option value="">{{ t('lottery.admin.chooseGroup') }}</option><option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }} · {{ group.platform }}</option></select></label>
          <label class="space-y-2 text-sm">{{ t('lottery.admin.subscriptionDays') }}<input v-model.number="model.days" data-testid="prize-days" type="number" min="1" max="36500" step="1" class="input"></label>
        </template>
        <div v-if="model.type === 'coupon'" class="space-y-2 text-sm sm:col-span-2">
          <label class="block" for="lottery-coupon-template">{{ t('lottery.admin.couponTemplate') }}</label>
          <select id="lottery-coupon-template" :value="model.coupon_template_id ?? ''" data-testid="prize-coupon" :disabled="couponsLoading" class="input" @change="changeCoupon">
            <option value="">{{ t('lottery.admin.chooseCoupon') }}</option>
            <option v-if="model.coupon_template_id && !coupons.some(coupon => coupon.id === model?.coupon_template_id)" :value="model.coupon_template_id" disabled>{{ model.coupon_name || `#${model.coupon_template_id}` }} · {{ t('lottery.admin.couponUnavailable') }}</option>
            <option v-for="coupon in coupons" :key="coupon.id" :value="coupon.id" :disabled="!couponAvailable(coupon)">{{ coupon.name }}{{ couponAvailable(coupon) ? '' : ` · ${t('lottery.admin.couponUnavailable')}` }}</option>
          </select>
          <p v-if="couponsLoading" data-testid="coupon-loading" class="text-xs text-[var(--text-soft)]">{{ t('lottery.common.loading') }}</p>
          <p v-else-if="couponError" role="alert" class="text-xs text-[var(--danger)]">{{ couponError }} <button type="button" class="underline" data-testid="coupon-retry" @click="loadCoupons">{{ t('lottery.common.retry') }}</button></p>
          <p v-else-if="!coupons.length" class="text-xs text-[var(--text-soft)]">{{ t('lottery.admin.noCouponTemplates') }}</p>
          <p class="text-xs leading-relaxed text-[var(--text-soft)]">{{ t('lottery.admin.couponHint') }}</p>
        </div>
        <template v-if="model.type === 'fragment'"><label class="space-y-2 text-sm">{{ t('lottery.admin.fragmentTypeName') }}<select v-model="model.fragment_id" data-testid="prize-fragment-kind" class="input" @change="changeFragment"><option value="">{{ t('lottery.admin.chooseFragmentType') }}</option><option v-if="model.fragment_id && !fragmentTypes.some(type => type.id === model?.fragment_id)" :value="model.fragment_id" disabled>{{ model.fragment_name || model.fragment_id }} · {{ t('lottery.admin.missingFragmentType') }}</option><option v-for="type in fragmentTypes" :key="type.id" :value="type.id" :disabled="!type.enabled">{{ type.name }}{{ type.enabled ? '' : ` · ${t('lottery.admin.prizeDisabled')}` }}</option></select></label><label class="space-y-2 text-sm">{{ t('lottery.admin.fragmentCount') }}<input v-model.number="model.fragment_count" data-testid="prize-fragments" type="number" min="1" max="1000000" step="1" class="input"></label></template>
        <label class="space-y-2 text-sm">{{ t('lottery.admin.probability') }}<input v-model.number="model.probability" data-testid="prize-probability" :disabled="model.display_only" type="number" min="0" max="100" step="0.01" class="input"></label>
        <label class="space-y-2 text-sm">{{ t('lottery.admin.displayProbability') }}<input :value="model.display_probability ?? ''" data-testid="prize-display-probability" type="number" min="0" max="100" step="0.01" class="input" @input="changeDisplayProbability"><span class="block text-xs leading-relaxed text-[var(--text-soft)]">{{ t('lottery.admin.displayProbabilityHint') }}</span></label>
        <div v-if="model.type !== 'none'" class="space-y-2 text-sm"><label class="block" for="lottery-prize-stock">{{ t('lottery.admin.stock') }}</label><input id="lottery-prize-stock" :value="model.stock ?? ''" data-testid="prize-stock" :disabled="model.stock === null" type="number" min="0" step="1" class="input" @input="changeStock"><label class="flex items-center gap-2"><input :checked="model.stock === null" data-testid="prize-unlimited" type="checkbox" @change="toggleStock">{{ t('lottery.common.unlimited') }}</label></div>
      </div>
      <div class="flex flex-wrap gap-5 text-sm"><label class="flex items-center gap-2"><input v-model="model.enabled" data-testid="prize-enabled" type="checkbox">{{ t('lottery.admin.prizeEnabled') }}</label><label v-if="model.type !== 'none'" class="flex items-center gap-2"><input v-model="model.display_only" data-testid="prize-display-only" type="checkbox" @change="toggleDisplayOnly">{{ t('lottery.admin.displayOnly') }}</label><label class="flex items-center gap-2"><input v-model="model.hide_from_pool" data-testid="prize-hide-from-pool" type="checkbox" @change="toggleHidden">{{ t('lottery.admin.hideFromPool') }}</label></div>
      <div v-if="model.type !== 'none'" class="space-y-1 text-sm">
        <label class="flex items-center gap-2">
          <input v-model="model.is_grand_prize" data-testid="prize-grand" type="checkbox" aria-describedby="lottery-grand-hint">
          {{ t('lottery.admin.grandPrize') }}
        </label>
        <p id="lottery-grand-hint" class="text-xs text-[var(--text-soft)]">{{ t('lottery.admin.grandPrizeHint') }}</p>
      </div>
      <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.displayOnlyHint') }}</p>
      <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.hideFromPoolHint') }}</p>
      <label v-if="model.type === 'custom'" class="block space-y-2 text-sm">{{ t('lottery.admin.description') }}<textarea v-model="model.description" data-testid="prize-description" rows="3" maxlength="500" class="input"></textarea><span class="block text-xs text-[var(--text-soft)]">{{ model.description.trim().length }} / 500</span></label>
      <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.stockHint') }}</p>
      <p v-if="error" role="alert" class="text-sm text-[var(--danger)]">{{ t(`lottery.admin.errors.${error}`) }}</p>
      <div class="flex justify-end gap-3"><button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('lottery.common.cancel') }}</button><button type="submit" data-testid="prize-confirm" class="btn btn-primary">{{ t('lottery.common.confirm') }}</button></div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { AdminGroup } from '@/types'
import type { FragmentType, Prize, PrizeType } from '@/features/lottery/types'
import { normalizePrize, prizeTypes, validatePrize } from './form'
import type { CouponTemplate } from '@/api/coupons'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ prize: Prize | null; groups: AdminGroup[]; fragmentTypes: FragmentType[] }>()
const emit = defineEmits<{ close: []; save: [Prize] }>()
const { t } = useI18n()
const model = ref<Prize | null>(null)
const error = ref('')
const coupons = ref<CouponTemplate[]>([]), couponsLoading = ref(false), couponsLoaded = ref(false), couponError = ref('')
watch(() => props.prize, prize => { model.value = prize ? { ...prize, hide_from_pool: prize.hide_from_pool ?? false, fragment_id: prize.type === 'fragment' ? prize.fragment_id || 'default' : '' } : null; error.value = '' }, { immediate: true })
watch(() => model.value?.type, type => { if (type === 'coupon' && !couponsLoaded.value) void loadCoupons() }, { immediate: true })
function couponAvailable(coupon: CouponTemplate) { return coupon.enabled && (coupon.max_issues === 0 || coupon.issued_count < coupon.max_issues) }
async function loadCoupons() {
  if (couponsLoading.value) return
  couponsLoading.value = true; couponError.value = ''
  try { const { adminCouponAPI } = await import('@/api/coupons'); coupons.value = (await adminCouponAPI.templates()).data; couponsLoaded.value = true }
  catch (cause) { couponError.value = extractApiErrorMessage(cause, t('lottery.admin.couponsFailed')) }
  finally { couponsLoading.value = false }
}
function changeCoupon(event: Event) {
  if (!model.value) return
  const coupon = coupons.value.find(item => item.id === Number((event.target as HTMLSelectElement).value))
  model.value.coupon_template_id = coupon?.id ?? null; model.value.coupon_name = coupon?.name ?? ''
}
function changeType(event: Event) {
  if (!model.value) return
  model.value = normalizePrize({ ...model.value, type: (event.target as HTMLSelectElement).value as PrizeType })
  if (model.value.type === 'balance') model.value.amount = 1
  if (model.value.type === 'subscription') model.value.days = 7
  if (model.value.type === 'fragment') { model.value.fragment_count = 1; model.value.fragment_id = props.fragmentTypes.find(type => type.enabled)?.id || ''; changeFragment() }
}
function changeGroup(event: Event) {
  if (!model.value) return
  const group = props.groups.find(item => item.id === Number((event.target as HTMLSelectElement).value))
  model.value.group_id = group?.id ?? null; model.value.group_name = group?.name ?? ''
}
function changeStock(event: Event) { if (model.value) model.value.stock = Number((event.target as HTMLInputElement).value) }
function changeDisplayProbability(event: Event) {
  if (!model.value) return
  const value = (event.target as HTMLInputElement).value
  model.value.display_probability = value === '' ? null : Number(value)
}
function toggleStock(event: Event) { if (model.value) model.value.stock = (event.target as HTMLInputElement).checked ? null : 0 }
function changeFragment() { if (model.value) model.value.fragment_name = props.fragmentTypes.find(type => type.id === model.value?.fragment_id)?.name || '' }
function toggleDisplayOnly() {
  if (model.value?.display_only) { model.value.hide_from_pool = false; model.value.probability = 0 }
}
function toggleHidden() { if (model.value?.hide_from_pool) model.value.display_only = false }
function submit() {
  if (!model.value) return
  const prize = normalizePrize(model.value)
  error.value = validatePrize(prize)
  if (prize.type === 'subscription' && !props.groups.some(group => group.id === prize.group_id)) error.value = 'subscriptionInvalid'
  if (prize.type === 'coupon' && prize.enabled && !prize.display_only && !coupons.value.some(coupon => coupon.id === prize.coupon_template_id && couponAvailable(coupon))) error.value = 'couponInvalid'
  if (prize.type === 'fragment' && prize.enabled && !prize.display_only && !props.fragmentTypes.some(type => type.id === prize.fragment_id && type.enabled)) error.value = 'fragmentReferenceInvalid'
  if (!error.value) emit('save', prize)
}
</script>
