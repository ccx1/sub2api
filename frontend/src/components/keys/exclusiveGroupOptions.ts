import type { Group } from '@/types'

export const isPrivateGroup = (group: Pick<Group, 'exclusive_owner_user_id'>) => Number(group.exclusive_owner_user_id) > 0

export function withGroupHeadings<T extends { value: number; label: string; privateGroup?: boolean }>(
  options: T[], labels: { platform: string; private: string }
): Array<T & { kind?: 'group'; disabled?: boolean }> {
  const platform = options.filter(option => !option.privateGroup)
  const privateOptions = options.filter(option => option.privateGroup)
  // 旧响应没有私有组时保持原下拉选项，避免影响普通 Key。
  if (!privateOptions.length) return options
  return [
    ...(platform.length ? [{ ...platform[0], value: -1, label: labels.platform, kind: 'group' as const, disabled: true }, ...platform] : []),
    { ...privateOptions[0], value: -2, label: labels.private, kind: 'group' as const, disabled: true }, ...privateOptions
  ]
}
