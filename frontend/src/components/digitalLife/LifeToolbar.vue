<template>
  <div class="life-tools">
    <LocaleSwitcher />
    <button
      v-if="motion"
      data-motion
      type="button"
      :aria-pressed="paused"
      :title="paused ? t('digitalLife.play') : t('digitalLife.pause')"
      :aria-label="paused ? t('digitalLife.play') : t('digitalLife.pause')"
      @click="$emit('update:paused', !paused)"
    >
      <Icon v-if="paused" name="play" size="sm" />
      <span v-else class="life-pause" aria-hidden="true"></span>
    </button>
    <button
      type="button"
      :aria-label="dark ? t('home.switchToLight') : t('home.switchToDark')"
      :title="dark ? t('home.switchToLight') : t('home.switchToDark')"
      @click="$emit('theme')"
    >
      <Icon :name="dark ? 'sun' : 'moon'" />
    </button>
    <slot />
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
defineProps<{ dark: boolean; paused: boolean; motion: boolean }>()
defineEmits<{ 'update:paused': [paused: boolean]; theme: [] }>()
const { t } = useI18n()
</script>
