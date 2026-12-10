<template>
  <button v-if="visible" type="button" data-testid="new-feature-badge" :data-notice-id="noticeId"
    :aria-label="t('common.dismissNewFeature')" :title="t('common.dismissNewFeature')"
    class="ml-1 inline-flex shrink-0 items-center rounded border border-amber-500 px-1.5 py-0.5 text-xs font-medium leading-tight text-amber-700 hover:bg-amber-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber-500 dark:border-amber-400 dark:text-amber-300 dark:hover:bg-amber-950/40"
    @click.stop.prevent="dismiss" @keydown.enter.stop.prevent="dismiss" @keydown.space.stop.prevent="dismiss">
    {{ t('common.newFeature') }}
  </button>
</template>

<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { isNoticeUserId, useNewFeatureNoticeStore } from '@/stores/newFeatureNotices'
import type { NewFeatureNoticeId } from '@/constants/newFeatureNotices'

const props = defineProps<{ noticeId: NewFeatureNoticeId; userId?: number | null }>()
const { t } = useI18n()
const notices = shallowRef<ReturnType<typeof useNewFeatureNoticeStore> | null>(null)
watch(() => props.userId, id => {
  if (!isNoticeUserId(id)) return
  notices.value ??= useNewFeatureNoticeStore()
  notices.value.loadUser(id)
}, { immediate: true, flush: 'sync' })
const visible = computed(() => isNoticeUserId(props.userId) && !!notices.value &&
  !notices.value.isDismissed(props.userId, props.noticeId))
function dismiss(): void {
  notices.value?.dismiss(props.userId, props.noticeId)
}
</script>
