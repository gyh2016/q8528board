<script setup lang="ts">
import { computed } from 'vue'
import { useTelemetry } from '../composables/useTelemetry'
import { useSystemInfo } from '../composables/useSystemInfo'

const props = withDefaults(
  defineProps<{
    showReadOnly?: boolean
  }>(),
  {
    showReadOnly: false,
  },
)

const { latest } = useTelemetry()
const { fanWritable, isMock } = useSystemInfo()

const fanFault = computed(() => latest.value?.fan.fault === true)
const throttleCount = computed(() => latest.value?.cpu.package_throttle_count ?? 0)
</script>

<template>
  <div
    v-if="fanFault || throttleCount > 0 || (props.showReadOnly && !fanWritable)"
    class="flex flex-col gap-2"
  >
    <div
      v-if="fanFault"
      role="alert"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-500/50 bg-rose-500/10 px-3.5 py-2.5 text-sm text-rose-700 dark:text-rose-300"
    >
      <div class="flex items-center gap-2 font-medium">
        <span aria-hidden="true">▲</span>
        <span>
          风扇故障告警（<code>fan1_fault = 1</code>）：EC 报告机箱风扇异常或停转，当前转速
          <strong class="tabular-nums">{{ latest?.fan.rpm ?? 0 }} RPM</strong>，请立即检查供电与风道。
        </span>
      </div>
    </div>

    <div
      v-if="throttleCount > 0"
      role="status"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 px-3.5 py-2 text-sm text-amber-800 dark:text-amber-300"
    >
      <div class="flex items-center gap-2">
        <span aria-hidden="true">▲</span>
        <span>
          过热降频提示：本次开机以来已累计触发
          <strong class="tabular-nums">{{ throttleCount }}</strong> 次 CPU 封装过热降频（<code>package_throttle_count</code>），建议适当调高高温段风扇曲线。
        </span>
      </div>
    </div>

    <div
      v-if="props.showReadOnly && !fanWritable"
      role="status"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-300 bg-slate-100 px-3.5 py-2 text-sm text-slate-700 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300"
    >
      <span>
        ℹ 只读降级模式：当前容器对 <code>fan.conf</code> 无写权限（{{ isMock ? 'Mock' : '只读挂载' }}），配置编辑已锁定，实时监控与日志不受影响。
      </span>
    </div>
  </div>
</template>
