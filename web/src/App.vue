<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { useSystemInfo } from './composables/useSystemInfo'
import { useTelemetry } from './composables/useTelemetry'
import { useTheme, type ThemePreference } from './composables/useTheme'
import { getActiveModules } from './modules/registry'

const route = useRoute()
const { systemInfo, isMock } = useSystemInfo()
const { latest, connectionState, activeFanTest } = useTelemetry()
const { preference, setTheme } = useTheme()

const themeOptions: { value: ThemePreference; icon: string; label: string; shortLabel: string }[] = [
  { value: 'system', icon: '◐', label: '跟随系统', shortLabel: '自动' },
  { value: 'light', icon: '☀', label: '亮色', shortLabel: '亮' },
  { value: 'dark', icon: '☾', label: '暗色', shortLabel: '暗' },
]

const nowMs = ref(Date.now())
let clockTimer: number | null = null

onMounted(() => {
  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
  }
})

const testRemainingSec = computed(() => {
  if (!activeFanTest.value.active) return 0
  if (activeFanTest.value.phase !== 'running' || !activeFanTest.value.expires_at) {
    return activeFanTest.value.duration_sec ?? 0
  }
  return Math.max(0, Math.ceil((activeFanTest.value.expires_at - nowMs.value) / 1000))
})

const testPillLabel = computed(() => {
  const st = activeFanTest.value
  if (!st.active) return ''
  if (st.phase === 'waiting_host') return `切速中 ${st.target_rpm} RPM`
  if (st.phase === 'ramping') return `稳速中 ${st.target_rpm} RPM`
  return `试速中 ${st.target_rpm} RPM · ${testRemainingSec.value}s`
})

const navModules = computed(() => getActiveModules(systemInfo.value?.modules))

const currentTitle = computed(() => {
  return navModules.value.find((m) => m.path === route.path)?.label ?? '监控概览'
})

const hasGlobalAlert = computed(
  () =>
    latest.value?.fan.fault === true ||
    (latest.value?.cpu.package_throttle_count ?? 0) > 0,
)
</script>

<template>
  <div class="flex min-h-screen flex-col md:flex-row">
    <!-- Desktop Sidebar -->
    <aside class="hidden w-56 shrink-0 flex-col justify-between border-r border-slate-200 bg-white px-3.5 py-4 dark:border-slate-800/90 dark:bg-slate-900/80 md:flex">
      <div>
        <div class="border-b border-slate-200 pb-3.5 dark:border-slate-800">
          <div class="flex items-center justify-between gap-2">
            <span class="text-base font-bold tracking-tight text-slate-900 dark:text-white">Q8528Board</span>
            <span
              v-if="isMock"
              class="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-600 dark:text-amber-400"
            >
              MOCK
            </span>
          </div>
          <div class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            TS-466C · IT8528 EC
          </div>
        </div>

        <nav class="mt-3 flex flex-col gap-1" aria-label="主导航">
          <RouterLink
            v-for="mod in navModules"
            :key="mod.id"
            :to="mod.path"
            class="flex items-center justify-between rounded-lg px-3 py-2 text-sm font-medium transition"
            :class="
              route.path === mod.path
                ? 'bg-sky-500/15 text-sky-600 dark:text-sky-400'
                : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800/70'
            "
          >
            <span>{{ mod.label }}</span>
            <span v-if="route.path === mod.path" aria-hidden="true" class="text-xs">●</span>
          </RouterLink>
        </nav>
      </div>

      <div class="space-y-2 border-t border-slate-200 pt-3 text-[11px] text-slate-400 dark:border-slate-800">
        <div>风扇控制仅改 <code>fan.conf</code></div>
        <div class="flex items-center justify-between">
          <span>版本 {{ systemInfo?.version ?? 'dev' }}</span>
          <span>{{ systemInfo?.mode ?? '...' }}</span>
        </div>
      </div>
    </aside>

    <!-- Main Content Column -->
    <div class="flex min-w-0 flex-1 flex-col pb-16 md:pb-0">
      <!-- Top Status Bar -->
      <header class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-white/90 px-4 py-3 backdrop-blur-xs dark:border-slate-800/90 dark:bg-slate-900/75">
        <div class="flex items-center gap-2">
          <span class="font-bold text-slate-900 dark:text-white md:hidden">Q8528Board</span>
          <span class="hidden text-sm font-semibold text-slate-900 dark:text-slate-100 md:inline">
            {{ currentTitle }}
          </span>
          <span
            v-if="isMock"
            class="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-600 dark:text-amber-400 md:hidden"
          >
            MOCK
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2 text-xs">
          <RouterLink
            v-if="activeFanTest.active"
            to="/fan"
            class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-semibold tabular-nums transition"
            :class="
              activeFanTest.phase === 'running'
                ? 'border-purple-500/45 bg-purple-500/15 text-purple-700 hover:bg-purple-500/25 dark:text-purple-300'
                : 'border-sky-500/45 bg-sky-500/15 text-sky-700 hover:bg-sky-500/25 dark:text-sky-300'
            "
          >
            <span
              aria-hidden="true"
              :class="activeFanTest.phase !== 'running' ? 'animate-pulse' : ''"
            >{{ activeFanTest.phase === 'running' ? '●' : '◌' }}</span>
            {{ testPillLabel }}
          </RouterLink>

          <span
            v-if="hasGlobalAlert"
            class="inline-flex items-center gap-1 rounded-full border border-rose-500/45 bg-rose-500/10 px-2.5 py-0.5 font-semibold text-rose-600 dark:text-rose-400"
          >
            ▲ {{ latest?.fan.fault ? '风扇故障' : '已触发降频' }}
          </span>

          <span
            class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-medium"
            :class="
              connectionState === 'connected'
                ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                : 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300'
            "
          >
            <span aria-hidden="true">{{ connectionState === 'connected' ? '●' : '◌' }}</span>
            {{ connectionState === 'connected' ? 'SSE 实时' : '重连中' }}
          </span>

          <div
            role="radiogroup"
            aria-label="页面主题模式"
            class="inline-flex overflow-hidden rounded-lg border border-slate-200 bg-slate-50 shadow-2xs dark:border-slate-700 dark:bg-slate-800/80"
          >
            <button
              v-for="opt in themeOptions"
              :key="opt.value"
              type="button"
              role="radio"
              :aria-checked="preference === opt.value"
              :title="opt.label"
              class="inline-flex items-center gap-1 border-l border-slate-200 px-2 py-1 font-medium transition first:border-l-0 dark:border-slate-700"
              :class="
                preference === opt.value
                  ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300'
                  : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-700/70'
              "
              @click="setTheme(opt.value)"
            >
              <span aria-hidden="true">{{ opt.icon }}</span>
              <span class="hidden sm:inline">{{ opt.label }}</span>
              <span class="sm:hidden">{{ opt.shortLabel }}</span>
            </button>
          </div>
        </div>
      </header>

      <!-- Route Content -->
      <main class="mx-auto w-full max-w-7xl flex-1 p-4 md:p-5">
        <RouterView />
      </main>
    </div>

    <!-- Mobile Bottom Tab Bar -->
    <nav
      class="fixed inset-x-0 bottom-0 z-20 grid border-t border-slate-200 bg-white/95 backdrop-blur-xs dark:border-slate-800 dark:bg-slate-900/95 md:hidden"
      :style="{ gridTemplateColumns: `repeat(${Math.max(1, navModules.length)}, minmax(0, 1fr))` }"
      aria-label="移动端底部导航"
    >
      <RouterLink
        v-for="mod in navModules"
        :key="mod.id"
        :to="mod.path"
        class="flex flex-col items-center justify-center py-2.5 text-xs font-medium"
        :class="
          route.path === mod.path
            ? 'text-sky-600 dark:text-sky-400'
            : 'text-slate-500 dark:text-slate-400'
        "
      >
        <span>{{ route.path === mod.path ? '● ' : '' }}{{ mod.shortLabel }}</span>
      </RouterLink>
    </nav>
  </div>
</template>
