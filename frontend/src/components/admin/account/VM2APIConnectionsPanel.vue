<template>
  <details class="min-w-0 rounded-lg border border-gray-200 p-3 dark:border-dark-700" @toggle="open">
    <summary class="cursor-pointer text-sm font-medium">{{ t('vm2api.connectionsTitle') }}</summary>
    <div class="mt-4 space-y-4">
      <p v-if="loading" role="status">{{ t('common.loading') }}</p>
      <div v-for="item in connections" :key="item.id" class="space-y-3 border-b border-gray-200 pb-4 dark:border-dark-700">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block"><span class="input-label">{{ t('vm2api.name') }}</span><input v-model="item.name" class="input" :disabled="busy" /></label>
          <label class="block"><span class="input-label">{{ t('vm2api.address') }}</span><input v-model="item.base_url" class="input" :disabled="busy" placeholder="http://vm2api:8787" /></label>
          <label class="block"><span class="input-label">{{ t('vm2api.managementKey') }}</span><input v-model="item.management_key" type="password" autocomplete="new-password" class="input" :disabled="busy" :placeholder="item.management_key_set ? t('vm2api.keyPreserve') : ''" /></label>
          <label class="block"><span class="input-label">{{ t('vm2api.tenant') }}</span><input v-model="item.tenant_user_id" class="input" :disabled="busy" /></label>
          <label class="block"><span class="input-label">{{ t('vm2api.runtime') }}</span><select v-model="item.runtime_type" class="input" :disabled="busy"><option value="docker">Docker</option><option value="kvm">KVM</option></select></label>
          <label class="block"><span class="input-label">{{ t('vm2api.proxy') }}</span><input v-model="item.proxy_id" class="input" :disabled="busy" /></label>
        </div>
        <div class="flex flex-wrap items-center gap-3"><label class="flex items-center gap-2 text-sm"><input v-model="item.enabled" type="checkbox" :disabled="busy" />{{ t('vm2api.enabled') }}</label><button type="button" class="btn btn-secondary" :disabled="busy" @click="test(item.id)">{{ t('vm2api.test') }}</button></div>
      </div>
      <p v-if="error" role="alert" class="break-words text-sm text-red-600">{{ error }}</p>
      <p v-if="message" role="status" class="text-sm text-green-600">{{ message }}</p>
      <div class="flex flex-wrap gap-3"><button type="button" class="btn btn-secondary" :disabled="busy || loading || !loaded" @click="add">{{ t('vm2api.addConnection') }}</button><button type="button" class="btn btn-primary" :disabled="busy || loading || !loaded" @click="save">{{ t('common.save') }}</button><button v-if="!loaded && !loading" type="button" class="btn btn-secondary" @click="load">{{ t('common.tryAgain') }}</button></div>
    </div>
  </details>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { vm2apiAPI, type VM2APIConnection } from '@/api/admin/vm2api'
const { t } = useI18n()
const connections = ref<VM2APIConnection[]>([])
const loaded = ref(false), loading = ref(false), busy = ref(false), error = ref(''), message = ref('')
function open(event: Event) { if ((event.target as HTMLDetailsElement).open && !loaded.value) void load() }
async function load() {
  loading.value = true; error.value = ''
  try { connections.value = await vm2apiAPI.connections(); loaded.value = true }
  catch (cause) { error.value = (cause as Error).message }
  finally { loading.value = false }
}
function add() { connections.value.push({ id: crypto.randomUUID(), name: '', base_url: '', management_key_set: false, tenant_user_id: '', runtime_type: 'docker', proxy_id: '', enabled: true }) }
async function save() {
  busy.value = true; error.value = ''; message.value = ''
  try {
    for (let index = 0; index < connections.value.length; index++) connections.value[index] = await vm2apiAPI.saveConnection(connections.value[index]!)
    message.value = t('vm2api.saved')
  }
  catch (cause) { error.value = (cause as Error).message }
  finally { busy.value = false }
}
async function test(id: string) {
  busy.value = true; error.value = ''; message.value = ''
  try { await vm2apiAPI.testConnection(id); message.value = t('vm2api.testPassed') }
  catch (cause) { error.value = (cause as Error).message }
  finally { busy.value = false }
}
</script>
