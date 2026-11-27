<template>
  <section class="mb-5" :aria-busy="busy">
    <button v-if="!opened" type="button" class="btn btn-secondary" @click="open">{{ t('twoFAAdmission.title') }}</button>
    <template v-else>
      <p v-if="error" role="alert" class="text-red-500">{{ error }}</p>
      <fieldset v-if="loaded" :disabled="busy"><OpenAITwoFAAdmissionCard v-model="draft" :groups="groups" /></fieldset>
      <div class="mt-3 flex gap-3">
        <button v-if="loaded" type="button" class="btn btn-primary" :disabled="busy" @click="save">{{ t('common.save') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="opened = false">{{ t('common.close') }}</button>
        <button v-if="!loaded" type="button" class="btn btn-secondary" :disabled="busy" @click="open">{{ t('common.tryAgain') }}</button>
      </div>
      <p v-if="saved" role="status">{{ t('common.saved') }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import { getByPlatform } from '@/api/admin/groups'
import type { Group } from '@/types'
import { defaultOpenAITwoFAAdmissionConfig, openaiTwoFAAdmissionError } from '@/utils/openaiTwoFAAdmission'
import OpenAITwoFAAdmissionCard from './OpenAITwoFAAdmissionCard.vue'

const { t } = useI18n()
const opened = ref(false), busy = ref(false), loaded = ref(false), saved = ref(false)
const error = ref(''), groups = ref<Group[]>([])
const draft = ref(defaultOpenAITwoFAAdmissionConfig())
const endpoint = '/admin/account-ops/token-guard-v2/admission'
async function open() {
  if (busy.value) return
  opened.value = true; busy.value = true; error.value = ''; saved.value = false
  try {
    const [response, available] = await Promise.all([apiClient.get(endpoint), getByPlatform('openai')])
    draft.value = response.data; groups.value = available; loaded.value = true
  } catch { error.value = t('twoFAAdmission.loadFailed') }
  finally { busy.value = false }
}
async function save() {
  if (busy.value) return
  error.value = ''; saved.value = false
  const invalid = openaiTwoFAAdmissionError(draft.value)
  if (invalid) { error.value = t(invalid); return }
  busy.value = true
  try { draft.value = (await apiClient.put(endpoint, draft.value)).data; saved.value = true }
  catch { error.value = t('twoFAAdmission.saveFailed') }
  finally { busy.value = false }
}
</script>
