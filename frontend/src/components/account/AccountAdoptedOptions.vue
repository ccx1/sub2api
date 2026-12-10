<template>
  <section class="space-y-3" :aria-disabled="disabled">
    <label v-if="platform === 'grok'" class="block text-sm">
      <input type="checkbox" :checked="model.grok_skip_server_error_pause === true" :disabled="disabled" data-testid="grok-skip-server-error-pause-toggle" @change="set('grok_skip_server_error_pause', checked($event))" />{{ t('admin.accounts.grokSkipServerErrorPause.title') }}
      <span class="input-hint block">{{ t('admin.accounts.grokSkipServerErrorPause.hint') }}</span>
    </label>
    <CostGuardSettingsFields v-if="allowCostGuard !== false" :model-value="costGuard" :disabled="disabled" @update:model-value="set('upstream_cost_guard', $event)" />
    <label v-if="platform === 'anthropic' && type === 'apikey'" class="block text-sm">
      <input type="checkbox" :checked="model.claude_tool_text_recovery === true" :disabled="disabled || model.anthropic_payload_passthrough === true" data-testid="claude-tool-text-recovery" @change="set('claude_tool_text_recovery', checked($event))" />{{ t('ranxiManagement.claudeRecovery') }}
      <span class="input-hint block">{{ t('ranxiManagement.claudeRecoveryHint') }}</span>
    </label>
    <label v-if="platform === 'anthropic' && type === 'apikey'" class="block text-sm">
      <input type="checkbox" :checked="model.anthropic_payload_passthrough === true" :disabled="disabled" data-testid="anthropic-payload-passthrough" @change="set('anthropic_payload_passthrough', checked($event))" />{{ t('admin.accounts.anthropic.rawPayloadTitle') }}
      <span class="input-hint block">{{ t('admin.accounts.anthropic.rawPayloadHint') }}</span>
    </label>
    <label v-if="platform === 'anthropic' && type === 'apikey'" class="block text-sm">
      <input type="checkbox" :checked="model.cache_ttl_billing_from_request === true" :disabled="disabled" data-testid="request-cache-ttl" @change="set('cache_ttl_billing_from_request', checked($event))" /> {{ t('ranxiManagement.clientTTL') }}
      <span class="input-hint block">{{ t('ranxiManagement.clientTTLHint') }}</span>
    </label>
    <ProbePenaltySettings v-if="platform === 'anthropic'" :model-value="penalty" :disabled="disabled" @update:model-value="set('probe_penalty', $event)" />
    <label v-if="type === 'apikey' && domesticPlatforms.includes(platform)" class="block text-sm">
      <input type="checkbox" :checked="model.domestic_route_auto_schedule === true" :disabled="disabled" data-testid="domestic-route-probe" @change="set('domestic_route_auto_schedule', checked($event))" /> {{ t('ranxiManagement.domesticProbe') }}
      <span class="input-hint block">{{ t('ranxiManagement.domesticProbeHint') }}</span>
    </label>
    <template v-if="type === 'apikey' && ['openai', 'qwen'].includes(platform)">
      <label class="block text-sm"><input type="checkbox" :checked="model.videos === true" :disabled="disabled" data-testid="openai-videos-capability" @change="set('videos', checked($event))" /> OpenAI Videos</label>
      <label v-if="platform === 'openai' && model.videos === true" class="block text-sm">
        <span class="input-label">{{ t('ranxiManagement.videoCreatePath') }}</span>
        <select :value="model.openai_video_create_path || '/v1/videos'" :disabled="disabled" class="input" data-testid="openai-video-create-path" @change="set('openai_video_create_path', ($event.target as HTMLSelectElement).value)">
          <option value="/v1/videos">/v1/videos</option><option value="/v1/videos/generations">/v1/videos/generations</option>
        </select>
        <span class="input-hint block">{{ t('ranxiManagement.videoCreatePathHint') }}</span>
      </label>
      <QwenVideoSettings v-if="platform === 'qwen' && model.videos === true" :model-value="videoProtocol" :disabled="disabled" @update:model-value="set('qwen_video_protocol', $event)" />
    </template>
    <section v-if="type === 'apikey' && poolErrorGuardPlatforms.includes(platform)" class="space-y-2">
      <label v-if="poolEnabled == null" class="block text-sm">
        <span class="input-label">{{ t('admin.accounts.poolMode') }}</span>
        <select :value="model.pool_mode === undefined ? 'preserve' : model.pool_mode ? 'enabled' : 'disabled'" :disabled="disabled" class="input" data-testid="adopted-pool-mode" @change="setPoolMode(($event.target as HTMLSelectElement).value)">
          <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option><option value="enabled">{{ t('common.enabled') }}</option><option value="disabled">{{ t('common.disabled') }}</option>
        </select>
      </label>
      <PoolErrorGuardFields v-if="poolEnabled === true || (poolEnabled == null && model.pool_mode !== false)" :model-value="poolGuard" :disabled="disabled" :user-id="userId" @update:model-value="set('pool_error_guard', $event)" />
      <p v-if="poolEnabled == null" class="input-hint">{{ t('admin.accounts.poolErrorGuard.preserveHint') }}</p>
    </section>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import ProbePenaltySettings from './ProbePenaltySettings.vue'
import QwenVideoSettings from './QwenVideoSettings.vue'
import CostGuardSettingsFields from './CostGuardSettingsFields.vue'
import type { CostGuardConfig } from '@/api/admin/costGuard'
import PoolErrorGuardFields from './PoolErrorGuardFields.vue'
import { poolErrorGuardPlatforms, readPoolErrorGuard, type PoolErrorGuardConfig } from '@/utils/poolErrorGuard'
const props = defineProps<{platform: string; type: string; disabled?: boolean; allowCostGuard?: boolean; poolEnabled?: boolean | null; userId?: number | null}>()
const model = defineModel<Record<string, unknown>>({required: true})
const {t} = useI18n()
const domesticPlatforms = ['deepseek', 'qwen', 'kimi', 'zhipu', 'minimax']
const penalty = computed(() => model.value.probe_penalty as {enabled: boolean; minimum_charge: number} ?? {enabled: false, minimum_charge: 0})
const videoProtocol = computed(() => (model.value.qwen_video_protocol as 'openai' | 'dashscope' | 'fixed_duration') || 'openai')
const costGuard = computed(() => model.value.upstream_cost_guard as CostGuardConfig | undefined)
const poolGuard = computed(() => model.value.pool_error_guard as PoolErrorGuardConfig ?? readPoolErrorGuard())
function checked(event: Event) { return (event.target as HTMLInputElement).checked }
function setPoolMode(value: string) {
  if (props.disabled) return
  if (value !== 'preserve') { set('pool_mode', value === 'enabled'); return }
  const next = { ...model.value }
  delete next.pool_mode; next.pool_mode_modified = true
  model.value = next
}
function set(key: string, value: unknown) {
  if (props.disabled) return
  const changed = ['videos', 'qwen_video_protocol', 'openai_video_create_path', 'pool_mode', 'pool_error_guard', 'upstream_cost_guard', 'grok_skip_server_error_pause', 'anthropic_payload_passthrough', 'claude_tool_text_recovery'].includes(key) ? {[`${key}_modified`]:true} : {}
  if (key === 'anthropic_payload_passthrough' && value === true && model.value.claude_tool_text_recovery === true) {
    model.value = {...model.value, ...changed, [key]: value, claude_tool_text_recovery: false, claude_tool_text_recovery_modified: true}
    return
  }
  model.value = {...model.value, ...changed, [key]: value}
}
</script>
