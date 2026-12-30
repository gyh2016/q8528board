<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { fetchFanLogs } from '../api/client'
import { onFanLogAppend } from '../composables/useTelemetry'

const lineLimit = ref<100 | 300 | 500>(100)
const autoFollow = ref(true)
const keyword = ref('')
const available = ref(true)
const loading = ref(true)
const error = ref<string | null>(null)
const copied = ref(false)
const lines = ref<string[]>([])
const preRef = ref<HTMLPreElement | null>(null)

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
  if (preRef.value) {
    preRef.value.scrollTop = preRef.value.scrollHeight
  }
}

const filteredLines = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return lines.value
  return lines.value.filter((line) => line.toLowerCase().includes(kw))
})

function lineClass(line: string): string {
  const upper = line.toUpperCase()
  if (upper.includes('ERROR') || upper.includes('FAIL') || upper.includes('FAULT')) {
    return 'text-rose-400'
  }
  if (upper.includes('RELOAD') || upper.includes('MODE')) {
    return 'text-emerald-400'
  }
  if (upper.includes('WARN')) {
    return 'text-amber-400'
  }
  return 'text-slate-200'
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
  <section class="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
    <div class="flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">
          宿主机温控日志
        </h2>
        <code class="rounded bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
          /tmp/qnap8528_fan.log
        </code>
        <button
          type="button"
          class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition"
          :class="
            autoFollow
              ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
              : 'border-slate-300 text-slate-500 dark:border-slate-700 dark:text-slate-400'
          "
          @click="autoFollow = !autoFollow"
        >
          {{ autoFollow ? '● 自动跟随' : '○ 已暂停跟随' }}
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div class="inline-flex overflow-hidden rounded-lg border border-slate-200 text-xs dark:border-slate-700">
          <button
            v-for="n in ([100, 300, 500] as const)"
            :key="n"
            type="button"
            class="border-l border-slate-200 px-2.5 py-1 first:border-l-0 dark:border-slate-700"
            :class="lineLimit === n ? 'bg-sky-500/15 font-semibold text-sky-600 dark:text-sky-400' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
            @click="lineLimit = n"
          >
            {{ n }} 行
          </button>
        </div>

        <input
          v-model="keyword"
          type="search"
          placeholder="筛选关键词 (如 reload / mode)"
          class="w-48 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs outline-none focus:border-sky-500 dark:border-slate-700 dark:bg-slate-950"
        />

        <button
          type="button"
          class="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          @click="loadLogs"
        >
          刷新
        </button>
        <button
          type="button"
          :disabled="filteredLines.length === 0"
          class="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-40 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          @click="copyAll"
        >
          {{ copied ? '已复制 ✓' : '复制' }}
        </button>
      </div>
    </div>

    <div
      v-if="error"
      class="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-600 dark:text-rose-300"
    >
      {{ error }}
    </div>

    <div
      v-else-if="!loading && !available"
      class="rounded-lg border border-dashed border-slate-300 p-6 text-center text-xs text-slate-500 dark:border-slate-700 dark:text-slate-400"
    >
      <p class="font-medium text-slate-700 dark:text-slate-200">未检测到宿主机温控日志文件</p>
      <p class="mt-1">
        请确认宿主机 <code>fan_ctrl.sh</code> 已启动并在 <code>docker-compose.yml</code> 中只读挂载：
        <code>/tmp:/host/tmp:ro</code>（配合 <code>Q8528_FAN_LOG=/host/tmp/qnap8528_fan.log</code>）
      </p>
    </div>

    <pre
      v-else
      ref="preRef"
      class="max-h-[65vh] min-h-[260px] overflow-auto rounded-lg border border-slate-800 bg-slate-950 p-3.5 font-mono text-xs leading-6"
    ><template v-if="filteredLines.length === 0"><span class="text-slate-500">{{ loading ? '正在读取日志...' : '暂无匹配日志行' }}</span></template><template v-else><div v-for="(line, i) in filteredLines" :key="i" :class="lineClass(line)">{{ line }}</div></template></pre>
  </section>
</template>
