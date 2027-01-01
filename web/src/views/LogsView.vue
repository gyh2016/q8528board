<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { fetchFanLogs } from '../api/client'
import ToggleSwitch from '../components/ToggleSwitch.vue'
import { onFanLogAppend } from '../composables/useTelemetry'

type LogLevelFilter = 'ALL' | 'RELOAD' | 'STATE' | 'INFO' | 'WARN' | 'ERROR'

const levelOptions: LogLevelFilter[] = ['ALL', 'RELOAD', 'STATE', 'INFO', 'WARN', 'ERROR']

const lineLimit = ref<100 | 300 | 500>(100)
const levelFilter = ref<LogLevelFilter>('ALL')
const autoFollow = ref(true)
const keyword = ref('')
const available = ref(true)
const loading = ref(true)
const error = ref<string | null>(null)
const copied = ref(false)
const lines = ref<string[]>([])
const boxRef = ref<HTMLDivElement | null>(null)

async function loadLogs() {
  loading.value = true
  error.value = null
  try {
    const res = await fetchFanLogs(lineLimit.value)
    available.value = res.available
    lines.value = res.lines
    await scrollToBottom()
  } catch (err) {
    error.value = err instanceof Error ? err.message : '读取温控日志失败'
  } finally {
    loading.value = false
  }
}

async function scrollToBottom() {
  if (!autoFollow.value) return
  await nextTick()
  if (boxRef.value) {
    boxRef.value.scrollTop = boxRef.value.scrollHeight
  }
}

const filteredLines = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const lv = levelFilter.value
  return lines.value.filter((line) => {
    if (lv !== 'ALL') {
      const upper = line.toUpperCase()
      if (lv === 'ERROR') {
        if (!upper.includes('ERROR') && !upper.includes('FAIL') && !upper.includes('FAULT')) {
          return false
        }
      } else if (!upper.includes(lv)) {
        return false
      }
    }
    if (kw && !line.toLowerCase().includes(kw)) return false
    return true
  })
})

function lineColor(line: string): string {
  const upper = line.toUpperCase()
  if (upper.includes('ERROR') || upper.includes('FAIL') || upper.includes('FAULT')) {
    return '#fb7185'
  }
  if (upper.includes('RELOAD') || upper.includes('MODE') || upper.includes('TEST')) {
    return '#34d399'
  }
  if (upper.includes('WARN')) {
    return '#fbbf24'
  }
  if (upper.includes('INFO')) {
    return '#a1a1aa'
  }
  return '#e4e4e7'
}

async function copyAll() {
  try {
    await navigator.clipboard.writeText(filteredLines.value.join('\n'))
    copied.value = true
    window.setTimeout(() => {
      copied.value = false
    }, 1800)
  } catch {
    // clipboard unavailable on insecure http context
  }
}

watch(lineLimit, () => {
  void loadLogs()
})

let stopSub: (() => void) | null = null

onMounted(() => {
  void loadLogs()
  stopSub = onFanLogAppend((evt) => {
    if (!autoFollow.value || evt.lines.length === 0) return
    available.value = true
    const merged = [...lines.value, ...evt.lines]
    if (merged.length > lineLimit.value) {
      merged.splice(0, merged.length - lineLimit.value)
    }
    lines.value = merged
    void scrollToBottom()
  })
})

onUnmounted(() => {
  stopSub?.()
})
</script>

<template>
  <section class="qb-panel">
    <div class="qb-panel-head">
      <div class="flex flex-wrap items-center gap-2.5">
        <h2 class="qb-panel-title">宿主机温控日志</h2>
        <code class="qb-badge-xs qb-mono">/tmp/qnap8528_fan.log</code>
        <div class="qb-seg" role="group" aria-label="日志级别筛选">
          <button
            v-for="lv in levelOptions"
            :key="lv"
            type="button"
            class="qb-mono"
            :class="{ 'is-active': levelFilter === lv }"
            @click="levelFilter = lv"
          >
            {{ lv }}
          </button>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <input
          v-model="keyword"
          type="search"
          placeholder="筛选关键词..."
          aria-label="筛选日志关键词"
          class="qb-input w-44 sm:w-48"
        />

        <div class="qb-seg" role="group" aria-label="日志行数限制">
          <button
            v-for="n in ([100, 300, 500] as const)"
            :key="n"
            type="button"
            :class="{ 'is-active': lineLimit === n }"
            @click="lineLimit = n"
          >
            {{ n }} 行
          </button>
        </div>

        <ToggleSwitch
          v-model="autoFollow"
          label="自动跟随"
          aria-label="切换日志自动跟随开关"
        />

        <button type="button" class="qb-btn qb-btn-sm" @click="loadLogs">
          刷新
        </button>
        <button
          type="button"
          :disabled="filteredLines.length === 0"
          class="qb-btn qb-btn-sm"
          @click="copyAll"
        >
          {{ copied ? '已复制 ✓' : '复制' }}
        </button>
      </div>
    </div>

    <div v-if="error" role="alert" class="p-4">
      <div class="qb-notice qb-notice-rose">
        <span>▲ {{ error }}</span>
        <button type="button" class="qb-btn qb-btn-xs" @click="loadLogs">重试</button>
      </div>
    </div>

    <div
      v-else-if="!loading && !available"
      class="p-8 text-center text-xs text-[var(--qb-text-2)]"
    >
      <p class="font-semibold text-[var(--qb-text-1)]">未检测到宿主机温控日志文件</p>
      <p class="mt-1.5 text-[var(--qb-text-3)]">
        请确认宿主机 <code>fan_ctrl.sh</code> 已启动并在 <code>docker-compose.yml</code> 中只读挂载
        <code>/tmp:/host/tmp:ro</code>（配合 <code>Q8528_FAN_LOG=/host/tmp/qnap8528_fan.log</code>）。
      </p>
    </div>

    <div v-else ref="boxRef" class="qb-log-box">
      <div v-if="filteredLines.length === 0" class="text-[#71717a]">
        {{ loading ? '正在读取日志...' : '暂无匹配日志行' }}
      </div>
      <template v-else>
        <div
          v-for="(line, i) in filteredLines"
          :key="i"
          class="flex gap-3 whitespace-pre-wrap break-all"
          :style="{ color: lineColor(line) }"
        >
          <span class="tabular-nums w-8 shrink-0 select-none text-right text-[#52525b]">
            {{ i + 1 }}
          </span>
          <span class="min-w-0 flex-1">{{ line }}</span>
        </div>
      </template>
    </div>
  </section>
</template>
