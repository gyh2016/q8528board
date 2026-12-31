<script setup lang="ts">
import { computed } from 'vue'
import type { LEDKind } from '../api/types'

const props = withDefaults(
  defineProps<{
    kind: LEDKind
    mode: string
    synced: boolean
    panelBrightness: number
    panelSynced: boolean
    delayOnMs?: number
    delayOffMs?: number
  }>(),
  {
    delayOnMs: 0,
    delayOffMs: 0,
  },
)

// When panel_brightness has not been written since boot (driver reads 0),
// preview at 80% unless user explicitly synced brightness to 0.
const effectiveBrightness = computed(() => {
  if (!props.panelSynced && props.panelBrightness === 0) {
    return 80
  }
  return Math.max(0, Math.min(100, props.panelBrightness))
})

const isPanelBlackout = computed(() => props.panelSynced && props.panelBrightness === 0)

const isHddHardwareDefault = computed(
  () => props.kind === 'hdd' && props.mode === 'off' && !isPanelBlackout.value,
)

const isTimerBlink = computed(
  () =>
    props.mode === 'green_blink' ||
    props.mode === 'red_blink' ||
    props.mode === 'blue_blink' ||
    props.mode === 'locate',
)

const visualKind = computed<
  'off' | 'unsynced' | 'green' | 'red' | 'blue' | 'bicolor' | 'hdd_default'
>(() => {
  if (isPanelBlackout.value) return 'off'
  if (isHddHardwareDefault.value) return 'hdd_default'
  if (!props.synced) return 'unsynced'

  switch (props.mode) {
    case 'green':
    case 'green_blink':
      return 'green'
    case 'red':
    case 'red_blink':
    case 'locate':
      return 'red'
    case 'blue':
    case 'blue_blink':
      return 'blue'
    case 'bicolor_blink':
      return 'bicolor'
    default:
      return 'off'
  }
})

const animationClass = computed(() => {
  if (isPanelBlackout.value) return ''
  if (visualKind.value === 'hdd_default') return 'qb-led-hdd-activity'
  if (!props.synced) return ''
  if (props.mode === 'bicolor_blink') return 'qb-led-bicolor'
  if (isTimerBlink.value) return 'qb-led-blink'
  return ''
})

const blinkPeriodMs = computed(() => {
  const on = props.delayOnMs > 0 ? props.delayOnMs : props.kind === 'status' ? 628 : props.kind === 'usb' ? 376 : 110
  const off = props.delayOffMs > 0 ? props.delayOffMs : on
  return Math.max(100, on + off)
})

const lampStyle = computed((): Record<string, string> => {
  const frac = effectiveBrightness.value / 100
  // Reflect brightness directly in color depth & subtle halo (works cleanly on both light and dark cards).
  const colorAlpha = frac <= 0 ? 0 : 0.18 + frac * 0.82
  const style: Record<string, string> = {}

  if (isTimerBlink.value && props.synced && !isPanelBlackout.value) {
    style.animationDuration = `${blinkPeriodMs.value}ms`
  }

  if (visualKind.value === 'bicolor') {
    style['--led-glow'] = (frac * 0.65).toFixed(2)
    style.opacity = colorAlpha.toFixed(2)
    return style
  }

  let rgb = ''
  switch (visualKind.value) {
    case 'green':
    case 'hdd_default':
      rgb = '16, 185, 129' // emerald-500
      break
    case 'red':
      rgb = '244, 63, 94' // rose-500
      break
    case 'blue':
      rgb = '14, 165, 233' // sky-500
      break
    case 'unsynced':
      style.backgroundColor = 'transparent'
      style.border = '1.5px dashed rgba(148, 163, 184, 0.7)'
      return style
    default:
      style.backgroundColor = 'rgba(148, 163, 184, 0.25)'
      style.border = '1px solid rgba(148, 163, 184, 0.4)'
      return style
  }

  const glow = frac
  style.backgroundColor = `rgba(${rgb}, ${colorAlpha.toFixed(2)})`
  style.boxShadow =
    glow > 0.05
      ? `0 0 ${(8 * glow).toFixed(1)}px ${(1.2 * glow).toFixed(1)}px rgba(${rgb}, ${(0.6 * glow).toFixed(2)})`
      : 'none'
  return style
})

const tooltipText = computed(() => {
  if (isPanelBlackout.value) return '面板熄灯 (0%)'
  if (isHddHardwareDefault.value) return '硬件默认（背板随读写绿闪 · 仅为示意动画）'
  if (!props.synced) return '开机未同步'
  const map: Record<string, string> = {
    off: '熄灭',
    green: '绿常亮',
    green_blink: `绿闪 (${props.delayOnMs}ms)`,
    red: '红常亮',
    red_blink: `红闪 (${props.delayOnMs}ms)`,
    bicolor_blink: '红绿交替闪',
    blue: '蓝常亮',
    blue_blink: `蓝闪 (${props.delayOnMs}ms)`,
    locate: `红闪定位 (${props.delayOnMs}ms)`,
  }
  return map[props.mode] ?? props.mode
})
</script>

<template>
  <span
    class="inline-block h-2.5 w-2.5 shrink-0 rounded-full transition-[background-color,box-shadow] duration-150"
    :class="animationClass"
    :style="lampStyle"
    :title="tooltipText"
    :aria-label="tooltipText"
  ></span>
</template>
