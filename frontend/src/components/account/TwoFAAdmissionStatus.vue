<template>
  <p v-if="state" class="text-xs text-amber-700 dark:text-amber-300" data-testid="two-fa-admission-status">
    {{ t(label, { count: state.pass_streak || 0, required: state.policy?.pass_count || 0 }) }}
    <span v-if="state.isolation_streak"> · {{ t('twoFAAdmission.streak29', { count: state.isolation_streak, required: state.policy?.isolation_count || 0 }) }}</span>
  </p>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ value?: unknown }>()
const { t } = useI18n()
const state = computed(() => {
  const value = props.value as { phase?: string; pass_streak?: number; isolation_streak?: number; policy?: { pass_count?: number; isolation_count?: number } } | null
  return value && ['pending', 'passed', 'isolated', 'isolation_pending', 'manual_override'].includes(value.phase || '') ? value : null
})
const label = computed(() => `twoFAAdmission.${state.value?.phase === 'isolation_pending' ? 'isolationPending' : state.value?.phase}`)
</script>
