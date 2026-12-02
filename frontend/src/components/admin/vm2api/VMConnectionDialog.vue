<template>
  <BaseDialog
    :show="show"
    :title="t(connection ? 'vm2api.editConnection' : 'vm2api.addConnection')"
    width="wide"
    :close-on-escape="!saving"
    :show-close-button="!saving"
    @close="close"
  >
    <form id="vm-connection-form" class="space-y-4" @submit.prevent="save">
      <fieldset :disabled="saving" class="grid min-w-0 gap-4 sm:grid-cols-2">
        <label class="block">
          <span class="input-label">{{ t('vm2api.provider') }}</span>
          <select v-model="provider" data-testid="hosting-provider" class="input" :disabled="!!connection">
            <option value="vm2api">{{ t('vm2api.providers.vm2api') }}</option>
            <option value="cps">{{ t('vm2api.providers.cps') }}</option>
            <option v-if="!externalHostingProvider(provider)" :value="provider" disabled>{{ t('vm2api.unknownProvider') }}</option>
          </select>
          <span v-if="connection" class="input-hint">{{ t('vm2api.providerImmutable') }}</span>
        </label>
        <label class="block">
          <span class="input-label">{{ t('vm2api.name') }}</span>
          <input v-model="form.name" data-testid="vm-name" class="input" required maxlength="200" />
        </label>
        <label class="block">
          <span class="input-label">{{ t('vm2api.address') }}</span>
          <input v-model="form.base_url" data-testid="vm-address" class="input" type="url" required :placeholder="isCPS ? 'https://cps.example.com' : 'http://vm2api:8787'" />
        </label>
        <label class="block">
          <span class="input-label">{{ t(isCPS ? 'vm2api.cpsAdminKey' : 'vm2api.managementKey') }}</span>
          <input
            v-model="form.management_key"
            data-testid="vm-key"
            type="password"
            autocomplete="new-password"
            class="input"
            :required="!form.management_key_set"
            :placeholder="form.management_key_set ? t('vm2api.keyPreserve') : ''"
          />
          <span v-if="form.management_key_set" class="mt-1 block text-xs text-gray-500 dark:text-gray-400">{{ t('vm2api.keyPreserve') }}</span>
          <span v-if="isCPS" class="input-hint">{{ t('vm2api.cpsAdminKeyHint') }}</span>
        </label>
        <label v-if="!isCPS" class="block">
          <span class="input-label">{{ t('vm2api.tenant') }}</span>
          <input v-model="form.tenant_user_id" data-testid="vm-tenant" class="input" required />
        </label>
        <label v-if="!isCPS" class="block">
          <span class="input-label">{{ t('vm2api.runtime') }}</span>
          <select v-model="form.runtime_type" data-testid="vm-runtime" class="input">
            <option value="docker">Docker</option>
            <option value="kvm">KVM</option>
          </select>
        </label>
        <label v-if="!isCPS" class="block">
          <span class="input-label">{{ t('vm2api.proxy') }}</span>
          <input v-model="form.proxy_id" data-testid="vm-proxy" class="input" />
        </label>
        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200">
          <input v-model="form.enabled" data-testid="vm-enabled" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-primary-600" />
          {{ t('vm2api.enabled') }}
        </label>
      </fieldset>
      <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    </form>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
        <button type="submit" form="vm-connection-form" data-testid="vm-save" class="btn btn-primary" :disabled="saving">
          {{ t(saving ? 'common.saving' : 'common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { vm2apiAPI, type VM2APIConnection } from '@/api/admin/vm2api'
import { externalHostingProvider } from '@/utils/externalHosting'

const props = defineProps<{ show: boolean; connection: VM2APIConnection | null }>()
const emit = defineEmits<{ close: []; saved: [connection: VM2APIConnection] }>()
const { t } = useI18n()
const saving = ref(false)
const error = ref('')
const blank = (): VM2APIConnection => ({
  provider: 'vm2api',
  id: '', name: '', base_url: '', management_key: '', management_key_set: false,
  tenant_user_id: '', runtime_type: 'docker', proxy_id: '', enabled: true
})
const form = ref(blank())
const provider = computed({ get: () => form.value.provider ?? 'vm2api', set: value => { form.value.provider = value } })
const isCPS = computed(() => provider.value === 'cps')

watch(() => props.show, show => {
  if (show) {
    form.value = props.connection ? { ...props.connection, management_key: '' } : blank()
    error.value = ''
  } else {
    form.value = blank()
  }
}, { immediate: true })

function close() {
  if (!saving.value) emit('close')
}

function validationError(): string {
  if (!externalHostingProvider(provider.value)) return t('vm2api.unknownProvider')
  if (!form.value.name.trim()) return t('vm2api.nameRequired')
  try {
    const url = new URL(form.value.base_url.trim())
    if (!['http:', 'https:'].includes(url.protocol)) return t('vm2api.addressInvalid')
  } catch {
    return t('vm2api.addressInvalid')
  }
  if (!isCPS.value && !form.value.tenant_user_id?.trim()) return t('vm2api.tenantRequired')
  if (!form.value.management_key_set && !form.value.management_key?.trim()) return t('vm2api.keyRequired')
  return ''
}

async function save() {
  if (saving.value) return
  error.value = validationError()
  if (error.value) return
  const payload = { ...form.value, name: form.value.name.trim(), base_url: form.value.base_url.trim(), tenant_user_id: form.value.tenant_user_id?.trim() || '', proxy_id: form.value.proxy_id?.trim() || '' }
  if (isCPS.value) Object.assign(payload, { tenant_user_id: '', runtime_type: 'docker', proxy_id: '' })
  if (!payload.management_key?.trim()) delete payload.management_key
  saving.value = true
  try {
    const saved = await vm2apiAPI.saveConnection(payload)
    emit('saved', { ...saved, management_key: undefined, management_key_set: saved.management_key_set || !!payload.management_key || form.value.management_key_set })
    form.value.management_key = ''
  } catch (cause) {
    error.value = (cause as Error)?.message || t('vm2api.saveFailed')
  } finally {
    saving.value = false
  }
}
</script>
