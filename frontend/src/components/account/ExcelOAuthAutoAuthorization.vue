<template>
  <fieldset class="space-y-3 border-t border-gray-200 pt-3 dark:border-dark-600" :disabled="busy" data-testid="excel-auto-authorization">
    <legend class="text-sm font-medium">{{ t('admin.accounts.excelAuto.title') }}</legend>
    <p class="input-hint">{{ t('admin.accounts.excelAuto.hint') }}</p>
    <label class="flex gap-2 text-sm"><input v-model="enabled" type="checkbox" />{{ t('admin.accounts.excelAuto.enabled') }}</label>
    <div v-if="enabled" class="grid gap-3 sm:grid-cols-2">
      <label><span class="input-label">{{ t('admin.accounts.excelAuto.email') }}</span><input v-model="email" type="email" autocomplete="off" class="input" /></label>
      <label><span class="input-label">{{ t('admin.accounts.excelAuto.password') }}</span><input v-model="password" type="password" autocomplete="new-password" class="input" /></label>
      <label class="sm:col-span-2"><span class="input-label">{{ t('admin.accounts.excelAuto.totp') }}</span><input v-model="totp" type="password" autocomplete="new-password" class="input" /></label>
    </div>
    <p v-if="message" role="status" class="break-words text-xs">{{ message }}</p>
    <p v-if="task" class="text-xs" data-testid="excel-auto-task">{{ t('admin.accounts.excelAuto.task') }}: {{ task.status }} / {{ task.stage }}</p>
    <div class="flex gap-2"><button type="button" class="btn btn-secondary" @click="refresh">{{ t('common.refresh') }}</button><button type="button" class="btn btn-primary" :disabled="enabled && (!email.trim() || !password)" @click="save">{{ t('common.save') }}</button></div>
  </fieldset>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { configureExcelOAuthLogin, getExcelOAuthTask, getExcelOAuthLoginState, type ExcelOAuthTask } from '@/api/admin/excelOAuth'
const props = defineProps<{ accountId: number; active: boolean }>()
const { t } = useI18n()
const enabled = ref(false), email = ref(''), password = ref(''), totp = ref(''), busy = ref(false), message = ref('')
const task = ref<ExcelOAuthTask | null>(null)
let generation = 0
let controller: AbortController | undefined
function clear() { generation++; controller?.abort(); email.value = ''; password.value = ''; totp.value = ''; enabled.value = false; task.value = null; busy.value = false; message.value = '' }
async function refresh() {
  if (!props.active || busy.value) return
  const current = ++generation; controller?.abort(); controller = new AbortController(); busy.value = true
  try {
    const [result, config] = await Promise.all([getExcelOAuthTask(props.accountId, controller.signal), getExcelOAuthLoginState(props.accountId, controller.signal)])
    if (current === generation) { task.value = result; enabled.value = config.enabled; email.value = config.email }
  }
  catch { if (current === generation) message.value = t('admin.accounts.excelAuto.failed') }
  finally { if (current === generation) busy.value = false }
}
async function save() {
  if (!props.active || busy.value) return
  const current = ++generation; busy.value = true; message.value = ''
  try {
    await configureExcelOAuthLogin(props.accountId, { enabled: enabled.value, email: email.value.trim(), password: password.value, totp_secret: totp.value.trim() })
    if (current === generation) { password.value = ''; totp.value = ''; message.value = t('admin.accounts.excelAuto.saved') }
  } catch { if (current === generation) message.value = t('admin.accounts.excelAuto.failed') }
  finally { if (current === generation) busy.value = false }
}
watch(() => [props.accountId, props.active], () => { clear(); if (props.active) void refresh() }, { immediate: true })
onBeforeUnmount(clear)
</script>
