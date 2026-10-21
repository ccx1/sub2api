import { describe, expect, it } from 'vitest'
import { isOfficialGeminiBaseUrl } from '../geminiBaseUrl'

describe('Gemini quota base URL classification', () => {
  it.each([undefined, null, '', ' ', 'https://generativelanguage.googleapis.com',
    'https://generativelanguage.googleapis.com/', 'https://GENERATIVELANGUAGE.GOOGLEAPIS.COM///'])('recognizes the official root endpoint %s', value => {
    expect(isOfficialGeminiBaseUrl(value)).toBe(true)
  })

  it.each(['https://relay.example.com', 'http://generativelanguage.googleapis.com',
    'https://generativelanguage.googleapis.com:443', 'https://generativelanguage.googleapis.com:',
    'https://user:password@generativelanguage.googleapis.com',
    'https://generativelanguage.googleapis.com#relay', 'https://generativelanguage.googleapis.com#',
    'https://generativelanguage.googleapis.com?', 'https://generativelanguage.googleapis.com/%2f',
    'https://generativelanguage.googleapis.com:8443', 'https://generativelanguage.googleapis.com/v1beta',
    'https://generativelanguage.googleapis.com?relay=1', 'not a URL'])('does not assign AI Studio quotas to %s', value => {
    expect(isOfficialGeminiBaseUrl(value)).toBe(false)
  })
})
