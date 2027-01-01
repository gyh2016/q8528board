<script setup lang="ts">
import { computed, ref } from 'vue'
import type { TelemetrySnapshot } from '../api/types'

const props = withDefaults(
  defineProps<{
    items: TelemetrySnapshot[]
    minRpm?: number | null
  }>(),
  {
    minRpm: 900,
  },
)

const windowSec = ref<300 | 900>(900)
const paused = ref(false)
const frozenItems = ref<TelemetrySnapshot[]>([])
const hoverIndex = ref<number | null>(null)

const visibleSeries = ref({
  cpuPkg: true,
  cpuMax: false,
  sys: true,
  caseTemp: true,
  hddMax: true,
  nvmeMax: true,
})

function togglePause() {
  if (!paused.value) {
    frozenItems.value = [...props.items]
    paused.value = true
  } else {
    paused.value = false
    frozenItems.value = []
  }
}

const sourceItems = computed(() => (paused.value ? frozenItems.value : props.items))

const points = computed(() => {
  const arr = sourceItems.value
  if (arr.length === 0) return []
  const latestTs = arr[arr.length - 1].ts
  const cutoff = latestTs - windowSec.value * 1000
  return arr.filter((p) => p.ts >= cutoff)
})

const W = 760
const PAD = { left: 42, right: 16, top: 10, bottom: 22 }
const PLOT_W = W - PAD.left - PAD.right

const H_TEMP = 152
const PLOT_H_TEMP = H_TEMP - PAD.top - PAD.bottom

const H_RPM = 104
const PLOT_H_RPM = H_RPM - PAD.top - PAD.bottom

const W_TWIN = 370
const PAD_TWIN = { left: 38, right: 12, top: 10, bottom: 22 }
const PLOT_W_TWIN = W_TWIN - PAD_TWIN.left - PAD_TWIN.right
const H_TWIN = 104
const PLOT_H_TWIN = H_TWIN - PAD_TWIN.top - PAD_TWIN.bottom

const tempBounds = computed(() => {
  let maxT = 95
  let minT = 25
  for (const p of points.value) {
    const vals = [
      p.temperatures.cpu_pkg,
      p.temperatures.cpu_max,
      p.temperatures.sys,
      p.temperatures.case,
      p.temperatures.hdd_max,
      p.temperatures.nvme_max,
    ]
    for (const v of vals) {
      if (v !== null) {
        if (v > maxT - 5) maxT = Math.ceil((v + 8) / 10) * 10
        if (v < minT + 2) minT = Math.max(0, Math.floor((v - 5) / 10) * 10)
      }
    }
  }
  return { min: minT, max: maxT }
})

const rpmBounds = computed(() => {
  let maxR = 2600
  let minR = 600
  for (const p of points.value) {
    if (p.fan.rpm !== null) {
      if (p.fan.rpm > maxR - 100) maxR = Math.ceil((p.fan.rpm + 200) / 400) * 400
      if (p.fan.rpm < minR) minR = 0
    }
  }
  return { min: minR, max: maxR }
})

const diskIoBounds = computed(() => {
  let maxMB = 80
  for (const p of points.value) {
    const peak = Math.max(p.system?.disk_read_mbs ?? 0, p.system?.disk_write_mbs ?? 0)
    if (peak > maxMB * 0.85) {
      if (peak <= 120) maxMB = Math.ceil((peak + 20) / 20) * 20
      else maxMB = Math.ceil((peak + 40) / 50) * 50
    }
  }
  return { min: 0, max: maxMB }
})

function xAtWide(index: number, total: number): number {
  if (total <= 1) return PAD.left + PLOT_W
  return PAD.left + (index / (total - 1)) * PLOT_W
}

function xAtTwin(index: number, total: number): number {
  if (total <= 1) return PAD_TWIN.left + PLOT_W_TWIN
  return PAD_TWIN.left + (index / (total - 1)) * PLOT_W_TWIN
}

function yTemp(v: number): number {
  const { min, max } = tempBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD.top + PLOT_H_TEMP - Math.max(0, Math.min(1, ratio)) * PLOT_H_TEMP
}

function yRpm(v: number): number {
  const { min, max } = rpmBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD.top + PLOT_H_RPM - Math.max(0, Math.min(1, ratio)) * PLOT_H_RPM
}

function yPct(v: number): number {
  const ratio = Math.max(0, Math.min(100, v)) / 100
  return PAD_TWIN.top + PLOT_H_TWIN - ratio * PLOT_H_TWIN
}

function yDiskIo(v: number): number {
  const { min, max } = diskIoBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD_TWIN.top + PLOT_H_TWIN - Math.max(0, Math.min(1, ratio)) * PLOT_H_TWIN
}

function buildLine(
  extractor: (s: TelemetrySnapshot) => number | null,
  xFn: (idx: number, total: number) => number,
  yFn: (v: number) => number,
): string {
  const arr = points.value
  const coords: string[] = []
  for (let i = 0; i < arr.length; i++) {
    const val = extractor(arr[i])
    if (val === null) continue
    coords.push(`${xFn(i, arr.length).toFixed(1)},${yFn(val).toFixed(1)}`)
  }
  return coords.join(' ')
}

const cpuPkgLine = computed(() => buildLine((s) => s.temperatures.cpu_pkg, xAtWide, yTemp))
const cpuMaxLine = computed(() => buildLine((s) => s.temperatures.cpu_max, xAtWide, yTemp))
const sysLine = computed(() => buildLine((s) => s.temperatures.sys, xAtWide, yTemp))
const caseLine = computed(() => buildLine((s) => s.temperatures.case, xAtWide, yTemp))
const hddMaxLine = computed(() => buildLine((s) => s.temperatures.hdd_max, xAtWide, yTemp))
const nvmeMaxLine = computed(() => buildLine((s) => s.temperatures.nvme_max, xAtWide, yTemp))
const rpmLine = computed(() => buildLine((s) => s.fan.rpm, xAtWide, yRpm))

const rpmArea = computed(() => {
  const line = rpmLine.value
  if (!line || points.value.length < 2) return ''
  const firstX = xAtWide(0, points.value.length).toFixed(1)
  const lastX = xAtWide(points.value.length - 1, points.value.length).toFixed(1)
  const baseY = (PAD.top + PLOT_H_RPM).toFixed(1)
  return `${firstX},${baseY} ${line} ${lastX},${baseY}`
})

const cpuUsageLine = computed(() =>
  buildLine((s) => s.system?.cpu_usage_percent ?? null, xAtTwin, yPct),
)
const memUsageLine = computed(() =>
  buildLine((s) => s.system?.mem_usage_percent ?? null, xAtTwin, yPct),
)
const diskReadLine = computed(() =>
  buildLine((s) => s.system?.disk_read_mbs ?? null, xAtTwin, yDiskIo),
)
const diskWriteLine = computed(() =>
  buildLine((s) => s.system?.disk_write_mbs ?? null, xAtTwin, yDiskIo),
)

const hasHddData = computed(() => points.value.some((p) => p.temperatures.hdd_max !== null))
const hasNvmeData = computed(() => points.value.some((p) => p.temperatures.nvme_max !== null))
const hasSystemData = computed(() =>
  points.value.some(
    (p) =>
      (p.system?.cpu_usage_percent !== null && p.system?.cpu_usage_percent !== undefined) ||
      (p.system?.mem_usage_percent !== null && p.system?.mem_usage_percent !== undefined) ||
      (p.system?.disk_read_mbs !== null && p.system?.disk_read_mbs !== undefined) ||
      (p.system?.disk_write_mbs !== null && p.system?.disk_write_mbs !== undefined),
  ),
)

const tempTicks = computed(() => {
  const { min, max } = tempBounds.value
  const step = Math.max(10, Math.round((max - min) / 3 / 10) * 10)
  const out: number[] = []
  for (let t = Math.ceil(min / 10) * 10; t <= max; t += step) {
    out.push(t)
  }
  return out
})

const rpmTicks = computed(() => {
  const { min, max } = rpmBounds.value
  const out: number[] = []
  for (let i = 0; i <= 3; i++) {
    out.push(Math.round((min + ((max - min) * i) / 3) / 100) * 100)
  }
  return out
})

const ioTicks = computed(() => {
  const max = diskIoBounds.value.max
  return [0, Math.round(max / 2), max]
})

const xTicks = computed(() => {
  const arr = points.value
  if (arr.length === 0) return []
  const spanMs = arr[arr.length - 1].ts - arr[0].ts
  const fmt = spanMs < 180_000 ? formatTime : formatHM
  const count = Math.min(5, arr.length)
  if (count === 1) {
    return [{ x: xAtWide(0, 1), label: fmt(arr[0].ts) }]
  }
  const out: { x: number; label: string }[] = []
  for (let i = 0; i < count; i++) {
    const idx = Math.round((i / (count - 1)) * (arr.length - 1))
    out.push({ x: xAtWide(idx, arr.length), label: fmt(arr[idx].ts) })
  }
  return out
})

const activePoint = computed(() => {
  if (points.value.length === 0) return null
  if (hoverIndex.value !== null) {
    const clamped = Math.min(points.value.length - 1, Math.max(0, hoverIndex.value))
    return points.value[clamped] ?? null
  }
  return points.value[points.value.length - 1]
})

const hoverXWide = computed(() => {
  if (hoverIndex.value === null || points.value.length === 0) return null
  const clamped = Math.min(points.value.length - 1, Math.max(0, hoverIndex.value))
  return xAtWide(clamped, points.value.length)
})

const hoverXTwin = computed(() => {
  if (hoverIndex.value === null || points.value.length === 0) return null
  const clamped = Math.min(points.value.length - 1, Math.max(0, hoverIndex.value))
  return xAtTwin(clamped, points.value.length)
})

function onWidePointerMove(e: PointerEvent) {
  const svg = e.currentTarget as SVGSVGElement
  const rect = svg.getBoundingClientRect()
  if (rect.width <= 0 || points.value.length === 0) return
  const relX = ((e.clientX - rect.left) / rect.width) * W
  const ratio = Math.max(0, Math.min(1, (relX - PAD.left) / PLOT_W))
  hoverIndex.value = Math.round(ratio * Math.max(0, points.value.length - 1))
}

function onTwinPointerMove(e: PointerEvent) {
  const svg = e.currentTarget as SVGSVGElement
  const rect = svg.getBoundingClientRect()
  if (rect.width <= 0 || points.value.length === 0) return
  const relX = ((e.clientX - rect.left) / rect.width) * W_TWIN
  const ratio = Math.max(0, Math.min(1, (relX - PAD_TWIN.left) / PLOT_W_TWIN))
  hoverIndex.value = Math.round(ratio * Math.max(0, points.value.length - 1))
}

function onPointerLeave() {
  hoverIndex.value = null
}

function formatTime(ts: number): string {
  return new Date(ts).toLocaleTimeString('zh-CN', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function formatHM(ts: number): string {
  return new Date(ts).toLocaleTimeString('zh-CN', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
  })
}

function fmtTemp(v: number | null | undefined): string {
  return v === null || v === undefined ? '--' : `${v.toFixed(1)}°C`
}

function fmtNum(v: number | null | undefined): string {
  return v === null || v === undefined ? '--' : v.toFixed(1)
}
</script>

<template>
  <section class="qb-panel">
    <div class="qb-panel-head">
      <h2 class="qb-panel-title">温度与转速趋势</h2>
      <div class="flex flex-wrap items-center gap-2">
        <div class="qb-seg" role="group" aria-label="时间窗口">
          <button
            type="button"
            :class="{ 'is-active': windowSec === 300 }"
            @click="windowSec = 300"
          >
            5 分钟
          </button>
          <button
            type="button"
            :class="{ 'is-active': windowSec === 900 }"
            @click="windowSec = 900"
          >
            15 分钟
          </button>
        </div>

        <button type="button" class="qb-btn qb-btn-sm" @click="togglePause">
          {{ paused ? '▶ 继续滚动' : '❚❚ 暂停' }}
        </button>
      </div>
    </div>

    <!-- Empty Waiting State -->
    <div
      v-if="points.length === 0"
      class="flex h-64 items-center justify-center text-xs text-[var(--qb-text-3)]"
    >
      正在等待实时遥测采样...
    </div>

    <template v-else>
      <!-- Synchronized Live / Hover Readout Strip -->
      <div
        v-if="activePoint"
        class="qb-mono tabular-nums flex flex-wrap items-center justify-between gap-2 border-b border-[var(--qb-border)] bg-[var(--qb-bg-subtle)] px-4 py-2 text-[11.5px]"
      >
        <span class="font-semibold text-[var(--qb-text-1)]">
          {{ hoverIndex !== null ? formatTime(activePoint.ts) : `LIVE · ${formatTime(activePoint.ts)}` }}
        </span>
        <div class="flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span style="color: var(--qb-accent)">CPU {{ fmtTemp(activePoint.temperatures.cpu_pkg) }}</span>
          <span style="color: var(--qb-amber)">SYS {{ fmtTemp(activePoint.temperatures.sys) }}</span>
          <span style="color: var(--qb-purple)">CASE {{ fmtTemp(activePoint.temperatures.case) }}</span>
          <span v-if="activePoint.temperatures.hdd_max !== null" style="color: var(--qb-rose)">
            HDD {{ fmtTemp(activePoint.temperatures.hdd_max) }}
          </span>
          <span v-if="activePoint.temperatures.nvme_max !== null" style="color: var(--qb-teal)">
            NVMe {{ fmtTemp(activePoint.temperatures.nvme_max) }}
          </span>
          <span class="font-semibold" style="color: var(--qb-emerald)">
            FAN {{ activePoint.fan.rpm ?? '--' }} RPM
          </span>
          <span
            v-if="activePoint.system?.cpu_usage_percent !== null && activePoint.system?.cpu_usage_percent !== undefined"
            style="color: var(--qb-indigo)"
          >
            负载 {{ activePoint.system.cpu_usage_percent.toFixed(1) }}%
          </span>
          <span
            v-if="activePoint.system?.disk_read_mbs !== null && activePoint.system?.disk_read_mbs !== undefined"
            style="color: var(--qb-cyan)"
          >
            读 {{ fmtNum(activePoint.system.disk_read_mbs) }} / 写 {{ fmtNum(activePoint.system.disk_write_mbs) }} MB/s
          </span>
        </div>
      </div>

      <!-- Lane 01: Sensor Temperatures (°C) -->
      <div class="border-b border-[var(--qb-border)] px-3.5 pb-1.5 pt-2.5">
        <div class="mb-1.5 flex flex-wrap items-center justify-between gap-2 text-[11px]">
          <span class="font-semibold text-[var(--qb-text-2)]">01 · 传感器温度 (°C)</span>
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              :aria-pressed="visibleSeries.cpuPkg"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.cpuPkg ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.cpuPkg = !visibleSeries.cpuPkg"
            >
              <span class="inline-block w-2.5 border-t-2" style="border-color: var(--qb-accent)"></span>
              CPU 封装
            </button>
            <button
              type="button"
              :aria-pressed="visibleSeries.cpuMax"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.cpuMax ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.cpuMax = !visibleSeries.cpuMax"
            >
              <span class="inline-block w-2.5 border-t-2 border-dashed" style="border-color: var(--qb-cyan)"></span>
              CPU 最高核
            </button>
            <button
              type="button"
              :aria-pressed="visibleSeries.sys"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.sys ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.sys = !visibleSeries.sys"
            >
              <span class="inline-block w-2.5 border-t-2 border-dashed" style="border-color: var(--qb-amber)"></span>
              主板 SYS
            </button>
            <button
              type="button"
              :aria-pressed="visibleSeries.caseTemp"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.caseTemp ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.caseTemp = !visibleSeries.caseTemp"
            >
              <span class="inline-block w-2.5 border-t-2 border-dotted" style="border-color: var(--qb-purple)"></span>
              机箱 CASE
            </button>
            <button
              v-if="hasHddData"
              type="button"
              :aria-pressed="visibleSeries.hddMax"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.hddMax ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.hddMax = !visibleSeries.hddMax"
            >
              <span class="inline-block w-2.5 border-t-2 border-dashed" style="border-color: var(--qb-rose)"></span>
              HDD 最高
            </button>
            <button
              v-if="hasNvmeData"
              type="button"
              :aria-pressed="visibleSeries.nvmeMax"
              class="inline-flex items-center gap-1.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] px-2 py-0.5 text-[11px] text-[var(--qb-text-2)] transition-opacity"
              :class="visibleSeries.nvmeMax ? 'opacity-100' : 'opacity-40'"
              @click="visibleSeries.nvmeMax = !visibleSeries.nvmeMax"
            >
              <span class="inline-block w-2.5 border-t-2" style="border-color: var(--qb-teal)"></span>
              NVMe 最高
            </button>
          </div>
        </div>

        <svg
          :viewBox="`0 0 ${W} ${H_TEMP}`"
          class="block h-auto w-full select-none touch-none cursor-crosshair"
          role="img"
          aria-label="实时传感器温度折线图"
          @pointermove="onWidePointerMove"
          @pointerleave="onPointerLeave"
        >
          <g v-for="t in tempTicks" :key="'t-' + t">
            <line
              :x1="PAD.left"
              :y1="yTemp(t)"
              :x2="W - PAD.right"
              :y2="yTemp(t)"
              stroke="var(--qb-border)"
              stroke-width="1"
            />
            <text
              :x="PAD.left - 6"
              :y="yTemp(t) + 3"
              text-anchor="end"
              fill="var(--qb-text-3)"
              font-size="9.5"
              class="qb-mono"
            >
              {{ t }}°
            </text>
          </g>

          <!-- 85°C Thermal Throttle Threshold -->
          <line
            :x1="PAD.left"
            :y1="yTemp(85)"
            :x2="W - PAD.right"
            :y2="yTemp(85)"
            stroke="var(--qb-rose)"
            stroke-opacity="0.45"
            stroke-dasharray="4 3"
            stroke-width="1"
          />
          <text
            :x="W - PAD.right - 2"
            :y="yTemp(85) - 3"
            text-anchor="end"
            fill="var(--qb-rose)"
            font-size="9"
            opacity="0.85"
          >
            85°C 降频警戒
          </text>

          <polyline
            v-if="visibleSeries.caseTemp && caseLine"
            fill="none"
            stroke="var(--qb-purple)"
            stroke-width="1.5"
            stroke-dasharray="2 3"
            stroke-linejoin="round"
            :points="caseLine"
          />
          <polyline
            v-if="visibleSeries.hddMax && hddMaxLine"
            fill="none"
            stroke="var(--qb-rose)"
            stroke-width="1.5"
            stroke-dasharray="4 2"
            stroke-linejoin="round"
            :points="hddMaxLine"
          />
          <polyline
            v-if="visibleSeries.nvmeMax && nvmeMaxLine"
            fill="none"
            stroke="var(--qb-teal)"
            stroke-width="1.6"
            stroke-linejoin="round"
            :points="nvmeMaxLine"
          />
          <polyline
            v-if="visibleSeries.sys && sysLine"
            fill="none"
            stroke="var(--qb-amber)"
            stroke-width="1.7"
            stroke-dasharray="5 3"
            stroke-linejoin="round"
            :points="sysLine"
          />
          <polyline
            v-if="visibleSeries.cpuMax && cpuMaxLine"
            fill="none"
            stroke="var(--qb-cyan)"
            stroke-width="1.4"
            stroke-dasharray="3 2"
            stroke-linejoin="round"
            :points="cpuMaxLine"
          />
          <polyline
            v-if="visibleSeries.cpuPkg && cpuPkgLine"
            fill="none"
            stroke="var(--qb-accent)"
            stroke-width="2.1"
            stroke-linejoin="round"
            :points="cpuPkgLine"
          />

          <g v-if="hoverXWide !== null && activePoint">
            <line
              :x1="hoverXWide"
              :y1="PAD.top"
              :x2="hoverXWide"
              :y2="H_TEMP - PAD.bottom"
              stroke="var(--qb-text-3)"
              stroke-dasharray="3 3"
              stroke-width="1"
            />
            <circle
              v-if="visibleSeries.cpuPkg && activePoint.temperatures.cpu_pkg !== null"
              :cx="hoverXWide"
              :cy="yTemp(activePoint.temperatures.cpu_pkg)"
              r="3.5"
              fill="var(--qb-accent)"
            />
            <circle
              v-if="visibleSeries.sys && activePoint.temperatures.sys !== null"
              :cx="hoverXWide"
              :cy="yTemp(activePoint.temperatures.sys)"
              r="3"
              fill="var(--qb-amber)"
            />
          </g>

          <text
            v-for="(xt, idx) in xTicks"
            :key="'tx-' + xt.x + xt.label"
            :x="xt.x"
            :y="H_TEMP - 6"
            :text-anchor="idx === 0 ? 'start' : idx === xTicks.length - 1 ? 'end' : 'middle'"
            fill="var(--qb-text-3)"
            font-size="9.5"
            class="qb-mono"
          >
            {{ xt.label }}
          </text>
        </svg>
      </div>

      <!-- Lane 02: Fan RPM Response -->
      <div
        class="px-3.5 pb-2 pt-2.5"
        :class="hasSystemData ? 'border-b border-[var(--qb-border)]' : ''"
      >
        <div class="mb-1 flex flex-wrap items-center justify-between gap-2 text-[11px]">
          <span class="font-semibold text-[var(--qb-text-2)]">02 · 机箱风扇响应 (RPM)</span>
          <span v-if="activePoint" class="qb-mono tabular-nums text-[var(--qb-text-3)]">
            <template v-if="minRpm">安全下限 {{ minRpm }} RPM · </template>
            PWM {{ activePoint.fan.pwm ?? '--' }} ({{ activePoint.fan.pwm_percent !== null && activePoint.fan.pwm_percent !== undefined ? activePoint.fan.pwm_percent + '%' : '--' }})
          </span>
        </div>

        <svg
          :viewBox="`0 0 ${W} ${H_RPM}`"
          class="block h-auto w-full select-none touch-none cursor-crosshair"
          role="img"
          aria-label="机箱风扇转速响应折线图"
          @pointermove="onWidePointerMove"
          @pointerleave="onPointerLeave"
        >
          <g v-for="r in rpmTicks" :key="'r-' + r">
            <line
              :x1="PAD.left"
              :y1="yRpm(r)"
              :x2="W - PAD.right"
              :y2="yRpm(r)"
              stroke="var(--qb-border)"
              stroke-width="1"
            />
            <text
              :x="PAD.left - 6"
              :y="yRpm(r) + 3"
              text-anchor="end"
              fill="var(--qb-text-3)"
              font-size="9.5"
              class="qb-mono"
            >
              {{ r }}
            </text>
          </g>

          <line
            v-if="minRpm && minRpm >= rpmBounds.min && minRpm <= rpmBounds.max"
            :x1="PAD.left"
            :y1="yRpm(minRpm)"
            :x2="W - PAD.right"
            :y2="yRpm(minRpm)"
            stroke="var(--qb-amber)"
            stroke-opacity="0.55"
            stroke-dasharray="4 3"
            stroke-width="1"
          />

          <polygon
            v-if="rpmArea"
            :points="rpmArea"
            fill="var(--qb-emerald)"
            fill-opacity="0.11"
          />
          <polyline
            v-if="rpmLine"
            fill="none"
            stroke="var(--qb-emerald)"
            stroke-width="2"
            stroke-linejoin="round"
            :points="rpmLine"
          />

          <g v-if="hoverXWide !== null && activePoint && activePoint.fan.rpm !== null">
            <line
              :x1="hoverXWide"
              :y1="PAD.top"
              :x2="hoverXWide"
              :y2="H_RPM - PAD.bottom"
              stroke="var(--qb-text-3)"
              stroke-dasharray="3 3"
              stroke-width="1"
            />
            <circle :cx="hoverXWide" :cy="yRpm(activePoint.fan.rpm)" r="3.5" fill="var(--qb-emerald)" />
          </g>

          <text
            v-for="(xt, idx) in xTicks"
            :key="'rx-' + xt.x + xt.label"
            :x="xt.x"
            :y="H_RPM - 6"
            :text-anchor="idx === 0 ? 'start' : idx === xTicks.length - 1 ? 'end' : 'middle'"
            fill="var(--qb-text-3)"
            font-size="9.5"
            class="qb-mono"
          >
            {{ xt.label }}
          </text>
        </svg>
      </div>

      <!-- Lane 03A / 03B: Twin Single-Axis Host Load & Disk Throughput -->
      <div v-if="hasSystemData" class="grid grid-cols-1 sm:grid-cols-2">
        <!-- 03A: CPU & Memory % -->
        <div class="border-b border-[var(--qb-border)] px-3.5 pb-2.5 pt-2.5 sm:border-r sm:border-b-0">
          <div class="mb-1 flex items-center justify-between gap-2 text-[11px]">
            <span class="font-semibold text-[var(--qb-text-2)]">03A · CPU &amp; 内存占用 (%)</span>
            <span v-if="activePoint?.system" class="qb-mono tabular-nums" style="color: var(--qb-indigo)">
              CPU {{ fmtNum(activePoint.system.cpu_usage_percent) }}% · MEM {{ fmtNum(activePoint.system.mem_usage_percent) }}%
            </span>
          </div>

          <svg
            :viewBox="`0 0 ${W_TWIN} ${H_TWIN}`"
            class="block h-auto w-full select-none touch-none cursor-crosshair"
            role="img"
            aria-label="CPU 与内存占用趋势图"
            @pointermove="onTwinPointerMove"
            @pointerleave="onPointerLeave"
          >
            <g v-for="v in [0, 50, 100]" :key="'pct-' + v">
              <line
                :x1="PAD_TWIN.left"
                :y1="yPct(v)"
                :x2="W_TWIN - PAD_TWIN.right"
                :y2="yPct(v)"
                stroke="var(--qb-border)"
                stroke-width="1"
              />
              <text
                :x="PAD_TWIN.left - 5"
                :y="yPct(v) + 3"
                text-anchor="end"
                fill="var(--qb-text-3)"
                font-size="9.5"
                class="qb-mono"
              >
                {{ v }}%
              </text>
            </g>

            <polyline
              v-if="memUsageLine"
              fill="none"
              stroke="#8b5cf6"
              stroke-width="1.6"
              stroke-dasharray="5 3"
              stroke-linejoin="round"
              :points="memUsageLine"
            />
            <polyline
              v-if="cpuUsageLine"
              fill="none"
              stroke="var(--qb-indigo)"
              stroke-width="1.9"
              stroke-linejoin="round"
              :points="cpuUsageLine"
            />

            <g v-if="hoverXTwin !== null && activePoint?.system">
              <line
                :x1="hoverXTwin"
                :y1="PAD_TWIN.top"
                :x2="hoverXTwin"
                :y2="H_TWIN - PAD_TWIN.bottom"
                stroke="var(--qb-text-3)"
                stroke-dasharray="3 3"
                stroke-width="1"
              />
              <circle
                v-if="activePoint.system.cpu_usage_percent !== null"
                :cx="hoverXTwin"
                :cy="yPct(activePoint.system.cpu_usage_percent)"
                r="3"
                fill="var(--qb-indigo)"
              />
            </g>
          </svg>
        </div>

        <!-- 03B: Disk Read / Write MB/s -->
        <div class="px-3.5 pb-2.5 pt-2.5">
          <div class="mb-1 flex items-center justify-between gap-2 text-[11px]">
            <span class="font-semibold text-[var(--qb-text-2)]">03B · 物理整盘吞吐 (MB/s)</span>
            <span v-if="activePoint?.system" class="qb-mono tabular-nums">
              <span style="color: var(--qb-cyan)">读 {{ fmtNum(activePoint.system.disk_read_mbs) }}</span>
              <span class="mx-1 text-[var(--qb-text-3)]">·</span>
              <span style="color: var(--qb-orange)">写 {{ fmtNum(activePoint.system.disk_write_mbs) }}</span>
            </span>
          </div>

          <svg
            :viewBox="`0 0 ${W_TWIN} ${H_TWIN}`"
            class="block h-auto w-full select-none touch-none cursor-crosshair"
            role="img"
            aria-label="物理整盘读写吞吐趋势图"
            @pointermove="onTwinPointerMove"
            @pointerleave="onPointerLeave"
          >
            <g v-for="v in ioTicks" :key="'io-' + v">
              <line
                :x1="PAD_TWIN.left"
                :y1="yDiskIo(v)"
                :x2="W_TWIN - PAD_TWIN.right"
                :y2="yDiskIo(v)"
                stroke="var(--qb-border)"
                stroke-width="1"
              />
              <text
                :x="PAD_TWIN.left - 5"
                :y="yDiskIo(v) + 3"
                text-anchor="end"
                fill="var(--qb-text-3)"
                font-size="9.5"
                class="qb-mono"
              >
                {{ v }}
              </text>
            </g>

            <polyline
              v-if="diskWriteLine"
              fill="none"
              stroke="var(--qb-orange)"
              stroke-width="1.6"
              stroke-dasharray="4 3"
              stroke-linejoin="round"
              :points="diskWriteLine"
            />
            <polyline
              v-if="diskReadLine"
              fill="none"
              stroke="var(--qb-cyan)"
              stroke-width="1.9"
              stroke-linejoin="round"
              :points="diskReadLine"
            />

            <g v-if="hoverXTwin !== null && activePoint?.system">
              <line
                :x1="hoverXTwin"
                :y1="PAD_TWIN.top"
                :x2="hoverXTwin"
                :y2="H_TWIN - PAD_TWIN.bottom"
                stroke="var(--qb-text-3)"
                stroke-dasharray="3 3"
                stroke-width="1"
              />
              <circle
                v-if="activePoint.system.disk_read_mbs !== null"
                :cx="hoverXTwin"
                :cy="yDiskIo(activePoint.system.disk_read_mbs)"
                r="3"
                fill="var(--qb-cyan)"
              />
            </g>
          </svg>
        </div>
      </div>
    </template>
  </section>
</template>
