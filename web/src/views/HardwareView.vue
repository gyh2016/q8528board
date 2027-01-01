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
const copiedKey = ref<string | null>(null)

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

async function copyValue(key: string, value: string) {
  if (!value) return
  try {
    await navigator.clipboard.writeText(value)
    copiedKey.value = key
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null
    }, 1500)
  } catch {
    // clipboard unavailable on insecure http context
  }
}

const loadedTimeText = computed(() => {
  if (!hw.value?.loaded_at) return '--'
  return new Date(hw.value.loaded_at).toLocaleString('zh-CN', { hour12: false })
})

const boardSummary = computed(() => {
  const mb = hw.value?.mainboard.find((f) => f.key === 'mainboard_model')?.value
  const bp = hw.value?.backplane.find((f) => f.key === 'backplane_model')?.value
  if (mb && bp) return `${mb} / ${bp}`
  return mb || bp || '--'
})

const capabilityRows = computed(() => {
  const info = systemInfo.value
  if (!info) return []
  const cpuDriver = info.sensors.cpu_sensor_driver || 'coretemp / k10temp'
  const cpuDetail =
    (info.sensors.cpu_core_count ?? 0) > 0
      ? `驱动 ${cpuDriver} · 封装 + ${info.sensors.cpu_core_count} 个核心传感器`
      : `驱动 ${cpuDriver} · 封装/Tdie 温度`
  const ecDetail =
    info.sensors.qnap8528_hwmon_detected
      ? `${info.sensors.fan_count ?? 1} 路风扇 / ${info.sensors.ec_temp_count ?? 0} 路有效 EC 温度`
      : '未探测到 qnap8528 hwmon'
  return [
    { label: `CPU 温度传感器 (${cpuDriver})`, ok: info.sensors.coretemp_detected, detail: cpuDetail },
    { label: 'EC 传感器 (qnap8528 hwmon)', ok: info.sensors.qnap8528_hwmon_detected, detail: ecDetail },
    { label: '风扇故障与控制权节点', ok: info.sensors.fan_fault_supported && info.sensors.pwm_enable_supported, detail: 'fan*_fault / pwm*_enable' },
    { label: 'CPU 过热降频计数', ok: info.sensors.throttle_count_supported, detail: 'package_throttle_count' },
    { label: 'fan.conf 写权限', ok: Boolean(info.modules.fan.writable), detail: '原地覆写（保留 inode）' },
    { label: '宿主机温控日志', ok: info.sensors.fan_log_readable, detail: 'Q8528_FAN_LOG (只读)' },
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

const readyCount = computed(() => capabilityRows.value.filter((r) => r.ok).length)

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="flex flex-col gap-3.5">
    <div v-if="error" role="alert" class="qb-notice qb-notice-rose">
      <span>▲ {{ error }}</span>
      <button type="button" class="qb-btn qb-btn-xs" @click="load">重试</button>
    </div>

    <div
      v-if="loading && !hw"
      class="qb-panel p-8 text-center text-xs text-[var(--qb-text-3)]"
    >
      正在读取硬件 VPD 与固件信息...
    </div>

    <template v-else-if="hw">
      <!-- 4-Column Hairline Firmware & Cache Ribbon -->
      <section class="qb-ribbon hw-ribbon">
        <div class="qb-ribbon-cell">
          <div class="qb-cell-k">
            <span>EC 固件版本</span>
            <code class="qb-mono text-[11px] text-[var(--qb-text-3)]">fw_version</code>
          </div>
          <div class="qb-hero-num">{{ hw.ec.fw_version || '--' }}</div>
        </div>

        <div class="qb-ribbon-cell">
          <div class="qb-cell-k">
            <span>CPLD 逻辑版本</span>
            <code class="qb-mono text-[11px] text-[var(--qb-text-3)]">cpld_version</code>
          </div>
          <div class="qb-hero-num">{{ hw.ec.cpld_version || '--' }}</div>
        </div>

        <div class="qb-ribbon-cell">
          <div class="qb-cell-k">
            <span>主板 / 背板型号</span>
            <code class="qb-mono text-[11px] text-[var(--qb-text-3)]">VPD</code>
          </div>
          <div class="qb-hero-num-sm">{{ boardSummary }}</div>
        </div>

        <div class="qb-ribbon-cell">
          <div class="qb-cell-k">
            <span>EC 缓存状态</span>
            <span class="qb-tag qb-tag-ok">{{ hw.cached ? '已缓存' : '已刷新' }}</span>
          </div>
          <div class="qb-mono tabular-nums text-[11.5px] text-[var(--qb-text-2)]">
            {{ loadedTimeText }}
          </div>
          <div>
            <button
              type="button"
              :disabled="refreshing"
              class="qb-btn qb-btn-sm"
              @click="handleRefresh"
            >
              {{ refreshing ? '读取 EC 中 (~2s)...' : '↻ 重新读取 EC / VPD' }}
            </button>
          </div>
        </div>
      </section>

      <!-- VPD Specification Tables -->
      <div class="grid grid-cols-1 gap-3.5 lg:grid-cols-2">
        <!-- Mainboard VPD -->
        <section class="qb-panel">
          <div class="qb-panel-head">
            <h2 class="qb-panel-title">主板信息（Mainboard VPD）</h2>
          </div>
          <div v-if="hw.mainboard.length > 0" class="overflow-x-auto">
            <table class="qb-tbl">
              <tbody>
                <tr v-for="item in hw.mainboard" :key="item.key">
                  <td>
                    <div class="font-medium text-[var(--qb-text-1)]">{{ item.label }}</div>
                    <code class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">{{ item.key }}</code>
                  </td>
                  <td class="text-right">
                    <button
                      type="button"
                      class="qb-mono font-semibold text-[var(--qb-text-1)] hover:text-[var(--qb-accent)]"
                      :title="item.value ? '点击复制' : ''"
                      @click="copyValue(item.key, item.value)"
                    >
                      {{ copiedKey === item.key ? '已复制 ✓' : item.value || '--' }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="qb-panel-body text-xs text-[var(--qb-text-3)]">
            未读取到主板 VPD 节点
          </div>
        </section>

        <!-- Backplane, Enclosure & Other VPD -->
        <div class="flex flex-col gap-3.5">
          <section class="qb-panel">
            <div class="qb-panel-head">
              <h2 class="qb-panel-title">背板信息（Backplane VPD）</h2>
            </div>
            <div v-if="hw.backplane.length > 0" class="overflow-x-auto">
              <table class="qb-tbl">
                <tbody>
                  <tr v-for="item in hw.backplane" :key="item.key">
                    <td>
                      <div class="font-medium text-[var(--qb-text-1)]">{{ item.label }}</div>
                      <code class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">{{ item.key }}</code>
                    </td>
                    <td class="text-right">
                      <button
                        type="button"
                        class="qb-mono font-semibold text-[var(--qb-text-1)] hover:text-[var(--qb-accent)]"
                        :title="item.value ? '点击复制' : ''"
                        @click="copyValue(item.key, item.value)"
                      >
                        {{ copiedKey === item.key ? '已复制 ✓' : item.value || '--' }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="qb-panel-body text-xs text-[var(--qb-text-3)]">
              未读取到背板 VPD 节点
            </div>
          </section>

          <section class="qb-panel">
            <div class="qb-panel-head">
              <h2 class="qb-panel-title">机箱信息（Enclosure VPD）</h2>
            </div>
            <div v-if="hw.enclosure.length > 0" class="overflow-x-auto">
              <table class="qb-tbl">
                <tbody>
                  <tr v-for="item in hw.enclosure" :key="item.key">
                    <td>
                      <div class="font-medium text-[var(--qb-text-1)]">{{ item.label }}</div>
                      <code class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">{{ item.key }}</code>
                    </td>
                    <td class="text-right">
                      <button
                        type="button"
                        class="qb-mono font-semibold text-[var(--qb-text-1)] hover:text-[var(--qb-accent)]"
                        :title="item.value ? '点击复制' : ''"
                        @click="copyValue(item.key, item.value)"
                      >
                        {{ copiedKey === item.key ? '已复制 ✓' : item.value || '--' }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="qb-panel-body text-xs text-[var(--qb-text-3)]">
              未读取到机箱 VPD 节点
            </div>
          </section>

          <section v-if="hw.other && hw.other.length > 0" class="qb-panel">
            <div class="qb-panel-head">
              <h2 class="qb-panel-title">其他 VPD 节点</h2>
            </div>
            <div class="overflow-x-auto">
              <table class="qb-tbl">
                <tbody>
                  <tr v-for="item in hw.other" :key="item.key">
                    <td>
                      <div class="font-medium text-[var(--qb-text-1)]">{{ item.label }}</div>
                      <code class="qb-mono text-[10.5px] text-[var(--qb-text-3)]">{{ item.key }}</code>
                    </td>
                    <td class="text-right">
                      <button
                        type="button"
                        class="qb-mono font-semibold text-[var(--qb-text-1)] hover:text-[var(--qb-accent)]"
                        @click="copyValue(item.key, item.value)"
                      >
                        {{ copiedKey === item.key ? '已复制 ✓' : item.value || '--' }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </div>
      </div>

      <!-- Node & Mount Capability Diagnostics -->
      <section class="qb-panel">
        <div class="qb-panel-head">
          <h2 class="qb-panel-title">驱动节点与容器挂载探测</h2>
          <span
            class="qb-tag tabular-nums"
            :class="readyCount === capabilityRows.length ? 'qb-tag-ok' : 'qb-tag-warn'"
          >
            {{ readyCount }} / {{ capabilityRows.length }} 就绪
          </span>
        </div>
        <div class="overflow-x-auto">
          <table class="qb-tbl">
            <tbody>
              <tr v-for="row in capabilityRows" :key="row.label">
                <td class="font-medium text-[var(--qb-text-1)]">{{ row.label }}</td>
                <td class="qb-mono text-[11.5px] text-[var(--qb-text-3)]">{{ row.detail }}</td>
                <td class="text-right">
                  <span class="qb-tag" :class="row.ok ? 'qb-tag-ok' : ''">
                    {{ row.ok ? '● 就绪' : '○ 未就绪' }}
                  </span>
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
.hw-ribbon {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

@media (max-width: 960px) {
  .hw-ribbon {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .hw-ribbon :deep(.qb-ribbon-cell) {
    border-bottom: 1px solid var(--qb-border);
  }

  .hw-ribbon :deep(.qb-ribbon-cell:nth-child(2n)) {
    border-right: none;
  }
}

@media (max-width: 560px) {
  .hw-ribbon {
    grid-template-columns: 1fr;
  }

  .hw-ribbon :deep(.qb-ribbon-cell) {
    border-right: none;
  }
}
</style>
