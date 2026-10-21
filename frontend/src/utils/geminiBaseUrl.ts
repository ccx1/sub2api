const OFFICIAL_GEMINI_API_HOST = 'generativelanguage.googleapis.com'

// 只判断配额所属来源，不包含显式缓存能力或写凭据逻辑。
export function isOfficialGeminiBaseUrl(raw: string | null | undefined): boolean {
  const value = (raw ?? '').trim()
  if (!value) return true
  try {
    const url = new URL(value)
    const authority = /^https:\/\/([^/?#]*)/i.exec(value)?.[1]
    return url.protocol === 'https:' &&
      authority?.toLowerCase() === OFFICIAL_GEMINI_API_HOST &&
      url.pathname.replace(/\/+$/, '') === '' && !/[?#]/.test(value)
  } catch {
    return false
  }
}
