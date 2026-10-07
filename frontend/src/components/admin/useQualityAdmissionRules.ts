import { computed, onBeforeUnmount, ref } from 'vue'
import { deleteQualityAdmissionRule, getQualityAdmissionRule, listQualityAdmissionRules, saveQualityAdmissionRule, type QualityAdmissionPolicy, type QualityAdmissionSnapshot } from '@/api/admin/qualityAdmission'
import { extractApiErrorMessage } from '@/utils/apiError'

type Translate = (key: string) => string
type PendingAction = { kind: 'select'; id: number } | { kind: 'new' }
const clone = (policy: QualityAdmissionPolicy): QualityAdmissionPolicy => ({
  ...policy,
  // Older saved rules predate continuous checks. Normalize missing fields in
  // the draft so switching rules and submitting a legacy rule stays safe.
  continuous_check_enabled: policy.continuous_check_enabled ?? false,
  continuous_check_interval_seconds: policy.continuous_check_interval_seconds ?? 3600,
  continuous_max_attempts: policy.continuous_max_attempts ?? 0,
  match_group_ids: [...(policy.match_group_ids || [])],
  judge: policy.judge ? { ...policy.judge } : null
})

export function useQualityAdmissionRules(t: Translate) {
  const rules = ref<QualityAdmissionPolicy[]>([]), defaults = ref<QualityAdmissionPolicy | null>(null)
  const selectedId = ref<number | null>(null), form = ref<QualityAdmissionPolicy | null>(null)
  const snapshot = ref<QualityAdmissionSnapshot | null>(null), baseline = ref('')
  const listLoading = ref(false), detailLoading = ref(false), saving = ref(false), deleting = ref(false)
  const listError = ref(''), loadError = ref(''), saveError = ref(''), deleteError = ref('')
  const conflict = ref(false), missing = ref(false), saved = ref(false), deletePrompt = ref(false)
  const pendingAction = ref<PendingAction | null>(null)
  const loading = computed(() => listLoading.value || detailLoading.value)
  const busy = computed(() => saving.value || deleting.value)
  const dirty = computed(() => !!form.value && JSON.stringify(form.value) !== baseline.value)
  const persisted = computed(() => snapshot.value?.policy || rules.value.find(rule => rule.id === selectedId.value) || null)
  let alive = true, detailRequest = 0, listRequest = 0

  function setDraft(policy: QualityAdmissionPolicy) {
    form.value = clone(policy)
    baseline.value = JSON.stringify(form.value)
    saved.value = false
    conflict.value = missing.value = false
    saveError.value = ''
  }
  function updateRule(policy: QualityAdmissionPolicy) {
    const index = rules.value.findIndex(rule => rule.id === policy.id)
    if (index < 0) rules.value.push(clone(policy))
    else rules.value[index] = clone(policy)
  }
  async function loadSnapshot(page = snapshot.value?.page || 1, replaceDraft = false) {
    const id = selectedId.value
    if (!id) return
    const request = ++detailRequest
    detailLoading.value = true
    loadError.value = ''
    try {
      const next = await getQualityAdmissionRule(id, page, 20)
      if (!alive || request !== detailRequest || selectedId.value !== id) return
      snapshot.value = next
      updateRule(next.policy)
      if (!form.value || replaceDraft) setDraft(next.policy)
      else if (next.policy.revision !== form.value.revision) conflict.value = true
    } catch (error) {
      if (alive && request === detailRequest) loadError.value = extractApiErrorMessage(error, t('qualityAdmission.loadFailed'))
    } finally { if (alive && request === detailRequest) detailLoading.value = false }
  }
  async function loadRules() {
    const request = ++listRequest
    listLoading.value = true
    listError.value = ''
    try {
      const result = await listQualityAdmissionRules()
      if (!alive || request !== listRequest) return
      rules.value = result.items
      defaults.value = result.defaults
      if (selectedId.value === null && result.items.length) await selectNow({ kind: 'select', id: result.items[0].id })
      else if (selectedId.value) {
        missing.value = !result.items.some(rule => rule.id === selectedId.value)
        if (!missing.value) await loadSnapshot()
      }
    } catch (error) {
      if (alive && request === listRequest) listError.value = extractApiErrorMessage(error, t('qualityAdmission.loadFailed'))
    } finally { if (alive && request === listRequest) listLoading.value = false }
  }
  async function selectNow(action: PendingAction) {
    detailRequest++
    detailLoading.value = false
    snapshot.value = null
    form.value = null
    loadError.value = saveError.value = deleteError.value = ''
    conflict.value = missing.value = saved.value = false
    if (action.kind === 'new') {
      if (!defaults.value) return
      selectedId.value = 0
      setDraft({ ...clone(defaults.value), id: 0, revision: 0, generation: 0, name: '', enabled: false, activated_at: null })
    } else {
      selectedId.value = action.id
      await loadSnapshot(1, true)
    }
  }
  function requestSelection(action: PendingAction) {
    if (busy.value || (action.kind === 'select' && action.id === selectedId.value)) return
    if (dirty.value) pendingAction.value = action
    else void selectNow(action)
  }
  async function discardAndSwitch() {
    const action = pendingAction.value
    pendingAction.value = null
    if (action) await selectNow(action)
  }
  async function save(validationError = '') {
    if (busy.value || loading.value || missing.value || conflict.value || !form.value || validationError) return
    saving.value = true
    saved.value = false
    saveError.value = ''
    try {
      const policy = await saveQualityAdmissionRule(clone(form.value))
      if (!alive) return
      selectedId.value = policy.id
      setDraft(policy)
      updateRule(policy)
      if (snapshot.value) snapshot.value.policy = clone(policy)
      saved.value = true
      await loadSnapshot()
    } catch (error) {
      if (!alive) return
      const failure = error as { code?: string; reason?: string; status?: number }
      conflict.value = /REVISION|STALE/.test(`${failure.code || ''} ${failure.reason || ''}`)
      saveError.value = extractApiErrorMessage(error, t('qualityAdmission.saveFailed'))
    } finally { if (alive) saving.value = false }
  }
  async function remove() {
    const policy = persisted.value
    if (!policy || policy.enabled || busy.value || loading.value || dirty.value || conflict.value || missing.value) return
    deleting.value = true
    deleteError.value = ''
    try {
      await deleteQualityAdmissionRule(policy.id, policy.revision)
      if (!alive) return
      rules.value = rules.value.filter(rule => rule.id !== policy.id)
      deletePrompt.value = false
      form.value = snapshot.value = null
      selectedId.value = null
      if (rules.value.length) await selectNow({ kind: 'select', id: rules.value[0].id })
    } catch (error) { if (alive) deleteError.value = extractApiErrorMessage(error, t('qualityAdmission.deleteFailed')) }
    finally { if (alive) deleting.value = false }
  }
  onBeforeUnmount(() => { alive = false; detailRequest++; listRequest++ })
  return { rules, defaults, selectedId, form, snapshot, listLoading, detailLoading, saving, deleting, loading, busy, dirty, persisted, listError, loadError, saveError, deleteError, conflict, missing, saved, deletePrompt, pendingAction, loadRules, loadSnapshot, requestSelection, discardAndSwitch, save, remove }
}
