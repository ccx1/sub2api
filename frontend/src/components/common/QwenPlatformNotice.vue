<script setup lang="ts">
import { useI18n } from 'vue-i18n'
defineProps<{ userId?: number }>()
const { t } = useI18n()
</script>
<template><p class="input-hint">{{ t('common.qwenPlatformHint') }}</p></template>
