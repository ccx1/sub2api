<template>
  <section class="rounded-lg border border-gray-200 p-4 dark:border-dark-600" data-testid="group-usage-policy">
    <h4 class="text-sm font-medium text-gray-900 dark:text-gray-100">{{ t('admin.groups.usagePolicy.title') }}</h4>
    <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.groups.usagePolicy.rule') }}</p>
    <p v-if="loading" class="mt-3 text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
    <div v-if="loadFailed" class="mt-3">
      <p class="text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.loadFailed') }}</p>
      <button type="button" class="btn btn-secondary mt-2" data-testid="usage-policy-retry" @click="load">{{ t('common.retry') }}</button>
    </div>
    <fieldset :disabled="!ready || saving" class="mt-4 space-y-3">
      <div class="flex items-center justify-between gap-4">
        <label :for="`${fieldId}-enabled`" class="text-sm text-gray-700 dark:text-gray-300">{{ t('admin.groups.usagePolicy.enable') }}</label>
        <Toggle :id="`${fieldId}-enabled`" v-model="enabled" :disabled="!ready || saving" :aria-label="t('admin.groups.usagePolicy.enable')" data-testid="usage-policy-enabled" />
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label :for="`${fieldId}-window`" class="input-label">{{ t('admin.groups.usagePolicy.windowDays') }}</label>
          <input :id="`${fieldId}-window`" v-model="windowDays" class="input" type="text" inputmode="numeric" :aria-invalid="!validWindow" data-testid="usage-policy-window" @keydown.enter.prevent="save" />
        </div>
        <div>
          <label :for="`${fieldId}-threshold`" class="input-label">{{ t('admin.groups.usagePolicy.thresholdM') }}</label>
          <input :id="`${fieldId}-threshold`" v-model="thresholdM" class="input" type="text" inputmode="decimal" :aria-invalid="!validThreshold" data-testid="usage-policy-threshold" @keydown.enter.prevent="save" />
        </div>
        <div>
          <label :for="`${fieldId}-rate`" class="input-label">{{ t('admin.groups.usagePolicy.qualifiedRate') }}</label>
          <input :id="`${fieldId}-rate`" v-model="qualifiedRate" class="input" type="text" inputmode="decimal" :aria-invalid="!validRate" data-testid="usage-policy-rate" @keydown.enter.prevent="save" />
          <p class="input-hint">{{ t('admin.groups.usagePolicy.rateHint', { rate: baseRate }) }}</p>
        </div>
        <div>
          <label :for="`${fieldId}-idle`" class="input-label">{{ t('admin.groups.usagePolicy.idleDays') }}</label>
          <input :id="`${fieldId}-idle`" v-model="idleDays" class="input" type="text" inputmode="numeric" :aria-invalid="!validIdle" data-testid="usage-policy-idle" @keydown.enter.prevent="save" />
          <p class="input-hint">{{ t('admin.groups.usagePolicy.idleHint') }}</p>
        </div>
        <div>
          <label :for="`${fieldId}-assessment`" class="input-label">{{ t('admin.groups.usagePolicy.assessmentDays') }}</label>
          <input :id="`${fieldId}-assessment`" v-model="assessmentDays" class="input" type="text" inputmode="numeric" :aria-invalid="!validAssessment" data-testid="usage-policy-assessment" @keydown.enter.prevent="save" />
          <p class="input-hint">{{ t('admin.groups.usagePolicy.assessmentHint') }}</p>
        </div>
      </div>
    </fieldset>
    <p v-if="ready && !valid" class="mt-2 text-xs text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.invalid') }}</p>
    <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.groups.usagePolicy.scopeHint') }}</p>
    <p class="mt-2 text-xs text-amber-700 dark:text-amber-300">{{ t('admin.groups.usagePolicy.accessHint') }}</p>
    <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.groups.usagePolicy.saveHint') }}</p>
    <p v-if="saveFailed" class="mt-2 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.saveFailed') }}</p>
    <button type="button" class="btn btn-secondary mt-3" :disabled="!ready || saving || restoring || overrideSaving || !valid" data-testid="usage-policy-save" @click="save">{{ saving ? t('common.saving') : t('admin.groups.usagePolicy.save') }}</button>

    <div class="mt-4 border-t border-gray-200 pt-4 dark:border-dark-600">
      <label :for="`${fieldId}-user`" class="input-label">{{ t('admin.groups.usagePolicy.userId') }}</label>
      <div class="flex flex-wrap gap-2">
        <input :id="`${fieldId}-user`" v-model="userId" class="input min-w-0 flex-1" type="text" inputmode="numeric" data-testid="usage-policy-user" @keydown.enter.prevent="queryUser" />
        <button type="button" class="btn btn-secondary" :disabled="!ready || saving || querying || restoring || overrideSaving || !validUser" data-testid="usage-policy-query" @click="queryUser">{{ querying ? t('common.loading') : t('admin.groups.usagePolicy.query') }}</button>
      </div>
      <p v-if="queryFailed" class="mt-2 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.queryFailed') }}</p>
      <dl v-if="userStatus" class="mt-3 grid grid-cols-1 gap-2 break-words text-sm sm:grid-cols-2" data-testid="usage-policy-user-status">
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.usage') }}</dt><dd>{{ userStatus.tokens / 1000000 }} M</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.effectiveRate') }}</dt><dd>{{ userStatus.rate_multiplier }}×</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.qualification') }}</dt><dd>{{ userStatus.qualified ? t('admin.groups.usagePolicy.qualified') : t('admin.groups.usagePolicy.unqualified') }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.access') }}</dt><dd>{{ userStatus.hidden ? t('admin.groups.usagePolicy.hidden') : t('admin.groups.usagePolicy.visible') }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.lastUsed') }}</dt><dd>{{ userStatus.last_used_at || t('admin.groups.usagePolicy.neverUsed') }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.graceStarted') }}</dt><dd>{{ userStatus.grace_started_at }}</dd></div>
        <div v-if="userStatus.restored_at"><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.restoredAt') }}</dt><dd>{{ userStatus.restored_at }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.effectiveAssessment') }}</dt><dd>{{ userStatus.assessment_days === 0 ? t('admin.groups.usagePolicy.assessmentDisabled') : t('admin.groups.usagePolicy.days', { days: userStatus.assessment_days }) }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.assessmentDeadline') }}</dt><dd>{{ userStatus.assessment_deadline || t('admin.groups.usagePolicy.assessmentDisabled') }}</dd></div>
        <div><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.assessmentState') }}</dt><dd>{{ assessmentState }}</dd></div>
        <div v-if="userStatus.hidden_reason"><dt class="text-gray-500">{{ t('admin.groups.usagePolicy.hiddenReason') }}</dt><dd>{{ userStatus.hidden_reason === 'assessment_failed' ? t('admin.groups.usagePolicy.assessmentFailed') : t('admin.groups.usagePolicy.inactive') }}</dd></div>
      </dl>
      <fieldset v-if="userStatus" :disabled="!ready || saving || restoring || querying || overrideSaving" class="mt-3 space-y-2">
        <label :for="`${fieldId}-override`" class="input-label">{{ t('admin.groups.usagePolicy.assessmentOverride') }}</label>
        <input :id="`${fieldId}-override`" v-model="overrideDays" class="input" type="text" inputmode="numeric" :aria-invalid="!validOverride" data-testid="usage-policy-assessment-override" @keydown.enter.prevent="saveOverride" />
        <p class="input-hint">{{ t('admin.groups.usagePolicy.overrideHint') }}</p>
        <p v-if="!validOverride" class="text-xs text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.overrideInvalid') }}</p>
        <p v-if="overrideFailed" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.overrideFailed') }}</p>
        <button type="button" class="btn btn-secondary" :disabled="!ready || saving || restoring || querying || overrideSaving || !validOverride" data-testid="usage-policy-override-save" @click="saveOverride">{{ overrideSaving ? t('common.saving') : t('admin.groups.usagePolicy.saveOverride') }}</button>
      </fieldset>
      <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.groups.usagePolicy.restoreHint') }}</p>
      <p v-if="restoreFailed" class="mt-2 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.groups.usagePolicy.restoreFailed') }}</p>
      <button v-if="userStatus" type="button" class="btn btn-secondary mt-2" :disabled="!ready || restoring || querying || saving || overrideSaving" data-testid="usage-policy-restore" @click="restoreUser">{{ restoring ? t('common.saving') : t('admin.groups.usagePolicy.restore') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { groupsAPI, type GroupUsagePolicy, type GroupUsagePolicyUser } from '@/api/admin/groups'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'

const props = withDefaults(defineProps<{ groupId: number; baseRate: number; active?: boolean }>(), { active: true })
const { t } = useI18n()
const appStore = useAppStore()
const loading = ref(false), loaded = ref(false), saving = ref(false)
const loadFailed = ref(false), saveFailed = ref(false)
const enabled = ref(false), windowDays = ref('30'), thresholdM = ref('100'), qualifiedRate = ref('0.5'), idleDays = ref('30')
const assessmentDays = ref('30'), overrideDays = ref(''), overrideSaving = ref(false), overrideFailed = ref(false)
const userId = ref(''), userStatus = ref<GroupUsagePolicyUser | null>(null)
const querying = ref(false), restoring = ref(false), queryFailed = ref(false), restoreFailed = ref(false)
const fieldId = computed(() => `group-${props.groupId}-usage-policy`)
const ready = computed(() => props.active && loaded.value && !loading.value)
const isIntegerInRange = (value: string, min: number, max: number) => /^\d+$/.test(value) && Number(value) >= min && Number(value) <= max
const isDecimalInRange = (value: string, min: number, max: number) => value.trim() !== '' && Number.isFinite(Number(value)) && Number(value) >= min && Number(value) <= max
const validWindow = computed(() => isIntegerInRange(windowDays.value, 1, 365))
const validThreshold = computed(() => isDecimalInRange(thresholdM.value, Number.MIN_VALUE, 1000000))
const validRate = computed(() => isDecimalInRange(qualifiedRate.value, 0, props.baseRate))
const validIdle = computed(() => isIntegerInRange(idleDays.value, 0, 3650))
const validAssessment = computed(() => isIntegerInRange(assessmentDays.value, 0, 3650))
const validOverride = computed(() => overrideDays.value.trim() === '' || isIntegerInRange(overrideDays.value, 0, 3650))
const valid = computed(() => validWindow.value && validThreshold.value && validRate.value && validIdle.value && validAssessment.value)
const validUser = computed(() => /^\d+$/.test(userId.value) && Number.isSafeInteger(Number(userId.value)) && Number(userId.value) > 0)
const assessmentState = computed(() => {
  if (!userStatus.value || userStatus.value.assessment_days === 0) return t('admin.groups.usagePolicy.assessmentDisabled')
  if (userStatus.value.in_assessment) return t('admin.groups.usagePolicy.inAssessment')
  if (userStatus.value.assessment_passed === true) return t('admin.groups.usagePolicy.assessmentPassed')
  if (userStatus.value.assessment_passed === false) return t('admin.groups.usagePolicy.assessmentFailed')
  return t('admin.groups.usagePolicy.assessmentPending')
})
let generation = 0, userGeneration = 0

function applyConfig(config: GroupUsagePolicy): void {
  enabled.value = config.enabled
  windowDays.value = String(config.window_days)
  thresholdM.value = String(config.threshold_m)
  qualifiedRate.value = String(config.qualified_rate)
  idleDays.value = String(config.idle_days)
  assessmentDays.value = String(config.assessment_days)
}

function applyUserStatus(status: GroupUsagePolicyUser): void {
  userStatus.value = status
  overrideDays.value = status.assessment_override_days == null ? '' : String(status.assessment_override_days)
}

function clearUser(): void {
  userGeneration++
  userStatus.value = null
  querying.value = restoring.value = queryFailed.value = restoreFailed.value = false
  overrideSaving.value = overrideFailed.value = false
  overrideDays.value = ''
}

async function load(): Promise<void> {
  const current = ++generation
  loaded.value = loading.value = saving.value = loadFailed.value = saveFailed.value = false
  clearUser()
  applyConfig({ enabled: false, window_days: 30, threshold_m: 100, qualified_rate: Math.min(0.5, props.baseRate), idle_days: 30, assessment_days: 30 })
  if (!props.active || props.groupId <= 0) return
  loading.value = true
  try {
    const config = await groupsAPI.getUsagePolicy(props.groupId)
    if (generation !== current) return
    applyConfig(config)
    loaded.value = true
  } catch {
    if (generation === current) loadFailed.value = true
  } finally {
    if (generation === current) loading.value = false
  }
}

async function save(): Promise<void> {
  if (!ready.value || saving.value || restoring.value || overrideSaving.value || !valid.value) return
  const current = generation
  saving.value = true
  saveFailed.value = false
  clearUser()
  try {
    const config = await groupsAPI.saveUsagePolicy(props.groupId, {
      enabled: enabled.value, window_days: Number(windowDays.value), threshold_m: Number(thresholdM.value),
      qualified_rate: Number(qualifiedRate.value), idle_days: Number(idleDays.value),
      assessment_days: Number(assessmentDays.value),
    })
    if (generation !== current) return
    applyConfig(config)
    appStore.showSuccess(t('admin.groups.usagePolicy.saved'))
  } catch {
    if (generation === current) saveFailed.value = true
  } finally {
    if (generation === current) saving.value = false
  }
}

async function queryUser(): Promise<void> {
  if (!ready.value || saving.value || querying.value || restoring.value || overrideSaving.value || !validUser.value) return
  const current = ++userGeneration, groupGeneration = generation
  userStatus.value = null
  queryFailed.value = restoreFailed.value = false
  querying.value = true
  try {
    const status = await groupsAPI.getUsagePolicyUser(props.groupId, Number(userId.value))
    if (current === userGeneration && groupGeneration === generation) applyUserStatus(status)
  } catch {
    if (current === userGeneration && groupGeneration === generation) queryFailed.value = true
  } finally {
    if (current === userGeneration && groupGeneration === generation) querying.value = false
  }
}

async function restoreUser(): Promise<void> {
  if (!ready.value || saving.value || restoring.value || querying.value || overrideSaving.value || !validUser.value || !userStatus.value) return
  const current = ++userGeneration, groupGeneration = generation, groupId = props.groupId, targetId = Number(userId.value)
  restoring.value = true
  restoreFailed.value = false
  try {
    await groupsAPI.restoreUsagePolicyUser(groupId, targetId)
    if (current !== userGeneration || groupGeneration !== generation) return
    userStatus.value = null
    appStore.showSuccess(t('admin.groups.usagePolicy.restored'))
    try {
      const status = await groupsAPI.getUsagePolicyUser(groupId, targetId)
      if (current === userGeneration && groupGeneration === generation) applyUserStatus(status)
    } catch {
      if (current === userGeneration && groupGeneration === generation) queryFailed.value = true
    }
  } catch {
    if (current === userGeneration && groupGeneration === generation) restoreFailed.value = true
  } finally {
    if (current === userGeneration && groupGeneration === generation) restoring.value = false
  }
}

async function saveOverride(): Promise<void> {
  if (!ready.value || saving.value || restoring.value || querying.value || overrideSaving.value || !validUser.value || !userStatus.value || !validOverride.value) return
  const current = ++userGeneration, groupGeneration = generation
  overrideSaving.value = true
  overrideFailed.value = false
  try {
    const days = overrideDays.value.trim() === '' ? null : Number(overrideDays.value)
    const status = await groupsAPI.setUsagePolicyUserAssessment(props.groupId, Number(userId.value), days)
    if (current !== userGeneration || groupGeneration !== generation) return
    applyUserStatus(status)
    appStore.showSuccess(t('admin.groups.usagePolicy.overrideSaved'))
  } catch {
    if (current === userGeneration && groupGeneration === generation) overrideFailed.value = true
  } finally {
    if (current === userGeneration && groupGeneration === generation) overrideSaving.value = false
  }
}

watch(userId, clearUser)
watch(() => [props.groupId, props.active], load, { immediate: true })
onBeforeUnmount(() => { generation++; userGeneration++ })
</script>
