import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import type { UserState } from './types'

/** 使用服务器时刻和单调时钟，避免用户设备时区或日期设置影响活动窗口。 */
export function useCampaignWindow(state: Ref<UserState | null>) {
  const serverNow = ref(0)
  let base = 0, elapsedStart = 0
  const timer = window.setInterval(() => {
    if (base) serverNow.value = base + performance.now() - elapsedStart
  }, 500)
  watch(() => state.value?.server_time, timestamp => {
    const parsed = timestamp ? Date.parse(timestamp) : NaN
    base = Number.isFinite(parsed) ? parsed : 0
    elapsedStart = performance.now(); serverNow.value = base
  }, { immediate: true })
  onScopeDispose(() => window.clearInterval(timer))
  const status = computed<'disabled' | 'notStarted' | 'ended' | 'open'>(() => {
    const config = state.value?.config
    if (!config?.enabled || !base) return 'disabled'
    const start = config.starts_at ? Date.parse(config.starts_at) : NaN
    const end = config.ends_at ? Date.parse(config.ends_at) : NaN
    if (Number.isFinite(start) && serverNow.value < start) return 'notStarted'
    if (Number.isFinite(end) && serverNow.value >= end) return 'ended'
    return 'open'
  })
  return { status, open: computed(() => status.value === 'open') }
}
