import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { syncUpstreamModels, type SyncUpstreamModelsResult } from '@/api/admin/accounts'

export type WhitelistState = 'pending' | 'submitted' | 'saved' | 'unchanged' | 'failed' | 'stopped'
export interface WhitelistRow {
  id: number
  state: WhitelistState
  detail?: 'empty' | 'account_policy' | 'account_changed' | 'unverified_catalog' | 'unknown'
}

export type WhitelistSummary = Record<'saved' | 'unchanged' | 'failed' | 'stopped', number>
type Options = {
  scope: () => number | null
  dialogOpen: () => boolean
  selection: () => number[]
  onComplete: (summary: WhitelistSummary, changed: boolean) => void
}
type SyncReceipt = SyncUpstreamModelsResult & { applied?: boolean; changed?: boolean; skipped?: string }

function classify(result: SyncReceipt): Pick<WhitelistRow, 'state' | 'detail'> {
  if (result.applied === true && !result.skipped) return { state: result.changed === false ? 'unchanged' : 'saved' }
  if (result.applied === undefined && result.discovery_source === 'upstream' &&
    Array.isArray(result.models) && result.models.length > 0 &&
    result.models.every(model => typeof model === 'string' && model.trim().length > 0) && !result.skipped) {
    // 本地旧契约只有原子保存成功后才返回非空 upstream 目录。
    return { state: 'saved' }
  }
  const detail = result.skipped
  return { state: 'failed', detail: detail === 'empty' || detail === 'account_policy' ||
    detail === 'account_changed' || detail === 'unverified_catalog' ? detail : 'unknown' }
}

export function useBatchUpstreamWhitelist(options: Options) {
  const ids = ref<number[]>([]), batchRows = ref<WhitelistRow[]>([])
  const busy = ref(false), startedInDialog = ref(false)
  let session = 0, stopped = false

  function stop() {
    stopped = true
    for (const row of batchRows.value) if (row.state === 'pending') row.state = 'stopped'
  }

  function retire() {
    stop()
    session++
    busy.value = false
    batchRows.value = []
    ids.value = []
  }

  watch(options.scope, retire, { flush: 'sync' })
  onBeforeUnmount(retire)
  watch([options.scope, options.dialogOpen], ([user, open]) => {
    ids.value = user != null && open ? [...options.selection()] : []
    startedInDialog.value = false
  }, { immediate: true, flush: 'sync' })

  const valid = computed(() => ids.value.length > 0 && ids.value.every(id => Number.isSafeInteger(id) && id > 0) && new Set(ids.value).size === ids.value.length)
  const canStart = computed(() => valid.value && !startedInDialog.value && !busy.value)
  const rows = computed(() => {
    const selected = new Set(ids.value)
    return batchRows.value.length === ids.value.length && batchRows.value.every(row => selected.has(row.id)) ? batchRows.value : []
  })

  async function process(queue: WhitelistRow[], current: number, adminID: number) {
    for (const row of queue) {
      if (current !== session || options.scope() !== adminID || stopped) break
      row.state = 'submitted'
      try {
        const receipt = await syncUpstreamModels(row.id, { apply: true, whitelist_only: true })
        if (current === session && options.scope() === adminID) Object.assign(row, classify(receipt))
      } catch {
        if (current === session && options.scope() === adminID) Object.assign(row, { state: 'failed', detail: 'unknown' })
      }
    }
  }

  async function run(retry = false, frozenBatch = false) {
    const adminID = options.scope()
    if (adminID == null || busy.value) return
    if (frozenBatch ? !retry || !batchRows.value.length : !options.dialogOpen() || !valid.value || (retry ? !rows.value.length : !canStart.value)) return
    if (!retry) {
      startedInDialog.value = true
      batchRows.value = ids.value.map(id => ({ id, state: 'pending' }))
    }
    const queue = batchRows.value.filter(row => row.state === (retry ? 'failed' : 'pending'))
    if (!queue.length) return
    for (const row of queue) { row.state = 'pending'; row.detail = undefined }
    const current = session
    stopped = false
    busy.value = true
    try { await process(queue, current, adminID) }
    finally {
      if (current === session && options.scope() === adminID) {
        busy.value = false
        const summary: WhitelistSummary = { saved: 0, unchanged: 0, failed: 0, stopped: 0 }
        for (const row of batchRows.value) if (row.state !== 'pending' && row.state !== 'submitted') summary[row.state]++
        options.onComplete(summary, queue.some(row => row.state === 'saved'))
      }
    }
  }
  return { rows, batchRows, busy, canStart, stop, run, retryBatch: () => run(true, true) }
}
