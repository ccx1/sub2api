<template>
  <AppLayout>
    <div class="token-guard">
      <SmartOpsNav />
      <header class="ops-heading">
        <div>
          <p class="eyebrow">{{ t('accountOps.smartTitle') }}</p>
          <h2>{{ t('tokenGuard.title') }}</h2>
          <p class="subtitle">{{ t('tokenGuard.description') }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button class="btn btn-secondary inline-flex items-center gap-2" :disabled="loading" @click="load()">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />{{ t('tokenGuard.refresh') }}
          </button>
          <button class="btn btn-primary inline-flex items-center gap-2" :disabled="running || loading" @click="run">
            <Icon name="play" size="sm" />{{ t(running ? 'tokenGuard.running' : 'tokenGuard.runNow') }}
          </button>
          <button v-if="running && currentJob" class="btn btn-secondary" :disabled="canceling || currentJob.cancel_requested" data-testid="cancel-guard-run" @click="cancelRun">
            {{ t(canceling || currentJob.cancel_requested ? 'tokenGuard.runCanceling' : 'common.cancel') }}
          </button>
        </div>
      </header>

      <p v-if="error" role="alert" class="error-banner">{{ error }}</p>
      <p v-if="notice" role="status" class="success-banner">{{ notice }}</p>

      <section class="summary-grid">
        <article class="summary-card"><span>{{ t('tokenGuard.statsProbed') }}</span><strong>{{ displayStats?.probed ?? 0 }}</strong><small data-testid="guard-progress">{{ running && currentJob ? currentJob.completed + '/' + currentJob.total : t('tokenGuard.interval') + ' ' + (draft?.interval_seconds ?? 0) + 's' }}</small></article>
        <article class="summary-card"><span>{{ t('tokenGuard.statsBad') }}</span><strong>{{ badCount }}</strong><small>{{ t('tokenGuard.failStreak') }} ≥ {{ draft?.fail_streak_threshold ?? 1 }}</small></article>
        <article class="summary-card"><span>{{ t('tokenGuard.statsRepaired') }}</span><strong>{{ displayStats?.repaired ?? 0 }}</strong><small>{{ t('tokenGuard.stateFixed') }} {{ displayStats?.state_fixed ?? 0 }}</small></article>
        <article class="summary-card"><span>{{ t('tokenGuard.lastRun') }}</span><strong class="text-base">{{ remote?.runtime.last_run ? date(remote.runtime.last_run) : t('tokenGuard.never') }}</strong><small>{{ remote?.runtime.last_message || '-' }}</small></article>
      </section>

      <div class="ops-columns">
        <section class="settings-card">
          <div class="section-title"><span class="icon-tile"><Icon name="shield" size="md" /></span><div><h3>{{ t('tokenGuard.title') }}</h3><p>{{ t('tokenGuard.enabledHint') }}</p></div></div>
          <form v-if="draft" class="settings-form" @submit.prevent="save">
            <fieldset :disabled="saving">
              <label class="enable-row"><span><strong>{{ t('tokenGuard.enabled') }}</strong><small>{{ t('tokenGuard.enabledHint') }}</small></span><input v-model="draft.enabled" type="checkbox" role="switch" :aria-label="t('tokenGuard.enabled')" /></label>

              <label class="field-label">{{ t('tokenGuard.activationMode') }}</label>
              <div class="mode-switch">
                <button type="button" class="mode-pill" :class="{ active: draft.activation_mode === 'builtin' }" @click="draft.activation_mode = 'builtin'">
                  <strong>{{ t('tokenGuard.modeBuiltin') }}</strong><small>{{ t('tokenGuard.modeBuiltinHint') }}</small>
                </button>
                <button type="button" class="mode-pill" :class="{ active: draft.activation_mode === 'external' }" @click="draft.activation_mode = 'external'">
                  <strong>{{ t('tokenGuard.modeExternal') }}</strong><small>{{ t('tokenGuard.modeExternalHint') }}</small>
                </button>
              </div>

              <label class="field-label">{{ t('tokenGuard.groupIds') }}</label>
              <Select
                v-model="selectedGroupIds"
                multiple
                searchable
                :options="groupOptions"
                :placeholder="t('tokenGuard.allGroups')"
                :aria-label="t('tokenGuard.groupIds')"
                :disabled="groupsLoading"
              />
              <p v-if="groupsLoadError" class="field-hint text-amber-600 dark:text-amber-400">{{ t('tokenGuard.groupsLoadError') }}</p>
              <p class="field-hint">{{ t('tokenGuard.groupIdsHint') }}</p>

              <div class="grid-2">
                <label class="field-label">{{ t('tokenGuard.interval') }}<input v-model.number="draft.interval_seconds" type="number" min="30" max="86400" class="input w-full" /></label>
                <label class="field-label">{{ t('tokenGuard.probeConcurrency') }}<input v-model.number="draft.probe_concurrency" type="number" min="1" max="16" class="input w-full" /></label>
                <label class="field-label">{{ t('tokenGuard.probeTimeout') }}<input v-model.number="draft.probe_timeout_seconds" type="number" min="5" max="900" class="input w-full" /></label>
                <label class="field-label">{{ t('tokenGuard.maxProbePerCycle') }}<input v-model.number="draft.max_probe_per_cycle" type="number" min="1" max="100" class="input w-full" /></label>
                <label class="field-label">{{ t('tokenGuard.failStreak') }}<input v-model.number="draft.fail_streak_threshold" type="number" min="1" max="10" class="input w-full" /></label>
              </div>

              <template v-if="draft.activation_mode === 'external'">
                <label class="field-label">{{ t('tokenGuard.probeEndpoint') }}<input v-model.trim="draft.probe_endpoint" class="input w-full" /></label>
                <label class="field-label">{{ t('tokenGuard.probeModel') }}<input v-model.trim="draft.probe_model" class="input w-full" placeholder="gpt-6-astra" /></label>
                <p class="field-hint">{{ t('tokenGuard.probeModelHint') }}</p>
                <label class="field-label">{{ t('tokenGuard.probeHeaders') }}</label>
                <textarea v-model="probeHeadersText" rows="3" class="input w-full" placeholder="Header-Name: value"></textarea>
                <p class="field-hint">{{ t('tokenGuard.headersHint') }}</p>
              </template>
              <p v-else class="field-hint builtin-note">{{ t('tokenGuard.builtinProbeNote') }}</p>

              <label class="kind-option"><input v-model="draft.auto_relogin" type="checkbox" /><span><strong>{{ t('tokenGuard.autoRelogin') }}</strong><small>{{ draft.activation_mode === 'builtin' ? t('tokenGuard.modeBuiltinHint') : t('tokenGuard.reloginEndpoint') }}</small></span></label>
              <template v-if="draft.activation_mode === 'external'">
                <input v-model.trim="draft.relogin_endpoint" class="input w-full" />
                <label class="field-label">{{ t('tokenGuard.reloginHeaders') }}</label>
                <textarea v-model="reloginHeadersText" rows="3" class="input w-full" placeholder="Header-Name: value"></textarea>
                <p class="field-hint">{{ t('tokenGuard.headersHint') }}</p>
              </template>
              <div class="kind-option" data-testid="guard-scheduling-policy"><span><strong>{{ t('tokenGuard.schedulingPolicy') }}</strong><small>{{ t('tokenGuard.schedulingPolicyHint') }}</small><small>{{ t('tokenGuard.scopeNote') }}</small></span></div>

              <label class="field-label">{{ t('tokenGuard.reloginAccounts') }}</label>
              <button type="button" class="creds-open" @click="openCredsModal">
                <span class="creds-open-left"><Icon name="key" size="sm" /><span>{{ t('tokenGuard.manageCredentials') }}</span></span>
                <span class="creds-count">{{ t('tokenGuard.credentialsCount', { total: credentials.length, active: activeCredentialCount }) }}</span>
              </button>
              <p class="field-hint">{{ t('tokenGuard.reloginAccountsHint') }}</p>

              <div class="grid-2">
                <label class="field-label">{{ t('tokenGuard.barkKey') }}<input v-model.trim="draft.bark_key" class="input w-full" placeholder="留空则不推送" /></label>
                <div>
                  <label class="kind-option"><input v-model="draft.notify_on_fix" type="checkbox" /><span><strong>{{ t('tokenGuard.notifyOnFix') }}</strong><small>Bark</small></span></label>
                  <label class="kind-option"><input v-model="draft.notify_on_fail" type="checkbox" /><span><strong>{{ t('tokenGuard.notifyOnFail') }}</strong><small>Bark</small></span></label>
                </div>
              </div>

              <div class="settings-actions"><span>{{ dirty ? t('tokenGuard.unsaved') : t('tokenGuard.saved') }}</span><button class="btn btn-primary" :disabled="saving || credentialLoginBusy || !dirty">{{ t(saving ? 'qualityOps.saving' : 'tokenGuard.save') }}</button></div>
            </fieldset>
          </form>
        </section>

        <div class="stack">
          <section class="events-card">
            <header class="events-heading"><div><h3>{{ t('tokenGuard.accounts') }}<span>{{ accounts.length }}</span></h3><p>{{ remote?.runtime.last_message || t('tokenGuard.description') }}</p></div></header>
            <div class="events-scroll">
              <table>
                <thead><tr><th>{{ t('tokenGuard.account') }}</th><th>{{ t('tokenGuard.dbStatus') }}</th><th>{{ t('tokenGuard.schedulable') }}</th><th>{{ t('tokenGuard.probe') }}</th><th>{{ t('tokenGuard.latency') }}</th><th>{{ t('tokenGuard.lastFix') }}</th><th>{{ t('tokenGuard.actions') }}</th></tr></thead>
                <tbody>
                  <tr v-for="item in accounts" :key="item.account_id">
                    <td><strong :title="item.account_name">{{ item.account_name || '-' }}</strong><small>#{{ item.account_id }}</small></td>
                    <td><span class="failure-badge" :class="item.account_status === 'error' ? 'danger' : ''">{{ item.account_status || '-' }}</span></td>
                    <td>{{ t(item.schedulable ? 'tokenGuard.on' : 'tokenGuard.off') }}</td>
                    <td><span class="failure-badge" :class="probeClass(item.probe_state)">{{ t(`tokenGuard.probeStates.${item.probe_state || 'pending'}`) }}</span><small>{{ item.probe_detail }}</small></td>
                    <td>{{ item.latency_ms ? item.latency_ms + 'ms' : '-' }}</td>
                    <td>{{ item.last_fix_at ? `${item.last_fix_action} · ${date(item.last_fix_at)}` : '-' }}<small>{{ item.last_fix_result }}</small></td>
                    <td><button class="link-btn" :disabled="reloginBusy === item.account_id" @click="relogin(item)">{{ t(reloginBusy === item.account_id ? 'tokenGuard.reloginBusy' : 'tokenGuard.relogin') }}</button></td>
                  </tr>
                </tbody>
              </table>
              <div v-if="!accounts.length" class="empty-state"><Icon name="shield" size="xl" /><h4>{{ t('tokenGuard.noAccounts') }}</h4></div>
            </div>
          </section>

          <section class="events-card">
            <header class="events-heading"><div><h3>{{ t('tokenGuard.events') }}<span>{{ events.length }}</span></h3><p>{{ remote?.runtime.last_message || '-' }}</p></div></header>
            <div class="events-scroll short">
              <table>
                <thead><tr><th>时间</th><th>{{ t('tokenGuard.account') }}</th><th>类型</th><th>详情</th></tr></thead>
                <tbody>
                  <tr v-for="event in events" :key="event.id">
                    <td class="whitespace-nowrap">{{ date(event.created_at) }}</td>
                    <td>{{ event.account_name || '-' }}<small v-if="event.account_id">#{{ event.account_id }}</small></td>
                    <td><span class="failure-badge" :class="eventClass(event.kind)">{{ t(`tokenGuard.eventKinds.${event.kind}`) }}</span></td>
                    <td class="detail">{{ event.detail }}</td>
                  </tr>
                </tbody>
              </table>
              <div v-if="!events.length" class="empty-state"><Icon name="infoCircle" size="xl" /><h4>{{ t('tokenGuard.noEvents') }}</h4></div>
            </div>
          </section>
        </div>
      </div>

      <!-- 凭证列表弹窗：新增/导入/过期时间/启用停用 -->
      <div v-if="credsModalOpen" class="creds-overlay" @click.self="closeCredsModal">
        <div class="creds-modal" role="dialog" aria-modal="true">
          <header class="creds-modal-head">
            <div>
              <h3>{{ t('tokenGuard.credentialsTitle') }}</h3>
              <p>{{ t('tokenGuard.credentialsSubtitle') }}</p>
            </div>
            <button class="icon-btn" :aria-label="t('tokenGuard.close')" @click="closeCredsModal"><Icon name="x" size="md" /></button>
          </header>

          <div class="creds-modal-body">
            <p class="field-hint">{{ t('tokenGuard.loginHint') }}</p>
            <p v-if="dirty" class="field-hint" data-testid="credential-login-save-hint">{{ t('tokenGuard.loginSaveFirst') }}</p>
            <p v-if="credNotice" role="status" class="success-banner">{{ credNotice }}</p>
            <section v-if="credentialLoginBusy || loginResults.length || loginError" class="creds-login-status" aria-live="polite">
              <div class="creds-login-heading">
                <p data-testid="credential-login-progress">{{ t('tokenGuard.loginProgress', { ...loginProgress }) }}</p>
                <button v-if="credentialLoginBusy" type="button" class="link-btn" data-testid="cancel-credential-login" :disabled="loginCanceling || loginStopRequested" @click="cancelCredentialLogin">
                  {{ t(loginCanceling || loginStopRequested ? 'tokenGuard.runCanceling' : 'common.cancel') }}
                </button>
              </div>
              <p v-if="loginEmail" class="field-hint">{{ t('tokenGuard.loginWorking', { email: loginEmail }) }}</p>
              <p v-if="loginError" role="alert" class="creds-inline-error">{{ loginError }}</p>
              <p v-if="loginNotice" role="status" class="field-hint">{{ loginNotice }}</p>
              <ul class="creds-login-results">
                <li v-for="result in loginResults" :key="result.email" :class="{ 'creds-inline-error': result.status === 'failed' }">
                  <strong>{{ result.email }}</strong><span>{{ result.message }}</span>
                </li>
              </ul>
            </section>
            <!-- 新增单条 -->
            <fieldset class="creds-add" :disabled="saving || credentialLoginBusy">
              <div class="creds-add-grid">
                <input v-model.trim="newCred.email" class="input" :placeholder="t('tokenGuard.email')" @keyup.enter="addCredential" />
                <input v-model.trim="newCred.password" class="input" :placeholder="t('tokenGuard.password')" @keyup.enter="addCredential" />
                <input v-model.trim="newCred.mfa_secret" class="input" :placeholder="t('tokenGuard.mfaSecret')" @keyup.enter="addCredential" />
                <input v-model="newCred.expires" type="datetime-local" class="input" :title="t('tokenGuard.expiresAt')" />
                <button type="button" class="btn btn-primary shrink-0" @click="addCredential"><Icon name="plus" size="sm" />{{ t('tokenGuard.add') }}</button>
              </div>
              <p v-if="credError" class="creds-inline-error">{{ credError }}</p>
              <p class="field-hint">{{ t('tokenGuard.addFormatHint') }}</p>
            </fieldset>

            <!-- 批量导入 -->
            <details class="creds-import">
              <summary><Icon name="upload" size="sm" />{{ t('tokenGuard.bulkImport') }}</summary>
              <fieldset :disabled="saving || credentialLoginBusy">
              <textarea v-model="importText" rows="5" class="input w-full font-mono text-xs" :placeholder="t('tokenGuard.importPlaceholder')"></textarea>
              <div class="creds-import-actions">
                <label class="file-btn">
                  <Icon name="document" size="sm" />{{ t('tokenGuard.importFile') }}
                  <input type="file" accept=".txt,text/plain" class="hidden" @change="onImportFile" />
                </label>
                <button type="button" class="btn btn-secondary" @click="applyImport">{{ t('tokenGuard.importApply') }}</button>
              </div>
              <p class="field-hint">{{ t('tokenGuard.importHint') }}</p>
              </fieldset>
            </details>

            <!-- 列表 -->
            <div class="creds-list">
              <div v-if="!credentials.length" class="creds-empty"><Icon name="inbox" size="xl" /><p>{{ t('tokenGuard.noCredentials') }}</p></div>
              <table v-else class="creds-table">
                <thead><tr>
                  <th>{{ t('tokenGuard.email') }}</th>
                  <th>{{ t('tokenGuard.mfaSecret') }}</th>
                  <th>{{ t('tokenGuard.expiresAt') }}</th>
                  <th>{{ t('tokenGuard.credStatus') }}</th>
                  <th>{{ t('tokenGuard.actions') }}</th>
                </tr></thead>
                <tbody>
                  <tr v-for="(cred, index) in credentials" :key="index" :class="{ 'row-inactive': !isCredActive(cred) }">
                    <td><strong :title="cred.email">{{ cred.email }}</strong></td>
                    <td class="mono">{{ cred.mfa_secret ? '••••' + cred.mfa_secret.slice(-4) : '-' }}</td>
                    <td>
                      <input :value="toDatetimeLocal(cred.expires_at)" type="datetime-local" class="input input-sm" :disabled="saving || credentialLoginBusy" @input="setExpiry(index, ($event.target as HTMLInputElement).value)" />
                      <button v-if="cred.expires_at" type="button" class="link-btn ml-1" :disabled="saving || credentialLoginBusy" @click="setExpiry(index, '')">{{ t('tokenGuard.clearExpiry') }}</button>
                    </td>
                    <td>
                      <span class="failure-badge" :class="credBadgeClass(cred)">{{ credStatusLabel(cred) }}</span>
                    </td>
                    <td class="creds-row-actions">
                      <button type="button" class="link-btn" data-testid="credential-login" :disabled="dirty || saving || credentialLoginBusy || !isCredActive(cred)" :title="dirty ? t('tokenGuard.loginSaveFirst') : !isCredActive(cred) ? credStatusLabel(cred) : t('tokenGuard.loginHint')" @click="loginCredential(cred)">{{ t(credentialLoginBusy && loginEmail === cred.email ? 'tokenGuard.loginBusy' : 'tokenGuard.login') }}</button>
                      <button type="button" class="link-btn" :disabled="saving || credentialLoginBusy" @click="toggleCredential(index)">{{ t(cred.disabled ? 'tokenGuard.enable' : 'tokenGuard.disable') }}</button>
                      <button type="button" class="link-btn danger" :disabled="saving || credentialLoginBusy" :aria-label="t('common.delete')" @click="removeCredential(index)"><Icon name="trash" size="sm" /></button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <footer class="creds-modal-foot">
            <span class="creds-foot-note">{{ t('tokenGuard.credentialsCount', { total: credentials.length, active: activeCredentialCount }) }}</span>
            <div class="creds-foot-actions">
              <button v-if="dirty" type="button" class="btn btn-primary" data-testid="save-credential-config" :disabled="saving || credentialLoginBusy" @click="save">{{ t(saving ? 'qualityOps.saving' : 'tokenGuard.save') }}</button>
              <button type="button" class="btn btn-primary" data-testid="credential-login-all" :disabled="dirty || saving || credentialLoginBusy || !activeCredentialCount" :title="dirty ? t('tokenGuard.loginSaveFirst') : t('tokenGuard.loginHint')" @click="loginAllCredentials">{{ t('tokenGuard.loginAll') }}</button>
              <button class="btn btn-secondary" @click="closeCredsModal">{{ t('tokenGuard.close') }}</button>
            </div>
          </footer>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import SmartOpsNav from '@/components/admin/operations/SmartOpsNav.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import { useTokenGuardLogin } from '@/composables/useTokenGuardLogin'
import { groupsAPI } from '@/api/admin/groups'
import type { AdminGroup, SelectOption } from '@/types'
import {
  getTokenGuardStatus,
  getTokenGuardJob,
  cancelTokenGuardJob,
  reloginTokenGuardAccount,
  startTokenGuardRun,
  saveTokenGuardConfig,
  type TokenGuardConfig,
  type TokenGuardEvent,
  type TokenGuardJob,
  type TokenGuardReloginAccount,
  type TokenGuardStatus
} from '@/api/admin/accountTokenGuard'

const { t } = useI18n()
const remote = ref<TokenGuardStatus | null>(null)
const draft = ref<TokenGuardConfig | null>(null)
const credentials = ref<TokenGuardReloginAccount[]>([])
const probeHeadersText = ref('')
const credsModalOpen = ref(false)
const importText = ref('')
const credError = ref('')
const credNotice = ref('')
const newCred = ref({ email: '', password: '', mfa_secret: '', expires: '' })
const reloginHeadersText = ref('')
const loading = ref(false), saving = ref(false), running = ref(false), reloginBusy = ref(0)
const error = ref(''), notice = ref('')
const groups = ref<AdminGroup[]>([])
const groupsLoading = ref(false)
const groupsLoadError = ref(false)
const currentJob = ref<TokenGuardJob | null>(null)
const canceling = ref(false)
let runController: AbortController | null = null
const stoppedJobs = new Set<string>()
let timer: ReturnType<typeof setInterval> | undefined
let alive = true

const accounts = computed(() => remote.value?.accounts ?? [])
const displayStats = computed(() => running.value && isActiveJob(currentJob.value)
  ? currentJob.value?.stats : remote.value?.runtime.stats)
const events = computed<TokenGuardEvent[]>(() => remote.value?.events ?? [])
const badCount = computed(() => accounts.value.filter(item => item.probe_state === 'auth' || item.account_status === 'error').length)
const selectedGroupIds = computed<number[]>({
  get: () => draft.value?.group_ids ?? [],
  set: (value) => {
    if (draft.value) {
      draft.value = {
        ...draft.value,
        group_ids: [...new Set(value.map(Number).filter(id => Number.isInteger(id) && id > 0))]
      }
    }
  }
})
const groupOptions = computed<SelectOption[]>(() => {
  const known = groups.value.map(group => ({
    value: group.id,
    label: `${group.name} (#${group.id})`
  }))
  const knownIds = new Set(groups.value.map(group => group.id))
  const missing = selectedGroupIds.value
    .filter(id => !knownIds.has(id))
    .map(id => ({ value: id, label: `#${id}` }))
  return [...missing, ...known]
})
const dirty = computed(() => {
  if (!draft.value || !remote.value) return false
  return JSON.stringify(collect()) !== JSON.stringify(normalize(remote.value.config))
})
const {
  busy: credentialLoginBusy, canceling: loginCanceling, stopRequested: loginStopRequested,
  currentEmail: loginEmail, error: loginError, notice: loginNotice, results: loginResults,
  progress: loginProgress, login: startCredentialLogin, cancel: cancelCredentialLogin
} = useTokenGuardLogin(t, () => { void load(true) })

async function loginCredential(cred: TokenGuardReloginAccount) {
  if (dirty.value || saving.value || !isCredActive(cred)) return
  credNotice.value = ''
  await startCredentialLogin([cred.email])
}

async function loginAllCredentials() {
  if (dirty.value || saving.value) return
  credNotice.value = ''
  await startCredentialLogin(credentials.value.filter(isCredActive).map(cred => cred.email))
}

const pad = (value: number) => String(value).padStart(2, '0')
const date = (value: string) => {
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? value : `${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`
}
const message = (e: unknown) => (e as { message?: string })?.message || t('qualityOps.error')

// 单行凭据解析：同时支持 `邮箱----密码----2FA` 与 `邮箱,密码,2FA` 两种分隔。
function parseCredentialLine(line: string): TokenGuardReloginAccount | null {
  const trimmed = line.trim()
  if (!trimmed) return null
  const parts = trimmed.includes('----') ? trimmed.split('----') : trimmed.split(/[,\t]/)
  const email = (parts[0] ?? '').trim().toLowerCase()
  const password = (parts[1] ?? '').trim()
  const mfa = (parts[2] ?? '').trim()
  if (!email || !password) return null
  return { email, password, mfa_secret: mfa }
}
const parseCredentialLines = (raw: string) => raw.split(/\r?\n/).map(parseCredentialLine).filter((x): x is TokenGuardReloginAccount => x !== null)
const parseHeaders = (raw: string) => raw.split(/\r?\n/).reduce<Record<string, string>>((acc, line) => {
  const index = line.indexOf(':')
  if (index > 0) {
    const name = line.slice(0, index).trim()
    const value = line.slice(index + 1).trim()
    if (name && value) acc[name] = value
  }
  return acc
}, {})
const headersTextOf = (headers: Record<string, string> | undefined) => Object.entries(headers ?? {}).map(([name, value]) => `${name}: ${value}`).join('\n')

function normalizeCred(item: TokenGuardReloginAccount): TokenGuardReloginAccount {
  const out: TokenGuardReloginAccount = { email: item.email.toLowerCase(), password: item.password, mfa_secret: item.mfa_secret ?? '' }
  if (item.disabled) out.disabled = true
  if (item.expires_at && item.expires_at > 0) out.expires_at = item.expires_at
  return out
}

function normalize(config: TokenGuardConfig): TokenGuardConfig {
  return {
    ...config,
    activation_mode: config.activation_mode === 'builtin' ? 'builtin' : 'external',
    group_ids: [...(config.group_ids ?? [])].sort((a, b) => a - b),
    relogin_accounts: [...(config.relogin_accounts ?? [])].map(normalizeCred).sort((a, b) => a.email.localeCompare(b.email)),
    probe_headers: config.probe_headers ?? {},
    relogin_headers: config.relogin_headers ?? {}
  }
}

function collect(): TokenGuardConfig {
  const base = draft.value!
  return normalize({ ...base, relogin_accounts: credentials.value.map(normalizeCred),
    probe_headers: parseHeaders(probeHeadersText.value), relogin_headers: parseHeaders(reloginHeadersText.value) })
}

const activeCredentialCount = computed(() => credentials.value.filter(isCredActive).length)
function isCredActive(cred: TokenGuardReloginAccount): boolean {
  if (cred.disabled) return false
  if (cred.expires_at && cred.expires_at > 0 && cred.expires_at <= Math.floor(Date.now() / 1000)) return false
  return true
}

const probeClass = (state: string) => (state === 'ok' ? 'ok' : state === 'auth' ? 'danger' : '')
const eventClass = (kind: string) => (kind === 'relogin_ok' || kind === 'state_fixed' || kind === 'probe_ok' ? 'ok' : kind === 'relogin_failed' || kind === 'state_failed' || kind === 'probe_auth' ? 'danger' : '')

async function load(silent = false) {
  if (loading.value || saving.value) return
  loading.value = true
  if (!silent) error.value = ''
  try {
    const status = await getTokenGuardStatus()
    if (!alive) return
    const preserveDraft = dirty.value
    remote.value = status
    if (!preserveDraft) {
      draft.value = { ...status.config, activation_mode: status.config.activation_mode === 'builtin' ? 'builtin' : 'external' }
      credentials.value = (status.config.relogin_accounts ?? []).map(item => ({ ...item }))
      probeHeadersText.value = headersTextOf(status.config.probe_headers)
      reloginHeadersText.value = headersTextOf(status.config.relogin_headers)
    }
    if (!running.value && isActiveJob(status.runtime.job) && !stoppedJobs.has(status.runtime.job!.id)) {
      void followJob(status.runtime.job!)
    }
  } catch (e) {
    if (alive && !silent) error.value = message(e)
  } finally {
    loading.value = false
  }
}

async function loadGroups() {
  groupsLoading.value = true
  groupsLoadError.value = false
  try {
    groups.value = await groupsAPI.getAll('openai')
  } catch {
    groupsLoadError.value = true
  } finally {
    groupsLoading.value = false
  }
}

async function save() {
  if (!draft.value || saving.value || credentialLoginBusy.value) return
  saving.value = true; error.value = ''; notice.value = ''
  if (credsModalOpen.value) { credError.value = ''; credNotice.value = '' }
  try {
    const saved = await saveTokenGuardConfig(collect())
    if (!alive) return
    draft.value = { ...saved, activation_mode: saved.activation_mode === 'builtin' ? 'builtin' : 'external' }
    credentials.value = (saved.relogin_accounts ?? []).map(item => ({ ...item }))
    probeHeadersText.value = headersTextOf(saved.probe_headers)
    reloginHeadersText.value = headersTextOf(saved.relogin_headers)
    if (remote.value) remote.value = { ...remote.value, config: saved }
    notice.value = t('tokenGuard.saved')
    if (credsModalOpen.value) credNotice.value = notice.value
  } catch (e) {
    error.value = message(e)
    if (credsModalOpen.value) credError.value = error.value
  } finally {
    saving.value = false
  }
}

async function run() {
  if (running.value) return
  running.value = true; error.value = ''; notice.value = ''
  try {
    const job = await startTokenGuardRun()
    if (!alive) return
    await followJob(job)
  } catch (e) {
    if (alive) error.value = message(e)
  } finally {
    running.value = false
  }
}

const isActiveJob = (job?: TokenGuardJob | null) => job?.status === 'pending' || job?.status === 'running'

function waitForPoll(signal: AbortSignal): Promise<void> {
  return new Promise(resolve => {
    const finish = () => { clearTimeout(timeout); signal.removeEventListener('abort', finish); resolve() }
    const timeout = setTimeout(finish, 1000)
    signal.addEventListener('abort', finish, { once: true })
    if (signal.aborted) finish()
  })
}

async function followJob(job: TokenGuardJob) {
  runController?.abort()
  const controller = new AbortController()
  runController = controller
  currentJob.value = job
  running.value = true
  let failures = 0
  try {
    while (alive && !controller.signal.aborted && isActiveJob(currentJob.value)) {
      await waitForPoll(controller.signal)
      if (!alive || controller.signal.aborted || !isActiveJob(currentJob.value)) break
      try {
        const polled = await getTokenGuardJob(job.id, controller.signal)
        if (!alive || controller.signal.aborted) return
        if (polled.id !== job.id) throw Object.assign(new Error('Job ID mismatch'), { status: 404 })
        if (isActiveJob(currentJob.value)) {
          currentJob.value = { ...polled, cancel_requested: currentJob.value?.cancel_requested || polled.cancel_requested }
        }
        failures = 0
      } catch (e) {
        if (controller.signal.aborted) return
        const status = (e as { status?: number; response?: { status?: number } }).response?.status ?? (e as { status?: number }).status
        if (status === 404) throw new Error(t('tokenGuard.jobUnavailable'))
        if (++failures >= 3) throw new Error(t('tokenGuard.jobPollingFailed'))
      }
    }
    if (!alive || controller.signal.aborted) return
    const current = currentJob.value!
    if (current.status === 'failed') throw new Error(current.error || t('qualityOps.error'))
    if (current.status === 'canceled') notice.value = t('tokenGuard.runCanceled')
    else if (current.status === 'succeeded') notice.value = t('tokenGuard.runDone', { ...current.stats })
    else throw new Error(t('tokenGuard.jobUnavailable'))
  } catch (e) {
    if (alive && !controller.signal.aborted) error.value = message(e)
  } finally {
    if (runController === controller) {
      stoppedJobs.add(job.id)
      runController = null
      running.value = false
      if (alive) void load(true)
    }
  }
}

async function cancelRun() {
  if (!currentJob.value || !isActiveJob(currentJob.value) || canceling.value || currentJob.value.cancel_requested) return
  canceling.value = true
  const id = currentJob.value.id
  try {
    const canceled = await cancelTokenGuardJob(id)
    if (canceled.id !== id) throw new Error(t('tokenGuard.jobUnavailable'))
    if (alive && currentJob.value?.id === id && isActiveJob(currentJob.value)) currentJob.value = canceled
  } catch (e) {
    if (alive) error.value = message(e)
  } finally {
    canceling.value = false
  }
}

async function relogin(item: { account_id: number }) {
  if (reloginBusy.value) return
  reloginBusy.value = item.account_id; error.value = ''; notice.value = ''
  try {
    const result = await reloginTokenGuardAccount(item.account_id)
    if (!alive) return
    notice.value = t('tokenGuard.reloginDone', { action: result.action })
    await load(true)
  } catch (e) {
    error.value = message(e)
  } finally {
    reloginBusy.value = 0
  }
}

// ------- 凭证列表弹窗逻辑 -------
function openCredsModal() { credError.value = ''; credNotice.value = ''; credsModalOpen.value = true }
function closeCredsModal() { credsModalOpen.value = false; credError.value = '' }

// datetime-local <-> UNIX 秒 互转（按本地时区）
function toDatetimeLocal(unix?: number): string {
  if (!unix || unix <= 0) return ''
  const d = new Date(unix * 1000)
  if (Number.isNaN(d.getTime())) return ''
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function fromDatetimeLocal(value: string): number {
  if (!value) return 0
  const ms = new Date(value).getTime()
  return Number.isNaN(ms) ? 0 : Math.floor(ms / 1000)
}

function addCredential() {
  credError.value = ''
  const email = newCred.value.email.trim().toLowerCase()
  const password = newCred.value.password.trim()
  if (!email || !password) { credError.value = t('tokenGuard.addRequired'); return }
  if (credentials.value.some(c => c.email === email)) { credError.value = t('tokenGuard.duplicateEmail'); return }
  const entry: TokenGuardReloginAccount = { email, password, mfa_secret: newCred.value.mfa_secret.trim() }
  const exp = fromDatetimeLocal(newCred.value.expires)
  if (exp > 0) entry.expires_at = exp
  credentials.value = [...credentials.value, entry].sort((a, b) => a.email.localeCompare(b.email))
  newCred.value = { email: '', password: '', mfa_secret: '', expires: '' }
}

function removeCredential(index: number) {
  credentials.value = credentials.value.filter((_, i) => i !== index)
}
function toggleCredential(index: number) {
  credentials.value = credentials.value.map((c, i) => i === index ? { ...c, disabled: !c.disabled } : c)
}
function setExpiry(index: number, value: string) {
  const exp = fromDatetimeLocal(value)
  credentials.value = credentials.value.map((c, i) => {
    if (i !== index) return c
    const next = { ...c }
    if (exp > 0) next.expires_at = exp
    else delete next.expires_at
    return next
  })
}

function applyImport() {
  credError.value = ''
  const parsed = parseCredentialLines(importText.value)
  if (!parsed.length) { credError.value = t('tokenGuard.importEmpty'); return }
  const map = new Map<string, TokenGuardReloginAccount>()
  for (const c of credentials.value) map.set(c.email, c)
  let added = 0
  for (const c of parsed) {
    if (!map.has(c.email)) added++
    // 导入覆盖已有同邮箱的密码/2FA，但保留其过期与停用设置。
    const prev = map.get(c.email)
    map.set(c.email, { ...c, disabled: prev?.disabled, expires_at: prev?.expires_at })
  }
  credentials.value = [...map.values()].sort((a, b) => a.email.localeCompare(b.email))
  importText.value = ''
  notice.value = t('tokenGuard.importDone', { count: parsed.length, added })
  credNotice.value = notice.value
}

function onImportFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => {
    importText.value = importText.value ? `${importText.value}\n${String(reader.result ?? '')}` : String(reader.result ?? '')
  }
  reader.readAsText(file)
  input.value = ''
}

function credStatusLabel(cred: TokenGuardReloginAccount): string {
  if (cred.disabled) return t('tokenGuard.credDisabled')
  if (cred.expires_at && cred.expires_at > 0 && cred.expires_at <= Math.floor(Date.now() / 1000)) return t('tokenGuard.credExpired')
  return t('tokenGuard.credActive')
}
function credBadgeClass(cred: TokenGuardReloginAccount): string {
  return isCredActive(cred) ? 'ok' : 'danger'
}

onMounted(() => {
  void load()
  void loadGroups()
  timer = setInterval(() => { if (document.visibilityState === 'visible') void load(true) }, 30_000)
})
onBeforeUnmount(() => { alive = false; runController?.abort(); if (timer) clearInterval(timer) })
</script>

<style scoped>
.token-guard { max-width: 1660px; margin: auto; @apply text-gray-900 dark:text-gray-100; }
.ops-heading { @apply mb-6 flex flex-wrap items-center justify-between gap-4; }
.eyebrow { @apply mb-1 text-[11px] font-semibold tracking-widest text-primary-600; }
.ops-heading h2 { @apply text-2xl font-semibold tracking-tight; }
.subtitle { @apply mt-2 max-w-3xl text-sm leading-6 text-gray-500 dark:text-gray-400; }

.summary-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 20px; @apply mb-5; }
.summary-card { @apply min-w-0 overflow-hidden rounded-2xl border border-gray-200/80 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-900; }
.summary-card > span { @apply block text-xs font-medium text-gray-400; }
.summary-card > strong { @apply mt-2 block text-2xl font-semibold tabular-nums tracking-tight; }
.summary-card > small { @apply mt-2 block truncate text-xs text-gray-400; }

.ops-columns { display: grid; grid-template-columns: minmax(320px,.32fr) minmax(0,.68fr); gap: 20px; }
.stack { display: flex; min-width: 0; flex-direction: column; gap: 20px; }
.settings-card, .events-card { @apply min-w-0 overflow-hidden rounded-2xl border border-gray-200/80 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900; }
.section-title { @apply flex items-center gap-3 border-b border-gray-100 p-5 dark:border-dark-700; }
.icon-tile { @apply flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/30; }
.section-title h3, .events-heading h3 { @apply text-base font-semibold; }
.section-title p, .events-heading p { @apply mt-1 text-xs text-gray-400; }
.settings-form { @apply p-5; }
.enable-row { @apply mb-6 flex items-center justify-between gap-4; }
.enable-row strong, .kind-option strong { @apply block text-sm font-medium; }
.enable-row small, .kind-option small { @apply mt-1 block text-xs leading-relaxed text-gray-400; }
.enable-row input { appearance:none; position:relative; width:40px; height:24px; border-radius:999px; cursor:pointer; flex-shrink:0; @apply bg-gray-200 transition-colors dark:bg-dark-600; }
.enable-row input::before { content:''; position:absolute; width:18px; height:18px; border-radius:50%; top:3px; left:3px; background:white; transition:transform .15s; box-shadow:0 1px 3px #0002; }
.enable-row input:checked { @apply bg-primary-600; }
.enable-row input:checked::before { transform:translateX(16px); }
.field-label { @apply mb-2 mt-5 block text-xs font-medium text-gray-600 dark:text-gray-300; }
.field-label .input { @apply mt-2; }
.field-hint { @apply mt-2 text-xs leading-relaxed text-gray-400; }
.kind-option { @apply mb-2 flex items-start gap-3 rounded-xl border border-gray-100 p-3 dark:border-dark-700; }
.kind-option:has(input:checked) { @apply border-primary-200 bg-primary-50/30 dark:border-primary-800 dark:bg-primary-950/20; }
.kind-option input { @apply mt-1 rounded text-primary-600; }
.settings-actions { @apply mt-5 flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700; }
.settings-actions span { @apply text-xs text-gray-400; }
.grid-2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 16px; }
.grid-2 .field-label { @apply mt-0; }

.events-card { @apply flex flex-col; }
.events-heading { @apply flex flex-wrap items-start justify-between gap-3 p-5; }
.events-heading h3 span { @apply ml-2 rounded-md bg-gray-100 px-2 py-0.5 text-xs font-normal tabular-nums text-gray-500 dark:bg-dark-800; }
.events-scroll { @apply min-h-0 flex-1 overflow-auto overscroll-contain; max-height: 24rem; scrollbar-gutter:stable; }
.events-scroll.short { max-height: 18rem; }
table { @apply w-full text-left text-xs; min-width: 780px; }
thead { @apply sticky top-0 z-10 bg-white text-gray-400 dark:bg-dark-900; }
th { @apply whitespace-nowrap px-4 py-3 font-medium; }
td { @apply border-b border-gray-100 px-4 py-3.5 align-top dark:border-dark-800; }
td strong { @apply block truncate text-[13px] font-medium; max-width: 220px; }
td small { @apply mt-1.5 block text-[10px] text-gray-400; }
tbody tr:hover { @apply bg-gray-50/70 dark:bg-dark-800/50; }
td.detail { max-width: 24rem; @apply whitespace-normal leading-5 text-gray-500 dark:text-gray-400; }
.failure-badge { @apply whitespace-nowrap rounded-md bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-700 dark:bg-amber-950/30 dark:text-amber-300; }
.failure-badge.ok { @apply bg-emerald-50 text-emerald-700 dark:bg-emerald-950/30 dark:text-emerald-300; }
.failure-badge.danger { @apply bg-red-50 text-red-600 dark:bg-red-950/30 dark:text-red-300; }
.link-btn { @apply rounded-lg border border-gray-200 px-2.5 py-1 text-[11px] font-medium text-primary-600 transition-colors hover:bg-primary-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:hover:bg-dark-800; }
.empty-state { @apply flex min-h-56 flex-col items-center justify-center gap-3 p-6 text-center text-gray-400; }
.empty-state h4 { @apply text-sm font-medium; }
.empty-state p { @apply max-w-sm text-xs leading-relaxed; }

.error-banner { @apply mb-4 rounded-xl border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-900 dark:bg-red-950/30 dark:text-red-300; }
.success-banner { @apply mb-4 rounded-xl bg-emerald-50 p-3 text-sm text-emerald-700 dark:bg-emerald-950/30 dark:text-emerald-300; }
button:disabled { @apply cursor-not-allowed opacity-40; }
textarea.input { @apply font-mono text-[11px] leading-5; }

/* 授权方式切换 */
.mode-switch { display:grid; grid-template-columns:1fr 1fr; gap:10px; @apply mb-1; }
.mode-pill { @apply flex flex-col items-start gap-1 rounded-xl border border-gray-200 p-3 text-left transition-colors dark:border-dark-700; }
.mode-pill strong { @apply text-sm font-medium; }
.mode-pill small { @apply text-xs leading-relaxed text-gray-400; }
.mode-pill.active { @apply border-primary-400 bg-primary-50/50 dark:border-primary-700 dark:bg-primary-950/20; }
.builtin-note { @apply mt-4 rounded-lg border border-primary-100 bg-primary-50/40 p-3 dark:border-primary-900 dark:bg-primary-950/20; }

/* 凭证入口按钮 */
.creds-open { @apply mt-1 flex w-full items-center justify-between gap-3 rounded-xl border border-gray-200 px-4 py-3 text-sm transition-colors hover:border-primary-300 hover:bg-primary-50/40 dark:border-dark-700 dark:hover:bg-dark-800; }
.creds-open-left { @apply flex items-center gap-2 font-medium; }
.creds-count { @apply rounded-md bg-gray-100 px-2 py-0.5 text-xs tabular-nums text-gray-500 dark:bg-dark-800; }

/* 弹窗 */
.creds-overlay { position:fixed; inset:0; z-index:50; @apply flex items-center justify-center bg-black/50 p-4; backdrop-filter:blur(2px); }
.creds-modal { @apply flex max-h-[88vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900; }
.creds-modal-head { @apply flex items-start justify-between gap-4 border-b border-gray-100 p-5 dark:border-dark-700; }
.creds-modal-head h3 { @apply text-base font-semibold; }
.creds-modal-head p { @apply mt-1 text-xs text-gray-400; }
.icon-btn { @apply rounded-lg p-1.5 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-800; }
.creds-modal-body { @apply min-h-0 flex-1 space-y-4 overflow-auto p-5; }
.creds-modal-foot { @apply flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 p-4 dark:border-dark-700; }
.creds-foot-note { @apply text-xs text-gray-400; }
.creds-foot-actions { @apply flex flex-wrap gap-2; }
.creds-login-status { @apply rounded-xl border border-gray-200 p-3 dark:border-dark-700; }
.creds-login-heading { @apply flex items-center justify-between gap-3 text-sm; }
.creds-login-results { @apply mt-2 max-h-32 space-y-2 overflow-auto text-xs; }
.creds-login-results li { @apply flex flex-wrap gap-x-2 gap-y-1 break-all; }
.creds-login-results strong { @apply font-medium; }

.creds-add { @apply rounded-xl border border-gray-100 bg-gray-50/50 p-3 dark:border-dark-700 dark:bg-dark-800/40; }
.creds-add-grid { display:grid; grid-template-columns:1.4fr 1.2fr 1fr 1fr auto; gap:8px; align-items:center; }
.creds-add-grid .btn { @apply inline-flex items-center gap-1 whitespace-nowrap; }
.creds-inline-error { @apply mt-2 text-xs text-red-600; }

.creds-import summary { @apply flex cursor-pointer items-center gap-2 text-sm font-medium text-primary-600; }
.creds-import textarea { @apply mt-3; }
.creds-import-actions { @apply mt-2 flex items-center gap-2; }
.file-btn { @apply inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-gray-200 px-3 py-1.5 text-xs font-medium transition-colors hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-800; }
.hidden { display:none; }

.creds-list { @apply overflow-x-auto rounded-xl border border-gray-100 dark:border-dark-700; }
.creds-empty { @apply flex flex-col items-center justify-center gap-2 p-8 text-center text-gray-400; }
.creds-table { @apply w-full text-left text-xs; min-width:760px; }
.creds-table th { @apply whitespace-nowrap px-3 py-2.5 font-medium text-gray-400; }
.creds-table td { @apply border-t border-gray-100 px-3 py-2.5 align-middle dark:border-dark-800; }
.creds-table td.mono, .creds-table .mono { font-family:ui-monospace,monospace; }
.creds-table .row-inactive { @apply opacity-55; }
.input-sm { @apply px-2 py-1 text-xs; width:auto; max-width:200px; }
.creds-row-actions { @apply flex items-center justify-end gap-2 whitespace-nowrap; }
.link-btn.danger { @apply border-red-200 text-red-500 hover:bg-red-50 dark:border-red-900 dark:hover:bg-red-950/30; }
.ml-1 { margin-left:0.25rem; }

@media(max-width:640px) { .creds-add-grid { grid-template-columns:1fr 1fr; } }
</style>
