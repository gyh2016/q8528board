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
// In RPM view, plot from 700..2500 so the <900 floor & below-first-point baseline remain cleanly visible.
const RPM_AXIS_MIN = 700
const RPM_AXIS_MAX = MAX_TARGET_RPM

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
    const clamped = Math.max(RPM_AXIS_MIN, Math.min(RPM_AXIS_MAX, v))
    return PAD.top + PLOT_H - ((clamped - RPM_AXIS_MIN) / (RPM_AXIS_MAX - RPM_AXIS_MIN)) * PLOT_H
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
    const raw = RPM_AXIS_MIN + ratio * (RPM_AXIS_MAX - RPM_AXIS_MIN)
    // Snap to 10 RPM steps when dragging for clean, easy-to-read targets
    const snapped = Math.round(raw / 10) * 10
    return Math.max(MIN_TARGET_RPM, Math.min(MAX_TARGET_RPM, snapped))
  }
  return Math.max(MIN_SAFE_PWM, Math.min(MAX_SAFE_PWM, Math.round(ratio * MAX_SAFE_PWM)))
}

const tempTicks = [20, 30, 40, 50, 60, 70, 80, 90, 100]
const yTicks = computed(() =>
  props.unit === 'rpm' ? [900, 1300, 1700, 2100, 2500] : [0, 40, 128, 192, 255],
)

const clampLow = computed(() => (props.unit === 'rpm' ? props.minRpm : props.minPwm))
const clampHigh = computed(() => (props.unit === 'rpm' ? props.maxRpm : props.maxPwm))
const forbiddenLineValue = computed(() => (props.unit === 'rpm' ? MIN_TARGET_RPM : MIN_SAFE_PWM))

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
        ? RPM_AXIS_MIN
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

function startDrag(idx: number, e: PointerEvent) {
  if (props.disabled) return
  e.stopPropagation()
  dragIndex.value = idx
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
  dragIndex.value = null
}

function onCanvasClick(e: PointerEvent) {
  if (props.disabled || dragIndex.value !== null) return
  const pos = clientToSvg(e)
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
  <div class="relative rounded-lg border border-slate-200 bg-slate-50/70 p-2 dark:border-slate-800 dark:bg-slate-950/60">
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
        class="fill-sky-500/8"
      />

      <!-- Forbidden low-speed zone (<900 RPM or <40 PWM) -->
      <rect
        :x="PAD.left"
        :y="yForValue(forbiddenLineValue)"
        :width="PLOT_W"
        :height="PAD.top + PLOT_H - yForValue(forbiddenLineValue)"
        class="fill-rose-500/12"
      />
      <text
        :x="PAD.left + 8"
        :y="yForValue(forbiddenLineValue) + 17"
        font-size="9.5"
        class="fill-rose-500/90"
      >
        {{ unit === 'rpm' ? '非单调低速区 (< 900 RPM · 转速模式限制下限 900)' : '禁区：PWM < 40（宿主机强制防停转）' }}
      </text>

      <!-- Horizontal grid -->
      <g v-for="v in yTicks" :key="'y-' + v">
        <line
          :x1="PAD.left"
          :y1="yForValue(v)"
          :x2="PAD.left + PLOT_W"
          :y2="yForValue(v)"
          class="stroke-slate-200 dark:stroke-slate-800"
          stroke-width="1"
        />
        <text
          :x="PAD.left - 6"
          :y="yForValue(v) + 3.5"
          text-anchor="end"
          class="fill-slate-400 dark:fill-slate-500"
          font-size="10"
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
          class="stroke-slate-200/80 dark:stroke-slate-800/80"
          stroke-width="1"
        />
        <text
          :x="xForTemp(t)"
          :y="H - 12"
          text-anchor="middle"
          class="fill-slate-400 dark:fill-slate-500"
          font-size="10"
        >
          {{ t }}°C
        </text>
      </g>

      <!-- MIN / MAX reference lines -->
      <line
        :x1="PAD.left"
        :y1="yForValue(clampLow)"
        :x2="PAD.left + PLOT_W"
        :y2="yForValue(clampLow)"
        stroke="#f59e0b"
        stroke-dasharray="5 3"
        stroke-width="1.2"
      />
      <text
        :x="PAD.left + 6"
        :y="yForValue(clampLow) - 5"
        font-size="9.5"
        fill="#f59e0b"
      >
        {{ unit === 'rpm' ? `最低转速 = ${minRpm} RPM (PWM ${minPwm})` : `MIN_PWM = ${minPwm}` }}
      </text>

      <line
        v-if="(unit === 'rpm' && maxRpm < MAX_TARGET_RPM) || (unit === 'pwm' && maxPwm < MAX_SAFE_PWM)"
        :x1="PAD.left"
        :y1="yForValue(clampHigh)"
        :x2="PAD.left + PLOT_W"
        :y2="yForValue(clampHigh)"
        stroke="#f59e0b"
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
          stroke="#a855f7"
          stroke-dasharray="6 3"
          stroke-width="1.6"
        />
        <text
          :x="PAD.left + PLOT_W - 6"
          :y="Math.max(PAD.top + 11, testRefY - 5)"
          text-anchor="end"
          font-size="9.5"
          font-weight="600"
          fill="#a855f7"
        >
          试速目标 {{ testTargetRpm }} RPM (PWM {{ testTargetPwm }})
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
          stroke="#38bdf8"
          stroke-width="2"
          stroke-dasharray="5 4"
        />
        <line
          :x1="xForTemp(displayNodes[0].temp)"
          :y1="PAD.top + PLOT_H"
          :x2="xForTemp(displayNodes[0].temp)"
          :y2="yForValue(displayNodes[0].value)"
          stroke="#38bdf8"
          stroke-width="1.2"
          stroke-dasharray="2 3"
        />

        <!-- Main interpolated segments + plateau -->
        <polyline
          fill="none"
          stroke="#38bdf8"
          stroke-width="2.5"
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
          stroke="#10b981"
          stroke-dasharray="4 3"
          stroke-width="1.4"
        />
        <g v-if="liveDot">
          <circle :cx="liveDot.x" :cy="liveDot.y" r="8" fill="#10b981" fill-opacity="0.22" />
          <circle :cx="liveDot.x" :cy="liveDot.y" r="4.2" fill="#10b981" />
          <rect
            :x="calloutX"
            :y="calloutY"
            width="144"
            height="35"
            rx="5"
            class="fill-white/95 stroke-emerald-500/70 dark:fill-slate-900/95"
            stroke-width="1"
          />
          <text :x="calloutX + 8" :y="calloutY + 14" font-size="10" font-weight="700" fill="#10b981">
            当前 {{ liveDot.temp.toFixed(1) }}°C
          </text>
          <text :x="calloutX + 8" :y="calloutY + 27" font-size="10" class="fill-slate-700 dark:fill-slate-200">
            <template v-if="liveDot.pwm === 0">不提速 (0)</template>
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
        <circle :cx="xForTemp(pt.temp)" :cy="yForValue(pt.value)" r="13" fill="transparent" />
        <circle
          :cx="xForTemp(pt.temp)"
          :cy="yForValue(pt.value)"
          :r="dragIndex === idx ? 6.5 : 5"
          class="fill-white dark:fill-slate-900"
          stroke="#38bdf8"
          stroke-width="2.4"
        />
        <text
          :x="nodeLabelPos(idx).x"
          :y="nodeLabelPos(idx).y"
          :text-anchor="nodeLabelPos(idx).anchor"
          font-size="9.5"
          class="pointer-events-none fill-slate-700 font-medium dark:fill-slate-200"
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
      <div class="rounded-lg border border-slate-300 bg-white/90 px-3.5 py-2 text-xs text-slate-600 shadow-xs dark:border-slate-700 dark:bg-slate-900/90 dark:text-slate-300">
        当前通道未启用（曲线留空）· 点击空白处或右侧「启用通道」添加节点
      </div>
    </div>

    <div class="mt-1 flex flex-wrap items-center justify-between gap-2 px-1 text-[11px] text-slate-500 dark:text-slate-400">
      <span>操作：拖拽圆点调温/{{ unit === 'rpm' ? '转速' : 'PWM' }} · 点击空白处加点 · 双击节点删除</span>
      <span>低于首点返回 0 · 点间线性插值 · 高于末点保持</span>
    </div>
  </div>
</template>
