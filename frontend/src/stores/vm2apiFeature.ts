import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  getVM2APIFeatureSettings,
  saveVM2APIFeatureSettings,
  type VM2APIFeatureSettings,
} from '@/api/admin/vm2apiFeature'

export const useVM2APIFeatureStore = defineStore('vm2apiFeature', () => {
  const enabled = ref(false)
  const loaded = ref(false)
  let pendingFetch: Promise<VM2APIFeatureSettings> | null = null
  let revision = 0

  async function fetch(force = false): Promise<VM2APIFeatureSettings> {
    if (pendingFetch) return pendingFetch
    if (loaded.value && !force) return { enabled: enabled.value }
    const requestRevision = revision
    pendingFetch = getVM2APIFeatureSettings().then(settings => {
      // 保存成功后，较早发起的读取不能覆盖已确认的新状态。
      if (requestRevision === revision) {
        enabled.value = settings.enabled
        loaded.value = true
      }
      return { enabled: enabled.value }
    })
    try {
      return await pendingFetch
    } finally {
      pendingFetch = null
    }
  }

  async function save(settings: VM2APIFeatureSettings): Promise<VM2APIFeatureSettings> {
    const saved = await saveVM2APIFeatureSettings(settings)
    revision++
    enabled.value = saved.enabled
    loaded.value = true
    return saved
  }

  return { enabled, loaded, fetch, save }
})
