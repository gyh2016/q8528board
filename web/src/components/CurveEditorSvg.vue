<script setup lang="ts">
import { computed, ref } from 'vue'
import type { CalibrationPoint, CurvePoint, CurvePointRPM, SpeedUnit } from '../api/types'
import {
  DEFAULT_CALIBRATION_POINTS,
  evalCurve,
  MAX_SAFE_PWM,
  MAX_TARGET_RPM,
  MIN_SAFE_PWM,
  MIN_TARGET_RPM,
  pwmToRpm,
  rpmToPwm,
} from '../utils/fanCurve'

const props = withDefaults(
  defineProps<{
    unit: SpeedUnit
    points: CurvePoint[]
    rpmPoints: CurvePointRPM[]
    minPwm: number
    maxPwm: number
    minRpm: number
    maxRpm: number
    currentTemp: number | null
    channelLabel: string
    calibration?: CalibrationPoint[]
    testTargetRpm?: number | null
    testTargetPwm?: number | null
    disabled?: boolean
  }>(),
  {
    calibration: () => DEFAULT_CALIBRATION_POINTS,
    testTargetRpm: null,
    testTargetPwm: null,
    disabled: false,
  },
)

const emit = defineEmits<{
  'update:points': [points: CurvePoint[]]
  'update:rpmPoints': [points: CurvePointRPM[]]
}>()

const W = 560
const H = 286
const PAD = { left: 50, right: 24, top: 26, bottom: 34 }
const PLOT_W = W - PAD.left - PAD.right
const PLOT_H = H - PAD.top - PAD.bottom
const TEMP_MIN = 20
const TEMP_MAX = 105

const calMinRpm = computed(() =>
  props.calibration.length >= 2 ? props.calibration[0].rpm : MIN_TARGET_RPM,
)
const calMaxRpm = computed(() =>
  props.calibration.length >= 2 ? props.calibration[props.calibration.length - 1].rpm : MAX_TARGET_RPM,
)
// In RPM view, extend bottom slightly below calMinRpm so the floor & below-first-point baseline remain cleanly visible.
const rpmAxisMin = computed(() => Math.max(0, calMinRpm.value - 200))
const rpmAxisMax = computed(() => Math.max(rpmAxisMin.value + 400, calMaxRpm.value))

const svgRef = ref<SVGSVGElement | null>(null)
const dragIndex = ref<number | null>(null)

interface DisplayNode {
  temp: number
  value: number // RPM in rpm mode, PWM in pwm mode
  pwm: number
  rpm: number
}

const displayNodes = computed<DisplayNode[]>(() => {
  if (props.unit === 'rpm') {
    return props.rpmPoints.map((p) => ({
      temp: p.temp,
      value: p.rpm,
      rpm: p.rpm,
      pwm: rpmToPwm(p.rpm, props.calibration),
    }))
  }
  return props.points.map((p) => ({
    temp: p.temp,
    value: p.pwm,
    pwm: p.pwm,
    rpm: pwmToRpm(p.pwm, props.calibration),
  }))
})

function xForTemp(t: number): number {
  const clamped = Math.max(TEMP_MIN, Math.min(TEMP_MAX, t))
  return PAD.left + ((clamped - TEMP_MIN) / (TEMP_MAX - TEMP_MIN)) * PLOT_W
}

function yForValue(v: number): number {
  if (props.unit === 'rpm') {
    const low = rpmAxisMin.value
    const high = rpmAxisMax.value
    const clamped = Math.max(low, Math.min(high, v))
    return PAD.top + PLOT_H - ((clamped - low) / (high - low)) * PLOT_H
  }
  const clamped = Math.max(0, Math.min(MAX_SAFE_PWM, v))
  return PAD.top + PLOT_H - (clamped / MAX_SAFE_PWM) * PLOT_H
}

function tempForX(x: number): number {
  const ratio = (x - PAD.left) / PLOT_W
  return Math.round(TEMP_MIN + Math.max(0, Math.min(1, ratio)) * (TEMP_MAX - TEMP_MIN))
}

function valueForY(y: number): number {
  const ratio = Math.max(0, Math.min(1, (PAD.top + PLOT_H - y) / PLOT_H))
  if (props.unit === 'rpm') {
    const raw = rpmAxisMin.value + ratio * (rpmAxisMax.value - rpmAxisMin.value)
    // Snap to 10 RPM steps when dragging for clean, easy-to-read targets
    const snapped = Math.round(raw / 10) * 10
    return Math.max(calMinRpm.value, Math.min(calMaxRpm.value, snapped))
  }
  return Math.max(MIN_SAFE_PWM, Math.min(MAX_SAFE_PWM, Math.round(ratio * MAX_SAFE_PWM)))
}

const tempTicks = [20, 30, 40, 50, 60, 70, 80, 90, 100]
const yTicks = computed(() => {
  if (props.unit !== 'rpm') return [0, 40, 128, 192, 255]
  const low = calMinRpm.value
  const high = calMaxRpm.value
  return [0, 1, 2, 3, 4].map((i) => Math.round((low + ((high - low) * i) / 4) / 10) * 10)
})

const clampLow = computed(() => (props.unit === 'rpm' ? props.minRpm : props.minPwm))
const clampHigh = computed(() => (props.unit === 'rpm' ? props.maxRpm : props.maxPwm))
const forbiddenLineValue = computed(() => (props.unit === 'rpm' ? calMinRpm.value : MIN_SAFE_PWM))

const activeCurvePolyline = computed(() => {
  const nodes = displayNodes.value
  if (nodes.length === 0) return ''
  const coords = nodes.map((p) => `${xForTemp(p.temp).toFixed(1)},${yForValue(p.value).toFixed(1)}`)
  const last = nodes[nodes.length - 1]
  if (last.temp < TEMP_MAX) {
    coords.push(`${xForTemp(TEMP_MAX).toFixed(1)},${yForValue(last.value).toFixed(1)}`)
  }
  return coords.join(' ')
})

const effectivePwmPoints = computed<CurvePoint[]>(() =>
  displayNodes.value.map((n) => ({ temp: n.temp, pwm: n.pwm })),
)

const liveEvalPwm = computed(() => evalCurve(effectivePwmPoints.value, props.currentTemp))
const liveEvalRpm = computed(() =>
  liveEvalPwm.value <= 0 ? 0 : pwmToRpm(liveEvalPwm.value, props.calibration),
)

const liveDot = computed(() => {
  if (props.currentTemp === null || displayNodes.value.length === 0) return null
  const val =
    props.unit === 'rpm'
      ? liveEvalPwm.value <= 0
        ? rpmAxisMin.value
        : liveEvalRpm.value
      : liveEvalPwm.value
  return {
    x: xForTemp(props.currentTemp),
    y: yForValue(val),
    temp: props.currentTemp,
    pwm: liveEvalPwm.value,
    rpm: liveEvalRpm.value,
  }
})

const testRefY = computed(() => {
  if (props.unit === 'rpm' && props.testTargetRpm) {
    return yForValue(props.testTargetRpm)
  }
  if (props.unit === 'pwm' && props.testTargetPwm) {
    return yForValue(props.testTargetPwm)
  }
  return null
})

const calloutX = computed(() => PAD.left + 8)
const calloutY = computed(() => PAD.top + 6)

function nodeLabelPos(idx: number): { x: number; y: number; anchor: 'start' | 'middle' | 'end' } {
  const nodes = displayNodes.value
  const pt = nodes[idx]
  const x = xForTemp(pt.temp)
  const y = yForValue(pt.value)
  const next = nodes[idx + 1]
  const closeToNext = next !== undefined && xForTemp(next.temp) - x < 46

  if (closeToNext && y < PAD.top + PLOT_H - 26) {
    return { x: x - 8, y: y + 15, anchor: 'end' }
  }
  if (x > W - PAD.right - 38) {
    return { x: x - 6, y: y - 9, anchor: 'end' }
  }
  return { x, y: y - 10, anchor: 'middle' }
}

function clientToSvg(e: PointerEvent): { x: number; y: number } | null {
  const svg = svgRef.value
  if (!svg) return null
  const rect = svg.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return null
  return {
    x: ((e.clientX - rect.left) / rect.width) * W,
    y: ((e.clientY - rect.top) / rect.height) * H,
  }
}

let didDragMove = false
let justDragged = false

function startDrag(idx: number, e: PointerEvent) {
  if (props.disabled) return
  e.preventDefault()
  e.stopPropagation()
  dragIndex.value = idx
  didDragMove = false
  const target = e.currentTarget as Element
  target.setPointerCapture?.(e.pointerId)
}

function onPointerMove(e: PointerEvent) {
  if (dragIndex.value === null || props.disabled) return
  const pos = clientToSvg(e)
  if (!pos) return

  const idx = dragIndex.value
  const nodes = displayNodes.value
  if (!nodes[idx]) return

  let nextTemp = tempForX(pos.x)
  const minT = idx > 0 ? nodes[idx - 1].temp + 1 : TEMP_MIN
  const maxT = idx < nodes.length - 1 ? nodes[idx + 1].temp - 1 : TEMP_MAX
  nextTemp = Math.max(minT, Math.min(maxT, nextTemp))
  const nextVal = valueForY(pos.y)
  didDragMove = true

  if (props.unit === 'rpm') {
    const pts = props.rpmPoints.map((p) => ({ ...p }))
    pts[idx] = { temp: nextTemp, rpm: nextVal, pwm: rpmToPwm(nextVal, props.calibration) }
    emit('update:rpmPoints', pts)
  } else {
    const pts = props.points.map((p) => ({ ...p }))
    pts[idx] = { temp: nextTemp, pwm: nextVal }
    emit('update:points', pts)
  }
}

function endDrag() {
  if (dragIndex.value !== null && didDragMove) {
    justDragged = true
    window.setTimeout(() => {
      justDragged = false
    }, 120)
  }
  dragIndex.value = null
  didDragMove = false
}

function onCanvasClick(e: MouseEvent) {
  if (props.disabled || dragIndex.value !== null || justDragged) return
  const pos = clientToSvg(e as unknown as PointerEvent)
  if (!pos) return
  if (
    pos.x < PAD.left ||
    pos.x > PAD.left + PLOT_W ||
    pos.y < PAD.top ||
    pos.y > PAD.top + PLOT_H
  ) {
    return
  }
  const newTemp = tempForX(pos.x)
  const newVal = valueForY(pos.y)
  if (displayNodes.value.some((p) => p.temp === newTemp)) {
    return
  }

  if (props.unit === 'rpm') {
    const next = [
      ...props.rpmPoints.map((p) => ({ ...p })),
      { temp: newTemp, rpm: newVal, pwm: rpmToPwm(newVal, props.calibration) },
    ].sort((a, b) => a.temp - b.temp)
    emit('update:rpmPoints', next)
  } else {
    const next = [...props.points.map((p) => ({ ...p })), { temp: newTemp, pwm: newVal }].sort(
      (a, b) => a.temp - b.temp,
    )
    emit('update:points', next)
  }
}

function removePoint(idx: number) {
  if (props.disabled) return
  if (props.unit === 'rpm') {
    emit(
      'update:rpmPoints',
      props.rpmPoints.filter((_, i) => i !== idx).map((p) => ({ ...p })),
    )
  } else {
    emit(
      'update:points',
      props.points.filter((_, i) => i !== idx).map((p) => ({ ...p })),
    )
  }
}
</script>

<template>
  <div class="relative rounded-[var(--qb-radius-sm)] border border-[var(--qb-border)] bg-[var(--qb-bg-subtle)] p-2">
    <svg
      ref="svgRef"
      :viewBox="`0 0 ${W} ${H}`"
      class="block h-auto w-full select-none touch-none"
      :class="disabled ? 'cursor-default' : 'cursor-crosshair'"
      role="img"
      :aria-label="`${channelLabel} 分段线性温控曲线编辑器`"
      @pointermove="onPointerMove"
      @pointerup="endDrag"
      @pointercancel="endDrag"
      @click="onCanvasClick"
    >
      <!-- Valid clamp band [MIN, MAX] -->
      <rect
        :x="PAD.left"
        :y="yForValue(Math.max(clampLow, clampHigh))"
        :width="PLOT_W"
        :height="Math.max(0, yForValue(Math.min(clampLow, clampHigh)) - yForValue(Math.max(clampLow, clampHigh)))"
        fill="var(--qb-accent)"
        fill-opacity="0.06"
      />

      <!-- Forbidden low-speed zone (<900 RPM or <40 PWM) -->
      <rect
        :x="PAD.left"
        :y="yForValue(forbiddenLineValue)"
        :width="PLOT_W"
        :height="PAD.top + PLOT_H - yForValue(forbiddenLineValue)"
        fill="var(--qb-rose)"
        fill-opacity="0.09"
      />
      <text
        :x="PAD.left + 8"
        :y="yForValue(forbiddenLineValue) + 16"
        font-size="9.5"
        fill="var(--qb-rose)"
      >
        {{ unit === 'rpm' ? '非单调低速区 (< 900 RPM)' : '禁区 PWM < 40 (防停转)' }}
      </text>

      <!-- Horizontal grid -->
      <g v-for="v in yTicks" :key="'y-' + v">
        <line
          :x1="PAD.left"
          :y1="yForValue(v)"
          :x2="PAD.left + PLOT_W"
          :y2="yForValue(v)"
          stroke="var(--qb-border)"
          stroke-width="1"
        />
        <text
          :x="PAD.left - 6"
          :y="yForValue(v) + 3.5"
          text-anchor="end"
          fill="var(--qb-text-3)"
          font-size="9.5"
          class="qb-mono"
        >
          {{ v }}
        </text>
      </g>

      <!-- Vertical temp grid -->
      <g v-for="t in tempTicks" :key="'temp-' + t">
        <line
          :x1="xForTemp(t)"
          :y1="PAD.top"
          :x2="xForTemp(t)"
          :y2="PAD.top + PLOT_H"
          stroke="var(--qb-border)"
          stroke-opacity="0.7"
          stroke-width="1"
        />
        <text
          :x="xForTemp(t)"
          :y="H - 12"
          text-anchor="middle"
          fill="var(--qb-text-3)"
          font-size="9.5"
          class="qb-mono"
        >
          {{ t }}°
        </text>
      </g>

      <!-- MIN / MAX reference lines -->
      <line
        :x1="PAD.left"
        :y1="yForValue(clampLow)"
        :x2="PAD.left + PLOT_W"
        :y2="yForValue(clampLow)"
        stroke="var(--qb-amber)"
        stroke-dasharray="5 3"
        stroke-width="1.2"
      />
      <text
        :x="PAD.left + 6"
        :y="yForValue(clampLow) - 5"
        font-size="9.5"
        fill="var(--qb-amber)"
        class="qb-mono"
      >
        {{ unit === 'rpm' ? `MIN = ${minRpm} RPM` : `MIN_PWM = ${minPwm}` }}
      </text>

      <line
        v-if="(unit === 'rpm' && maxRpm < MAX_TARGET_RPM) || (unit === 'pwm' && maxPwm < MAX_SAFE_PWM)"
        :x1="PAD.left"
        :y1="yForValue(clampHigh)"
        :x2="PAD.left + PLOT_W"
        :y2="yForValue(clampHigh)"
        stroke="var(--qb-amber)"
        stroke-dasharray="5 3"
        stroke-width="1.2"
      />

      <!-- Active temporary acoustic test speed reference line -->
      <g v-if="testRefY !== null">
        <line
          :x1="PAD.left"
          :y1="testRefY"
          :x2="PAD.left + PLOT_W"
          :y2="testRefY"
          stroke="var(--qb-purple)"
          stroke-dasharray="6 3"
          stroke-width="1.5"
        />
        <text
          :x="PAD.left + PLOT_W - 6"
          :y="Math.max(PAD.top + 11, testRefY - 5)"
          text-anchor="end"
          font-size="9.5"
          font-weight="600"
          fill="var(--qb-purple)"
          class="qb-mono"
        >
          试速 {{ testTargetRpm }} RPM (PWM {{ testTargetPwm }})
        </text>
      </g>

      <!-- Piecewise linear curve when enabled -->
      <g v-if="displayNodes.length > 0">
        <!-- Below first point = 0 (no boost) -->
        <line
          :x1="PAD.left"
          :y1="PAD.top + PLOT_H"
          :x2="xForTemp(displayNodes[0].temp)"
          :y2="PAD.top + PLOT_H"
          stroke="var(--qb-accent)"
          stroke-width="1.8"
          stroke-dasharray="4 4"
        />
        <line
          :x1="xForTemp(displayNodes[0].temp)"
          :y1="PAD.top + PLOT_H"
          :x2="xForTemp(displayNodes[0].temp)"
          :y2="yForValue(displayNodes[0].value)"
          stroke="var(--qb-accent)"
          stroke-width="1.2"
          stroke-dasharray="2 3"
        />

        <!-- Main interpolated segments + plateau -->
        <polyline
          fill="none"
          stroke="var(--qb-accent)"
          stroke-width="2.4"
          stroke-linejoin="round"
          :points="activeCurvePolyline"
        />
      </g>

      <!-- Live temperature vertical marker & interpolated dot -->
      <g v-if="currentTemp !== null">
        <line
          :x1="xForTemp(currentTemp)"
          :y1="PAD.top"
          :x2="xForTemp(currentTemp)"
          :y2="PAD.top + PLOT_H"
          stroke="var(--qb-emerald)"
          stroke-dasharray="4 3"
          stroke-width="1.3"
        />
        <g v-if="liveDot">
          <circle :cx="liveDot.x" :cy="liveDot.y" r="8" fill="var(--qb-emerald)" fill-opacity="0.22" />
          <circle :cx="liveDot.x" :cy="liveDot.y" r="4" fill="var(--qb-emerald)" />
          <rect
            :x="calloutX"
            :y="calloutY"
            width="154"
            height="35"
            rx="5"
            fill="var(--qb-bg-surface)"
            stroke="var(--qb-emerald)"
            stroke-opacity="0.65"
            stroke-width="1"
          />
          <text
            :x="calloutX + 8"
            :y="calloutY + 14"
            font-size="10"
            font-weight="600"
            fill="var(--qb-emerald)"
            class="qb-mono"
          >
            当前 {{ liveDot.temp.toFixed(1) }}°C
          </text>
          <text
            :x="calloutX + 8"
            :y="calloutY + 27"
            font-size="10"
            fill="var(--qb-text-2)"
            class="qb-mono"
          >
            <template v-if="liveDot.pwm === 0">低于首点 · 不提速</template>
            <template v-else>{{ liveDot.rpm }} RPM (PWM {{ liveDot.pwm }})</template>
          </text>
        </g>
      </g>

      <!-- Draggable curve nodes -->
      <g
        v-for="(pt, idx) in displayNodes"
        :key="`node-${idx}`"
        :class="disabled ? '' : 'cursor-grab active:cursor-grabbing'"
        @pointerdown="startDrag(idx, $event)"
        @dblclick.stop="removePoint(idx)"
      >
        <circle :cx="xForTemp(pt.temp)" :cy="yForValue(pt.value)" r="15" fill="transparent" />
        <circle
          :cx="xForTemp(pt.temp)"
          :cy="yForValue(pt.value)"
          :r="dragIndex === idx ? 7 : 5.5"
          fill="var(--qb-bg-surface)"
          stroke="var(--qb-accent)"
          stroke-width="2.4"
        />
        <text
          :x="nodeLabelPos(idx).x"
          :y="nodeLabelPos(idx).y"
          :text-anchor="nodeLabelPos(idx).anchor"
          font-size="9.5"
          font-weight="500"
          fill="var(--qb-text-1)"
          class="pointer-events-none qb-mono"
        >
          {{ pt.temp }}°:{{ pt.value }}
        </text>
      </g>
    </svg>

    <!-- Disabled channel overlay hint -->
    <div
      v-if="displayNodes.length === 0"
      class="pointer-events-none absolute inset-0 flex items-center justify-center"
    >
      <div class="rounded-[var(--qb-radius-sm)] border border-[var(--qb-border)] bg-[var(--qb-bg-surface)] px-3 py-1.5 text-xs text-[var(--qb-text-2)]">
        通道已关闭（留空）· 点击空白处或右侧开关启用
      </div>
    </div>

    <div class="mt-1.5 px-1 text-[11px] text-[var(--qb-text-3)]">
      拖拽节点调速 · 点击空白加点 · 双击删除
    </div>
  </div>
</template>
