<template>
  <BaseDialog :show="true" :title="t('modelTrace.tab')" width="wide" @close="emit('close')">
    <p class="mb-4 text-sm font-medium">{{ account.name }}</p>
    <p v-if="error" role="alert" class="mb-4 text-sm text-red-600">{{ error }}</p>
    <p v-if="loading" class="mb-4 text-sm text-gray-500">{{ t('common.loading') }}</p>
    <ModelTracePanel :account="account" :model-id="modelId" :model-options="modelOptions" :reasoning-levels="reasoningLevels" @update:model-id="modelId = $event" />
  </BaseDialog>
</template>
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ModelTracePanel from './ModelTracePanel.vue'
import { getAvailableModels, getModelReasoning } from '@/api/admin/accounts'
import type { Account } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ account: Account }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const modelId = ref(''), modelOptions = ref<Array<{ value: string; label: string }>>([]), reasoningLevels = ref<string[]>([])
const loading = ref(false), error = ref('')
let alive = true, sequence = 0
onMounted(async () => {
  loading.value = true
  try {
    const models = await getAvailableModels(props.account.id)
    if (!alive) return
    modelOptions.value = models.map(model => ({ value: model.id, label: model.display_name || model.id }))
    modelId.value = models[0]?.id ?? ''
  } catch (failure) { if (alive) error.value = extractApiErrorMessage(failure, t('modelTrace.requestFailed')) }
  finally { if (alive) loading.value = false }
})
watch(modelId, async id => {
  const current = ++sequence; reasoningLevels.value = []
  if (!id.trim()) return
  try {
    const result = await getModelReasoning(props.account.id, id)
    if (alive && current === sequence) reasoningLevels.value = result.supported_reasoning_levels ?? []
  } catch { /* 无推理档位元数据时仍允许使用供应商默认值。 */ }
})
onBeforeUnmount(() => { alive = false; sequence++ })
</script>
