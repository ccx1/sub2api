<template>
  <BaseDialog :show="method !== null" :title="t('uidPayment.help.title')" close-on-click-outside @close="emit('close')">
    <ol class="space-y-3 text-sm leading-6">
      <li>{{ t('uidPayment.help.prepare') }}</li>
      <li>{{ t('uidPayment.help.order') }}</li>
      <li>{{ t(method === 'okx_pay' ? 'uidPayment.help.okx' : 'uidPayment.help.binance') }}</li>
      <li>{{ t('uidPayment.help.confirm') }}</li>
    </ol>
    <p class="mt-4 rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-950 dark:text-amber-200">{{ t('uidPayment.help.warning') }}</p>
    <div class="mt-4 flex flex-wrap gap-3">
      <a v-for="app in apps" :key="app.name" :href="app.url" target="_blank" rel="noopener noreferrer" class="btn btn-secondary">{{ t('uidPayment.help.download', { name: app.name }) }}</a>
    </div>
    <template #footer><button type="button" class="btn btn-primary" @click="emit('close')">{{ t('common.close') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
defineProps<{ method: 'binance_pay' | 'okx_pay' | null }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const apps = [{ name: 'Binance', url: 'https://www.binance.com/download' }, { name: 'OKX', url: 'https://www.okx.com/download' }]
</script>
