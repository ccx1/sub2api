import { watch } from 'vue'
import { useRoute } from 'vue-router'
import { creditDisplayAudienceForPath, setCreditDisplayAudience } from '@/utils/creditDisplay'

export function useCreditDisplayScope(): void {
  const route = useRoute()
  // 根据页面而非登录角色区分单位，覆盖管理区共享组件及管理员访问用户页面。
  watch(() => route.path, path => setCreditDisplayAudience(creditDisplayAudienceForPath(path)), {
    immediate: true,
    flush: 'sync',
  })
}
