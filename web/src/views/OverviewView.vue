<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { fetchFanConfig, refreshDisks, setNightMode } from '../api/client'
import type { FanConfigResponse } from '../api/types'
import AlertBanners from '../components/AlertBanners.vue'
import TrendChart from '../components/TrendChart.vue'
import {
  onFanConfigUpdated,
  setDisksSnapshot,
  setLEDSnapshot,
  useTelemetry,
} from '../composables/useTelemetry'

const { latest, history, ledSnapshot, disksSnapshot } = useTelemetry()
const fanConfig = ref<FanConfigResponse | null>(null)
const diskRefreshing = ref(false)
const nightBusy = ref(false)

async function loadFanSummary() {
  try {
    fanConfig.value = await fetchFanConfig()
  } catch {
    // Non-fatal if fan.conf is not mounted yet
  }
}

async function handleRefreshDisks() {
  if (diskRefreshing.value) return
  diskRefreshing.value = true
  try {
    const snap = await refreshDisks()
    setDisksSnapshot(snap)
  } finally {
    diskRefreshing.value = false
  }
}

async function handleQuickNightToggle() {
  if (!ledSnapshot.value?.writable || nightBusy.value) return
  nightBusy.value = true
  try {
    const snap = await setNightMode(!ledSnapshot.value.night_mode)
    setLEDSnapshot(snap)
  } finally {
    nightBusy.value = false
  }
}

let stopListen: (() => void) | null = null

onMounted(() => {
  void loadFanSummary()
  stopListen = onFanConfigUpdated(() => {
    void loadFanSummary()
  })
})

onUnmounted(() => {
  stopListen?.()
})

const controlBadge = computed(() => {
  const mode = latest.value?.fan.control_mode
  const confMode = fanConfig.value?.mode
  if (mode === 'ec_auto') {
    return {
      text: 'EC 原厂接管',
      cls: 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    }
  }
  if (mode === 'host_script') {
    const suffix = confMode ? ` · ${confMode}` : ''
    return {
      text: `脚本接管${suffix}`,
      cls: 'border-sky-500/40 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    }
  }
  return {
    text: '控制权未知',
    cls: 'border-slate-300 bg-slate-100 text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300',
  }
})

function tempColorClass(t: number | null): string {
  if (t === null) return 'text-slate-400'
  if (t >= 85) return 'text-rose-600 dark:text-rose-400'
  if (t >= 70) return 'text-amber-600 dark:text-amber-400'
  return 'text-slate-900 dark:text-slate-100'
}

function fmtTemp(t: number | null | undefined): string {
  return t === null || t === undefined ? '--' : t.toFixed(1)
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <AlertBanners />

    <!-- KPI Cards Grid (Phase 2 disk/LED quick cards slot cleanly into this grid) -->
    <div class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-4">
      <!-- 1. Fan KPI Card -->
      <article class="flex flex-col justify-between gap-2.5 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <div class="flex items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>机箱风扇 (fan1)</span>
          <span
            class="inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium"
            :class="
              latest?.fan.fault === true
                ? 'border-rose-500/40 bg-rose-500/10 text-rose-600 dark:text-rose-400'
                : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            "
          >
            {{ latest?.fan.fault === true ? '▲ 故障' : '● 正常' }}
          </span>
        </div>

        <div class="flex items-baseline justify-between gap-2">
          <div class="text-2xl font-bold tracking-tight tabular-nums text-slate-900 dark:text-slate-100">
            {{ latest?.fan.rpm !== null && latest?.fan.rpm !== undefined ? latest.fan.rpm.toLocaleString() : '--' }}
            <span class="ml-1 text-xs font-medium text-slate-500 dark:text-slate-400">RPM</span>
          </div>
          <span class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium" :class="controlBadge.cls">
            {{ controlBadge.text }}
          </span>
        </div>

        <div class="space-y-1.5">
          <div class="h-1.5 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800">
            <div
              class="h-full rounded-full bg-emerald-500 transition-all duration-300"
              :style="{ width: `${Math.min(100, Math.max(0, latest?.fan.pwm_percent ?? 0))}%` }"
            ></div>
          </div>
          <div class="flex items-center justify-between text-xs tabular-nums text-slate-500 dark:text-slate-400">
            <span>
              PWM <strong class="text-slate-700 dark:text-slate-200">{{ latest?.fan.pwm ?? '--' }}</strong> / 255
              ({{ latest?.fan.pwm_percent !== null && latest?.fan.pwm_percent !== undefined ? latest.fan.pwm_percent + '%' : '--' }})
            </span>
            <code>enable={{ latest?.fan.pwm_enable ?? '--' }}</code>
          </div>
        </div>
      </article>

      <!-- 2. CPU Temp Card -->
      <article class="flex flex-col justify-between gap-2.5 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <div class="flex items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>CPU 温度 (coretemp)</span>
          <span class="tabular-nums text-[11px] text-sky-600 dark:text-sky-400">
            最高核 {{ fmtTemp(latest?.temperatures.cpu_max) }}°C
          </span>
        </div>

        <div
          class="text-2xl font-bold tracking-tight tabular-nums"
          :class="tempColorClass(latest?.temperatures.cpu_pkg ?? null)"
        >
          {{ fmtTemp(latest?.temperatures.cpu_pkg) }}
          <span class="ml-1 text-xs font-medium text-slate-500 dark:text-slate-400">°C 封装</span>
        </div>

        <div class="grid grid-cols-4 gap-1.5">
          <div
            v-for="(core, idx) in (latest?.temperatures.cpu_cores.length ? latest.temperatures.cpu_cores : [null, null, null, null])"
            :key="idx"
            class="rounded-md border border-slate-200 bg-slate-50 px-1.5 py-1 text-center text-[11px] tabular-nums dark:border-slate-800 dark:bg-slate-950/60"
          >
            <div class="text-[10px] text-slate-400">C{{ idx }}</div>
            <div class="font-semibold" :class="tempColorClass(core)">
              {{ core === null ? '--' : `${Math.round(core)}°` }}
            </div>
          </div>
        </div>
      </article>

      <!-- 3. Motherboard & Case Temps Card -->
      <article class="flex flex-col justify-between gap-2.5 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <div class="flex items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>主板与机箱 (qnap8528)</span>
          <span class="text-[11px] text-slate-400">已忽略占位节点</span>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">主板 SYS</div>
            <div
              class="text-2xl font-bold tracking-tight tabular-nums"
              :class="tempColorClass(latest?.temperatures.sys ?? null)"
            >
              {{ fmtTemp(latest?.temperatures.sys) }}<span class="ml-0.5 text-xs font-medium text-slate-400">°C</span>
            </div>
          </div>
          <div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400">机箱 CASE</div>
            <div
              class="text-2xl font-bold tracking-tight tabular-nums"
              :class="tempColorClass(latest?.temperatures.case ?? null)"
            >
              {{ fmtTemp(latest?.temperatures.case) }}<span class="ml-0.5 text-xs font-medium text-slate-400">°C</span>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span class="tabular-nums">
            <template v-if="latest?.temperatures.hdd_max !== null && latest?.temperatures.hdd_max !== undefined">
              HDD {{ latest.temperatures.hdd_max.toFixed(1) }}°C
            </template>
            <template v-if="latest?.temperatures.nvme_max !== null && latest?.temperatures.nvme_max !== undefined">
              <template v-if="latest?.temperatures.hdd_max !== null && latest?.temperatures.hdd_max !== undefined"> · </template>
              NVMe {{ latest.temperatures.nvme_max.toFixed(1) }}°C
            </template>
            <template
              v-if="
                (latest?.temperatures.hdd_max === null || latest?.temperatures.hdd_max === undefined) &&
                (latest?.temperatures.nvme_max === null || latest?.temperatures.nvme_max === undefined)
              "
            >
              硬盘温度见下方列表
            </template>
          </span>
          <button
            v-if="ledSnapshot?.writable"
            type="button"
            :disabled="nightBusy"
            class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-700 transition hover:bg-slate-100 disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            @click="handleQuickNightToggle"
          >
            {{
              ledSnapshot.night_mode
                ? `☀ 恢复面板灯 (${ledSnapshot.last_non_zero_brightness}%)`
                : '☾ 夜间熄灯'
            }}
          </button>
        </div>
      </article>

      <!-- 4. Thermal Throttle & Config Card -->
      <article class="flex flex-col justify-between gap-2.5 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <div class="flex items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>过热降频与配置</span>
          <span
            class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium"
            :class="
              (latest?.cpu.package_throttle_count ?? 0) > 0
                ? 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            "
          >
            {{ (latest?.cpu.package_throttle_count ?? 0) > 0 ? '已触发降频' : '零降频' }}
          </span>
        </div>

        <div class="text-2xl font-bold tracking-tight tabular-nums text-slate-900 dark:text-slate-100">
          {{ latest?.cpu.package_throttle_count ?? '--' }}
          <span class="ml-1 text-xs font-medium text-slate-500 dark:text-slate-400">次累计降频</span>
        </div>

        <div class="flex items-center justify-between gap-2 text-xs">
          <span class="truncate text-slate-500 dark:text-slate-400">
            <template v-if="fanConfig">
              [{{ fanConfig.min_pwm }}, {{ fanConfig.max_pwm }}] · 滞回 {{ fanConfig.hysteresis }}°C · {{ fanConfig.interval }}s
            </template>
            <template v-else>
              未加载 fan.conf
            </template>
          </span>
          <RouterLink
            to="/fan"
            class="shrink-0 font-medium text-sky-600 hover:text-sky-500 dark:text-sky-400"
          >
            调曲线 →
          </RouterLink>
        </div>
      </article>
    </div>

    <!-- Disk Temperatures Section (Zero-priv hwmon + optional host file / standby-safe smartctl) -->
    <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">硬盘温度（SATA / NVMe）</h2>
          <span
            v-if="disksSnapshot?.hdd_max !== null && disksSnapshot?.hdd_max !== undefined"
            class="inline-flex rounded-full border border-rose-500/35 bg-rose-500/10 px-2 py-0.5 text-[11px] font-medium tabular-nums text-rose-700 dark:text-rose-300"
          >
            HDD 最高 {{ disksSnapshot.hdd_max.toFixed(1) }}°C
          </span>
          <span
            v-if="disksSnapshot?.nvme_max !== null && disksSnapshot?.nvme_max !== undefined"
            class="inline-flex rounded-full border border-teal-500/35 bg-teal-500/10 px-2 py-0.5 text-[11px] font-medium tabular-nums text-teal-700 dark:text-teal-300"
          >
            NVMe 最高 {{ disksSnapshot.nvme_max.toFixed(1) }}°C
          </span>
        </div>

        <div class="flex items-center gap-2 text-xs">
          <span v-if="disksSnapshot?.sources?.length" class="text-[11px] text-slate-400">
            来源：{{ disksSnapshot.sources.join(' + ') }} · 每 {{ disksSnapshot.poll_interval_sec }}s
          </span>
          <button
            type="button"
            :disabled="diskRefreshing"
            class="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
            @click="handleRefreshDisks"
          >
            {{ diskRefreshing ? '采集中...' : '↻ 刷新盘温' }}
          </button>
        </div>
      </div>

      <div
        v-if="disksSnapshot && disksSnapshot.items.length > 0"
        class="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3"
      >
        <div
          v-for="disk in disksSnapshot.items"
          :key="disk.device"
          class="flex items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50/70 px-3 py-2 text-xs dark:border-slate-800 dark:bg-slate-950/50"
        >
          <div class="min-w-0">
            <div class="flex items-center gap-1.5 font-semibold text-slate-800 dark:text-slate-100">
              <code class="font-mono">{{ disk.device }}</code>
              <span class="rounded bg-slate-200/80 px-1.5 py-0.2 text-[10px] uppercase text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                {{ disk.kind }}
              </span>
            </div>
            <div class="truncate text-[11px] text-slate-400">
              {{ disk.model || disk.source }}
            </div>
          </div>

          <div class="shrink-0 text-right tabular-nums">
            <span
              v-if="disk.standby"
              class="inline-flex rounded-full border border-indigo-500/35 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-700 dark:text-indigo-300"
            >
              ☾ 休眠
            </span>
            <span
              v-else-if="disk.temp_c !== null"
              class="text-base font-bold"
              :class="disk.temp_c >= 55 ? 'text-rose-600 dark:text-rose-400' : disk.temp_c >= 45 ? 'text-amber-600 dark:text-amber-400' : 'text-slate-900 dark:text-slate-100'"
            >
              {{ disk.temp_c.toFixed(1) }}<span class="ml-0.5 text-[11px] font-normal text-slate-400">°C</span>
            </span>
            <span v-else class="text-slate-400">--</span>
          </div>
        </div>
      </div>

      <p v-else class="text-xs text-slate-500 dark:text-slate-400">
        暂未检测到可读硬盘温度节点（默认零特权自动探测内核 <code>nvme</code> / <code>drivetemp</code> hwmon 及可选 <code>/host/tmp/qnap8528_disks.json</code>；如需容器直读 SATA/NVMe SMART，可在 <code>docker-compose.yml</code> 启用 <code>Q8528_DISK_SMARTCTL=true</code> 并映射实际存在的磁盘设备）。
      </p>

      <div
        v-if="disksSnapshot?.warnings?.length"
        role="status"
        class="mt-2.5 space-y-1 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-800 dark:text-amber-300"
      >
        <div v-for="(w, idx) in disksSnapshot.warnings" :key="idx">
          ▲ {{ w }}
        </div>
      </div>
    </section>

    <!-- Real-time Dual-Axis Trend Chart -->
    <TrendChart :items="history" />
  </div>
</template>
