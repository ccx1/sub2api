import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { NewFeatureNoticeId } from '@/constants/newFeatureNotices'

const STORAGE_PREFIX = 'sub2api:new-feature-notices:v1:'
export const isNoticeUserId = (id: number | null | undefined): id is number =>
  typeof id === 'number' && Number.isSafeInteger(id) && id > 0

export const useNewFeatureNoticeStore = defineStore('newFeatureNotices', () => {
  const dismissedByUser = ref<Record<string, string[]>>({})

  function loadUser(id: number | null | undefined): void {
    if (!isNoticeUserId(id) || dismissedByUser.value[id] !== undefined) return
    let dismissed: string[] = []
    try {
      const raw = localStorage.getItem(`${STORAGE_PREFIX}${id}`)
      const parsed: unknown = raw ? JSON.parse(raw) : []
      if (Array.isArray(parsed)) dismissed = [...new Set(parsed.filter((item): item is string => typeof item === 'string'))]
    } catch {
      // 偏好损坏或存储不可用时仍展示提示。
    }
    dismissedByUser.value = { ...dismissedByUser.value, [id]: dismissed }
  }

  function isDismissed(id: number | null | undefined, noticeId: NewFeatureNoticeId): boolean {
    if (!isNoticeUserId(id)) return false
    loadUser(id)
    return dismissedByUser.value[id]?.includes(noticeId) ?? false
  }

  function dismiss(id: number | null | undefined, noticeId: NewFeatureNoticeId): void {
    if (!isNoticeUserId(id) || isDismissed(id, noticeId)) return
    const dismissed = [...dismissedByUser.value[id]!, noticeId]
    dismissedByUser.value = { ...dismissedByUser.value, [id]: dismissed }
    try {
      localStorage.setItem(`${STORAGE_PREFIX}${id}`, JSON.stringify(dismissed))
    } catch {
      // 持久化失败不影响本次会话的跨入口同步。
    }
  }

  return { loadUser, isDismissed, dismiss }
})
