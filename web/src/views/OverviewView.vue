<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { fetchFanConfig, refreshDisks, startFanTest } from '../api/client'
import type { FanConfigResponse } from '../api/types'
import AlertBanners from '../components/AlertBanners.vue'
import TrendChart from '../components/TrendChart.vue'
import { useSystemInfo } from '../composables/useSystemInfo'
import {
  onFanConfigUpdated,
  setDisksSnapshot,
  setFanTestStatus,
  useTelemetry,
} from '../composables/useTelemetry'
import { CHANNEL_DEFS, DEFAULT_CALIBRATION_POINTS, evalAllChannels, pwmToPercent, pwmToRpm } from '../utils/fanCurve'

const router = useRouter()
const { latest, history, disksSnapshot } = useTelemetry()
const { fanWritable, systemInfo } = useSystemInfo()

const fanConfig = ref<FanConfigResponse | null>(null)
const diskRefreshing = ref(false)
const quickTestBusy = ref(false)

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

const calibrationAvailable = computed(() => Boolean(fanConfig.value?.calibration?.available))

async function handleQuickTest() {
  if (!fanWritable.value || quickTestBusy.value) return
  quickTestBusy.value = true
  try {
    const st = calibrationAvailable.value
      ? await startFanTest({
          rpm: Math.min(
            fanConfig.value?.calibration.max_rpm ?? 2500,
            Math.max(fanConfig.value?.calibration.min_rpm ?? 900, 1500),
          ),
          duration_sec: 30,
          label: '概览快捷试速',
        })
      : await startFanTest({
          pwm: 140,
          duration_sec: 30,
          label: '概览快捷 PWM 140',
        })
    setFanTestStatus(st)
    void router.push('/fan')
  } finally {
    quickTestBusy.value = false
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

const controlText = computed(() => {
  const mode = latest.value?.fan.control_mode
  const confMode = fanConfig.value?.mode
  if (mode === 'ec_auto') return 'EC 接管'
  if (mode === 'host_script') return confMode ? `脚本 · ${confMode}` : '脚本接管'
  return '未知'
})

const calPoints = computed(() =>
  fanConfig.value?.calibration.points?.length
    ? fanConfig.value.calibration.points
    : DEFAULT_CALIBRATION_POINTS,
)

const evalSummary = computed(() => {
  if (!fanConfig.value) return null
  return evalAllChannels(fanConfig.value, latest.value?.temperatures)
})

const dominantLabel = computed(() => {
  const key = evalSummary.value?.dominantChannel
  if (!key) return null
  return CHANNEL_DEFS.find((c) => c.key === key)?.label ?? key
})

const cpuDriverLabel = computed(() => systemInfo.value?.sensors.cpu_sensor_driver || 'CPU')

const cpuCoresList = computed(() => latest.value?.temperatures.cpu_cores ?? [])

const cpuCoreGridClass = computed(() => {
  const n = cpuCoresList.value.length
  if (n <= 2) return 'grid-cols-2'
  if (n === 3) return 'grid-cols-3'
  return 'grid-cols-4'
})

const allFans = computed(() => latest.value?.fans ?? [])
const secondaryFans = computed(() => allFans.value.slice(1))
const anyFanFault = computed(
  () => latest.value?.fan.fault === true || allFans.value.some((f) => f.fault === true),
)

const extraEcTemps = computed(() => {
  const list = latest.value?.temperatures.ec_temps ?? []
  return list.filter((c) => c.id !== 'temp1' && c.id !== 'temp6')
})

const memSummary = computed(() => {
  const sys = latest.value?.system
  if (!sys?.mem_total_mb) return '--'
  const u = ((sys.mem_used_mb ?? 0) / 1024).toFixed(1)
  const t = (sys.mem_total_mb / 1024).toFixed(1)
  return `${u}/${t} GB`
})

function tempColor(t: number | null | undefined): string {
  if (t === null || t === undefined) return 'var(--qb-text-3)'
  if (t >= 85) return 'var(--qb-rose)'
  if (t >= 70) return 'var(--qb-amber)'
  return 'var(--qb-text-1)'
}

function diskTempColor(t: number | null | undefined): string {
  if (t === null || t === undefined) return 'var(--qb-text-3)'
  if (t >= 55) return 'var(--qb-rose)'
  if (t >= 45) return 'var(--qb-amber)'
  return 'var(--qb-text-1)'
}

function diskBarColor(t: number | null, kind: 'hdd' | 'nvme'): string {
  if (t === null) return 'var(--qb-text-3)'
  if (t >= 55) return 'var(--qb-rose)'
  if (t >= 45) return 'var(--qb-amber)'
  return kind === 'nvme' ? 'var(--qb-teal)' : 'var(--qb-accent)'
}

function diskBarPct(t: number | null): number {
  if (t === null) return 0
  return Math.min(100, Math.max(8, ((t - 20) / 40) * 100))
}

function fmtTemp(t: number | null | undefined): string {
  return t === null || t === undefined ? '--' : t.toFixed(1)
}
</script>

<template>
  <div class="flex flex-col gap-3.5">
    <AlertBanners />

    <!-- Unified 4-Column Hairline Telemetry Ribbon -->
    <section class="qb-ribbon overview-ribbon">
      <!-- 1. Fan KPI -->
      <div class="qb-ribbon-cell">
        <div class="qb-cell-k">
          <span>{{ allFans.length > 1 ? `机箱风扇 · ${allFans.length} 路` : '机箱风扇 · fan1' }}</span>
          <span
            class="qb-tag"
            :class="anyFanFault ? 'qb-tag-hot' : 'qb-tag-ok'"
          >
            {{ anyFanFault ? '▲ 故障' : '● 正常' }}
          </span>
        </div>

        <div class="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5">
          <div>
            <span class="qb-hero-num">
              {{ latest?.fan.rpm !== null && latest?.fan.rpm !== undefined ? latest.fan.rpm.toLocaleString() : '--' }}
            </span>
            <span class="qb-hero-unit">RPM</span>
          </div>
          <div v-if="secondaryFans.length > 0" class="qb-mono tabular-nums flex flex-wrap gap-1.5 text-[11px]">
            <span
              v-for="f in secondaryFans"
              :key="f.id"
              class="qb-badge-xs"
              :style="f.fault ? { color: 'var(--qb-rose)', borderColor: 'var(--qb-rose-border)' } : {}"
            >
              {{ f.id }} {{ f.rpm !== null && f.rpm !== undefined ? f.rpm : '--' }}
            </span>
          </div>
        </div>

        <div class="flex flex-col gap-1.5">
          <div class="qb-bar-track">
            <div
              class="qb-bar-fill"
              style="background: var(--qb-emerald)"
              :style="{ width: `${Math.min(100, Math.max(0, latest?.fan.pwm_percent ?? 0))}%` }"
            ></div>
          </div>
          <div class="qb-sub-line qb-mono tabular-nums">
            <span>
              PWM {{ latest?.fan.pwm ?? '--' }}/255
              ({{ latest?.fan.pwm_percent !== null && latest?.fan.pwm_percent !== undefined ? latest.fan.pwm_percent + '%' : '--' }})
            </span>
            <span>{{ controlText }}</span>
          </div>
        </div>
      </div>

      <!-- 2. CPU Package, Cores & Thermal Throttle -->
      <div class="qb-ribbon-cell">
        <div class="qb-cell-k">
          <span>CPU 封装 · {{ cpuDriverLabel }}</span>
          <span
            v-if="latest?.cpu.package_throttle_count !== null && latest?.cpu.package_throttle_count !== undefined"
            class="qb-tag"
            :class="latest.cpu.package_throttle_count > 0 ? 'qb-tag-warn' : 'qb-tag-ok'"
            :title="`CPU 封装累计过热降频 ${latest.cpu.package_throttle_count} 次`"
          >
            {{ latest.cpu.package_throttle_count > 0 ? `▲ 降频 ${latest.cpu.package_throttle_count} 次` : '● 零降频' }}
          </span>
        </div>

        <div class="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5">
          <div>
            <span
              class="qb-hero-num"
              :style="{ color: tempColor(latest?.temperatures.cpu_pkg) }"
            >
              {{ fmtTemp(latest?.temperatures.cpu_pkg) }}
            </span>
            <span class="qb-hero-unit">°C</span>
          </div>
          <span class="qb-mono tabular-nums text-[11px]" style="color: var(--qb-accent)">
            {{ cpuCoresList.length > 0 ? `最高核 ${fmtTemp(latest?.temperatures.cpu_max)}°C` : `${cpuDriverLabel} 单通道` }}
          </span>
        </div>

        <div v-if="cpuCoresList.length > 0" class="grid gap-1.5 qb-mono tabular-nums" :class="cpuCoreGridClass">
          <div
            v-for="(core, idx) in cpuCoresList.slice(0, 8)"
            :key="idx"
            class="flex flex-col gap-0.5 rounded-[var(--qb-radius-xs)] border border-[var(--qb-border)] bg-[var(--qb-bg-subtle)] px-1.5 py-1"
          >
            <span class="text-[10px] text-[var(--qb-text-3)]">C{{ idx }}</span>
            <span class="text-[11px] font-semibold" :style="{ color: tempColor(core) }">
              {{ `${Math.round(core)}°` }}
            </span>
          </div>
        </div>
        <div v-else class="qb-sub-line qb-mono tabular-nums">
          <span>封装 / Tdie 测温</span>
          <span>{{ fmtTemp(latest?.temperatures.cpu_pkg) }}°C</span>
        </div>
      </div>

      <!-- 3. Mainboard SYS & Case -->
      <div class="qb-ribbon-cell">
        <div class="qb-cell-k">
          <span>主板 &amp; 机箱 · EC</span>
          <span class="qb-mono text-[11px] text-[var(--qb-text-3)]">qnap8528</span>
        </div>

        <div class="grid grid-cols-2 gap-2.5">
          <div>
            <div class="text-[10.5px] text-[var(--qb-text-3)]">主板 SYS</div>
            <div class="qb-hero-num-sm" :style="{ color: tempColor(latest?.temperatures.sys) }">
              {{ fmtTemp(latest?.temperatures.sys) }}<span class="qb-hero-unit">°</span>
            </div>
          </div>
          <div>
            <div class="text-[10.5px] text-[var(--qb-text-3)]">机箱 CASE</div>
            <div class="qb-hero-num-sm" :style="{ color: tempColor(latest?.temperatures.case) }">
              {{ fmtTemp(latest?.temperatures.case) }}<span class="qb-hero-unit">°</span>
            </div>
          </div>
        </div>

        <div v-if="extraEcTemps.length > 0" class="qb-sub-line qb-mono tabular-nums flex-wrap gap-x-2 gap-y-0.5">
          <span v-for="ch in extraEcTemps.slice(0, 2)" :key="ch.id">
            {{ ch.label }} {{ ch.temp_c.toFixed(1) }}°C
          </span>
        </div>
        <div v-else class="qb-sub-line qb-mono tabular-nums">
          <span>HDD 峰 {{ fmtTemp(latest?.temperatures.hdd_max ?? disksSnapshot?.hdd_max) }}°C</span>
          <span>NVMe 峰 {{ fmtTemp(latest?.temperatures.nvme_max ?? disksSnapshot?.nvme_max) }}°C</span>
        </div>
      </div>

      <!-- 4. Host Load & Disk Throughput -->
      <div class="qb-ribbon-cell">
        <div class="qb-cell-k">
          <span>主机负载与吞吐</span>
          <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ memSummary }}</span>
        </div>

        <div class="grid grid-cols-2 gap-2.5">
          <div>
            <div class="text-[10.5px] text-[var(--qb-text-3)]">CPU 占用</div>
            <div class="qb-hero-num-sm">
              {{ latest?.system?.cpu_usage_percent !== null && latest?.system?.cpu_usage_percent !== undefined ? Math.round(latest.system.cpu_usage_percent) : '--' }}<span class="qb-hero-unit">%</span>
            </div>
          </div>
          <div>
            <div class="text-[10.5px] text-[var(--qb-text-3)]">内存占用</div>
            <div class="qb-hero-num-sm">
              {{ latest?.system?.mem_usage_percent !== null && latest?.system?.mem_usage_percent !== undefined ? Math.round(latest.system.mem_usage_percent) : '--' }}<span class="qb-hero-unit">%</span>
            </div>
          </div>
        </div>

        <div class="qb-sub-line qb-mono tabular-nums">
          <span style="color: var(--qb-cyan)">
            读 {{ latest?.system?.disk_read_mbs !== null && latest?.system?.disk_read_mbs !== undefined ? latest.system.disk_read_mbs.toFixed(1) : '--' }} MB/s
          </span>
          <span style="color: var(--qb-orange)">
            写 {{ latest?.system?.disk_write_mbs !== null && latest?.system?.disk_write_mbs !== undefined ? latest.system.disk_write_mbs.toFixed(1) : '--' }} MB/s
          </span>
        </div>
      </div>
    </section>

    <!-- Asymmetric 8:4 Split Workspace -->
    <div class="overview-split">
      <!-- Left: 3-Lane Synchronized Single-Axis Telemetry Chart -->
      <div class="min-w-0">
        <TrendChart :items="history" :min-rpm="calibrationAvailable ? (fanConfig?.rpm_view.min_rpm ?? null) : null" />
      </div>

      <!-- Right: Storage Bay Temperature Table + Active Policy Summary -->
      <div class="flex min-w-0 flex-col gap-3.5">
        <section class="qb-panel">
          <div class="qb-panel-head">
            <h2 class="qb-panel-title">存储盘位温度</h2>
            <button
              type="button"
              :disabled="diskRefreshing"
              class="qb-btn qb-btn-sm"
              @click="handleRefreshDisks"
            >
              {{ diskRefreshing ? '采集中...' : '↻ 刷新' }}
            </button>
          </div>

          <div v-if="disksSnapshot && disksSnapshot.items.length > 0" class="overflow-x-auto">
            <table class="qb-tbl">
              <thead>
                <tr>
                  <th>盘位 / 设备</th>
                  <th>型号</th>
                  <th class="text-right">温度 / 状态</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="disk in disksSnapshot.items" :key="disk.device">
                  <td>
                    <div class="flex items-center gap-1.5 font-semibold text-[var(--qb-text-1)]">
                      <code class="qb-mono">{{ disk.device }}</code>
                      <span class="qb-badge-xs qb-mono uppercase">{{ disk.kind }}</span>
                    </div>
                    <div class="text-[10.5px] text-[var(--qb-text-3)]">{{ disk.source }}</div>
                  </td>
                  <td
                    class="max-w-[136px] truncate text-[var(--qb-text-2)]"
                    :title="disk.model || disk.source"
                  >
                    {{ disk.model || '--' }}
                  </td>
                  <td class="w-[100px] text-right">
                    <span v-if="disk.standby" class="qb-tag qb-tag-sleep">☾ 休眠</span>
                    <template v-else-if="disk.temp_c !== null">
                      <div
                        class="qb-mono tabular-nums font-semibold"
                        :style="{ color: diskTempColor(disk.temp_c) }"
                      >
                        {{ disk.temp_c.toFixed(1) }}°C
                      </div>
                      <div class="qb-bar-track mt-1">
                        <div
                          class="qb-bar-fill"
                          :style="{
                            width: `${diskBarPct(disk.temp_c)}%`,
                            background: diskBarColor(disk.temp_c, disk.kind),
                          }"
                        ></div>
                      </div>
                    </template>
                    <span v-else class="text-[var(--qb-text-3)]">--</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div v-else class="qb-panel-body text-xs text-[var(--qb-text-3)]">
            暂未检测到可读硬盘温度节点（默认探测内核 <code>nvme</code> / <code>drivetemp</code> 及可选状态文件；可按需开启 <code>Q8528_DISK_SMARTCTL=true</code>）。
          </div>

          <div
            v-if="disksSnapshot?.warnings?.length"
            role="status"
            class="border-t border-[var(--qb-border)] bg-[var(--qb-amber-soft)] px-3.5 py-2 text-[11px] text-[var(--qb-amber)]"
          >
            <div v-for="(w, idx) in disksSnapshot.warnings" :key="idx">▲ {{ w }}</div>
          </div>
        </section>

        <!-- Active Policy Snapshot -->
        <section class="qb-panel">
          <div class="qb-panel-head">
            <div>
              <h2 class="qb-panel-title">当前温控策略摘要</h2>
              <div class="qb-mono text-[11px] text-[var(--qb-text-3)]">fan.conf · 宿主机热加载</div>
            </div>
            <span v-if="fanConfig" class="qb-tag qb-tag-accent qb-mono">
              {{ fanConfig.mode }}
            </span>
          </div>

          <div v-if="fanConfig" class="qb-panel-body flex flex-col gap-2.5 text-xs">
            <div class="flex items-center justify-between gap-2">
              <span class="text-[var(--qb-text-2)]">当前主导通道</span>
              <span class="qb-mono tabular-nums font-semibold" style="color: var(--qb-emerald)">
                {{ dominantLabel ?? '下限保底' }} →
                <template v-if="calibrationAvailable">
                  {{ evalSummary ? pwmToRpm(evalSummary.targetPWM, calPoints) : fanConfig.rpm_view.min_rpm }} RPM
                </template>
                <template v-else>
                  PWM {{ evalSummary ? evalSummary.targetPWM : fanConfig.min_pwm }} ({{ pwmToPercent(evalSummary ? evalSummary.targetPWM : fanConfig.min_pwm) }}%)
                </template>
              </span>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-[var(--qb-text-2)]">{{ calibrationAvailable ? '转速安全范围' : 'PWM 安全范围' }}</span>
              <span class="qb-mono tabular-nums text-[var(--qb-text-1)]">
                <template v-if="calibrationAvailable">
                  {{ fanConfig.rpm_view.min_rpm }} – {{ fanConfig.rpm_view.max_rpm }} RPM
                </template>
                <template v-else>
                  {{ fanConfig.min_pwm }} – {{ fanConfig.max_pwm }} ({{ pwmToPercent(fanConfig.min_pwm) }}% – {{ pwmToPercent(fanConfig.max_pwm) }}%)
                </template>
              </span>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-[var(--qb-text-2)]">平滑与滞回</span>
              <span class="qb-mono tabular-nums text-[var(--qb-text-1)]">
                DOWN_STEP {{ fanConfig.down_step }} · 滞回 {{ fanConfig.hysteresis }}°C · {{ fanConfig.interval }}s
              </span>
            </div>

            <div class="flex gap-2 border-t border-[var(--qb-border)] pt-2.5">
              <RouterLink to="/fan" class="qb-btn qb-btn-sm flex-1">
                编辑 6 路曲线
              </RouterLink>
              <button
                v-if="fanWritable"
                type="button"
                :disabled="quickTestBusy"
                class="qb-btn qb-btn-sm qb-btn-purple flex-1"
                @click="handleQuickTest"
              >
                {{
                  quickTestBusy
                    ? '启动中...'
                    : calibrationAvailable
                      ? '▶ 试速 1500 RPM'
                      : '▶ 试速 PWM 140'
                }}
              </button>
            </div>
          </div>

          <div v-else class="qb-panel-body text-xs text-[var(--qb-text-3)]">
            未加载 <code>fan.conf</code> 配置。
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.overview-ribbon {
  grid-template-columns: 1.12fr 1.18fr 1fr 1.05fr;
}

.overview-split {
  display: grid;
  grid-template-columns: minmax(0, 1.85fr) minmax(300px, 1fr);
  gap: 14px;
}

@media (max-width: 1100px) {
  .overview-ribbon {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .overview-ribbon :deep(.qb-ribbon-cell:nth-child(-n + 2)) {
    border-bottom: 1px solid var(--qb-border);
  }

  .overview-ribbon :deep(.qb-ribbon-cell:nth-child(2n)) {
    border-right: none;
  }

  .overview-split {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .overview-ribbon {
    grid-template-columns: 1fr;
  }

  .overview-ribbon :deep(.qb-ribbon-cell) {
    border-right: none;
    border-bottom: 1px solid var(--qb-border);
  }

  .overview-ribbon :deep(.qb-ribbon-cell:last-child) {
    border-bottom: none;
  }
}
</style>
