<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { fetchHardware, refreshHardware } from '../api/client'
import type { HardwareInfo } from '../api/types'
import { useSystemInfo } from '../composables/useSystemInfo'
import { useTelemetry } from '../composables/useTelemetry'

const { systemInfo, refresh: refreshSysInfo } = useSystemInfo()
const { disksSnapshot } = useTelemetry()

const hw = ref<HardwareInfo | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  error.value = null
  try {
    hw.value = await fetchHardware()
  } catch (err) {
    error.value = err instanceof Error ? err.message : '读取硬件信息失败'
  } finally {
    loading.value = false
  }
}

async function handleRefresh() {
  if (refreshing.value) return
  refreshing.value = true
  error.value = null
  try {
    const [nextHW] = await Promise.all([refreshHardware(), refreshSysInfo()])
    hw.value = nextHW
  } catch (err) {
    error.value = err instanceof Error ? err.message : '重新读取 EC/VPD 失败'
  } finally {
    refreshing.value = false
  }
}

const loadedTimeText = computed(() => {
  if (!hw.value?.loaded_at) return '--'
  return new Date(hw.value.loaded_at).toLocaleString('zh-CN', { hour12: false })
})

const capabilityRows = computed(() => {
  const info = systemInfo.value
  if (!info) return []
  return [
    { label: 'CPU 传感器 (coretemp)', ok: info.sensors.coretemp_detected, detail: 'temp1_input ~ temp5_input' },
    { label: 'EC 传感器 (qnap8528 hwmon)', ok: info.sensors.qnap8528_hwmon_detected, detail: 'fan1_input / pwm1 / temp1 / temp6' },
    { label: '风扇故障与控制权节点', ok: info.sensors.fan_fault_supported && info.sensors.pwm_enable_supported, detail: 'fan1_fault / pwm1_enable' },
    { label: 'CPU 过热降频计数', ok: info.sensors.throttle_count_supported, detail: 'package_throttle_count' },
    { label: 'fan.conf 写权限', ok: Boolean(info.modules.fan.writable), detail: '原地覆写（保留 inode）' },
    { label: '宿主机温控日志', ok: info.sensors.fan_log_readable, detail: '/tmp/qnap8528_fan.log (只读)' },
    { label: 'LED 目录写权限', ok: Boolean(info.modules.leds.writable), detail: '/host/leds:rw 独立并行挂载' },
    {
      label: '硬盘测温采集',
      ok: Boolean(disksSnapshot.value?.available),
      detail: disksSnapshot.value?.sources?.length
        ? `来源：${disksSnapshot.value.sources.join(' + ')}（每 ${disksSnapshot.value.poll_interval_sec}s）`
        : '未探测到盘温节点',
    },
  ]
})

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <!-- Header & Cache Control Bar -->
    <section class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
      <div>
        <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">
          EC / CPLD 固件与 VPD 硬件信息
        </h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          由于读取 EC VPD 需按字节加锁延时（全量 ~2 秒），后端仅在启动时缓存一次；最近读取：
          <span class="tabular-nums font-medium text-slate-700 dark:text-slate-200">{{ loadedTimeText }}</span>
          <span v-if="hw?.cached" class="ml-1 text-slate-400">（内存缓存）</span>
        </p>
      </div>
      <button
        type="button"
        :disabled="refreshing"
        class="rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
        @click="handleRefresh"
      >
        {{ refreshing ? '正在读取 EC...' : '↻ 重新读取 EC / VPD' }}
      </button>
    </section>

    <div
      v-if="error"
      role="alert"
      class="rounded-lg border border-rose-500/45 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
    >
      ▲ {{ error }}
    </div>

    <div
      v-if="loading && !hw"
      class="rounded-xl border border-slate-200 bg-white p-8 text-center text-sm text-slate-500 dark:border-slate-800 dark:bg-slate-900/75"
    >
      正在读取硬件 VPD 与固件信息...
    </div>

    <template v-else-if="hw">
      <!-- EC & CPLD Firmware Summary -->
      <section class="grid grid-cols-1 gap-3.5 sm:grid-cols-3">
        <article class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <div class="text-xs text-slate-500 dark:text-slate-400">EC 固件版本 (<code>fw_version</code>)</div>
          <div class="mt-1.5 font-mono text-xl font-bold text-slate-900 dark:text-white">
            {{ hw.ec.fw_version || '--' }}
          </div>
        </article>
        <article class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <div class="text-xs text-slate-500 dark:text-slate-400">CPLD 版本 (<code>cpld_version</code>)</div>
          <div class="mt-1.5 font-mono text-xl font-bold text-slate-900 dark:text-white">
            {{ hw.ec.cpld_version || '--' }}
          </div>
        </article>
        <article class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <div class="text-xs text-slate-500 dark:text-slate-400">Q8528Board 运行状态</div>
          <div class="mt-1.5 flex items-baseline gap-2">
            <span class="font-mono text-xl font-bold text-slate-900 dark:text-white">
              {{ systemInfo?.version ?? 'dev' }}
            </span>
            <span class="inline-flex rounded-full border border-slate-200 px-2 py-0.5 text-[11px] font-medium uppercase text-slate-600 dark:border-slate-700 dark:text-slate-300">
              {{ systemInfo?.mode ?? 'live' }}
            </span>
          </div>
        </article>
      </section>

      <!-- VPD Tables Grid -->
      <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <!-- Mainboard VPD -->
        <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">主板信息（Mainboard VPD）</h3>
          <div v-if="hw.mainboard.length > 0" class="divide-y divide-slate-100 text-xs dark:divide-slate-800">
            <div
              v-for="item in hw.mainboard"
              :key="item.key"
              class="flex items-center justify-between gap-3 py-2"
            >
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">{{ item.label }}</div>
                <code class="text-[10.5px] text-slate-400">{{ item.key }}</code>
              </div>
              <span class="font-mono font-semibold text-slate-900 dark:text-slate-100">{{ item.value || '--' }}</span>
            </div>
          </div>
          <p v-else class="text-xs text-slate-400">未读取到主板 VPD 节点</p>
        </section>

        <!-- Backplane & Enclosure VPD -->
        <div class="flex flex-col gap-4">
          <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
            <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">背板信息（Backplane VPD）</h3>
            <div v-if="hw.backplane.length > 0" class="divide-y divide-slate-100 text-xs dark:divide-slate-800">
              <div
                v-for="item in hw.backplane"
                :key="item.key"
                class="flex items-center justify-between gap-3 py-2"
              >
                <div>
                  <div class="font-medium text-slate-700 dark:text-slate-200">{{ item.label }}</div>
                  <code class="text-[10.5px] text-slate-400">{{ item.key }}</code>
                </div>
                <span class="font-mono font-semibold text-slate-900 dark:text-slate-100">{{ item.value || '--' }}</span>
              </div>
            </div>
            <p v-else class="text-xs text-slate-400">未读取到背板 VPD 节点</p>
          </section>

          <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
            <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">机箱信息（Enclosure VPD）</h3>
            <div v-if="hw.enclosure.length > 0" class="divide-y divide-slate-100 text-xs dark:divide-slate-800">
              <div
                v-for="item in hw.enclosure"
                :key="item.key"
                class="flex items-center justify-between gap-3 py-2"
              >
                <div>
                  <div class="font-medium text-slate-700 dark:text-slate-200">{{ item.label }}</div>
                  <code class="text-[10.5px] text-slate-400">{{ item.key }}</code>
                </div>
                <span class="font-mono font-semibold text-slate-900 dark:text-slate-100">{{ item.value || '--' }}</span>
              </div>
            </div>
            <p v-else class="text-xs text-slate-400">未读取到机箱 VPD 节点</p>
          </section>
        </div>
      </div>

      <!-- Node Capability Diagnostics -->
      <section class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
        <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">
          驱动节点与容器挂载探测状态
        </h3>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div
            v-for="row in capabilityRows"
            :key="row.label"
            class="flex items-center justify-between gap-2 rounded-lg border border-slate-200 px-3 py-2 text-xs dark:border-slate-800"
          >
            <div>
              <div class="font-medium text-slate-800 dark:text-slate-100">{{ row.label }}</div>
              <div class="text-[11px] text-slate-400">{{ row.detail }}</div>
            </div>
            <span
              class="inline-flex shrink-0 items-center rounded-full border px-2 py-0.5 text-[11px] font-medium"
              :class="
                row.ok
                  ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                  : 'border-slate-300 bg-slate-100 text-slate-500 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400'
              "
            >
              {{ row.ok ? '● 就绪' : '○ 未就绪' }}
            </span>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
