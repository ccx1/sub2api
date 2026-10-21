<template>
  <fieldset :disabled="disabled" class="space-y-3" data-testid="cps-profile-settings">
    <div class="flex items-center justify-between gap-3">
      <span class="input-label mb-0">{{ t('admin.accounts.openai.cpsProfile.title') }}</span>
      <Toggle :model-value="model !== null" :aria-label="t('admin.accounts.openai.cpsProfile.customize')" @update:model-value="toggleProfile" />
    </div>
    <p class="input-hint">{{ t('admin.accounts.openai.cpsProfile.description') }}</p>
    <template v-if="model !== null">
      <label class="block">
        <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.mode') }}</span>
        <select :value="isCustom ? 'custom' : 'preset'" class="input" @change="changeMode(valueOf($event))">
          <option value="preset">{{ t('admin.accounts.openai.cpsProfile.preset') }}</option>
          <option value="custom">{{ t('admin.accounts.openai.cpsProfile.exactUserAgent') }}</option>
        </select>
      </label>
      <template v-if="preset">
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.client') }}</span>
            <select :value="preset.client" class="input" @change="updatePreset({ client: valueOf($event) as 'desktop' | 'cli' })"><option value="desktop">Desktop</option><option value="cli">CLI</option></select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.platform') }}</span>
            <select :value="preset.platform" class="input" @change="updatePreset({ platform: valueOf($event) as 'macos' | 'linux' | 'windows' })"><option value="macos">macOS</option><option value="windows">Windows</option><option value="linux">Linux</option></select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.architecture') }}</span>
            <select :value="preset.arch ?? ''" class="input" @change="updateOptionalPreset('arch', valueOf($event))"><option value="">{{ t('admin.accounts.openai.cpsProfile.platformDefault') }}</option><option value="arm64">arm64</option><option value="x86_64">x86_64</option></select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.versionMode') }}</span>
            <select :value="preset.versionMode" class="input" @change="updatePreset({ versionMode: valueOf($event) as 'latest' | 'fixed' })"><option value="latest">{{ t('admin.accounts.openai.cpsProfile.latest') }}</option><option value="fixed">{{ t('admin.accounts.openai.cpsProfile.fixed') }}</option></select>
          </label>
          <label v-if="preset.client === 'cli'" class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.cliEntry') }}</span>
            <select :value="preset.cliEntry ?? ''" class="input" @change="updateOptionalPreset('cliEntry', valueOf($event))"><option value="">Core</option><option value="tui">TUI</option><option value="exec">Exec</option></select>
          </label>
          <label v-if="preset.versionMode === 'latest'" class="block">
            <span class="input-label">{{ t('admin.accounts.openai.cpsProfile.versionLag') }}</span>
            <select :value="preset.versionLag ?? 0" class="input" @change="setLag(valueOf($event))"><option value="0">0</option><option v-for="lag in 10" :key="lag" :value="lag">{{ lag }}</option></select>
          </label>
          <label v-if="preset.versionMode === 'fixed'" class="block"><span class="input-label">Core version</span><input :value="preset.codexVersion ?? ''" class="input" @input="updateOptionalPreset('codexVersion', valueOf($event))" /></label>
          <label v-if="preset.versionMode === 'fixed' && preset.client === 'desktop'" class="block"><span class="input-label">Desktop version</span><input :value="preset.desktopVersion ?? ''" class="input" @input="updateOptionalPreset('desktopVersion', valueOf($event))" /></label>
          <label v-if="preset.versionMode === 'fixed' && preset.client === 'desktop'" class="block"><span class="input-label">Desktop build</span><input :value="preset.desktopBuild ?? ''" class="input" @input="updateOptionalPreset('desktopBuild', valueOf($event))" /></label>
        </div>
        <p v-if="preset.versionMode === 'latest'" class="input-hint">{{ t('admin.accounts.openai.cpsProfile.automaticHint') }}</p>
        <p v-if="automaticLimited" class="text-xs text-amber-700 dark:text-amber-400">{{ t('admin.accounts.openai.cpsProfile.automaticLimited') }}</p>
      </template>
      <template v-else-if="custom">
        <label class="block"><span class="input-label">User-Agent</span><textarea :value="custom.userAgent" class="input font-mono text-xs" rows="3" @input="updateCustom('userAgent', valueOf($event))" /></label>
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block"><span class="input-label">originator</span><input :value="custom.originator ?? ''" class="input" @input="updateCustom('originator', valueOf($event))" /></label>
          <label class="block"><span class="input-label">Core version</span><input :value="custom.codexVersion ?? ''" class="input" @input="updateCustom('codexVersion', valueOf($event))" /></label>
        </div>
        <p class="input-hint">{{ t('admin.accounts.openai.cpsProfile.customHint') }}</p>
      </template>
      <details class="space-y-2">
        <summary class="cursor-pointer text-sm text-gray-600 dark:text-gray-300">{{ t('admin.accounts.openai.cpsProfile.advanced') }}</summary>
        <textarea v-model="jsonDraft" class="input mt-2 font-mono text-xs" rows="7" :aria-label="t('admin.accounts.openai.cpsProfile.advanced')" @input="jsonDirty = true" />
        <button type="button" class="btn btn-secondary" @click="applyJSON">{{ t('admin.accounts.openai.cpsProfile.applyJSON') }}</button>
      </details>
    </template>
    <p v-if="error" class="text-xs text-red-600 dark:text-red-400" role="alert">{{ t(error) }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { DEFAULT_OPENAI_CPS_PROFILE, changeOpenAICPSPreset, parseOpenAICPSProfile, validateOpenAICPSProfile, type OpenAICPSProfile, type OpenAICPSPresetProfile, type OpenAICPSCustomProfile } from '@/utils/openaiCPSProfile'

defineProps<{ disabled?: boolean }>()
const model = defineModel<OpenAICPSProfile | null>({ default: null })
const error = defineModel<string | null>('error', { default: null })
const { t } = useI18n()
const jsonDraft = ref('')
const jsonDirty = ref(false)
const isCustom = computed(() => model.value !== null && 'mode' in model.value)
const preset = computed(() => model.value && !('mode' in model.value) ? model.value : null)
const custom = computed(() => model.value && 'mode' in model.value ? model.value : null)
const automaticLimited = computed(() => preset.value?.client === 'desktop' && preset.value.versionMode === 'latest' && preset.value.platform === 'macos' && preset.value.arch === 'x86_64')
const valueOf = (event: Event) => (event.target as HTMLInputElement).value

function toggleProfile(enabled: boolean) { jsonDirty.value = false; model.value = enabled ? { ...DEFAULT_OPENAI_CPS_PROFILE } : null }
function changeMode(mode: string) { jsonDirty.value = false; model.value = mode === 'custom' ? { mode: 'custom', userAgent: '' } : { ...DEFAULT_OPENAI_CPS_PROFILE } }
function updatePreset(patch: Partial<OpenAICPSPresetProfile>) { if (preset.value) model.value = changeOpenAICPSPreset(preset.value, patch) }
function updateOptionalPreset(key: keyof OpenAICPSPresetProfile, value: string) {
  if (!preset.value) return
  const next = { ...preset.value } as Record<string, unknown>
  if (value) next[key] = value; else delete next[key]
  model.value = next as OpenAICPSPresetProfile
}
function setLag(value: string) { if (!preset.value) return; const next = { ...preset.value }; if (Number(value)) next.versionLag = Number(value); else delete next.versionLag; model.value = next }
function updateCustom(key: keyof OpenAICPSCustomProfile, value: string) {
  if (!custom.value) return
  const next = { ...custom.value } as Record<string, unknown>
  if (value || key === 'userAgent') next[key] = value; else delete next[key]
  model.value = next as OpenAICPSCustomProfile
}
function applyJSON() {
  try { model.value = parseOpenAICPSProfile(JSON.parse(jsonDraft.value)); jsonDirty.value = false; error.value = null }
  catch (problem) { error.value = problem instanceof Error && problem.message.startsWith('admin.') ? problem.message : 'admin.accounts.openai.cpsProfile.invalidJSON' }
}
watch(model, value => {
  if (!jsonDirty.value) jsonDraft.value = JSON.stringify(value ?? DEFAULT_OPENAI_CPS_PROFILE, null, 2)
  error.value = jsonDirty.value ? 'admin.accounts.openai.cpsProfile.unappliedJSON' : value ? validateOpenAICPSProfile(value) : null
}, { immediate: true, deep: true })
watch(jsonDirty, dirty => { if (dirty) error.value = 'admin.accounts.openai.cpsProfile.unappliedJSON' })
</script>
