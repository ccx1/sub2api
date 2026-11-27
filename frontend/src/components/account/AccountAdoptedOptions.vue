<template>
  <section class="space-y-3" :aria-disabled="disabled">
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
      <QwenVideoSettings v-if="platform === 'qwen' && model.videos === true" :model-value="videoProtocol" :disabled="disabled" @update:model-value="set('qwen_video_protocol', $event)" />
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import ProbePenaltySettings from './ProbePenaltySettings.vue'
import QwenVideoSettings from './QwenVideoSettings.vue'
const props = defineProps<{platform: string; type: string; disabled?: boolean}>()
const model = defineModel<Record<string, unknown>>({required: true})
const {t} = useI18n()
const domesticPlatforms = ['deepseek', 'qwen', 'kimi', 'zhipu', 'minimax']
const penalty = computed(() => model.value.probe_penalty as {enabled: boolean; minimum_charge: number} ?? {enabled: false, minimum_charge: 0})
const videoProtocol = computed(() => (model.value.qwen_video_protocol as 'openai' | 'dashscope' | 'fixed_duration') || 'openai')
function checked(event: Event) { return (event.target as HTMLInputElement).checked }
function set(key: string, value: unknown) {
  if (props.disabled) return
  const changed = key === 'videos' || key === 'qwen_video_protocol' ? {[`${key}_modified`]:true} : {}
  model.value = {...model.value, ...changed, [key]: value}
}
</script>
