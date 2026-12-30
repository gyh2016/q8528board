import { ref, watchEffect } from 'vue'

export type ThemePreference = 'dark' | 'light' | 'system'

const STORAGE_KEY = 'q8528board.theme'
const saved = (typeof localStorage !== 'undefined'
  ? (localStorage.getItem(STORAGE_KEY) as ThemePreference | null)
  : null)

const preference = ref<ThemePreference>(saved ?? 'dark')

let initialized = false

function applyTheme(pref: ThemePreference) {
  if (typeof document === 'undefined') return
  const prefersDark =
    typeof window !== 'undefined' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  const isDark = pref === 'dark' || (pref === 'system' && prefersDark)
  document.documentElement.classList.toggle('dark', isDark)
}

export function useTheme() {
  if (!initialized && typeof window !== 'undefined') {
    initialized = true
    watchEffect(() => {
      applyTheme(preference.value)
      try {
        localStorage.setItem(STORAGE_KEY, preference.value)
      } catch {
        // ignore storage quota errors
      }
    })
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (preference.value === 'system') {
        applyTheme('system')
      }
    })
  }

  function cycleTheme() {
    const order: ThemePreference[] = ['dark', 'light', 'system']
    const idx = order.indexOf(preference.value)
    preference.value = order[(idx + 1) % order.length]
  }

  return {
    preference,
    cycleTheme,
  }
}
