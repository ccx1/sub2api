<template>
  <fieldset :disabled="disabled" class="space-y-3">
    <legend class="input-label">{{ t('apiKeyAccountPolicy.title') }}</legend>
    <p class="input-hint">{{ t('apiKeyAccountPolicy.hint') }}</p>
    <div class="flex flex-wrap gap-2" data-test="account-selection">
      <button v-for="id in modelValue" :key="id" type="button" class="btn btn-secondary btn-sm" :aria-label="t('apiKeyAccountPolicy.remove', { id })" @click="toggle(id)">
        #{{ id }} ×
      </button>
      <span v-if="!modelValue.length" class="text-sm text-gray-500">{{ t('apiKeyAccountPolicy.unrestricted') }}</span>
    </div>
    <button type="button" class="btn btn-secondary btn-sm" :aria-expanded="expanded" data-test="account-picker-toggle" @click="expand">
      {{ t('apiKeyAccountPolicy.choose') }}
    </button>
    <div v-if="expanded" class="space-y-2 rounded border border-gray-200 p-3 dark:border-dark-600">
      <label class="block">
        <span class="sr-only">{{ t('apiKeyAccountPolicy.search') }}</span>
        <input v-model="search" type="search" class="input" :placeholder="t('apiKeyAccountPolicy.search')" data-test="account-search" />
      </label>
      <p v-if="loading" role="status" class="input-hint">{{ t('common.loading') }}</p>
      <div v-else-if="error" role="alert" class="text-sm text-red-600">
        {{ error }} <button type="button" class="btn btn-secondary btn-sm" @click="load">{{ t('common.retry') }}</button>
      </div>
      <p v-else-if="!items.length" class="input-hint">{{ t('apiKeyAccountPolicy.empty') }}</p>
      <label v-for="account in items" :key="account.id" class="flex min-w-0 items-center gap-2 text-sm">
        <input type="checkbox" :checked="modelValue.includes(account.id)" :disabled="disabled || (!modelValue.includes(account.id) && modelValue.length >= 200)" :data-account-id="account.id" @change="toggle(account.id)" />
        <span class="truncate">#{{ account.id }} {{ account.name }} · {{ account.platform }} · {{ account.status }}</span>
      </label>
      <div class="flex items-center justify-between gap-2">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || page <= 1" data-test="account-prev" @click="changePage(-1)">{{ t('apiKeyAccountPolicy.previous') }}</button>
        <span class="text-xs">{{ page }} / {{ pages }}</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || page >= pages" data-test="account-next" @click="changePage(1)">{{ t('common.next') }}</button>
      </div>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AccountListItem } from '@/types'

const props = defineProps<{ modelValue: number[]; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: number[]] }>()
const { t } = useI18n()
const expanded = ref(false), search = ref(''), page = ref(1), total = ref(0)
const items = ref<AccountListItem[]>([]), loading = ref(false), error = ref('')
const pages = computed(() => Math.max(1, Math.ceil(total.value / 20)))
let generation = 0
let controller: AbortController | undefined

onUnmounted(() => { generation++; controller?.abort() })
watch(search, () => { page.value = 1; void load() })

function toggle(id: number) {
  if (props.disabled) return
  const selected = props.modelValue.includes(id)
  if (!selected && props.modelValue.length >= 200) return
  emit('update:modelValue', selected ? props.modelValue.filter(value => value !== id) : [...props.modelValue, id])
}

function expand() {
  expanded.value = !expanded.value
  if (expanded.value) void load()
}

function changePage(delta: number) {
  page.value += delta
  void load()
}

async function load() {
  const current = ++generation
  controller?.abort()
  controller = new AbortController()
  loading.value = true
  error.value = ''
  items.value = []
  try {
    const result = await adminAPI.accounts.list(page.value, 20, { search: search.value, lite: 'true' }, { signal: controller.signal })
    if (current !== generation) return
    items.value = result.items
    total.value = result.total
  } catch (cause) {
    if (current === generation) error.value = extractApiErrorMessage(cause, t('apiKeyAccountPolicy.loadFailed'))
  } finally {
    if (current === generation) loading.value = false
  }
}
</script>
