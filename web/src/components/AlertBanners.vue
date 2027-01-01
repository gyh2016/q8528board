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

const faultyFans = computed(() => {
  const fans = latest.value?.fans ?? []
  const list = fans.filter((f) => f.fault === true)
  if (list.length > 0) return list
  if (latest.value?.fan.fault === true) {
    return [{ id: 'fan1', label: '机箱风扇', rpm: latest.value.fan.rpm }]
  }
  return []
})
const fanFault = computed(() => faultyFans.value.length > 0)
const throttleCount = computed(() => latest.value?.cpu.package_throttle_count ?? 0)
</script>

<template>
  <div
    v-if="fanFault || throttleCount > 0 || (props.showReadOnly && !fanWritable)"
    class="flex flex-col gap-2"
  >
    <div v-if="fanFault" role="alert" class="qb-notice qb-notice-rose font-medium">
      <div class="flex items-center gap-2">
        <span aria-hidden="true">▲</span>
        <span>
          风扇故障告警（<code>{{ faultyFans.map((f) => `${f.id}_fault=1`).join(', ') }}</code>）：EC 报告风扇异常或停转，当前转速
          <strong class="qb-mono tabular-nums">
            {{ faultyFans.map((f) => `${f.id}: ${f.rpm ?? 0} RPM`).join(' · ') }}
          </strong>，请立即检查供电与风道。
        </span>
      </div>
    </div>

    <div v-if="throttleCount > 0" role="status" class="qb-notice qb-notice-amber">
      <div class="flex items-center gap-2">
        <span aria-hidden="true">▲</span>
        <span>
          过热降频提示：本次开机以来已累计触发
          <strong class="qb-mono tabular-nums">{{ throttleCount }}</strong> 次 CPU 封装过热降频（<code>package_throttle_count</code>），建议适当调高高温段风扇曲线。
        </span>
      </div>
    </div>

    <div v-if="props.showReadOnly && !fanWritable" role="status" class="qb-notice">
      <span>
        ℹ 只读降级模式：当前容器对 <code>fan.conf</code> 无写权限（{{ isMock ? 'Mock' : '只读挂载' }}），配置编辑已锁定，实时监控与日志不受影响。
      </span>
    </div>
  </div>
</template>
