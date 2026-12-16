<template>
  <BaseDialog :show="true" :title="title" width="wide" :show-close-button="!saving" :close-on-escape="!saving" @close="close">
    <p v-if="loading" role="status" class="input-hint">{{ t('common.loading') }}</p>
    <template v-else-if="bank">
      <form v-if="editor" id="pelican-bank-editor" class="space-y-4" @submit.prevent="save">
        <label class="block text-sm">
          {{ t('pelicanQuestionBank.prompt') }}
          <textarea v-model="editor.prompt" class="input mt-2 w-full" rows="6" required maxlength="32000" :disabled="saving" data-test="bank-prompt" />
        </label>
        <label class="block text-sm">
          {{ t('pelicanQuestionBank.criteria') }}
          <textarea v-model="editor.criteria" class="input mt-2 w-full" rows="4" :disabled="saving" data-test="bank-criteria" />
        </label>
      </form>
      <div v-else-if="deleting" class="space-y-3 text-sm">
        <p>{{ t('pelicanQuestionBank.deleteHint') }}</p>
        <p class="whitespace-pre-wrap break-words">{{ deleting.prompt }}</p>
      </div>
      <template v-else>
        <p class="input-hint">{{ t('pelicanQuestionBank.hint') }}</p>
        <ol class="mt-3 divide-y divide-gray-200 dark:divide-dark-600">
          <li v-for="(entry, index) in bank.questions" :key="entry.id" class="space-y-2 py-3" data-test="bank-entry">
            <p class="whitespace-pre-wrap break-words text-sm">{{ index + 1 }}. {{ entry.prompt }}</p>
            <details v-if="entry.criteria.length" class="text-xs text-gray-500">
              <summary class="cursor-pointer">{{ t('pelicanQuestionBank.review', { count: entry.criteria.length }) }}</summary>
              <ul class="ml-4 mt-2 list-disc"><li v-for="line in entry.criteria" :key="line" class="break-words">{{ line }}</li></ul>
            </details>
            <div class="flex flex-wrap gap-2">
              <button type="button" class="btn btn-secondary btn-sm" data-test="bank-edit" @click="edit(entry)">{{ t('common.edit') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" data-test="bank-delete" :disabled="bank.questions.length === 1" @click="deleting = entry">{{ t('common.delete') }}</button>
            </div>
          </li>
        </ol>
      </template>
    </template>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-3">
        <template v-if="editor || deleting">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="cancel">{{ t('common.cancel') }}</button>
          <button v-if="conflict" type="button" class="btn btn-primary" data-test="bank-reload" @click="load">{{ t('pelicanQuestionBank.reload') }}</button>
          <button v-else-if="editor" class="btn btn-primary" type="submit" form="pelican-bank-editor" data-test="bank-save" :disabled="saving || !editor.prompt.trim()">{{ t(saving ? 'common.saving' : 'common.save') }}</button>
          <button v-else type="button" class="btn btn-danger" data-test="bank-confirm-delete" :disabled="saving" @click="save">{{ t('common.delete') }}</button>
        </template>
        <template v-else-if="bank">
          <span class="mr-auto text-xs text-gray-500" role="status">{{ saved ? t('common.saved') : t('pelicanQuestionBank.count', { count: bank.questions.length }) }}</span>
          <button type="button" class="btn btn-secondary" @click="close">{{ t('common.close') }}</button>
          <button type="button" class="btn btn-primary" data-test="bank-add" :disabled="bank.questions.length >= 100" @click="edit()">{{ t('pelicanQuestionBank.add') }}</button>
        </template>
        <button v-else-if="!loading" type="button" class="btn btn-secondary" @click="load">{{ t('common.retry') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { getQuestionBank, updateQuestionBank, type PelicanQuestionBank, type PelicanQuestionEntry } from '@/api/admin/pelicanQuestionBank'
import { extractApiErrorCode } from '@/utils/apiError'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const bank = ref<PelicanQuestionBank | null>(null)
const editor = ref<{ id: string; prompt: string; criteria: string } | null>(null)
const deleting = ref<PelicanQuestionEntry | null>(null)
const loading = ref(false), saving = ref(false), saved = ref(false), conflict = ref(false), error = ref('')
const title = computed(() => t(editor.value ? (editor.value.id ? 'pelicanQuestionBank.edit' : 'pelicanQuestionBank.add') : (deleting.value ? 'pelicanQuestionBank.delete' : 'pelicanQuestionBank.title')))
let generation = 0

onMounted(load)
onUnmounted(() => { generation++ })

function close() { if (!saving.value) emit('close') }
function cancel() { editor.value = null; deleting.value = null; conflict.value = false; error.value = '' }
function edit(entry?: PelicanQuestionEntry) { editor.value = { id: entry?.id ?? '', prompt: entry?.prompt ?? '', criteria: entry?.criteria.join('\n') ?? '' } }

async function load() {
  const current = ++generation
  cancel()
  bank.value = null
  saved.value = false
  loading.value = true
  try {
    const result = await getQuestionBank()
    if (current === generation) bank.value = result
  } catch {
    if (current === generation) error.value = t('pelicanQuestionBank.loadFailed')
  } finally {
    if (current === generation) loading.value = false
  }
}

function nextQuestions(): PelicanQuestionEntry[] | null {
  if (!bank.value) return null
  const questions = bank.value.questions
  if (editor.value) {
    const { id, prompt, criteria } = editor.value
    const entry = { id, prompt: prompt.trim(), criteria: criteria.split('\n').map(line => line.trim()).filter(Boolean) }
    if (!entry.prompt) return null
    return id ? questions.map(q => q.id === id ? entry : q) : [...questions, entry]
  }
  return deleting.value && questions.length > 1 ? questions.filter(q => q.id !== deleting.value?.id) : null
}

async function save() {
  if (saving.value || conflict.value || !bank.value) return
  const questions = nextQuestions()
  if (!questions) return
  const current = generation
  saving.value = true
  error.value = ''
  try {
    const result = await updateQuestionBank({ revision: bank.value.revision, questions })
    if (current !== generation) return
    bank.value = result
    saved.value = true
    cancel()
  } catch (cause) {
    if (current !== generation) return
    const code = extractApiErrorCode(cause)
    conflict.value = code === 'PELICAN_BANK_CONFLICT'
    const messages: Record<string, string> = { PELICAN_BANK_CONFLICT: 'conflict', DUPLICATE_PELICAN_PROMPT: 'duplicate', INVALID_PELICAN_PROMPT: 'invalidPrompt', INVALID_PELICAN_CRITERIA: 'invalidCriteria' }
    error.value = t(`pelicanQuestionBank.${messages[code ?? ''] ?? 'saveFailed'}`)
  } finally {
    if (current === generation) saving.value = false
  }
}
</script>
