import { ref, watchEffect } from 'vue'

export type ThemePreference = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

const STORAGE_KEY = 'q8528board.theme.v2'

function readSavedPreference(): ThemePreference {
  if (typeof localStorage === 'undefined') return 'system'
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw === 'system' || raw === 'light' || raw === 'dark') {
      return raw
    }
  } catch {
    // ignore storage access errors
  }
  return 'system'
}

const preference = ref<ThemePreference>(readSavedPreference())
const resolvedTheme = ref<ResolvedTheme>('light')

let initialized = false

function applyTheme(pref: ThemePreference) {
  if (typeof document === 'undefined') return
  const prefersDark =
    typeof window !== 'undefined' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  const isDark = pref === 'dark' || (pref === 'system' && prefersDark)
  resolvedTheme.value = isDark ? 'dark' : 'light'
  document.documentElement.classList.toggle('dark', isDark)
  document.documentElement.style.colorScheme = isDark ? 'dark' : 'light'
}

export function useTheme() {
  if (!initialized && typeof window !== 'undefined') {
    initialized = true
    watchEffect(() => {
      applyTheme(preference.value)
    })
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (preference.value === 'system') {
        applyTheme('system')
      }
    })
  }

  function setTheme(next: ThemePreference) {
    preference.value = next
    try {
      if (next === 'system') {
        localStorage.removeItem(STORAGE_KEY)
      } else {
        localStorage.setItem(STORAGE_KEY, next)
      }
    } catch {
      // ignore storage quota errors
    }
  }

  function cycleTheme() {
    const order: ThemePreference[] = ['system', 'light', 'dark']
    const idx = order.indexOf(preference.value)
    setTheme(order[(idx + 1) % order.length])
  }

  return {
    preference,
    resolvedTheme,
    setTheme,
    cycleTheme,
  }
}
