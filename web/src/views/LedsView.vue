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
import { useSystemInfo } from '../composables/useSystemInfo'
import { setLEDSnapshot, useTelemetry } from '../composables/useTelemetry'

const { ledSnapshot } = useTelemetry()
const { deviceModel, backplaneModel } = useSystemInfo()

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

const selectedBezelId = ref<string>('status')

const statusLed = computed(() =>
  ledSnapshot.value?.items.find((i) => i.kind === 'status') ?? null,
)
const indicatorLeds = computed(() =>
  (ledSnapshot.value?.items ?? []).filter((i) => i.kind !== 'panel_brightness'),
)
const showColdBootNotice = computed(() => {
  const snap = ledSnapshot.value
  if (!snap || !snap.available) return false
  if (!snap.any_synced) return true
  return Boolean(statusLed.value && !statusLed.value.synced)
})

function bezelLabel(item: LEDState): string {
  if (item.id === 'status') return 'STATUS'
  if (item.id === 'usb') return 'USB'
  if (item.id === 'ident') return 'IDENT'
  if (item.id === 'jbod') return 'JBOD'
  if (item.id.toLowerCase() === '10gbe') return '10G'
  if (item.id.startsWith('hdd')) return `HDD${item.id.slice(3)}`
  if (item.id.startsWith('m2ssd')) return `M.2 ${item.id.slice(5)}`
  return item.id.toUpperCase()
}

function shouldShowBezelDivider(idx: number): boolean {
  const items = indicatorLeds.value
  if (idx === 0) return false
  const prev = items[idx - 1]?.kind
  const cur = items[idx]?.kind
  const groupOf = (k: string | undefined) =>
    k === 'status' || k === 'usb' ? 'sys' : k === 'hdd' ? 'hdd' : k === 'm2ssd' ? 'ssd' : 'other'
  return groupOf(prev) !== groupOf(cur)
}

function itemDescription(item: LEDState): string {
  switch (item.kind) {
    case 'status':
      return '红/绿双色状态灯'
    case 'usb':
      return '前置 USB 拷贝蓝灯'
    case 'hdd':
      return backplaneModel.value
        ? `${backplaneModel.value} 背板读写绿闪（示意） · 支持红闪定位`
        : '背板读写绿闪（示意） · 支持红闪定位'
    case 'm2ssd':
      return 'EC 绿灯 / 红闪定位'
    default:
      if (item.id === 'ident') return '机箱定位识别灯'
      if (item.id === 'jbod') return '扩展柜指示灯'
      if (item.id.toLowerCase() === '10gbe') return '10GbE 网络指示灯'
      return item.kind
  }
}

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
    return '硬件默认'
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
  if (!active) return ''
  switch (mode) {
    case 'green':
    case 'green_blink':
      return 'qb-btn-emerald'
    case 'red':
    case 'red_blink':
    case 'locate':
      return 'qb-btn-rose'
    case 'bicolor_blink':
      return 'qb-btn-amber'
    case 'blue':
    case 'blue_blink':
      return 'qb-btn-accent'
    default:
      if (item.kind === 'hdd') return 'qb-btn-emerald'
      return 'qb-btn-accent'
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
  <div class="flex flex-col gap-3.5">
    <!-- Read-Only Mount Hint -->
    <div v-if="ledSnapshot && !ledSnapshot.writable" role="status" class="qb-notice qb-notice-amber">
      <span>
        <strong>ℹ 当前 LED 节点为只读状态</strong>：如需控制前面板亮度与灯光，请在
        <code>docker-compose.yml</code> 中并行挂载可写目录
        <code>/sys/devices/platform/qnap8528/leds:/host/leds:rw</code>。
      </span>
    </div>

    <!-- Cold-Boot Unsynced Driver Notice -->
    <div v-if="showColdBootNotice" class="qb-notice qb-notice-accent">
      <div class="min-w-0 flex-1 text-[var(--qb-text-1)]">
        <strong>开机状态同步说明</strong>：<code>qnap8528</code> 驱动无法从 EC 回读开机前灯态，未写入节点在 sysfs 恒读作 <code>0</code>。任意写入一次即可同步并在同开机周期内保留。
      </div>
      <button
        type="button"
        :disabled="!isWritable || busyId !== null"
        class="qb-btn qb-btn-sm qb-btn-primary shrink-0"
        @click="handleInitDefaults"
      >
        {{ busyId === 'init' ? '同步中...' : '初始化推荐灯光 (80% + 绿灯)' }}
      </button>
    </div>

    <div v-if="error" role="alert" class="qb-notice qb-notice-rose">
      <span>▲ {{ error }}</span>
      <button type="button" class="qb-btn qb-btn-xs" @click="loadLEDs">重试</button>
    </div>

    <div
      v-if="loading && !ledSnapshot"
      class="qb-panel p-8 text-center text-xs text-[var(--qb-text-3)]"
    >
      正在探测 <code>qnap8528</code> LED 节点...
    </div>

    <div
      v-else-if="ledSnapshot && !ledSnapshot.available"
      class="qb-panel p-8 text-center text-xs text-[var(--qb-text-3)]"
    >
      未在宿主机 sysfs 中探测到 <code>qnap8528::*</code> LED 节点，请确认驱动已加载并挂载 <code>/sys:/host/sys:ro</code>。
    </div>

    <template v-else-if="ledSnapshot">
      <!-- Global Front Panel Brightness + Simulated Bezel Strip -->
      <section class="qb-panel">
        <div class="qb-panel-head">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="qb-panel-title">前面板全局亮度</h2>
            <span
              class="qb-tag tabular-nums"
              :class="
                displayNightMode
                  ? 'qb-tag-sleep'
                  : effectivePanelSynced
                    ? 'qb-tag-ok'
                    : ''
              "
            >
              {{
                displayNightMode
                  ? '☾ 夜间熄灯 (0%)'
                  : effectivePanelSynced
                    ? `● ${sliderValue}%`
                    : `未同步 (预览 ${sliderValue}%)`
              }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              :disabled="!isWritable || busyId !== null"
              class="qb-btn qb-btn-sm"
              :class="displayNightMode ? 'qb-btn-accent' : ''"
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
              class="qb-btn qb-btn-sm"
              @click="handleResetIndicators"
            >
              {{ busyId === 'reset' ? '重置中...' : '重置盘位/USB 默认' }}
            </button>
          </div>
        </div>

        <div class="qb-panel-body flex flex-col gap-3.5">
          <!-- Simulated Front Bezel Strip -->
          <div class="bezel-strip">
            <div class="flex items-center gap-2.5">
              <span class="qb-mono text-[11px] tracking-[0.08em] text-[var(--qb-text-3)]">
                {{ deviceModel.toUpperCase().startsWith('QNAP') ? deviceModel.toUpperCase() : `QNAP ${deviceModel.toUpperCase()}` }} FRONT BEZEL
              </span>
              <span class="qb-badge-xs qb-mono tabular-nums">亮度 {{ sliderValue }}%</span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <template v-for="(item, idx) in indicatorLeds" :key="'bz-' + item.id">
                <span
                  v-if="shouldShowBezelDivider(idx)"
                  class="mx-1 h-[22px] w-px shrink-0 bg-[var(--qb-border-strong)]"
                  aria-hidden="true"
                ></span>
                <button
                  type="button"
                  class="bezel-node"
                  :class="{ 'is-selected': selectedBezelId === item.id }"
                  @click="selectedBezelId = item.id"
                >
                  <LedLamp
                    :kind="item.kind"
                    :mode="item.mode"
                    :synced="item.synced"
                    :panel-brightness="sliderValue"
                    :panel-synced="effectivePanelSynced"
                    :delay-on-ms="currentDelayFor(item)"
                    :delay-off-ms="currentDelayFor(item)"
                  />
                  <span class="qb-mono">{{ bezelLabel(item) }}</span>
                </button>
              </template>
            </div>
          </div>

          <!-- Smooth Brightness Slider + Segmented Presets -->
          <div class="flex flex-wrap items-center gap-3">
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">0%</span>
            <input
              v-model.number="sliderValue"
              type="range"
              min="0"
              :max="ledSnapshot.panel_max || 100"
              step="1"
              aria-label="前面板全局亮度"
              :disabled="!isWritable"
              class="qb-range h-1.5 min-w-[160px] flex-1"
              @pointerdown="onBrightnessPointerDown"
              @keydown="onSliderKeyDown"
              @keyup="onSliderKeyUp"
              @input="onSliderInput"
              @change="onSliderChange"
            />
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ ledSnapshot.panel_max || 100 }}%</span>
            <strong class="qb-mono tabular-nums w-11 text-right text-sm text-[var(--qb-text-1)]">
              {{ sliderValue }}%
            </strong>
            <div class="qb-seg" role="group" aria-label="快捷亮度档位">
              <button
                v-for="pct in brightnessPresets"
                :key="pct"
                type="button"
                :disabled="!isWritable || busyId !== null"
                :class="{ 'is-active': sliderValue === pct && effectivePanelSynced && !displayNightMode }"
                @click="commitBrightnessPreset(pct)"
              >
                {{ pct }}%
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- High-Density Hardware LED Node Matrix -->
      <section class="qb-panel">
        <div class="qb-panel-head">
          <h2 class="qb-panel-title">指示灯节点矩阵</h2>
        </div>

        <div class="overflow-x-auto">
          <table class="qb-tbl">
            <thead>
              <tr>
                <th>灯位 / sysfs 节点</th>
                <th>当前状态</th>
                <th>模式切换</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in indicatorLeds"
                :key="item.id"
                :class="selectedBezelId === item.id ? 'led-row-selected' : ''"
                @click="selectedBezelId = item.id"
              >
                <td class="w-[230px]">
                  <div class="flex items-center gap-2.5">
                    <LedLamp
                      :kind="item.kind"
                      :mode="item.mode"
                      :synced="item.synced"
                      :panel-brightness="sliderValue"
                      :panel-synced="effectivePanelSynced"
                      :delay-on-ms="currentDelayFor(item)"
                      :delay-off-ms="currentDelayFor(item)"
                    />
                    <div class="min-w-0">
                      <div class="flex flex-wrap items-center gap-1.5 font-semibold text-[var(--qb-text-1)]">
                        <span>{{ item.label }}</span>
                        <span
                          v-if="!item.synced && item.kind !== 'hdd'"
                          class="qb-badge-xs qb-mono"
                        >
                          未同步
                        </span>
                        <span
                          v-if="hasExternalTrigger(item)"
                          class="qb-tag qb-tag-accent qb-mono"
                        >
                          {{ item.trigger }}
                        </span>
                      </div>
                      <code class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">{{ item.node_name }}</code>
                    </div>
                  </div>
                </td>

                <td class="w-[175px] text-[11.5px] text-[var(--qb-text-2)]">
                  <div>{{ modeLabel(item, item.mode) }}</div>
                  <div class="text-[10.5px] text-[var(--qb-text-3)]">{{ itemDescription(item) }}</div>
                </td>

                <td>
                  <div class="flex flex-wrap gap-1.5">
                    <button
                      v-for="mode in item.supported_modes"
                      :key="mode"
                      type="button"
                      :disabled="!isWritable || busyId !== null"
                      class="qb-btn qb-btn-xs"
                      :class="modeButtonClass(item, mode)"
                      @click.stop="handleSetMode(item.id, mode)"
                    >
                      {{ modeLabel(item, mode) }}
                    </button>
                  </div>

                  <!-- Blink Frequency Micro-Slider (Contextual: only shown in timer blink mode) -->
                  <div
                    v-if="item.has_timer && item.synced && isTimerBlinkMode(item.mode)"
                    class="qb-mono tabular-nums mt-2 flex flex-wrap items-center gap-2 border-t border-[var(--qb-border)] pt-2"
                    @click.stop
                  >
                    <span class="text-[10.5px] text-[var(--qb-text-3)]">间隔</span>
                    <input
                      v-model.number="customDelays[item.id]"
                      type="range"
                      min="50"
                      max="2000"
                      step="10"
                      :aria-label="`${item.label} 闪烁间隔`"
                      :disabled="!isWritable"
                      class="qb-range h-1.5 w-36"
                      @input="onDelaySliderInput(item)"
                      @change="commitDelaySlider(item)"
                    />
                    <span class="min-w-[52px] text-[11px] font-semibold text-[var(--qb-text-1)]">
                      {{ currentDelayFor(item) }}ms
                    </span>
                    <button
                      v-for="preset in blinkPresetsFor(item)"
                      :key="preset.ms"
                      type="button"
                      :disabled="!isWritable || busyId !== null"
                      class="qb-btn qb-btn-xs"
                      :class="currentDelayFor(item) === preset.ms ? 'qb-btn-accent' : ''"
                      @click="handleSetMode(item.id, item.mode, preset.ms)"
                    >
                      {{ preset.ms }}ms<span v-if="preset.hw" class="ml-0.5 opacity-75">硬件</span>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.bezel-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
  padding: 12px 16px;
  background: var(--qb-bg-subtle);
  border: 1px solid var(--qb-border);
  border-radius: 7px;
}

.bezel-node {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  min-width: 48px;
  white-space: nowrap;
  font-size: 10px;
  font-weight: 500;
  color: var(--qb-text-2);
  padding: 5px 7px;
  border-radius: 5px;
  transition: background-color 120ms ease, color 120ms ease;
}

.bezel-node:hover {
  background: var(--qb-bg-hover);
  color: var(--qb-text-1);
}

.bezel-node.is-selected {
  background: var(--qb-bg-active);
  color: var(--qb-accent);
  font-weight: 600;
}

.led-row-selected :deep(td),
.led-row-selected td {
  background: var(--qb-bg-active);
}
</style>
