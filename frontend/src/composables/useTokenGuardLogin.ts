import { onBeforeUnmount, ref } from 'vue'
import {
  cancelTokenGuardLoginJob, getTokenGuardLoginJob, startTokenGuardLogin,
  type TokenGuardLoginJob
} from '@/api/admin/accountTokenGuard'

type Translate = (key: string, values?: Record<string, string | number>) => string
export interface TokenGuardLoginResult {
  email: string
  status: TokenGuardLoginJob['status']
  message: string
}

function pause(signal: AbortSignal): Promise<void> {
  return new Promise(resolve => {
    const finish = () => { clearTimeout(timer); signal.removeEventListener('abort', finish); resolve() }
    const timer = setTimeout(finish, 1000)
    signal.addEventListener('abort', finish, { once: true })
    if (signal.aborted) finish()
  })
}

export function useTokenGuardLogin(t: Translate, refresh: () => void) {
  const busy = ref(false), canceling = ref(false), stopRequested = ref(false)
  const currentJob = ref<TokenGuardLoginJob | null>(null)
  const currentEmail = ref(''), error = ref(''), notice = ref('')
  const results = ref<TokenGuardLoginResult[]>([])
  const progress = ref({ total: 0, completed: 0, succeeded: 0, failed: 0 })
  let controller: AbortController | null = null
  let pollController: AbortController | null = null
  let alive = true
  const message = (cause: unknown) => (cause as { message?: string })?.message || t('tokenGuard.loginFailed')

  function validate(job: TokenGuardLoginJob, email: string, id?: string) {
    if (!job.id || (id && job.id !== id) || job.email.toLowerCase() !== email.toLowerCase()
      || !['running', 'succeeded', 'failed', 'canceled'].includes(job.status)) {
      throw Object.assign(new Error(t('tokenGuard.loginJobUnavailable')), { status: 404 })
    }
  }

  async function cancel() {
    if (!busy.value || canceling.value) return
    stopRequested.value = true
    const job = currentJob.value
    if (!job || job.status !== 'running') return
    canceling.value = true
    try {
      const canceled = await cancelTokenGuardLoginJob(job.id)
      validate(canceled, job.email, job.id)
      if (alive && currentJob.value?.id === job.id && currentJob.value.status === 'running') {
        currentJob.value = canceled
        if (canceled.status !== 'running') pollController?.abort()
      }
    } catch (cause) {
      if (alive) { error.value = message(cause); stopRequested.value = false }
    } finally {
      canceling.value = false
    }
  }

  async function follow(job: TokenGuardLoginJob, signal: AbortSignal) {
    const poll = new AbortController()
    pollController = poll
    const abort = () => poll.abort()
    signal.addEventListener('abort', abort, { once: true })
    let failures = 0
    try {
      while (alive && !signal.aborted && currentJob.value?.status === 'running') {
        await pause(poll.signal)
        if (!alive || signal.aborted || currentJob.value?.status !== 'running') break
        try {
          const polled = await getTokenGuardLoginJob(job.id, poll.signal)
          if (!alive || signal.aborted) return
          validate(polled, job.email, job.id)
          if (currentJob.value?.status === 'running') currentJob.value = polled
          failures = 0
        } catch (cause) {
          if (signal.aborted || currentJob.value?.status !== 'running') return
          const http = cause as { status?: number; response?: { status?: number } }
          if ((http.response?.status ?? http.status) === 404) throw new Error(t('tokenGuard.loginJobUnavailable'))
          if (++failures >= 3) throw new Error(t('tokenGuard.loginPollingFailed'))
        }
      }
    } finally {
      signal.removeEventListener('abort', abort)
      if (pollController === poll) pollController = null
    }
  }

  function record(job: TokenGuardLoginJob) {
    if (job.status === 'failed') throw new Error(job.error || t('tokenGuard.loginFailed'))
    if (job.status === 'canceled') {
      stopRequested.value = true
      return t('tokenGuard.loginCanceled')
    }
    progress.value.succeeded++
    return t(job.created ? 'tokenGuard.loginCreated' : 'tokenGuard.loginUpdated', { account: job.account_id ?? '-' })
  }

  async function login(emails: string[]) {
    if (busy.value || !emails.length || !alive) return
    busy.value = true; stopRequested.value = false; error.value = ''; notice.value = ''
    results.value = []
    progress.value = { total: emails.length, completed: 0, succeeded: 0, failed: 0 }
    const active = new AbortController()
    controller = active
    try {
      for (const email of emails) {
        if (!alive || active.signal.aborted || stopRequested.value) break
        currentEmail.value = email; currentJob.value = null
        try {
          const started = await startTokenGuardLogin(email)
          if (!alive || active.signal.aborted) return
          validate(started, email)
          currentJob.value = started
          if (stopRequested.value) await cancel()
          await follow(started, active.signal)
          if (!alive || active.signal.aborted) return
          const job = currentJob.value!
          results.value.push({ email, status: job.status, message: record(job) })
        } catch (cause) {
          if (!alive || active.signal.aborted) return
          const detail = message(cause)
          progress.value.failed++
          results.value.push({ email, status: 'failed', message: detail })
          if (emails.length === 1) error.value = detail
        }
        progress.value.completed++
      }
      if (alive) notice.value = stopRequested.value ? t('tokenGuard.loginCanceled')
        : emails.length === 1 ? error.value ? '' : results.value[0]?.message ?? ''
          : t('tokenGuard.loginBatchDone', { ...progress.value })
    } finally {
      if (controller === active) {
        controller = null; busy.value = false; currentEmail.value = ''
        if (alive && progress.value.succeeded) refresh()
      }
    }
  }

  onBeforeUnmount(() => { alive = false; controller?.abort() })
  return { busy, canceling, stopRequested, currentJob, currentEmail, error, notice, results, progress, login, cancel }
}
