<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { setNightMode } from './api/client'
import BrandLogo from './components/BrandLogo.vue'
import CommandPalette from './components/CommandPalette.vue'
import { useSystemInfo } from './composables/useSystemInfo'
import { setLEDSnapshot, useTelemetry } from './composables/useTelemetry'
import { useTheme, type ThemePreference } from './composables/useTheme'
import { getActiveModules } from './modules/registry'

const route = useRoute()
const { systemInfo, isMock, deviceModel } = useSystemInfo()
const { latest, connectionState, activeFanTest, ledSnapshot } = useTelemetry()
const { preference, setTheme } = useTheme()

const cmdOpen = ref(false)
const nightBusy = ref(false)
const toastMessage = ref('')
let toastTimer: number | null = null

const themeOptions: { value: ThemePreference; label: string; shortLabel: string }[] = [
  { value: 'light', label: '亮', shortLabel: '亮' },
  { value: 'dark', label: '暗', shortLabel: '暗' },
  { value: 'system', label: '自动', shortLabel: '自' },
]

const nowMs = ref(Date.now())
let clockTimer: number | null = null

onMounted(() => {
  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  if (clockTimer !== null) window.clearInterval(clockTimer)
  if (toastTimer !== null) window.clearTimeout(toastTimer)
})

function showToast(msg: string) {
  toastMessage.value = msg
  if (toastTimer !== null) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toastMessage.value = ''
  }, 2400)
}

async function handleTopNightToggle() {
  if (!ledSnapshot.value?.writable || nightBusy.value) return
  nightBusy.value = true
  try {
    const snap = await setNightMode(!ledSnapshot.value.night_mode)
    setLEDSnapshot(snap)
    showToast(
      snap.night_mode
        ? '已开启夜间熄灯 (0%)'
        : `已恢复前面板亮度 (${snap.panel_brightness ?? snap.last_non_zero_brightness}%)`,
    )
  } catch (err) {
    showToast(err instanceof Error ? err.message : '切换夜间熄灯失败')
  } finally {
    nightBusy.value = false
  }
}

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
  const speedText = st.target_rpm ? `${st.target_rpm} RPM` : `PWM ${st.target_pwm ?? '--'}`
  if (st.phase === 'waiting_host') return `切速中 ${speedText}`
  if (st.phase === 'ramping') return `稳速中 ${speedText}`
  return `试速 ${speedText} · ${testRemainingSec.value}s`
})

const navModules = computed(() => getActiveModules(systemInfo.value?.modules))
const controlModules = computed(() => navModules.value.filter((m) => m.group === 'control'))
const diagModules = computed(() => navModules.value.filter((m) => m.group === 'diagnostics'))

const currentTitle = computed(() => {
  return navModules.value.find((m) => m.path === route.path)?.label ?? '监控概览'
})

const hasGlobalAlert = computed(
  () =>
    latest.value?.fan.fault === true ||
    Boolean(latest.value?.fans?.some((f) => f.fault === true)) ||
    (latest.value?.cpu.package_throttle_count ?? 0) > 0,
)

const miniTelemetry = computed(() => {
  const t = latest.value?.temperatures.cpu_pkg
  const r = latest.value?.fan.rpm
  const tStr = t !== null && t !== undefined ? `${t.toFixed(1)}°C` : '--°C'
  const rStr = r !== null && r !== undefined ? `${r} RPM` : '-- RPM'
  return `${tStr} · ${rStr}`
})

function sidebarMeta(id: string): string {
  if (id === 'overview') {
    const t = latest.value?.temperatures.cpu_pkg
    return t !== null && t !== undefined ? `${Math.round(t)}°` : '--'
  }
  if (id === 'fan') {
    const r = latest.value?.fan.rpm
    return r !== null && r !== undefined ? String(r) : '--'
  }
  if (id === 'leds') {
    const led = ledSnapshot.value
    if (!led || !led.available) return '--'
    if (led.night_mode) return '熄灯'
    const panel = led.items.find((i) => i.kind === 'panel_brightness')
    if (!panel?.synced) return '--'
    const b = led.panel_brightness
    return b !== null && b !== undefined ? `${b}%` : '--'
  }
  if (id === 'hardware') return 'EC'
  return ''
}
</script>

<template>
  <div class="flex min-h-screen flex-col md:flex-row">
    <!-- Desktop Precision Sidebar (224px) -->
    <aside
      class="sticky top-0 z-20 hidden h-screen w-[224px] shrink-0 flex-col justify-between border-r border-[var(--qb-border)] bg-[var(--qb-bg-surface)] md:flex"
    >
      <div class="p-3">
        <!-- Brand Header -->
        <div class="flex items-center justify-between border-b border-[var(--qb-border)] px-2 pb-3 pt-1">
          <RouterLink
            to="/"
            class="flex items-center gap-2.5 rounded-[var(--qb-radius-xs)] transition-opacity hover:opacity-85"
          >
            <BrandLogo :size="26" />
            <div class="min-w-0">
              <div class="text-[13.5px] font-semibold tracking-tight text-[var(--qb-text-1)]">
                Q8528Board
              </div>
              <div class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">
                {{ deviceModel }} · IT8528
              </div>
            </div>
          </RouterLink>
          <span
            v-if="isMock"
            class="qb-badge-xs qb-mono border-[var(--qb-amber-border)] bg-[var(--qb-amber-soft)] text-[var(--qb-amber)]"
          >
            MOCK
          </span>
        </div>

        <!-- Command Palette Trigger -->
        <button
          type="button"
          class="mt-2.5 flex w-full items-center justify-between rounded-[var(--qb-radius-sm)] border border-[var(--qb-border)] bg-[var(--qb-bg-subtle)] px-2.5 py-1.5 text-xs text-[var(--qb-text-3)] transition-colors hover:border-[var(--qb-border-strong)] hover:text-[var(--qb-text-2)]"
          @click="cmdOpen = true"
        >
          <span>快捷命令...</span>
          <span class="qb-kbd">⌘K</span>
        </button>

        <!-- Control Nav Group -->
        <div v-if="controlModules.length > 0" class="mt-3.5">
          <div class="px-2 pb-1.5 text-[10.5px] font-semibold tracking-wider text-[var(--qb-text-3)] uppercase">
            监控与控制
          </div>
          <nav class="flex flex-col gap-0.5" aria-label="监控与控制导航">
            <RouterLink
              v-for="mod in controlModules"
              :key="mod.id"
              :to="mod.path"
              class="flex items-center justify-between rounded-[var(--qb-radius-sm)] px-2.5 py-[7px] text-[13px] font-medium transition-colors"
              :class="
                route.path === mod.path
                  ? 'bg-[var(--qb-bg-active)] text-[var(--qb-accent)]'
                  : 'text-[var(--qb-text-2)] hover:bg-[var(--qb-bg-hover)] hover:text-[var(--qb-text-1)]'
              "
            >
              <span class="flex items-center gap-2">
                <!-- Minimalist 16x16 stroke icons -->
                <svg
                  v-if="mod.id === 'overview'"
                  class="h-[15px] w-[15px] shrink-0"
                  :class="route.path === mod.path ? 'opacity-100' : 'opacity-75'"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                >
                  <rect x="2" y="2" width="5" height="5" rx="1" />
                  <rect x="9" y="2" width="5" height="5" rx="1" />
                  <rect x="2" y="9" width="5" height="5" rx="1" />
                  <rect x="9" y="9" width="5" height="5" rx="1" />
                </svg>
                <svg
                  v-else-if="mod.id === 'fan'"
                  class="h-[15px] w-[15px] shrink-0"
                  :class="route.path === mod.path ? 'opacity-100' : 'opacity-75'"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                >
                  <path d="M2 12 L5.5 10 L9 6 L14 3" />
                  <circle cx="5.5" cy="10" r="1.5" />
                  <circle cx="9" cy="6" r="1.5" />
                </svg>
                <svg
                  v-else
                  class="h-[15px] w-[15px] shrink-0"
                  :class="route.path === mod.path ? 'opacity-100' : 'opacity-75'"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                >
                  <circle cx="8" cy="8" r="3" />
                  <path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M12.6 3.4l-1.4 1.4M4.8 11.2l-1.4 1.4" />
                </svg>
                <span>{{ mod.label }}</span>
              </span>
              <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">
                {{ sidebarMeta(mod.id) }}
              </span>
            </RouterLink>
          </nav>
        </div>

        <!-- Diagnostics Nav Group -->
        <div v-if="diagModules.length > 0" class="mt-3.5">
          <div class="px-2 pb-1.5 text-[10.5px] font-semibold tracking-wider text-[var(--qb-text-3)] uppercase">
            硬件与诊断
          </div>
          <nav class="flex flex-col gap-0.5" aria-label="硬件与诊断导航">
            <RouterLink
              v-for="mod in diagModules"
              :key="mod.id"
              :to="mod.path"
              class="flex items-center justify-between rounded-[var(--qb-radius-sm)] px-2.5 py-[7px] text-[13px] font-medium transition-colors"
              :class="
                route.path === mod.path
                  ? 'bg-[var(--qb-bg-active)] text-[var(--qb-accent)]'
                  : 'text-[var(--qb-text-2)] hover:bg-[var(--qb-bg-hover)] hover:text-[var(--qb-text-1)]'
              "
            >
              <span class="flex items-center gap-2">
                <svg
                  v-if="mod.id === 'hardware'"
                  class="h-[15px] w-[15px] shrink-0"
                  :class="route.path === mod.path ? 'opacity-100' : 'opacity-75'"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                >
                  <rect x="3" y="3" width="10" height="10" rx="1.5" />
                  <path d="M6 1v2M10 1v2M6 13v2M10 13v2M1 6h2M1 10h2M13 6h2M13 10h2" />
                </svg>
                <svg
                  v-else
                  class="h-[15px] w-[15px] shrink-0"
                  :class="route.path === mod.path ? 'opacity-100' : 'opacity-75'"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                >
                  <path d="M2.5 4h11M2.5 8h8M2.5 12h10" />
                </svg>
                <span>{{ mod.label }}</span>
              </span>
              <span v-if="sidebarMeta(mod.id)" class="qb-mono text-[11px] text-[var(--qb-text-3)]">
                {{ sidebarMeta(mod.id) }}
              </span>
            </RouterLink>
          </nav>
        </div>
      </div>

      <!-- Minimal Sidebar Footer -->
      <div class="border-t border-[var(--qb-border)] px-3.5 py-3">
        <div class="qb-mono flex items-center justify-between text-[11px] text-[var(--qb-text-3)]">
          <span>{{ systemInfo?.version ?? 'dev' }}</span>
          <span class="uppercase">{{ systemInfo?.mode ?? '...' }}</span>
        </div>
      </div>
    </aside>

    <!-- Main Content Column -->
    <div class="flex min-w-0 flex-1 flex-col pb-14 md:pb-0">
      <!-- Sticky Top Status Bar (48px) -->
      <header
        class="sticky top-0 z-15 flex min-h-12 flex-wrap items-center justify-between gap-2 border-b border-[var(--qb-border)] bg-[var(--qb-bg-surface)] px-4 py-2 md:px-5"
      >
        <div class="flex items-center gap-2 min-w-0">
          <RouterLink
            to="/"
            class="flex items-center gap-2 text-sm font-bold tracking-tight text-[var(--qb-text-1)] md:hidden"
          >
            <BrandLogo :size="22" />
            <span>Q8528Board</span>
          </RouterLink>
          <span class="hidden text-[13.5px] font-semibold tracking-tight text-[var(--qb-text-1)] md:inline">
            {{ currentTitle }}
          </span>
          <span
            v-if="isMock"
            class="qb-badge-xs qb-mono border-[var(--qb-amber-border)] bg-[var(--qb-amber-soft)] text-[var(--qb-amber)] md:hidden"
          >
            MOCK
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- Active Acoustic Speed Test Pill -->
          <RouterLink
            v-if="activeFanTest.active"
            to="/fan"
            class="qb-tag qb-tag-purple tabular-nums font-semibold transition-opacity hover:opacity-85"
          >
            <span
              class="qb-dot qb-dot-purple"
              :class="activeFanTest.phase !== 'running' ? 'animate-pulse' : ''"
              aria-hidden="true"
            ></span>
            {{ testPillLabel }}
          </RouterLink>

          <!-- Global Hardware Fault / Throttle Alert Pill -->
          <RouterLink
            v-if="hasGlobalAlert"
            to="/"
            class="qb-tag qb-tag-hot font-semibold"
          >
            ▲ {{ latest?.fan.fault ? '风扇故障' : '已触发降频' }}
          </RouterLink>

          <!-- SSE Status & Compact Live Telemetry -->
          <span
            class="qb-tag tabular-nums"
            :class="connectionState === 'connected' ? '' : 'qb-tag-warn'"
          >
            <span
              class="qb-dot"
              :class="connectionState === 'connected' ? 'qb-dot-live' : 'qb-dot-amber animate-pulse'"
              aria-hidden="true"
            ></span>
            <span>{{ connectionState === 'connected' ? 'SSE' : '重连中' }}</span>
            <span class="hidden opacity-35 sm:inline">|</span>
            <span class="qb-mono hidden text-[var(--qb-text-1)] sm:inline">{{ miniTelemetry }}</span>
          </span>

          <!-- Quick Night Blackout Toggle -->
          <button
            v-if="ledSnapshot?.writable"
            type="button"
            :disabled="nightBusy"
            class="qb-btn qb-btn-sm"
            :class="ledSnapshot.night_mode ? 'qb-btn-accent' : ''"
            @click="handleTopNightToggle"
          >
            {{
              ledSnapshot.night_mode
                ? `☀ 恢复 (${ledSnapshot.last_non_zero_brightness}%)`
                : '☾ 夜间熄灯'
            }}
          </button>

          <!-- Theme Segmented Control -->
          <div class="qb-seg" role="radiogroup" aria-label="页面主题模式">
            <button
              v-for="opt in themeOptions"
              :key="opt.value"
              type="button"
              role="radio"
              :aria-checked="preference === opt.value"
              :class="{ 'is-active': preference === opt.value }"
              @click="setTheme(opt.value)"
            >
              <span class="hidden sm:inline">{{ opt.label }}</span>
              <span class="sm:hidden">{{ opt.shortLabel }}</span>
            </button>
          </div>
        </div>
      </header>

      <!-- Route Content -->
      <main class="mx-auto w-full max-w-[1440px] flex-1 px-4 py-4 md:px-5 md:py-[18px]">
        <RouterView />
      </main>
    </div>

    <!-- Mobile Bottom Tab Bar -->
    <nav
      class="fixed inset-x-0 bottom-0 z-20 grid border-t border-[var(--qb-border)] bg-[var(--qb-bg-surface)] md:hidden"
      :style="{ gridTemplateColumns: `repeat(${Math.max(1, navModules.length)}, minmax(0, 1fr))` }"
      aria-label="移动端底部导航"
    >
      <RouterLink
        v-for="mod in navModules"
        :key="mod.id"
        :to="mod.path"
        class="flex flex-col items-center justify-center py-2.5 text-[11.5px] font-medium transition-colors"
        :class="
          route.path === mod.path
            ? 'text-[var(--qb-accent)] font-semibold'
            : 'text-[var(--qb-text-2)]'
        "
      >
        <span>{{ mod.shortLabel }}</span>
      </RouterLink>
    </nav>

    <!-- Global Command Palette (⌘K) -->
    <CommandPalette v-model:open="cmdOpen" @notify="showToast" />

    <!-- Global Toast -->
    <div
      v-if="toastMessage"
      role="status"
      aria-live="polite"
      class="fixed right-5 bottom-16 z-50 rounded-[var(--qb-radius-sm)] bg-[var(--qb-text-1)] px-3.5 py-2 text-xs font-medium text-[var(--qb-bg-canvas)] md:bottom-5"
      :style="{ boxShadow: 'var(--qb-shadow-pop)' }"
    >
      {{ toastMessage }}
    </div>
  </div>
</template>
