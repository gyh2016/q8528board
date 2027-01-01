<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { setNightMode, startFanTest } from '../api/client'
import { useSystemInfo } from '../composables/useSystemInfo'
import { setFanTestStatus, setLEDSnapshot, useTelemetry } from '../composables/useTelemetry'
import { useTheme } from '../composables/useTheme'
import { getActiveModules } from '../modules/registry'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  notify: [message: string]
}>()

interface PaletteItem {
  id: string
  label: string
  hint: string
  keywords: string
  run: () => void | Promise<void>
}

const router = useRouter()
const { systemInfo, fanWritable } = useSystemInfo()
const { ledSnapshot } = useTelemetry()
const { resolvedTheme, setTheme } = useTheme()

const query = ref('')
const activeIndex = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

const navHintMap: Record<string, string> = {
  overview: 'G O',
  fan: 'G F',
  leds: 'G L',
  hardware: 'G H',
  logs: 'G T',
}

const commands = computed<PaletteItem[]>(() => {
  const mods = getActiveModules(systemInfo.value?.modules)
  const items: PaletteItem[] = mods.map((m) => ({
    id: `nav-${m.id}`,
    label: `跳转：${m.label}`,
    hint: navHintMap[m.id] ?? 'GO',
    keywords: `${m.label} ${m.shortLabel} ${m.id} ${m.path}`,
    run: () => {
      void router.push(m.path)
    },
  }))

  if (ledSnapshot.value?.writable) {
    const isNight = ledSnapshot.value.night_mode
    items.push({
      id: 'toggle-night',
      label: isNight
        ? `恢复前面板亮度 (${ledSnapshot.value.last_non_zero_brightness}%)`
        : '开启夜间熄灯 (0%)',
      hint: 'LED',
      keywords: '夜间 熄灯 亮度 led night brightness',
      run: async () => {
        try {
          const snap = await setNightMode(!isNight)
          setLEDSnapshot(snap)
          emit('notify', snap.night_mode ? '已开启夜间熄灯 (0%)' : `已恢复前面板亮度 (${snap.panel_brightness ?? snap.last_non_zero_brightness}%)`)
        } catch (err) {
          emit('notify', err instanceof Error ? err.message : '切换夜间熄灯失败')
        }
      },
    })
  }

  if (fanWritable.value) {
    for (const preset of [
      { pwm: 140, pct: 55 },
      { pwm: 200, pct: 78 },
    ]) {
      items.push({
        id: `test-pwm-${preset.pwm}`,
        label: `启动临时听噪试速：PWM ${preset.pwm} (${preset.pct}% · 30s)`,
        hint: 'TEST',
        keywords: `试速 听噪 风扇 pwm rpm fan test ${preset.pwm} ${preset.pct}`,
        run: async () => {
          void router.push('/fan')
          try {
            const st = await startFanTest({
              pwm: preset.pwm,
              duration_sec: 30,
              label: `命令面板 PWM ${preset.pwm}`,
            })
            setFanTestStatus(st)
            emit('notify', `开始临时试速 PWM ${preset.pwm}`)
          } catch (err) {
            emit('notify', err instanceof Error ? err.message : '启动临时试速失败')
          }
        },
      })
    }
  }

  items.push({
    id: 'toggle-theme',
    label: resolvedTheme.value === 'dark' ? '切换为亮色主题' : '切换为暗色主题',
    hint: 'THEME',
    keywords: '主题 亮色 暗色 theme light dark',
    run: () => {
      const next = resolvedTheme.value === 'dark' ? 'light' : 'dark'
      setTheme(next)
      emit('notify', next === 'dark' ? '已切换至暗色主题' : '已切换至亮色主题')
    },
  })

  return items
})

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return commands.value
  return commands.value.filter(
    (c) => c.label.toLowerCase().includes(q) || c.keywords.toLowerCase().includes(q),
  )
})

watch(
  () => props.open,
  async (val) => {
    if (val) {
      query.value = ''
      activeIndex.value = 0
      await nextTick()
      inputRef.value?.focus()
    }
  },
)

watch(filtered, () => {
  activeIndex.value = 0
})

function close() {
  emit('update:open', false)
}

function execute(item: PaletteItem | undefined) {
  if (!item) return
  close()
  void item.run()
}

function onInputKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (filtered.value.length > 0) {
      activeIndex.value = (activeIndex.value + 1) % filtered.value.length
    }
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (filtered.value.length > 0) {
      activeIndex.value = (activeIndex.value - 1 + filtered.value.length) % filtered.value.length
    }
  } else if (e.key === 'Enter') {
    e.preventDefault()
    execute(filtered.value[activeIndex.value])
  } else if (e.key === 'Escape') {
    e.preventDefault()
    close()
  }
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    emit('update:open', !props.open)
  } else if (e.key === 'Escape' && props.open) {
    close()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-50 flex items-start justify-center bg-black/50 pt-[12vh] backdrop-blur-[2px]"
      @click.self="close"
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="快捷命令面板"
        class="w-[min(520px,92vw)] overflow-hidden rounded-[var(--qb-radius-lg)] border border-[var(--qb-border-strong)] bg-[var(--qb-bg-surface)]"
        :style="{ boxShadow: 'var(--qb-shadow-pop)' }"
      >
        <input
          ref="inputRef"
          v-model="query"
          type="text"
          autocomplete="off"
          placeholder="输入命令或页面名称（例如：试速、熄灯、日志、硬件）..."
          class="w-full border-b border-[var(--qb-border)] bg-transparent px-4 py-3 text-[13.5px] text-[var(--qb-text-1)] placeholder:text-[var(--qb-text-3)] focus:outline-none"
          @keydown="onInputKeydown"
        />

        <div class="max-h-80 overflow-y-auto p-1.5">
          <template v-if="filtered.length > 0">
            <button
              v-for="(item, idx) in filtered"
              :key="item.id"
              type="button"
              class="flex w-full items-center justify-between rounded-[var(--qb-radius-sm)] px-2.5 py-2 text-left text-[12.5px] transition-colors"
              :class="
                idx === activeIndex
                  ? 'bg-[var(--qb-bg-active)] text-[var(--qb-text-1)] font-medium'
                  : 'text-[var(--qb-text-2)] hover:bg-[var(--qb-bg-hover)] hover:text-[var(--qb-text-1)]'
              "
              @mouseenter="activeIndex = idx"
              @click="execute(item)"
            >
              <span>{{ item.label }}</span>
              <span class="qb-kbd">{{ item.hint }}</span>
            </button>
          </template>
          <div v-else class="py-5 text-center text-xs text-[var(--qb-text-3)]">
            无匹配命令
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
