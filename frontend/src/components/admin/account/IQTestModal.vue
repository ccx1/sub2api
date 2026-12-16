<template>
  <PelicanRecordsDashboard v-if="show && dashboardOpen" :key="String(dashboardAccountOnly)" :accounts="props.accounts || []" :account="props.account" :manual-record="records[0] || null" :account-only="dashboardAccountOnly" @show-all="dashboardAccountOnly = false" @close="dashboardOpen = false" />
  <BaseDialog :show="show" :title="t('admin.accounts.pelicanTest.title')" width="full" :close-on-escape="!dashboardOpen" @close="handleClose">
    <div class="space-y-5">
      <div v-if="account" class="flex flex-col items-start gap-3 rounded-xl border border-amber-200 bg-amber-50/70 p-3 dark:border-amber-800/60 dark:bg-amber-950/20 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex min-w-0 items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-amber-500 text-white">
            <Icon name="brain" size="md" :stroke-width="2" />
          </div>
          <div class="min-w-0 [overflow-wrap:anywhere]">
            <div class="font-semibold text-gray-900 dark:text-gray-100">{{ account.name }}</div>
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ account.platform }} · {{ t('admin.accounts.pelicanTest.subtitle') }}</div>
          </div>
        </div>
        <span class="whitespace-nowrap rounded-full bg-white px-2.5 py-1 text-xs font-medium text-amber-700 shadow-sm dark:bg-dark-800 dark:text-amber-300">
          {{ t('admin.accounts.pelicanTest.noScoring') }}
        </span>
      </div>

      <div>
        <label class="input-label mb-1.5 block">{{ t('admin.accounts.pelicanTest.question') }}</label>
        <Select data-testid="question-select" :model-value="questionKind" :options="questionOptions" :disabled="running" @update:model-value="selectQuestion" />
        <p v-if="questionKind === 'candy'" class="mt-2 text-xs text-gray-500">{{ t('admin.accounts.pelicanTest.candyHint') }}</p>
      </div>
      <div v-if="questionKind === 'pelican'" class="space-y-2">
        <label class="input-label">{{ t('pelicanQuestionBank.mode') }}</label>
        <Select data-testid="manual-prompt-mode" :model-value="promptMode" :options="promptModeOptions" :disabled="running" @update:model-value="selectPromptMode" />
        <p v-if="promptMode === 'random'" class="input-hint">{{ t('pelicanQuestionBank.manualHint') }}</p>
      </div>
      <p v-if="preparationError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ preparationError }}</p>
      <div class="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_280px]">
        <TextArea
          v-if="promptMode !== 'random'"
          v-model="prompt"
          :label="t('admin.accounts.pelicanTest.promptLabel')"
          :disabled="running"
          :rows="5"
          :hint="t('admin.accounts.pelicanTest.promptHint')"
        />
        <div v-else class="whitespace-pre-wrap break-words rounded border border-gray-200 p-3 text-sm dark:border-dark-600" data-testid="manual-random-question">{{ manualQuestion?.prompt || t('pelicanQuestionBank.pendingQuestion') }}</div>
        <div class="space-y-3">
          <Select
            v-model="modelId"
            :label="t('admin.accounts.pelicanTest.model')"
            :options="modelOptions"
            searchable
            creatable
            :disabled="running"
            :hint="t('admin.accounts.pelicanTest.modelHint', { model: defaultModel })"
          />
          <div>
            <label class="input-label mb-1.5 block">{{ t('admin.accounts.pelicanTest.reasoning') }}</label>
            <Select v-model="reasoningEffort" :options="reasoningOptions" :disabled="running" />
          </div>
          <Input
            v-model="parallelCount"
            type="number"
            :label="t('admin.accounts.pelicanTest.parallel')"
            :disabled="running"
            :hint="t('admin.accounts.pelicanTest.parallelHint')"
          />
        </div>
      </div>

      <div class="rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:border-dark-600 dark:bg-dark-800/70 dark:text-gray-300">
        <div class="flex items-start gap-2">
          <Icon name="shield" size="sm" class="mt-0.5 shrink-0 text-emerald-500" />
          <span>{{ deliveryContract }}</span>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 pb-2 dark:border-dark-600">
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
            :class="activeTab === 'results' ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300' : 'text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-700'"
            @click="openManualResults"
          >
            {{ viewingScheduled ? t('admin.accounts.pelicanTest.scheduledPreview') : t('admin.accounts.pelicanTest.results') }}
          </button>
          <button
            type="button"
            class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
            :class="activeTab === 'history' ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300' : 'text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-700'"
            data-testid="open-pelican-history"
            @click="dashboardAccountOnly = true; dashboardOpen = true"
          >
            {{ t('admin.accounts.pelicanTest.history') }}<span v-if="records.length" class="ml-1">({{ records.length }})</span>
          </button>
          <button type="button" class="rounded-md px-3 py-1.5 text-sm font-medium"
            :class="activeTab === 'schedule' ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300' : 'text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-700'"
            @click="activeTab = 'schedule'">{{ t('admin.accounts.pelicanTest.schedule') }}</button>
        </div>
        <span v-if="running" class="flex items-center gap-1.5 text-xs text-primary-600 dark:text-primary-300">
          <Icon name="refresh" size="sm" class="animate-spin" />
          {{ t('admin.accounts.pelicanTest.running', { count: runs.length }) }}
        </span>
      </div>

      <ScheduledTestsPanel v-if="show && account && activeTab === 'schedule'" :key="account.id" :show="true" embedded
        :account-id="account.id" :default-model="modelId" :model-options="[{ value: modelId, label: modelId }]"
        :pelican-config="{ question_kind: questionKind, prompt_mode: promptMode, prompt, reasoning_effort: reasoningEffort, parallel_count: Number(parallelCount) }"
        :disabled="running" @preview="previewScheduled" @history="scheduledRecords = $event" />
      <div v-else-if="activeTab === 'history'" class="space-y-2">
        <button v-for="result in scheduledRecords" :key="`scheduled-${result.id}`" type="button"
          class="flex w-full items-center justify-between rounded-lg border border-gray-200 px-3 py-2 text-left transition-colors hover:border-primary-300 hover:bg-primary-50/50 dark:border-dark-600 dark:hover:border-primary-700 dark:hover:bg-primary-900/10"
          @click="previewScheduled(result)">
          <span class="min-w-0">
            <span class="block truncate text-sm font-medium text-gray-800 dark:text-gray-100">
              {{ t('admin.accounts.pelicanTest.sourceScheduled') }} · {{ result.pelican_config?.model_id || modelId }} / {{ result.pelican_config?.reasoning_effort || reasoningEffort }}
            </span>
            <span class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">
              {{ formatDate(result.started_at) }} · {{ t('admin.accounts.pelicanTest.duration') }} {{ (result.latency_ms / 1000).toFixed(1) }} s
            </span>
          </span>
          <span class="text-xs" :class="result.status === 'success' ? 'text-emerald-600' : 'text-red-500'">{{ t(result.status === 'success' ? 'admin.accounts.pelicanTest.success' : 'admin.accounts.pelicanTest.failed') }}</span>
        </button>
        <div v-for="record in records" :key="record.id" class="flex w-full items-center justify-between rounded-lg border border-gray-200 px-3 py-2 text-left dark:border-dark-600">
          <button type="button" class="min-w-0 text-left" @click="loadRecord(record)">
            <span class="block truncate text-sm font-medium text-gray-800 dark:text-gray-100">{{ t('admin.accounts.pelicanTest.sourceManual') }} · {{ record.modelId }} / {{ record.reasoningEffort }}</span>
            <span class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">{{ formatDate(record.createdAt) }} · {{ record.runs.length }} {{ t('admin.accounts.pelicanTest.outputs') }}</span>
          </button>
        </div>
        <div v-if="scheduledRecords.length === 0 && records.length === 0" class="rounded-lg border border-dashed border-gray-300 py-10 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400">
          {{ t('admin.accounts.pelicanTest.noHistory') }}
        </div>
      </div>

      <div v-else>
        <div v-if="runs.length === 0" class="rounded-lg border border-dashed border-gray-300 py-10 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400">
          {{ t('admin.accounts.pelicanTest.emptyResults') }}
        </div>
        <div v-else class="grid grid-cols-1 gap-4 xl:grid-cols-2">
          <article v-for="(run, index) in runs" :key="run.id" class="min-w-0 overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800">
            <header class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 px-3 py-2 dark:border-dark-600">
              <div class="flex items-center gap-2">
                <span class="flex h-6 w-6 items-center justify-center rounded-full bg-primary-100 text-xs font-semibold text-primary-700 dark:bg-primary-900/50 dark:text-primary-300">{{ index + 1 }}</span>
                <span class="text-sm font-medium text-gray-800 dark:text-gray-100">{{ t('admin.accounts.pelicanTest.output') }} {{ index + 1 }}</span>
              </div>
              <div class="flex items-center gap-1">
                <span v-if="run.status === 'running'" class="text-xs text-amber-600 dark:text-amber-300">{{ t('admin.accounts.pelicanTest.runningShort') }}</span>
                <span v-else-if="run.status === 'success'" class="text-xs text-emerald-600 dark:text-emerald-300">{{ t('admin.accounts.pelicanTest.success') }}</span>
                <span v-else class="text-xs text-red-600 dark:text-red-300">{{ t('admin.accounts.pelicanTest.failed') }}</span>
                <button v-if="run.output" type="button" class="rounded-md p-1.5 text-gray-500 hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-300" :title="t('admin.accounts.pelicanTest.download')" @click="downloadHtml(run)">
                  <Icon name="download" size="sm" />
                </button>
              </div>
            </header>
            <div class="space-y-1 px-3 py-2 text-xs text-gray-500 [overflow-wrap:anywhere] dark:text-gray-400" data-testid="run-metadata">
              <div>{{ t(run.source === 'scheduled' ? 'admin.accounts.pelicanTest.sourceScheduled' : 'admin.accounts.pelicanTest.sourceManual') }} · {{ run.modelId || '—' }} / {{ run.reasoningEffort || '—' }}</div>
              <div>{{ t('admin.accounts.pelicanTest.generatedAt') }}：{{ run.startedAt ? formatDate(run.startedAt) : '—' }}</div>
              <div>{{ t('admin.accounts.pelicanTest.duration') }}：{{ run.durationMs == null ? '—' : `${(run.durationMs / 1000).toFixed(1)} s` }}</div>
              <div v-if="run.pelicanQuestion">{{ run.pelicanQuestion.id }} · {{ run.pelicanQuestion.version }}</div>
              <details v-if="run.pelicanQuestion?.criteria.length">
                <summary class="cursor-pointer">{{ t('pelicanQuestionBank.review', { count: run.pelicanQuestion.criteria.length }) }}</summary>
                <ul class="ml-4 list-disc"><li v-for="criterion in run.pelicanQuestion.criteria" :key="criterion">{{ criterion }}</li></ul>
              </details>
            </div>
            <div v-if="run.html" class="aspect-[4/3] bg-white dark:bg-white">
              <iframe :srcdoc="run.html" class="h-full w-full border-0" sandbox="allow-scripts" referrerpolicy="no-referrer" :title="`${t('admin.accounts.pelicanTest.output')} ${index + 1}`"></iframe>
            </div>
            <pre class="max-h-48 overflow-auto whitespace-pre-wrap break-words border-t border-gray-200 bg-gray-950 p-3 text-xs leading-relaxed text-gray-200 dark:border-dark-600">{{ run.output || run.error || t('admin.accounts.pelicanTest.waiting') }}</pre>
          </article>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-3">
        <button type="button" class="btn btn-secondary" :disabled="running || !hasDownloadable" @click="downloadAll">
          <Icon name="download" size="sm" />
          {{ t('admin.accounts.pelicanTest.downloadAll') }}
        </button>
        <div class="flex flex-wrap gap-3">
          <button type="button" class="btn btn-secondary" :disabled="running" @click="handleClose">{{ t('common.close') }}</button>
          <button v-if="activeTab !== 'schedule'" type="button" class="btn btn-primary flex items-center gap-2" :disabled="running || !canStart" @click="startTest">
            <Icon v-if="running" name="refresh" size="sm" class="animate-spin" />
            <Icon v-else name="play" size="sm" />
            {{ running ? t('admin.accounts.pelicanTest.generating') : t('admin.accounts.pelicanTest.start') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { questionPrompt, questionContract, isTextAnswerKind, STATE_PROBE_QUESTION, type IntelligenceQuestion } from '@/utils/intelligenceTest'
import { useI18n } from 'vue-i18n'
import { extractPelicanHtml as extractHtml } from '@/utils/pelicanHtml'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import TextArea from '@/components/common/TextArea.vue'
import Select from '@/components/common/Select.vue'
import { Icon } from '@/components/icons'
import { buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'
import { getAvailableModels, getModelReasoning } from '@/api/admin/accounts'
import { newQuestion } from '@/api/admin/pelicanQuestionBank'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account, AccountListItem, PelicanTestConfig, ScheduledTestResult } from '@/types'
import ScheduledTestsPanel from './ScheduledTestsPanel.vue'
import PelicanRecordsDashboard from './PelicanRecordsDashboard.vue'

const { t } = useI18n()

const STORAGE_PREFIX = 'sub2api-pelican-test:'

type RunStatus = 'running' | 'success' | 'error'
interface TestRun {
  pelicanQuestion?: PelicanTestConfig['pelican_question']
  questionKind?: IntelligenceQuestion | typeof STATE_PROBE_QUESTION | 'random_reasoning'
  id: string
  status: RunStatus
  output: string
  html: string
  error: string
  source?: 'manual' | 'scheduled'
  startedAt?: string
  finishedAt?: string
  durationMs?: number
  modelId?: string
  reasoningEffort?: string
}
interface TestRecord {
  promptMode?: 'custom' | 'random'
  pelicanQuestion?: PelicanTestConfig['pelican_question']
  questionKind?: IntelligenceQuestion
  id: string
  createdAt: string
  prompt: string
  modelId: string
  reasoningEffort: string
  runs: (TestRun & { questionKind: IntelligenceQuestion })[]
}

const props = defineProps<{ show: boolean; account: Account | null; accounts?: AccountListItem[] }>()
const emit = defineEmits<{ (event: 'close'): void }>()

const questionKind = ref<IntelligenceQuestion>('candy')
const prompt = ref(questionPrompt('candy'))
const promptMode = ref<'custom' | 'random'>('custom')
const manualQuestion = ref<PelicanTestConfig['pelican_question']>()
const preparationError = ref('')
let runGeneration = 0
// Claude accounts cannot serve the OpenAI default.
const defaultModel = computed(() => props.account?.platform === 'anthropic' ? 'claude-opus-5-5' : 'gpt-6-astra')
const modelId = ref(defaultModel.value)
const reasoningEffort = ref('medium')
const reasoningLevels = ref<string[]>(['low', 'medium', 'high'])
const availableModels = ref<Array<{ id: string; display_name?: string }>>([])
const modelOptions = computed(() => availableModels.value.map((model) => ({ value: model.id, label: model.display_name || model.id })))
const parallelCount = ref<string | number>(1)
const activeTab = ref<'results' | 'history' | 'schedule'>('results')
const running = ref(false)
const viewingScheduled = ref(false)
const dashboardOpen = ref(false)
const dashboardAccountOnly = ref(true)
const runs = ref<TestRun[]>([])
const records = ref<TestRecord[]>([])
const scheduledRecords = ref<ScheduledTestResult[]>([])
const controllers = new Map<string, AbortController>()

const deliveryContract = computed(() => questionContract(questionKind.value))
const questionOptions = computed(() => ['candy', 'pelican'].map(value => ({ value, label: t(`admin.accounts.pelicanTest.${value}Question`) })))
const promptModeOptions = computed(() => [{ value: 'custom', label: t('pelicanQuestionBank.customMode') }, { value: 'random', label: t('pelicanQuestionBank.randomMode') }])
function selectQuestion(value: string | number | boolean | null) {
  if (running.value || (value !== 'candy' && value !== 'pelican')) return
  questionKind.value = value
  promptMode.value = 'custom'
  manualQuestion.value = undefined
  prompt.value = questionPrompt(value)
}
function selectPromptMode(value: string | number | boolean | null) {
  if (running.value || (value !== 'custom' && value !== 'random')) return
  promptMode.value = value
  manualQuestion.value = undefined
  preparationError.value = ''
  if (value === 'custom') prompt.value = questionPrompt('pelican')
}
const reasoningOptions = computed(() => reasoningLevels.value.map((value) => ({ value, label: value })))
const canStart = computed(() => Boolean(props.account && (promptMode.value === 'random' || prompt.value.trim()) && modelId.value.trim() && normalizeCount() > 0))
const hasDownloadable = computed(() => runs.value.some((run) => Boolean(run.output)))

const storageKey = computed(() => `${STORAGE_PREFIX}${props.account?.id ?? 'unknown'}`)

function normalizeCount(): number {
  const value = Number(parallelCount.value)
  if (!Number.isFinite(value)) return 1
  return Math.min(8, Math.max(1, Math.floor(value)))
}

function readRecords() {
  try {
    const parsed = JSON.parse(localStorage.getItem(storageKey.value) || '[]')
    records.value = Array.isArray(parsed) ? parsed : []
  } catch {
    records.value = []
  }
}

function saveRecords() {
  try {
    localStorage.setItem(storageKey.value, JSON.stringify(records.value.slice(0, 8)))
  } catch {
    // A large model response must not prevent the current result from being shown.
  }
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value))
}


function editSchedule(config: PelicanTestConfig, model: string) {
  if (running.value) return
  if (config.question_kind === 'random_reasoning') return
  if (config.question_kind === 'candy' || config.question_kind === 'pelican') questionKind.value = config.question_kind
  promptMode.value = config.prompt_mode || 'custom'
  manualQuestion.value = config.pelican_question
  prompt.value = config.prompt
  modelId.value = model
  reasoningEffort.value = config.reasoning_effort
  parallelCount.value = config.parallel_count
}

function openManualResults() {
  if (running.value) return
  viewingScheduled.value = false
  runs.value = []
  activeTab.value = 'results'
}

function previewScheduled(result: ScheduledTestResult) {
  if (running.value) return
  const config = result.pelican_config
  if (config) editSchedule(config, config.model_id || modelId.value)
  const html = isTextAnswerKind(config?.question_kind) ? '' : extractHtml(result.response_text)
  runs.value = [{ id: `scheduled-${result.id}`, questionKind: config?.question_kind || 'pelican', status: result.status === 'success' ? 'success' : 'error', output: result.response_text, html, error: result.error_message,
    pelicanQuestion: config?.pelican_question,
    source: 'scheduled', startedAt: result.started_at, finishedAt: result.finished_at,
    durationMs: result.latency_ms, modelId: config?.model_id, reasoningEffort: config?.reasoning_effort
  }]
  viewingScheduled.value = true
  activeTab.value = 'results'
}

function loadRecord(record: TestRecord) {
  if (running.value) return
  questionKind.value = record.questionKind || 'pelican'
  promptMode.value = record.promptMode || 'custom'
  manualQuestion.value = record.pelicanQuestion
  prompt.value = record.prompt
  modelId.value = record.modelId
  reasoningEffort.value = record.reasoningEffort || 'medium'
  runs.value = record.runs.map((run) => ({ ...run, questionKind: run.questionKind || record.questionKind || 'pelican', modelId: run.modelId || record.modelId, reasoningEffort: run.reasoningEffort || record.reasoningEffort }))
  viewingScheduled.value = false
  activeTab.value = 'results'
}

function handleClose() {
  runGeneration++
  dashboardOpen.value = false
  for (const controller of controllers.values()) controller.abort()
  controllers.clear()
  running.value = false
  emit('close')
}

interface ManualTestRequest {
  accountID: number
  modelID: string
  prompt: string
  reasoningEffort: string
  pelicanQuestion?: PelicanTestConfig['pelican_question']
}

async function prepareManualTest(): Promise<ManualTestRequest> {
  const request: ManualTestRequest = { accountID: props.account!.id, modelID: modelId.value.trim(), prompt: `${prompt.value.trim()}\n\n${deliveryContract.value}`, reasoningEffort: reasoningEffort.value }
  if (promptMode.value === 'random') {
    const issued = await newQuestion()
    if (!issued.pelican_question || !issued.actual_prompt) throw new Error(t('pelicanQuestionBank.loadFailed'))
    request.pelicanQuestion = issued.pelican_question
    request.prompt = issued.actual_prompt
  }
  return request
}

async function consumeRun(run: TestRun, signal: AbortSignal, request: ManualTestRequest) {
  const response = await fetch(buildApiUrl(`/admin/accounts/${request.accountID}/pelican-test`), {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${localStorage.getItem('auth_token')}`,
      'Content-Type': 'application/json',
      [ADMIN_UI_REQUEST_HEADER]: '1'
    },
    body: JSON.stringify({
      model_id: request.modelID,
      prompt: request.prompt,
      ...(request.pelicanQuestion ? { pelican_question: request.pelicanQuestion } : {}),
      mode: 'default',
      reasoning_effort: request.reasoningEffort
    }),
    signal
  })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const reader = response.body?.getReader()
  if (!reader) throw new Error(t('admin.accounts.pelicanTest.noResponseBody'))
  const decoder = new TextDecoder()
  let buffer = ''
  let completed = false
  const consumeLine = (line: string) => {
    if (!line.startsWith('data:')) return
    const json = line.replace(/^data:\s*/, '').trim()
    if (!json) return
    let event: { type?: string; text?: string; success?: boolean; error?: string }
    try {
      event = JSON.parse(json) as { type?: string; text?: string; success?: boolean; error?: string }
    } catch {
      return
    }
    if (event.type === 'content' && event.text) run.output += event.text
    if (event.type === 'test_complete') {
      completed = true
      if (!event.success) throw new Error(event.error || t('admin.accounts.pelicanTest.failed'))
    }
    if (event.type === 'error') throw new Error(event.error || t('admin.accounts.pelicanTest.failed'))
  }
  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    const lines = buffer.split('\n')
    buffer = lines.pop() || ''
    for (const line of lines) consumeLine(line.trim())
  }
  if (buffer.trim()) consumeLine(buffer.trim())
  if (!completed || !run.output.trim()) throw new Error(t('admin.accounts.pelicanTest.emptyResponse'))
  run.html = run.questionKind === 'candy' ? '' : extractHtml(run.output)
  if (run.questionKind !== 'candy' && !run.html) throw new Error(t('admin.accounts.pelicanTest.invalidHtml'))
  run.status = 'success'
}

async function startOne(run: TestRun, request: ManualTestRequest) {
  const started = performance.now()
  run.startedAt = new Date().toISOString()
  const controller = new AbortController()
  controllers.set(run.id, controller)
  try {
    await consumeRun(run, controller.signal, request)
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') return
    run.status = 'error'
    run.error = error instanceof Error ? error.message : t('admin.accounts.pelicanTest.failed')
  } finally {
    run.durationMs = Math.max(0, Math.round(performance.now() - started))
    run.finishedAt = new Date().toISOString()
    controllers.delete(run.id)
  }
}

async function startTest() {
  if (running.value || !props.account || !canStart.value) return
  const current = ++runGeneration
  running.value = true
  preparationError.value = ''
  let request: ManualTestRequest
  try {
    request = await prepareManualTest()
  } catch (cause) {
    if (current === runGeneration) {
      preparationError.value = extractApiErrorMessage(cause, t('pelicanQuestionBank.loadFailed'))
      running.value = false
    }
    return
  }
  if (current !== runGeneration) return
  manualQuestion.value = request.pelicanQuestion
  if (request.pelicanQuestion) prompt.value = request.pelicanQuestion.prompt
  viewingScheduled.value = false
  const count = normalizeCount()
  parallelCount.value = count
  runs.value = Array.from({ length: count }, (_, index) => ({
    id: `${Date.now()}-${index}`,
    questionKind: questionKind.value,
    status: 'running',
    output: '',
    html: '',
    error: '',
    source: 'manual',
    modelId: request.modelID,
    reasoningEffort: request.reasoningEffort,
    pelicanQuestion: request.pelicanQuestion
  }))
  activeTab.value = 'results'
  running.value = true
  await Promise.all(runs.value.map((run) => startOne(run, request)))
  if (current !== runGeneration) return
  running.value = false
  const record: TestRecord = {
    id: `${Date.now()}`,
    createdAt: new Date().toISOString(),
    questionKind: questionKind.value,
    prompt: prompt.value.trim(),
    promptMode: promptMode.value,
    pelicanQuestion: request.pelicanQuestion,
    modelId: request.modelID,
    reasoningEffort: request.reasoningEffort,
    runs: runs.value.map((run) => ({ ...run, questionKind: questionKind.value }))
  }
  records.value = [record, ...records.value.filter((item) => item.id !== record.id)]
  saveRecords()
}

function downloadHtml(run: TestRun) {
  const textAnswer = isTextAnswerKind(run.questionKind)
  const content = textAnswer ? run.output : run.html || extractHtml(run.output)
  if (!content) return
  const url = URL.createObjectURL(new Blob([content], { type: textAnswer ? 'text/plain;charset=utf-8' : 'text/html;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = `intelligence-test-${new Date().toISOString().replace(/[:.]/g, '-')}.${textAnswer ? 'txt' : 'html'}`
  link.click()
  URL.revokeObjectURL(url)
}

function downloadAll() {
  runs.value.filter((run) => run.output).forEach((run) => downloadHtml(run))
}

onBeforeUnmount(() => { runGeneration++; for (const controller of controllers.values()) controller.abort() })

async function loadModels() {
  if (!props.account) return
  try {
    const models = await getAvailableModels(props.account.id)
    availableModels.value = models.map((model) => ({ id: model.id, display_name: model.display_name }))
    if (availableModels.value.length && !availableModels.value.some((model) => model.id === modelId.value)) modelId.value = availableModels.value[0].id
  } catch {
    availableModels.value = []
  }
}
async function loadReasoning() {
  if (!props.account || !modelId.value.trim()) return
  try {
    const result = await getModelReasoning(props.account.id, modelId.value.trim())
    reasoningLevels.value = result.supported_reasoning_levels
    reasoningEffort.value = result.default_reasoning_level && reasoningLevels.value.includes(result.default_reasoning_level)
      ? result.default_reasoning_level
      : (reasoningLevels.value[0] || '')
  } catch {
    reasoningLevels.value = ['low', 'medium', 'high']
    if (!reasoningLevels.value.includes(reasoningEffort.value)) reasoningEffort.value = 'medium'
  }
}
watch(modelId, () => { if (props.show) void loadReasoning() })

watch(() => [props.show, props.account?.id] as const, ([show]) => {
  runGeneration++
  for (const controller of controllers.values()) controller.abort()
  controllers.clear()
  running.value = false
  promptMode.value = 'custom'
  manualQuestion.value = undefined
  preparationError.value = ''
  dashboardOpen.value = false
  if (show) {
    readRecords()
    activeTab.value = 'results'
    viewingScheduled.value = false
    scheduledRecords.value = []
    questionKind.value = 'candy'
    prompt.value = questionPrompt('candy')
    modelId.value = defaultModel.value
    reasoningEffort.value = 'medium'
    parallelCount.value = 1
    runs.value = []
    void loadModels()
    void loadReasoning()
  } else {
    for (const controller of controllers.values()) controller.abort()
    controllers.clear()
  }
}, { immediate: true })
</script>
