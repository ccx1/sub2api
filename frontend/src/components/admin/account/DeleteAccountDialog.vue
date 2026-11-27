<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accounts.deleteAccount')"
    width="narrow"
    :close-on-escape="!loading"
    :show-close-button="!loading"
    @close="cancel"
  >
    <div class="space-y-4">
      <p class="text-sm text-gray-600 dark:text-gray-400">{{ message }}</p>
      <label class="flex items-start gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          v-model="deleteProxy"
          type="checkbox"
          :disabled="loading"
          class="mt-0.5 h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
          aria-describedby="delete-account-proxy-hint"
        />
        <span>{{ t('admin.accounts.deleteWithProxy') }}</span>
      </label>
      <p id="delete-account-proxy-hint" class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.deleteWithProxyHint') }}
      </p>
    </div>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="cancel">
          {{ t('common.cancel') }}
        </button>
        <button type="button" class="btn btn-danger" :disabled="loading" @click="confirm">
          {{ t(loading ? 'common.submitting' : 'common.delete') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'

const props = defineProps<{ show: boolean; message: string; loading: boolean }>()
const emit = defineEmits<{ confirm: [deleteProxy: boolean]; cancel: [] }>()
const { t } = useI18n()
const deleteProxy = ref(false)

watch(() => props.show, (show) => {
  if (show) deleteProxy.value = false
})

const cancel = () => { if (!props.loading) emit('cancel') }
const confirm = () => { if (!props.loading) emit('confirm', deleteProxy.value) }
</script>
