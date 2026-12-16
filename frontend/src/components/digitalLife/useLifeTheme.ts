import { onMounted, onUnmounted, ref } from 'vue'

export const lifeModels = [
  { id: 'openai', name: 'OpenAI' },
  { id: 'anthropic', name: 'Claude' },
  { id: 'gemini', name: 'Gemini' },
  { id: 'deepseek', name: 'DeepSeek' },
  { id: 'kimi', name: 'Kimi' },
  { id: 'grok', name: 'Grok' }
] as const

export function useLifeTheme() {
  const root = document.documentElement
  const isDark = ref(root.classList.contains('dark'))
  const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)')
  const paused = ref(Boolean(reduce?.matches))
  const observe = new MutationObserver(() => {
    isDark.value = root.classList.contains('dark')
  })
  function onPreference() {
    paused.value = Boolean(reduce?.matches)
  }
  function toggleTheme() {
    isDark.value = !isDark.value
    root.classList.toggle('dark', isDark.value)
    localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
  }
  onMounted(() => {
    observe.observe(root, { attributes: true, attributeFilter: ['class'] })
    reduce?.addEventListener?.('change', onPreference)
  })
  onUnmounted(() => {
    observe.disconnect()
    reduce?.removeEventListener?.('change', onPreference)
  })
  return { isDark, paused, toggleTheme }
}
