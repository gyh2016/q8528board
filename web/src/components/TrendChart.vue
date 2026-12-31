<script setup lang="ts">
import { computed, ref } from 'vue'
import type { TelemetrySnapshot } from '../api/types'

const props = defineProps<{
  items: TelemetrySnapshot[]
}>()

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
  rpm: true,
  cpuUsage: true,
  memUsage: true,
  diskRead: true,
  diskWrite: true,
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

const W = 720
const H = 228
const H_SYS = 196
const PAD = { left: 46, right: 56, top: 16, bottom: 26 }
const PLOT_W = W - PAD.left - PAD.right
const PLOT_H = H - PAD.top - PAD.bottom
const PLOT_H_SYS = H_SYS - PAD.top - PAD.bottom

const tempBounds = computed(() => {
  let maxT = 80
  let minT = 20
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
        if (v > maxT - 5) maxT = Math.ceil((v + 10) / 10) * 10
        if (v < minT + 2) minT = Math.max(0, Math.floor((v - 5) / 10) * 10)
      }
    }
  }
  return { min: minT, max: maxT }
})

const rpmBounds = computed(() => {
  let maxR = 2000
  for (const p of points.value) {
    if (p.fan.rpm !== null && p.fan.rpm > maxR - 150) {
      maxR = Math.ceil((p.fan.rpm + 200) / 400) * 400
    }
  }
  return { min: 0, max: maxR }
})

const diskIoBounds = computed(() => {
  let maxMB = 40
  for (const p of points.value) {
    const r = p.system?.disk_read_mbs ?? 0
    const w = p.system?.disk_write_mbs ?? 0
    const peak = Math.max(r, w)
    if (peak > maxMB * 0.85) {
      if (peak <= 100) maxMB = Math.ceil((peak + 15) / 20) * 20
      else maxMB = Math.ceil((peak + 40) / 50) * 50
    }
  }
  return { min: 0, max: maxMB }
})

function xAt(index: number, total: number): number {
  if (total <= 1) return PAD.left + PLOT_W
  return PAD.left + (index / (total - 1)) * PLOT_W
}

function yTemp(v: number): number {
  const { min, max } = tempBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD.top + PLOT_H - Math.max(0, Math.min(1, ratio)) * PLOT_H
}

function yRpm(v: number): number {
  const { min, max } = rpmBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD.top + PLOT_H - Math.max(0, Math.min(1, ratio)) * PLOT_H
}

function yPct(v: number): number {
  const ratio = Math.max(0, Math.min(100, v)) / 100
  return PAD.top + PLOT_H_SYS - ratio * PLOT_H_SYS
}

function yDiskIo(v: number): number {
  const { min, max } = diskIoBounds.value
  const ratio = (v - min) / Math.max(1, max - min)
  return PAD.top + PLOT_H_SYS - Math.max(0, Math.min(1, ratio)) * PLOT_H_SYS
}

function buildPolyline(
  extractor: (s: TelemetrySnapshot) => number | null,
  yFn: (v: number) => number,
): string {
  const arr = points.value
  const coords: string[] = []
  for (let i = 0; i < arr.length; i++) {
    const val = extractor(arr[i])
    if (val === null) continue
    coords.push(`${xAt(i, arr.length).toFixed(1)},${yFn(val).toFixed(1)}`)
  }
  return coords.join(' ')
}

const cpuPkgLine = computed(() => buildPolyline((s) => s.temperatures.cpu_pkg, yTemp))
const cpuMaxLine = computed(() => buildPolyline((s) => s.temperatures.cpu_max, yTemp))
const sysLine = computed(() => buildPolyline((s) => s.temperatures.sys, yTemp))
const caseLine = computed(() => buildPolyline((s) => s.temperatures.case, yTemp))
const hddMaxLine = computed(() => buildPolyline((s) => s.temperatures.hdd_max, yTemp))
const nvmeMaxLine = computed(() => buildPolyline((s) => s.temperatures.nvme_max, yTemp))
const rpmLine = computed(() => buildPolyline((s) => s.fan.rpm, yRpm))

const cpuUsageLine = computed(() =>
  buildPolyline((s) => s.system?.cpu_usage_percent ?? null, yPct),
)
const memUsageLine = computed(() =>
  buildPolyline((s) => s.system?.mem_usage_percent ?? null, yPct),
)
const diskReadLine = computed(() =>
  buildPolyline((s) => s.system?.disk_read_mbs ?? null, yDiskIo),
)
const diskWriteLine = computed(() =>
  buildPolyline((s) => s.system?.disk_write_mbs ?? null, yDiskIo),
)

const hasHddData = computed(() => points.value.some((p) => p.temperatures.hdd_max !== null))
const hasNvmeData = computed(() => points.value.some((p) => p.temperatures.nvme_max !== null))
const hasSystemData = computed(() =>
  points.value.some(
    (p) =>
      p.system?.cpu_usage_percent !== null && p.system?.cpu_usage_percent !== undefined ||
      p.system?.mem_usage_percent !== null && p.system?.mem_usage_percent !== undefined ||
      p.system?.disk_read_mbs !== null && p.system?.disk_read_mbs !== undefined ||
      p.system?.disk_write_mbs !== null && p.system?.disk_write_mbs !== undefined,
  ),
)

const sysYTicks = computed(() => {
  const steps = 4
  const io = diskIoBounds.value
  const ticks = []
  for (let i = 0; i <= steps; i++) {
    const frac = i / steps
    const y = PAD.top + PLOT_H_SYS * (1 - frac)
    ticks.push({
      y,
      pctLabel: `${Math.round(frac * 100)}%`,
      ioLabel: `${Math.round(io.min + (io.max - io.min) * frac)}`,
    })
  }
  return ticks
})

const rpmArea = computed(() => {
  const line = rpmLine.value
  if (!line || points.value.length < 2) return ''
  const firstX = xAt(0, points.value.length).toFixed(1)
  const lastX = xAt(points.value.length - 1, points.value.length).toFixed(1)
  const baseY = (PAD.top + PLOT_H).toFixed(1)
  return `${firstX},${baseY} ${line} ${lastX},${baseY}`
})

const yTicks = computed(() => {
  const steps = 4
  const t = tempBounds.value
  const r = rpmBounds.value
  const ticks = []
  for (let i = 0; i <= steps; i++) {
    const frac = i / steps
    const y = PAD.top + PLOT_H * (1 - frac)
    ticks.push({
      y,
      tempLabel: `${Math.round(t.min + (t.max - t.min) * frac)}°C`,
      rpmLabel: `${Math.round(r.min + (r.max - r.min) * frac)}`,
    })
  }
  return ticks
})

const xTicks = computed(() => {
  const arr = points.value
  if (arr.length === 0) return []
  const count = Math.min(6, arr.length)
  if (count === 1) {
    return [{ x: xAt(0, 1), label: formatTime(arr[0].ts) }]
  }
  const out = []
  for (let i = 0; i < count; i++) {
    const idx = Math.round((i / (count - 1)) * (arr.length - 1))
    out.push({
      x: xAt(idx, arr.length),
      label: formatTime(arr[idx].ts),
    })
  }
  return out
})

const hoveredPoint = computed(() => {
  if (hoverIndex.value === null) return null
  return points.value[hoverIndex.value] ?? null
})

const hoveredX = computed(() => {
  if (hoverIndex.value === null) return 0
  return xAt(hoverIndex.value, points.value.length)
})

function onPointerMove(e: PointerEvent) {
  const svg = e.currentTarget as SVGSVGElement
  const rect = svg.getBoundingClientRect()
  if (rect.width <= 0 || points.value.length === 0) return
  const relX = ((e.clientX - rect.left) / rect.width) * W
  const clamped = Math.max(PAD.left, Math.min(PAD.left + PLOT_W, relX))
  const ratio = (clamped - PAD.left) / PLOT_W
  hoverIndex.value = Math.round(ratio * Math.max(0, points.value.length - 1))
}

function onPointerLeave() {
  hoverIndex.value = null
}

function formatTime(ts: number): string {
  const d = new Date(ts)
  return d.toLocaleTimeString('zh-CN', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function fmtTemp(v: number | null): string {
  return v === null ? '--' : `${v.toFixed(1)}°C`
}

function fmtPct(v: number | null | undefined): string {
  return v === null || v === undefined ? '--' : `${v.toFixed(1)}%`
}

function fmtMBs(v: number | null | undefined): string {
  return v === null || v === undefined ? '--' : `${v.toFixed(1)} MB/s`
}

function fmtMemGB(usedMB: number | null | undefined, totalMB: number | null | undefined): string {
  if (!totalMB) return ''
  const u = ((usedMB ?? 0) / 1024).toFixed(1)
  const t = (totalMB / 1024).toFixed(1)
  return ` (${u}/${t} GB)`
}
</script>

<template>
  <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">实时温度与转速趋势</h2>
        <p class="text-xs text-slate-500 dark:text-slate-400">
          左轴温度 (°C) / 右轴风扇转速 (RPM) · 内存缓冲 {{ points.length }} 点
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div class="inline-flex overflow-hidden rounded-lg border border-slate-200 text-xs dark:border-slate-700">
          <button
            type="button"
            class="px-2.5 py-1 transition"
            :class="windowSec === 300 ? 'bg-sky-500/15 font-semibold text-sky-600 dark:text-sky-400' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
            @click="windowSec = 300"
          >
            5 分钟
          </button>
          <button
            type="button"
            class="border-l border-slate-200 px-2.5 py-1 transition dark:border-slate-700"
            :class="windowSec === 900 ? 'bg-sky-500/15 font-semibold text-sky-600 dark:text-sky-400' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
            @click="windowSec = 900"
          >
            15 分钟
          </button>
        </div>

        <button
          type="button"
          class="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          @click="togglePause"
        >
          {{ paused ? '▶ 继续滚动' : '❚❚ 暂停查看' }}
        </button>
      </div>
    </div>

    <div class="relative">
      <div
        v-if="points.length === 0"
        class="flex h-52 items-center justify-center rounded-lg border border-dashed border-slate-200 text-sm text-slate-400 dark:border-slate-800"
      >
        正在等待实时遥测采样...
      </div>

      <svg
        v-else
        :viewBox="`0 0 ${W} ${H}`"
        class="block h-auto w-full select-none touch-none"
        role="img"
        aria-label="实时温度与风扇转速折线图"
        @pointermove="onPointerMove"
        @pointerleave="onPointerLeave"
      >
        <!-- Horizontal grid lines + dual Y labels -->
        <g v-for="tick in yTicks" :key="tick.y">
          <line
            :x1="PAD.left"
            :y1="tick.y"
            :x2="PAD.left + PLOT_W"
            :y2="tick.y"
            class="stroke-slate-200 dark:stroke-slate-800"
            stroke-width="1"
          />
          <text
            :x="PAD.left - 6"
            :y="tick.y + 3.5"
            text-anchor="end"
            class="fill-slate-400 dark:fill-slate-500"
            font-size="10.5"
          >
            {{ tick.tempLabel }}
          </text>
          <text
            :x="PAD.left + PLOT_W + 6"
            :y="tick.y + 3.5"
            text-anchor="start"
            class="fill-emerald-600/80 dark:fill-emerald-400/80"
            font-size="10.5"
          >
            {{ tick.rpmLabel }}
          </text>
        </g>

        <!-- X-axis timestamps -->
        <g v-for="xt in xTicks" :key="xt.x + xt.label">
          <text
            :x="xt.x"
            :y="H - 8"
            text-anchor="middle"
            class="fill-slate-400 dark:fill-slate-500"
            font-size="10"
          >
            {{ xt.label }}
          </text>
        </g>

        <!-- Fan RPM Fill & Curve -->
        <polygon
          v-if="visibleSeries.rpm && rpmArea"
          :points="rpmArea"
          class="fill-emerald-500/10"
        />
        <polyline
          v-if="visibleSeries.rpm && rpmLine"
          fill="none"
          stroke="#10b981"
          stroke-width="1.9"
          stroke-linejoin="round"
          :points="rpmLine"
        />

        <!-- Case Temp (dotted violet) -->
        <polyline
          v-if="visibleSeries.caseTemp && caseLine"
          fill="none"
          stroke="#a855f7"
          stroke-width="1.8"
          stroke-dasharray="2.5 3"
          stroke-linejoin="round"
          :points="caseLine"
        />

        <!-- Sys Temp (dashed amber) -->
        <polyline
          v-if="visibleSeries.sys && sysLine"
          fill="none"
          stroke="#f59e0b"
          stroke-width="1.9"
          stroke-dasharray="6 3"
          stroke-linejoin="round"
          :points="sysLine"
        />

        <!-- CPU Max Core (dashed cyan) -->
        <polyline
          v-if="visibleSeries.cpuMax && cpuMaxLine"
          fill="none"
          stroke="#06b6d4"
          stroke-width="1.6"
          stroke-dasharray="4 2"
          stroke-linejoin="round"
          :points="cpuMaxLine"
        />

        <!-- HDD Max Temp (dash-dot rose) -->
        <polyline
          v-if="visibleSeries.hddMax && hddMaxLine"
          fill="none"
          stroke="#f43f5e"
          stroke-width="1.7"
          stroke-dasharray="5 2 1.5 2"
          stroke-linejoin="round"
          :points="hddMaxLine"
        />

        <!-- NVMe Max Temp (dashed teal) -->
        <polyline
          v-if="visibleSeries.nvmeMax && nvmeMaxLine"
          fill="none"
          stroke="#14b8a6"
          stroke-width="1.7"
          stroke-dasharray="3 2"
          stroke-linejoin="round"
          :points="nvmeMaxLine"
        />

        <!-- CPU Package Temp (solid sky) -->
        <polyline
          v-if="visibleSeries.cpuPkg && cpuPkgLine"
          fill="none"
          stroke="#38bdf8"
          stroke-width="2.2"
          stroke-linejoin="round"
          :points="cpuPkgLine"
        />

        <!-- Crosshair & Highlight Dots -->
        <g v-if="hoveredPoint">
          <line
            :x1="hoveredX"
            :y1="PAD.top"
            :x2="hoveredX"
            :y2="PAD.top + PLOT_H"
            class="stroke-slate-400 dark:stroke-slate-500"
            stroke-dasharray="3 3"
            stroke-width="1"
          />
          <circle
            v-if="visibleSeries.cpuPkg && hoveredPoint.temperatures.cpu_pkg !== null"
            :cx="hoveredX"
            :cy="yTemp(hoveredPoint.temperatures.cpu_pkg)"
            r="3.8"
            fill="#38bdf8"
          />
          <circle
            v-if="visibleSeries.sys && hoveredPoint.temperatures.sys !== null"
            :cx="hoveredX"
            :cy="yTemp(hoveredPoint.temperatures.sys)"
            r="3.5"
            fill="#f59e0b"
          />
          <circle
            v-if="visibleSeries.caseTemp && hoveredPoint.temperatures.case !== null"
            :cx="hoveredX"
            :cy="yTemp(hoveredPoint.temperatures.case)"
            r="3.5"
            fill="#a855f7"
          />
          <circle
            v-if="visibleSeries.rpm && hoveredPoint.fan.rpm !== null"
            :cx="hoveredX"
            :cy="yRpm(hoveredPoint.fan.rpm)"
            r="3.8"
            fill="#10b981"
          />
        </g>
      </svg>

      <!-- Synchronized Hover Readout Strip (covers both Temp/Fan and CPU/Mem/Disk IO) -->
      <div
        v-if="hoveredPoint"
        class="mt-2 flex flex-col gap-1 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs tabular-nums dark:border-slate-700/80 dark:bg-slate-800/70"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold text-slate-700 dark:text-slate-200">
            {{ formatTime(hoveredPoint.ts) }}
          </span>
          <div class="flex flex-wrap gap-x-3.5 gap-y-0.5">
            <span class="text-sky-600 dark:text-sky-400">CPU 封装 {{ fmtTemp(hoveredPoint.temperatures.cpu_pkg) }}</span>
            <span class="text-amber-600 dark:text-amber-400">主板 {{ fmtTemp(hoveredPoint.temperatures.sys) }}</span>
            <span class="text-purple-600 dark:text-purple-400">机箱 {{ fmtTemp(hoveredPoint.temperatures.case) }}</span>
            <span v-if="hoveredPoint.temperatures.hdd_max !== null" class="text-rose-600 dark:text-rose-400">
              HDD {{ fmtTemp(hoveredPoint.temperatures.hdd_max) }}
            </span>
            <span v-if="hoveredPoint.temperatures.nvme_max !== null" class="text-teal-600 dark:text-teal-400">
              NVMe {{ fmtTemp(hoveredPoint.temperatures.nvme_max) }}
            </span>
            <span class="text-emerald-600 dark:text-emerald-400">
              风扇 {{ hoveredPoint.fan.rpm ?? '--' }} RPM · PWM {{ hoveredPoint.fan.pwm ?? '--' }}
            </span>
          </div>
        </div>
        <div
          v-if="hoveredPoint.system"
          class="flex flex-wrap justify-end gap-x-3.5 gap-y-0.5 border-t border-slate-200/70 pt-1 dark:border-slate-700/70"
        >
          <span class="text-indigo-600 dark:text-indigo-400">
            CPU 占用 {{ fmtPct(hoveredPoint.system.cpu_usage_percent) }}
          </span>
          <span class="text-violet-600 dark:text-violet-400">
            内存 {{ fmtPct(hoveredPoint.system.mem_usage_percent) }}{{ fmtMemGB(hoveredPoint.system.mem_used_mb, hoveredPoint.system.mem_total_mb) }}
          </span>
          <span class="text-cyan-600 dark:text-cyan-400">
            硬盘读 {{ fmtMBs(hoveredPoint.system.disk_read_mbs) }}
          </span>
          <span class="text-orange-600 dark:text-orange-400">
            硬盘写 {{ fmtMBs(hoveredPoint.system.disk_write_mbs) }}
          </span>
        </div>
      </div>
    </div>

    <!-- Clickable Legend Filters (Temp & Fan) -->
    <div class="mt-3 flex flex-wrap items-center gap-2 text-xs">
      <span class="text-[11px] text-slate-400">温控曲线：</span>
      <button
        type="button"
        :aria-pressed="visibleSeries.cpuPkg"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.cpuPkg
            ? 'border-sky-500/45 bg-sky-500/12 font-medium text-sky-700 hover:bg-sky-500/20 dark:text-sky-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.cpuPkg = !visibleSeries.cpuPkg"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.cpuPkg ? 'border-sky-500 bg-sky-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.cpuPkg ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-sky-400"></span>
        CPU 封装
      </button>
      <button
        type="button"
        :aria-pressed="visibleSeries.cpuMax"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.cpuMax
            ? 'border-cyan-500/45 bg-cyan-500/12 font-medium text-cyan-700 hover:bg-cyan-500/20 dark:text-cyan-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.cpuMax = !visibleSeries.cpuMax"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.cpuMax ? 'border-cyan-500 bg-cyan-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.cpuMax ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-dashed border-cyan-400"></span>
        CPU 最高核
      </button>
      <button
        type="button"
        :aria-pressed="visibleSeries.sys"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.sys
            ? 'border-amber-500/45 bg-amber-500/12 font-medium text-amber-700 hover:bg-amber-500/20 dark:text-amber-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.sys = !visibleSeries.sys"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.sys ? 'border-amber-500 bg-amber-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.sys ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-dashed border-amber-500"></span>
        主板 SYS
      </button>
      <button
        type="button"
        :aria-pressed="visibleSeries.caseTemp"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.caseTemp
            ? 'border-purple-500/45 bg-purple-500/12 font-medium text-purple-700 hover:bg-purple-500/20 dark:text-purple-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.caseTemp = !visibleSeries.caseTemp"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.caseTemp ? 'border-purple-500 bg-purple-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.caseTemp ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-dotted border-purple-500"></span>
        机箱 CASE
      </button>
      <button
        v-if="hasHddData"
        type="button"
        :aria-pressed="visibleSeries.hddMax"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.hddMax
            ? 'border-rose-500/45 bg-rose-500/12 font-medium text-rose-700 hover:bg-rose-500/20 dark:text-rose-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.hddMax = !visibleSeries.hddMax"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.hddMax ? 'border-rose-500 bg-rose-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.hddMax ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-dashed border-rose-500"></span>
        HDD 最高
      </button>
      <button
        v-if="hasNvmeData"
        type="button"
        :aria-pressed="visibleSeries.nvmeMax"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.nvmeMax
            ? 'border-teal-500/45 bg-teal-500/12 font-medium text-teal-700 hover:bg-teal-500/20 dark:text-teal-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.nvmeMax = !visibleSeries.nvmeMax"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.nvmeMax ? 'border-teal-500 bg-teal-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.nvmeMax ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-dotted border-teal-500"></span>
        NVMe 最高
      </button>
      <button
        type="button"
        :aria-pressed="visibleSeries.rpm"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
        :class="
          visibleSeries.rpm
            ? 'border-emerald-500/45 bg-emerald-500/12 font-medium text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300'
            : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
        "
        @click="visibleSeries.rpm = !visibleSeries.rpm"
      >
        <span
          class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
          :class="visibleSeries.rpm ? 'border-emerald-500 bg-emerald-500 text-white' : 'border-slate-300 dark:border-slate-600'"
        >{{ visibleSeries.rpm ? '✓' : '' }}</span>
        <span class="inline-block w-3.5 border-t-2 border-emerald-500"></span>
        风扇 RPM（右轴）
      </button>
    </div>

    <!-- Synchronized Panel 2: CPU Usage %, Memory Usage %, Disk Read/Write MB/s -->
    <div
      v-if="points.length > 0 && hasSystemData"
      class="mt-4 border-t border-slate-200 pt-4 dark:border-slate-800"
    >
      <div class="mb-2 flex flex-wrap items-baseline justify-between gap-2">
        <h3 class="text-xs font-semibold text-slate-800 dark:text-slate-200">
          系统负载与硬盘读写
        </h3>
        <span class="text-[11px] text-slate-500 dark:text-slate-400">
          左轴 CPU / 内存占用 (%) · 右轴物理整盘读/写速率 (MB/s)
        </span>
      </div>

      <svg
        :viewBox="`0 0 ${W} ${H_SYS}`"
        class="block h-auto w-full select-none touch-none"
        role="img"
        aria-label="实时 CPU 占用、内存占用与硬盘读写速率折线图"
        @pointermove="onPointerMove"
        @pointerleave="onPointerLeave"
      >
        <g v-for="tick in sysYTicks" :key="'sys-' + tick.y">
          <line
            :x1="PAD.left"
            :y1="tick.y"
            :x2="PAD.left + PLOT_W"
            :y2="tick.y"
            class="stroke-slate-200 dark:stroke-slate-800"
            stroke-width="1"
          />
          <text
            :x="PAD.left - 6"
            :y="tick.y + 3.5"
            text-anchor="end"
            class="fill-slate-400 dark:fill-slate-500"
            font-size="10.5"
          >
            {{ tick.pctLabel }}
          </text>
          <text
            :x="PAD.left + PLOT_W + 6"
            :y="tick.y + 3.5"
            text-anchor="start"
            class="fill-cyan-600/80 dark:fill-cyan-400/80"
            font-size="10.5"
          >
            {{ tick.ioLabel }}
          </text>
        </g>

        <g v-for="xt in xTicks" :key="'sys-x-' + xt.x + xt.label">
          <text
            :x="xt.x"
            :y="H_SYS - 7"
            text-anchor="middle"
            class="fill-slate-400 dark:fill-slate-500"
            font-size="10"
          >
            {{ xt.label }}
          </text>
        </g>

        <!-- Disk Write MB/s (dashed orange, right axis) -->
        <polyline
          v-if="visibleSeries.diskWrite && diskWriteLine"
          fill="none"
          stroke="#f97316"
          stroke-width="1.8"
          stroke-dasharray="5 3"
          stroke-linejoin="round"
          :points="diskWriteLine"
        />

        <!-- Disk Read MB/s (solid cyan, right axis) -->
        <polyline
          v-if="visibleSeries.diskRead && diskReadLine"
          fill="none"
          stroke="#06b6d4"
          stroke-width="1.8"
          stroke-linejoin="round"
          :points="diskReadLine"
        />

        <!-- Memory Usage % (dashed violet, left axis) -->
        <polyline
          v-if="visibleSeries.memUsage && memUsageLine"
          fill="none"
          stroke="#8b5cf6"
          stroke-width="1.9"
          stroke-dasharray="6 3"
          stroke-linejoin="round"
          :points="memUsageLine"
        />

        <!-- CPU Usage % (solid indigo, left axis) -->
        <polyline
          v-if="visibleSeries.cpuUsage && cpuUsageLine"
          fill="none"
          stroke="#6366f1"
          stroke-width="2.1"
          stroke-linejoin="round"
          :points="cpuUsageLine"
        />

        <!-- Synchronized Crosshair & Highlight Dots -->
        <g v-if="hoveredPoint">
          <line
            :x1="hoveredX"
            :y1="PAD.top"
            :x2="hoveredX"
            :y2="PAD.top + PLOT_H_SYS"
            class="stroke-slate-400 dark:stroke-slate-500"
            stroke-dasharray="3 3"
            stroke-width="1"
          />
          <circle
            v-if="visibleSeries.cpuUsage && hoveredPoint.system?.cpu_usage_percent !== null && hoveredPoint.system?.cpu_usage_percent !== undefined"
            :cx="hoveredX"
            :cy="yPct(hoveredPoint.system.cpu_usage_percent)"
            r="3.6"
            fill="#6366f1"
          />
          <circle
            v-if="visibleSeries.memUsage && hoveredPoint.system?.mem_usage_percent !== null && hoveredPoint.system?.mem_usage_percent !== undefined"
            :cx="hoveredX"
            :cy="yPct(hoveredPoint.system.mem_usage_percent)"
            r="3.4"
            fill="#8b5cf6"
          />
          <circle
            v-if="visibleSeries.diskRead && hoveredPoint.system?.disk_read_mbs !== null && hoveredPoint.system?.disk_read_mbs !== undefined"
            :cx="hoveredX"
            :cy="yDiskIo(hoveredPoint.system.disk_read_mbs)"
            r="3.4"
            fill="#06b6d4"
          />
          <circle
            v-if="visibleSeries.diskWrite && hoveredPoint.system?.disk_write_mbs !== null && hoveredPoint.system?.disk_write_mbs !== undefined"
            :cx="hoveredX"
            :cy="yDiskIo(hoveredPoint.system.disk_write_mbs)"
            r="3.4"
            fill="#f97316"
          />
        </g>
      </svg>

      <!-- Legend Filters for System Load & Disk IO -->
      <div class="mt-2.5 flex flex-wrap items-center gap-2 text-xs">
        <span class="text-[11px] text-slate-400">负载与 I/O：</span>
        <button
          type="button"
          :aria-pressed="visibleSeries.cpuUsage"
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
          :class="
            visibleSeries.cpuUsage
              ? 'border-indigo-500/45 bg-indigo-500/12 font-medium text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
              : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
          "
          @click="visibleSeries.cpuUsage = !visibleSeries.cpuUsage"
        >
          <span
            class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
            :class="visibleSeries.cpuUsage ? 'border-indigo-500 bg-indigo-500 text-white' : 'border-slate-300 dark:border-slate-600'"
          >{{ visibleSeries.cpuUsage ? '✓' : '' }}</span>
          <span class="inline-block w-3.5 border-t-2 border-indigo-500"></span>
          CPU 占用 %
        </button>
        <button
          type="button"
          :aria-pressed="visibleSeries.memUsage"
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
          :class="
            visibleSeries.memUsage
              ? 'border-violet-500/45 bg-violet-500/12 font-medium text-violet-700 hover:bg-violet-500/20 dark:text-violet-300'
              : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
          "
          @click="visibleSeries.memUsage = !visibleSeries.memUsage"
        >
          <span
            class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
            :class="visibleSeries.memUsage ? 'border-violet-500 bg-violet-500 text-white' : 'border-slate-300 dark:border-slate-600'"
          >{{ visibleSeries.memUsage ? '✓' : '' }}</span>
          <span class="inline-block w-3.5 border-t-2 border-dashed border-violet-500"></span>
          内存占用 %
        </button>
        <button
          type="button"
          :aria-pressed="visibleSeries.diskRead"
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
          :class="
            visibleSeries.diskRead
              ? 'border-cyan-500/45 bg-cyan-500/12 font-medium text-cyan-700 hover:bg-cyan-500/20 dark:text-cyan-300'
              : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
          "
          @click="visibleSeries.diskRead = !visibleSeries.diskRead"
        >
          <span
            class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
            :class="visibleSeries.diskRead ? 'border-cyan-500 bg-cyan-500 text-white' : 'border-slate-300 dark:border-slate-600'"
          >{{ visibleSeries.diskRead ? '✓' : '' }}</span>
          <span class="inline-block w-3.5 border-t-2 border-cyan-500"></span>
          硬盘读取 MB/s（右轴）
        </button>
        <button
          type="button"
          :aria-pressed="visibleSeries.diskWrite"
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 transition"
          :class="
            visibleSeries.diskWrite
              ? 'border-orange-500/45 bg-orange-500/12 font-medium text-orange-700 hover:bg-orange-500/20 dark:text-orange-300'
              : 'border-slate-200 bg-slate-50/70 text-slate-400 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
          "
          @click="visibleSeries.diskWrite = !visibleSeries.diskWrite"
        >
          <span
            class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border text-[10px]"
            :class="visibleSeries.diskWrite ? 'border-orange-500 bg-orange-500 text-white' : 'border-slate-300 dark:border-slate-600'"
          >{{ visibleSeries.diskWrite ? '✓' : '' }}</span>
          <span class="inline-block w-3.5 border-t-2 border-dashed border-orange-500"></span>
          硬盘写入 MB/s（右轴）
        </button>
      </div>
    </div>
  </section>
</template>
