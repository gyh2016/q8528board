<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  fetchLEDs,
  initDefaultLEDs,
  resetLEDIndicators,
  setLEDMode,
  setNightMode,
  setPanelBrightness,
} from '../api/client'
import type { LEDSnapshot, LEDState } from '../api/types'
import LedLamp from '../components/LedLamp.vue'
import { setLEDSnapshot, useTelemetry } from '../composables/useTelemetry'

const { ledSnapshot } = useTelemetry()

const loading = ref(false)
const busyId = ref<string | null>(null)
const error = ref<string | null>(null)
const sliderValue = ref(80)
const isDraggingBrightness = ref(false)
const brightnessSyncing = ref(false)
const brightnessPresets = [25, 50, 80, 100]
// Per-LED custom blink delay slider values (ms)
const customDelays = ref<Record<string, number>>({})
const delayTimers: Record<string, number> = {}

let debounceTimer: number | null = null
let brightnessPumpPromise: Promise<void> | null = null
let pendingBrightness: { value: number; preview: boolean } | null = null
let sentPreviewDuringDrag = false
let skipNextSliderChangeValue: number | null = null

const isWritable = computed(() => ledSnapshot.value?.writable ?? false)

const panelLed = computed(() =>
  ledSnapshot.value?.items.find((i) => i.kind === 'panel_brightness') ?? null,
)
const panelSynced = computed(() => panelLed.value?.synced ?? false)

const effectivePanelSynced = computed(
  () => panelSynced.value || isDraggingBrightness.value || brightnessSyncing.value,
)

const displayNightMode = computed(() => {
  if (isDraggingBrightness.value || brightnessSyncing.value || pendingBrightness !== null) {
    return sliderValue.value === 0
  }
  return ledSnapshot.value?.night_mode ?? false
})

const statusLed = computed(() =>
  ledSnapshot.value?.items.find((i) => i.kind === 'status') ?? null,
)
const usbLed = computed(() =>
  ledSnapshot.value?.items.find((i) => i.kind === 'usb') ?? null,
)
const hddLeds = computed(() =>
  (ledSnapshot.value?.items ?? []).filter((i) => i.kind === 'hdd'),
)
const m2Leds = computed(() =>
  (ledSnapshot.value?.items ?? []).filter((i) => i.kind === 'm2ssd'),
)
const showColdBootNotice = computed(() => {
  const snap = ledSnapshot.value
  if (!snap || !snap.available) return false
  if (!snap.any_synced) return true
  return Boolean(statusLed.value && !statusLed.value.synced)
})

function syncSliderFromSnapshot(snap: LEDSnapshot | null) {
  if (!snap) return
  if (
    isDraggingBrightness.value ||
    debounceTimer !== null ||
    brightnessSyncing.value ||
    pendingBrightness !== null
  ) {
    return
  }
  const panel = snap.items.find((i) => i.kind === 'panel_brightness')
  if (panel?.synced && snap.panel_brightness !== null) {
    sliderValue.value = snap.panel_brightness
  } else {
    sliderValue.value = snap.last_non_zero_brightness || 80
  }
}

watch(
  ledSnapshot,
  (snap) => {
    syncSliderFromSnapshot(snap)
  },
  { immediate: true },
)

async function loadLEDs() {
  loading.value = true
  error.value = null
  try {
    const snap = await fetchLEDs()
    setLEDSnapshot(snap)
    syncSliderFromSnapshot(snap)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '加载 LED 状态失败'
  } finally {
    loading.value = false
  }
}

function clearDebounce() {
  if (debounceTimer !== null) {
    window.clearTimeout(debounceTimer)
    debounceTimer = null
  }
}

function pumpBrightnessQueue(): Promise<void> {
  if (brightnessPumpPromise) return brightnessPumpPromise
  brightnessSyncing.value = true
  brightnessPumpPromise = (async () => {
    try {
      while (pendingBrightness !== null) {
        const next = pendingBrightness
        pendingBrightness = null
        error.value = null
        const snap = await setPanelBrightness(next.value, next.preview)
        if (pendingBrightness === null) {
          setLEDSnapshot(snap)
        }
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : '设置面板亮度失败'
    } finally {
      brightnessPumpPromise = null
      brightnessSyncing.value = false
      if (!isDraggingBrightness.value && debounceTimer === null && pendingBrightness === null) {
        syncSliderFromSnapshot(ledSnapshot.value)
      }
    }
  })()
  return brightnessPumpPromise
}

function enqueueBrightness(val: number, preview: boolean) {
  if (!isWritable.value) return
  if (preview && pendingBrightness !== null && !pendingBrightness.preview) {
    return
  }
  pendingBrightness = { value: val, preview }
  void pumpBrightnessQueue()
}

function commitBrightnessPreset(val: number) {
  if (!isWritable.value || busyId.value) return
  isDraggingBrightness.value = false
  sentPreviewDuringDrag = false
  skipNextSliderChangeValue = null
  clearDebounce()
  sliderValue.value = val
  enqueueBrightness(val, false)
}

function onBrightnessPointerDown() {
  if (!isWritable.value) return
  isDraggingBrightness.value = true
  sentPreviewDuringDrag = false
  skipNextSliderChangeValue = null
}

function finishBrightnessDrag() {
  if (!isDraggingBrightness.value) return
  const val = sliderValue.value
  const hadTimer = debounceTimer !== null
  const hadPreview = sentPreviewDuringDrag
  isDraggingBrightness.value = false
  sentPreviewDuringDrag = false
  clearDebounce()

  const serverBrightness = ledSnapshot.value?.panel_brightness
  const changed = hadTimer || hadPreview || !panelSynced.value || serverBrightness !== val
  if (changed) {
    skipNextSliderChangeValue = val
    enqueueBrightness(val, false)
  }
}

const SLIDER_NAV_KEYS = new Set([
  'ArrowLeft',
  'ArrowRight',
  'ArrowUp',
  'ArrowDown',
  'PageUp',
  'PageDown',
  'Home',
  'End',
])

function onSliderKeyDown(e: KeyboardEvent) {
  if (!isWritable.value || !SLIDER_NAV_KEYS.has(e.key)) return
  if (!isDraggingBrightness.value) {
    isDraggingBrightness.value = true
    sentPreviewDuringDrag = false
    skipNextSliderChangeValue = null
  }
}

function onSliderKeyUp(e: KeyboardEvent) {
  if (!SLIDER_NAV_KEYS.has(e.key)) return
  finishBrightnessDrag()
}

function onSliderInput() {
  if (!isWritable.value) return
  clearDebounce()
  const val = sliderValue.value
  debounceTimer = window.setTimeout(() => {
    debounceTimer = null
    if (isDraggingBrightness.value) {
      sentPreviewDuringDrag = true
      enqueueBrightness(val, true)
    } else {
      enqueueBrightness(val, false)
    }
  }, 120)
}

function onSliderChange() {
  if (!isWritable.value) return
  if (isDraggingBrightness.value) {
    // Wait for pointerup / keyup to commit so held-key steps don't clobber lastNonZero.
    return
  }
  const val = sliderValue.value
  if (skipNextSliderChangeValue === val) {
    skipNextSliderChangeValue = null
    return
  }
  skipNextSliderChangeValue = null
  clearDebounce()
  enqueueBrightness(val, false)
}

async function handleToggleNightMode() {
  if (!isWritable.value || busyId.value) return
  const nextNight = !displayNightMode.value
  clearDebounce()
  pendingBrightness = null
  isDraggingBrightness.value = false
  sentPreviewDuringDrag = false
  skipNextSliderChangeValue = null
  busyId.value = 'night_mode'
  error.value = null
  try {
    if (brightnessPumpPromise) {
      await brightnessPumpPromise
    }
    const snap = await setNightMode(nextNight)
    setLEDSnapshot(snap)
    syncSliderFromSnapshot(snap)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '切换夜间熄灯失败'
  } finally {
    busyId.value = null
  }
}

watch(
  () => ledSnapshot.value?.items,
  (items) => {
    if (!items) return
    for (const it of items) {
      if (it.has_timer && !delayTimers[it.id]) {
        customDelays.value[it.id] = it.delay_on_ms || it.default_blink_ms
      }
    }
  },
  { immediate: true },
)

async function handleSetMode(id: string, mode: string, delayMs?: number) {
  if (!isWritable.value || busyId.value) return
  if (delayTimers[id]) {
    window.clearTimeout(delayTimers[id])
    delete delayTimers[id]
  }
  busyId.value = id
  error.value = null
  try {
    const snap = await setLEDMode(id, mode, delayMs, delayMs)
    setLEDSnapshot(snap)
  } catch (err) {
    error.value = err instanceof Error ? err.message : `设置 ${id} 模式失败`
  } finally {
    busyId.value = null
  }
}

function isTimerBlinkMode(mode: string): boolean {
  return mode === 'green_blink' || mode === 'red_blink' || mode === 'blue_blink' || mode === 'locate'
}

function blinkPresetsFor(item: LEDState): { ms: number; hw: boolean }[] {
  switch (item.kind) {
    case 'status':
      return [
        { ms: 628, hw: true },
        { ms: 250, hw: false },
        { ms: 500, hw: false },
        { ms: 1000, hw: false },
      ]
    case 'usb':
      return [
        { ms: 376, hw: true },
        { ms: 200, hw: false },
        { ms: 500, hw: false },
        { ms: 1000, hw: false },
      ]
    default:
      return [
        { ms: 110, hw: true },
        { ms: 250, hw: false },
        { ms: 500, hw: false },
        { ms: 1000, hw: false },
      ]
  }
}

function currentDelayFor(item: LEDState): number {
  return customDelays.value[item.id] ?? item.delay_on_ms ?? item.default_blink_ms
}

function onDelaySliderInput(item: LEDState) {
  if (!isWritable.value) return
  if (delayTimers[item.id]) {
    window.clearTimeout(delayTimers[item.id])
  }
  const val = Math.max(50, Math.min(2000, Math.round(Number(customDelays.value[item.id] ?? item.default_blink_ms))))
  delayTimers[item.id] = window.setTimeout(() => {
    delete delayTimers[item.id]
    void handleSetMode(item.id, item.mode, val)
  }, 140)
}

function commitDelaySlider(item: LEDState) {
  if (!isWritable.value) return
  const val = Math.max(50, Math.min(2000, Math.round(Number(customDelays.value[item.id] ?? item.default_blink_ms))))
  void handleSetMode(item.id, item.mode, val)
}

async function handleResetIndicators() {
  if (!isWritable.value || busyId.value) return
  busyId.value = 'reset'
  error.value = null
  try {
    const snap = await resetLEDIndicators()
    setLEDSnapshot(snap)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '恢复盘位指示灯默认失败'
  } finally {
    busyId.value = null
  }
}

async function handleInitDefaults() {
  if (!isWritable.value || busyId.value) return
  clearDebounce()
  pendingBrightness = null
  isDraggingBrightness.value = false
  sentPreviewDuringDrag = false
  skipNextSliderChangeValue = null
  busyId.value = 'init'
  error.value = null
  try {
    if (brightnessPumpPromise) {
      await brightnessPumpPromise
    }
    const snap = await initDefaultLEDs()
    setLEDSnapshot(snap)
    syncSliderFromSnapshot(snap)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '初始化默认灯光失败'
  } finally {
    busyId.value = null
  }
}

function modeLabel(item: LEDState, mode: string): string {
  if (item.kind === 'hdd' && mode === 'off') {
    return '硬件默认 (随读写)'
  }
  const labels: Record<string, string> = {
    off: '灭',
    green: '绿常亮',
    green_blink: '绿闪',
    red: '红常亮',
    red_blink: '红闪',
    bicolor_blink: '红绿交替',
    blue: '蓝常亮',
    blue_blink: '蓝闪',
    locate: '红闪定位',
    on: '亮',
  }
  return labels[mode] ?? mode
}

function hasExternalTrigger(item: LEDState): boolean {
  return Boolean(item.trigger && item.trigger !== 'none' && item.trigger !== 'timer')
}

function modeButtonClass(item: LEDState, mode: string): string {
  const active = (item.synced || (item.kind === 'hdd' && mode === 'off')) && item.mode === mode
  if (!active) {
    return 'border-slate-200 bg-slate-50 text-slate-600 hover:border-slate-300 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300 dark:hover:bg-slate-800'
  }
  switch (mode) {
    case 'green':
    case 'green_blink':
      return 'border-emerald-500/60 bg-emerald-500/15 font-semibold text-emerald-700 dark:text-emerald-300'
    case 'red':
    case 'red_blink':
    case 'locate':
      return 'border-rose-500/60 bg-rose-500/15 font-semibold text-rose-700 dark:text-rose-300'
    case 'bicolor_blink':
      return 'border-amber-500/60 bg-amber-500/15 font-semibold text-amber-700 dark:text-amber-300'
    case 'blue':
    case 'blue_blink':
      return 'border-sky-500/60 bg-sky-500/15 font-semibold text-sky-700 dark:text-sky-300'
    default:
      if (item.kind === 'hdd') {
        return 'border-emerald-500/50 bg-emerald-500/12 font-semibold text-emerald-700 dark:text-emerald-300'
      }
      return 'border-slate-400 bg-slate-200/80 font-semibold text-slate-800 dark:border-slate-500 dark:bg-slate-700 dark:text-slate-100'
  }
}

onMounted(() => {
  void loadLEDs()
  window.addEventListener('pointerup', finishBrightnessDrag)
  window.addEventListener('pointercancel', finishBrightnessDrag)
})

onUnmounted(() => {
  window.removeEventListener('pointerup', finishBrightnessDrag)
  window.removeEventListener('pointercancel', finishBrightnessDrag)
  clearDebounce()
  for (const key of Object.keys(delayTimers)) {
    window.clearTimeout(delayTimers[key])
    delete delayTimers[key]
  }
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <!-- Read-Only Mount Hint -->
    <div
      v-if="ledSnapshot && !ledSnapshot.writable"
      role="status"
      class="rounded-xl border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-xs text-amber-900 dark:text-amber-200"
    >
      <strong>ℹ 当前 LED 节点为只读状态</strong>：如需控制前面板亮度与灯光，请在
      <code>docker-compose.yml</code> 中并行挂载可写目录：
      <code>- /sys/devices/platform/qnap8528/leds:/host/leds:rw</code>（与风扇 <code>hwmon/pwm1</code> 完全隔离）。
    </div>

    <!-- Cold-Boot Unsynced Driver Notice -->
    <div
      v-if="showColdBootNotice"
      class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-500/40 bg-sky-500/10 px-4 py-3 text-xs text-sky-900 dark:text-sky-200"
    >
      <div>
        <strong>ℹ 驱动未同步提示</strong>：<code>qnap8528</code> 内核模块没有从 EC 回读开机灯光状态的能力，未写入过的节点在 sysfs 中恒读作 <code>0</code>（不代表物理灯已熄灭）。点击任意模式或右侧按钮写入一次后即可同步，且同一开机周期内重启容器会自动保留状态。
      </div>
      <button
        type="button"
        :disabled="!isWritable || busyId !== null"
        class="shrink-0 rounded-lg bg-sky-600 px-3 py-1.5 text-xs font-semibold text-white transition hover:bg-sky-500 disabled:cursor-not-allowed disabled:opacity-45"
        @click="handleInitDefaults"
      >
        {{ busyId === 'init' ? '同步中...' : '初始化推荐灯光 (80% + 绿灯)' }}
      </button>
    </div>

    <div
      v-if="error"
      role="alert"
      class="rounded-lg border border-rose-500/45 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
    >
      ▲ {{ error }}
    </div>

    <div
      v-if="loading && !ledSnapshot"
      class="rounded-xl border border-slate-200 bg-white p-8 text-center text-sm text-slate-500 dark:border-slate-800 dark:bg-slate-900/75"
    >
      正在探测 <code>qnap8528</code> LED 节点...
    </div>

    <div
      v-else-if="ledSnapshot && !ledSnapshot.available"
      class="rounded-xl border border-dashed border-slate-300 p-8 text-center text-sm text-slate-500 dark:border-slate-700"
    >
      未在宿主机 sysfs 中探测到 <code>qnap8528::*</code> LED 节点，请确认驱动已加载并挂载 <code>/sys:/host/sys:ro</code>。
    </div>

    <template v-else-if="ledSnapshot">
      <!-- Global Front Panel Brightness Bar -->
      <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2.5">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">前面板全局亮度</h2>
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium tabular-nums"
                :class="
                  displayNightMode
                    ? 'border-indigo-500/40 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
                    : effectivePanelSynced
                      ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                      : 'border-slate-300 bg-slate-100 text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300'
                "
              >
                {{
                  displayNightMode
                    ? '☾ 夜间熄灯 (0%)'
                    : effectivePanelSynced
                      ? `● 当前 ${sliderValue}%`
                      : `开机未同步 (按 ${sliderValue}% 预览)`
                }}
              </span>
            </div>
            <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
              <code>qnap8528::panel_brightness</code> · 控制所有指示灯的物理总亮度（含背板默认绿闪）；调至 0% 与夜间熄灯完全同步，恢复时回到熄灯前亮度。
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              :disabled="!isWritable || busyId !== null"
              class="rounded-lg border px-3 py-1.5 text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-45"
              :class="
                displayNightMode
                  ? 'border-amber-500/50 bg-amber-500/15 text-amber-800 hover:bg-amber-500/25 dark:text-amber-300'
                  : 'border-indigo-500/45 bg-indigo-500/12 text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
              "
              @click="handleToggleNightMode"
            >
              {{
                displayNightMode
                  ? `☀ 恢复亮度 (${ledSnapshot.last_non_zero_brightness}%)`
                  : '☾ 一键夜间熄灯'
              }}
            </button>
            <button
              type="button"
              :disabled="!isWritable || busyId !== null"
              class="rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
              @click="handleResetIndicators"
            >
              {{ busyId === 'reset' ? '重置中...' : '重置盘位/USB 为默认' }}
            </button>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <span class="text-xs tabular-nums text-slate-400">0% 熄灯</span>
          <input
            v-model.number="sliderValue"
            type="range"
            min="0"
            :max="ledSnapshot.panel_max || 100"
            step="1"
            :disabled="!isWritable"
            class="h-2 min-w-[160px] flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
            @pointerdown="onBrightnessPointerDown"
            @keydown="onSliderKeyDown"
            @keyup="onSliderKeyUp"
            @input="onSliderInput"
            @change="onSliderChange"
          />
          <span class="text-xs tabular-nums text-slate-400">{{ ledSnapshot.panel_max || 100 }}%</span>
          <span class="w-12 text-right text-sm font-bold tabular-nums text-slate-800 dark:text-slate-100">
            {{ sliderValue }}%
          </span>
        </div>

        <div class="mt-3 flex flex-wrap items-center gap-1.5 text-xs tabular-nums">
          <span class="text-[11px] text-slate-400">快捷亮度：</span>
          <button
            v-for="pct in brightnessPresets"
            :key="pct"
            type="button"
            :disabled="!isWritable || busyId !== null"
            class="rounded-md border px-2.5 py-1 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-45"
            :class="
              sliderValue === pct && effectivePanelSynced && !displayNightMode
                ? 'border-sky-500/60 bg-sky-500/15 text-sky-700 dark:text-sky-300'
                : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300 dark:hover:bg-slate-800'
            "
            @click="commitBrightnessPreset(pct)"
          >
            {{ pct }}%
          </button>
        </div>
      </section>

      <!-- Block 1: 系统状态 -->
      <section
        v-if="statusLed"
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75"
      >
        <div class="mb-3">
          <div class="flex flex-wrap items-center gap-2">
            <LedLamp
              :kind="statusLed.kind"
              :mode="statusLed.mode"
              :synced="statusLed.synced"
              :panel-brightness="sliderValue"
              :panel-synced="effectivePanelSynced"
              :delay-on-ms="currentDelayFor(statusLed)"
              :delay-off-ms="currentDelayFor(statusLed)"
            />
            <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">系统状态</h2>
            <code class="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500 dark:bg-slate-800 dark:text-slate-400">
              {{ statusLed.node_name }}
            </code>
            <span
              v-if="!statusLed.synced"
              class="inline-flex rounded-full border border-slate-300 bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400"
            >
              未同步 (sysfs=0)
            </span>
            <span
              v-if="hasExternalTrigger(statusLed)"
              class="inline-flex rounded-full border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 text-[11px] text-sky-700 dark:text-sky-300"
            >
              trigger: {{ statusLed.trigger }}
            </span>
          </div>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
            红/绿双色系统状态灯，默认 628ms 走 EC 硬件闪烁，也支持自定义软件闪烁间隔与红绿交替闪烁。
          </p>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            v-for="mode in statusLed.supported_modes"
            :key="mode"
            type="button"
            :disabled="!isWritable || busyId !== null"
            class="rounded-lg border px-3 py-1.5 text-xs transition disabled:cursor-not-allowed disabled:opacity-45"
            :class="modeButtonClass(statusLed, mode)"
            @click="handleSetMode(statusLed.id, mode)"
          >
            {{ modeLabel(statusLed, mode) }}
          </button>
        </div>

        <!-- Blink Speed Slider & Presets (visible when in timer blink mode) -->
        <div
          v-if="statusLed.has_timer && statusLed.synced && isTimerBlinkMode(statusLed.mode)"
          class="mt-3 space-y-2 border-t border-slate-100 pt-2.5 text-xs tabular-nums dark:border-slate-800/80"
        >
          <div class="flex flex-wrap items-center gap-2.5">
            <span class="text-[11px] text-slate-500 dark:text-slate-400">闪烁间隔</span>
            <span class="text-[11px] text-slate-400">快 50ms</span>
            <input
              v-model.number="customDelays[statusLed.id]"
              type="range"
              min="50"
              max="2000"
              step="10"
              :disabled="!isWritable"
              class="h-1.5 min-w-[140px] flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
              @input="onDelaySliderInput(statusLed)"
              @change="commitDelaySlider(statusLed)"
            />
            <span class="text-[11px] text-slate-400">慢 2000ms</span>
            <span class="w-15 text-right font-semibold text-slate-700 dark:text-slate-200">
              {{ currentDelayFor(statusLed) }} ms
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-slate-400">快捷：</span>
            <button
              v-for="preset in blinkPresetsFor(statusLed)"
              :key="preset.ms"
              type="button"
              :disabled="!isWritable || busyId !== null"
              class="rounded-md border px-2 py-0.5 text-[11px] font-medium transition disabled:opacity-45"
              :class="
                currentDelayFor(statusLed) === preset.ms
                  ? 'border-sky-500/60 bg-sky-500/15 text-sky-700 dark:text-sky-300'
                  : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300 dark:hover:bg-slate-800'
              "
              @click="handleSetMode(statusLed.id, statusLed.mode, preset.ms)"
            >
              {{ preset.ms }}ms<span v-if="preset.hw" class="ml-0.5 opacity-75">(硬件)</span>
            </button>
          </div>
        </div>
      </section>

      <!-- Block 2: 前置 USB 指示灯 -->
      <section
        v-if="usbLed"
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75"
      >
        <div class="mb-3">
          <div class="flex flex-wrap items-center gap-2">
            <LedLamp
              :kind="usbLed.kind"
              :mode="usbLed.mode"
              :synced="usbLed.synced"
              :panel-brightness="sliderValue"
              :panel-synced="effectivePanelSynced"
              :delay-on-ms="currentDelayFor(usbLed)"
              :delay-off-ms="currentDelayFor(usbLed)"
            />
            <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">前置 USB 指示灯</h2>
            <code class="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500 dark:bg-slate-800 dark:text-slate-400">
              {{ usbLed.node_name }}
            </code>
            <span
              v-if="!usbLed.synced"
              class="inline-flex rounded-full border border-slate-300 bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400"
            >
              未同步 (sysfs=0)
            </span>
            <span
              v-if="hasExternalTrigger(usbLed)"
              class="inline-flex rounded-full border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 text-[11px] text-sky-700 dark:text-sky-300"
            >
              trigger: {{ usbLed.trigger }}
            </span>
          </div>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
            前面板 USB 一键拷贝蓝灯，支持常亮、默认 376ms 硬件闪烁与自定义闪烁速度。
          </p>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            v-for="mode in usbLed.supported_modes"
            :key="mode"
            type="button"
            :disabled="!isWritable || busyId !== null"
            class="rounded-lg border px-3 py-1.5 text-xs transition disabled:cursor-not-allowed disabled:opacity-45"
            :class="modeButtonClass(usbLed, mode)"
            @click="handleSetMode(usbLed.id, mode)"
          >
            {{ modeLabel(usbLed, mode) }}
          </button>
        </div>

        <div
          v-if="usbLed.has_timer && usbLed.synced && isTimerBlinkMode(usbLed.mode)"
          class="mt-3 space-y-2 border-t border-slate-100 pt-2.5 text-xs tabular-nums dark:border-slate-800/80"
        >
          <div class="flex flex-wrap items-center gap-2.5">
            <span class="text-[11px] text-slate-500 dark:text-slate-400">闪烁间隔</span>
            <span class="text-[11px] text-slate-400">快 50ms</span>
            <input
              v-model.number="customDelays[usbLed.id]"
              type="range"
              min="50"
              max="2000"
              step="10"
              :disabled="!isWritable"
              class="h-1.5 min-w-[140px] flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
              @input="onDelaySliderInput(usbLed)"
              @change="commitDelaySlider(usbLed)"
            />
            <span class="text-[11px] text-slate-400">慢 2000ms</span>
            <span class="w-15 text-right font-semibold text-slate-700 dark:text-slate-200">
              {{ currentDelayFor(usbLed) }} ms
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-slate-400">快捷：</span>
            <button
              v-for="preset in blinkPresetsFor(usbLed)"
              :key="preset.ms"
              type="button"
              :disabled="!isWritable || busyId !== null"
              class="rounded-md border px-2 py-0.5 text-[11px] font-medium transition disabled:opacity-45"
              :class="
                currentDelayFor(usbLed) === preset.ms
                  ? 'border-sky-500/60 bg-sky-500/15 text-sky-700 dark:text-sky-300'
                  : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300 dark:hover:bg-slate-800'
              "
              @click="handleSetMode(usbLed.id, usbLed.mode, preset.ms)"
            >
              {{ preset.ms }}ms<span v-if="preset.hw" class="ml-0.5 opacity-75">(硬件)</span>
            </button>
          </div>
        </div>
      </section>

      <!-- Block 3: HDD1-4 -->
      <section
        v-if="hddLeds.length > 0"
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75"
      >
        <div class="mb-3">
          <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">HDD1–4（3.5 寸 SATA 机械盘位）</h2>
          <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            未设置红灯覆盖时，盘位绿灯由 SBR00 背板硬件直控并随硬盘读写自动闪烁（页面绿灯仅为示意动画，不反映真实实时读写闪烁）；设置红闪定位支持 110ms 硬件闪烁与自定义闪烁速度。
          </p>
        </div>

        <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
          <article
            v-for="item in hddLeds"
            :key="item.id"
            class="flex flex-col justify-between gap-2.5 rounded-lg border border-slate-200 bg-slate-50/60 p-3.5 dark:border-slate-800 dark:bg-slate-950/40"
          >
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <LedLamp
                  :kind="item.kind"
                  :mode="item.mode"
                  :synced="item.synced"
                  :panel-brightness="sliderValue"
                  :panel-synced="effectivePanelSynced"
                  :delay-on-ms="currentDelayFor(item)"
                  :delay-off-ms="currentDelayFor(item)"
                />
                <span class="text-xs font-semibold text-slate-900 dark:text-slate-100">{{ item.label }}</span>
                <code class="text-[10.5px] text-slate-400">{{ item.node_name }}</code>
                <span
                  v-if="hasExternalTrigger(item)"
                  class="inline-flex rounded-full border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 text-[10.5px] text-sky-700 dark:text-sky-300"
                >
                  {{ item.trigger }}
                </span>
              </div>
            </div>

            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="mode in item.supported_modes"
                :key="mode"
                type="button"
                :disabled="!isWritable || busyId !== null"
                class="rounded-md border px-2.5 py-1 text-xs transition disabled:cursor-not-allowed disabled:opacity-45"
                :class="modeButtonClass(item, mode)"
                @click="handleSetMode(item.id, mode)"
              >
                {{ modeLabel(item, mode) }}
              </button>
            </div>

            <div
              v-if="item.has_timer && item.synced && isTimerBlinkMode(item.mode)"
              class="space-y-1.5 border-t border-slate-200/70 pt-2 text-[11px] tabular-nums dark:border-slate-800"
            >
              <div class="flex items-center gap-2">
                <span class="text-slate-500 dark:text-slate-400">速度</span>
                <input
                  v-model.number="customDelays[item.id]"
                  type="range"
                  min="50"
                  max="2000"
                  step="10"
                  :disabled="!isWritable"
                  class="h-1.5 min-w-[90px] flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
                  @input="onDelaySliderInput(item)"
                  @change="commitDelaySlider(item)"
                />
                <span class="w-14 text-right font-semibold text-slate-700 dark:text-slate-200">
                  {{ currentDelayFor(item) }} ms
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-1">
                <button
                  v-for="preset in blinkPresetsFor(item)"
                  :key="preset.ms"
                  type="button"
                  :disabled="!isWritable || busyId !== null"
                  class="rounded-md border px-1.5 py-0.5 font-medium transition disabled:opacity-45"
                  :class="
                    currentDelayFor(item) === preset.ms
                      ? 'border-sky-500/60 bg-sky-500/15 text-sky-700 dark:text-sky-300'
                      : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800'
                  "
                  @click="handleSetMode(item.id, item.mode, preset.ms)"
                >
                  {{ preset.ms }}ms<span v-if="preset.hw" class="ml-0.5 opacity-75">硬件</span>
                </button>
              </div>
            </div>
          </article>
        </div>
      </section>

      <!-- Block 4: SSD1-2 -->
      <section
        v-if="m2Leds.length > 0"
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75"
      >
        <div class="mb-3">
          <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">SSD1–2（M.2 NVMe 槽位）</h2>
          <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            EC 同时接管绿色活动灯与红色故障/定位灯，支持默认 110ms 硬件闪烁与自定义闪烁速度。
          </p>
        </div>

        <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
          <article
            v-for="item in m2Leds"
            :key="item.id"
            class="flex flex-col justify-between gap-2.5 rounded-lg border border-slate-200 bg-slate-50/60 p-3.5 dark:border-slate-800 dark:bg-slate-950/40"
          >
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <LedLamp
                  :kind="item.kind"
                  :mode="item.mode"
                  :synced="item.synced"
                  :panel-brightness="sliderValue"
                  :panel-synced="effectivePanelSynced"
                  :delay-on-ms="currentDelayFor(item)"
                  :delay-off-ms="currentDelayFor(item)"
                />
                <span class="text-xs font-semibold text-slate-900 dark:text-slate-100">{{ item.label }}</span>
                <code class="text-[10.5px] text-slate-400">{{ item.node_name }}</code>
                <span
                  v-if="!item.synced"
                  class="inline-flex rounded-full border border-slate-300 bg-slate-100 px-1.5 py-0.5 text-[10.5px] text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400"
                >
                  未同步 (sysfs=0)
                </span>
                <span
                  v-if="hasExternalTrigger(item)"
                  class="inline-flex rounded-full border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 text-[10.5px] text-sky-700 dark:text-sky-300"
                >
                  {{ item.trigger }}
                </span>
              </div>
            </div>

            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="mode in item.supported_modes"
                :key="mode"
                type="button"
                :disabled="!isWritable || busyId !== null"
                class="rounded-md border px-2.5 py-1 text-xs transition disabled:cursor-not-allowed disabled:opacity-45"
                :class="modeButtonClass(item, mode)"
                @click="handleSetMode(item.id, mode)"
              >
                {{ modeLabel(item, mode) }}
              </button>
            </div>

            <div
              v-if="item.has_timer && item.synced && isTimerBlinkMode(item.mode)"
              class="space-y-1.5 border-t border-slate-200/70 pt-2 text-[11px] tabular-nums dark:border-slate-800"
            >
              <div class="flex items-center gap-2">
                <span class="text-slate-500 dark:text-slate-400">速度</span>
                <input
                  v-model.number="customDelays[item.id]"
                  type="range"
                  min="50"
                  max="2000"
                  step="10"
                  :disabled="!isWritable"
                  class="h-1.5 min-w-[90px] flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
                  @input="onDelaySliderInput(item)"
                  @change="commitDelaySlider(item)"
                />
                <span class="w-14 text-right font-semibold text-slate-700 dark:text-slate-200">
                  {{ currentDelayFor(item) }} ms
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-1">
                <button
                  v-for="preset in blinkPresetsFor(item)"
                  :key="preset.ms"
                  type="button"
                  :disabled="!isWritable || busyId !== null"
                  class="rounded-md border px-1.5 py-0.5 font-medium transition disabled:opacity-45"
                  :class="
                    currentDelayFor(item) === preset.ms
                      ? 'border-sky-500/60 bg-sky-500/15 text-sky-700 dark:text-sky-300'
                      : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800'
                  "
                  @click="handleSetMode(item.id, item.mode, preset.ms)"
                >
                  {{ preset.ms }}ms<span v-if="preset.hw" class="ml-0.5 opacity-75">硬件</span>
                </button>
              </div>
            </div>
          </article>
        </div>
      </section>
    </template>
  </div>
</template>
