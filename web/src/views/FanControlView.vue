<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ApiError,
  fetchFanConfig,
  fetchFanLogs,
  saveFanConfig,
  startFanTest,
  stopFanTest,
} from '../api/client'
import type {
  CalibrationInfo,
  CurveChannelKey,
  CurvePoint,
  CurvePointRPM,
  FanConfig,
  FanConfigMeta,
  FanConfigRPMView,
  FanMode,
  HostBackupStatus,
  SpeedUnit,
} from '../api/types'
import AlertBanners from '../components/AlertBanners.vue'
import CurveEditorSvg from '../components/CurveEditorSvg.vue'
import ToggleSwitch from '../components/ToggleSwitch.vue'
import { useSystemInfo } from '../composables/useSystemInfo'
import {
  onFanConfigUpdated,
  onFanLogAppend,
  onFanTestUpdated,
  setFanTestStatus,
  useTelemetry,
} from '../composables/useTelemetry'
import {
  CHANNEL_DEFS,
  cloneFanConfig,
  cloneRpmView,
  DEFAULT_CALIBRATION_POINTS,
  evalAllChannels,
  getChannelTemp,
  MAX_SAFE_PWM,
  MAX_TARGET_RPM,
  MIN_SAFE_PWM,
  MIN_TARGET_RPM,
  pwmToPercent,
  pwmToRpm,
  rpmToPwm,
  syncPwmFromRpmView,
  syncRpmViewFromPwm,
  validateFanConfig,
  validateRpmDraft,
} from '../utils/fanCurve'

const { latest, activeFanTest } = useTelemetry()
const { fanWritable } = useSystemInfo()

const loading = ref(true)
const loadError = ref<string | null>(null)
const saving = ref(false)
const saveError = ref<string | null>(null)
const conflictNotice = ref(false)
const externalUpdateNotice = ref(false)

// Default unit adapts to calibration availability once loaded (TS-466C / custom -> RPM; other models -> PWM).
const unit = ref<SpeedUnit>('pwm')
let unitInitialized = false
const calibration = ref<CalibrationInfo>({
  available: false,
  source: 'none',
  profile_name: '',
  min_rpm: MIN_TARGET_RPM,
  max_rpm: MAX_TARGET_RPM,
  min_pwm: 76,
  max_pwm: 255,
  points: [],
  raw_measured: [],
})

const original = ref<FanConfig | null>(null)
const draft = ref<FanConfig | null>(null)
const originalRpm = ref<FanConfigRPMView | null>(null)
const rpmDraft = ref<FanConfigRPMView | null>(null)
const meta = ref<FanConfigMeta | null>(null)
const hostBackup = ref<HostBackupStatus>({
  status: 'unknown',
  ok: true,
  message: '',
})

const activeChannel = ref<CurveChannelKey>('cpu_pkg')
const stashedCurves = ref<Partial<Record<CurveChannelKey, CurvePoint[]>>>({})
const stashedRpmCurves = ref<Partial<Record<CurveChannelKey, CurvePointRPM[]>>>({})

// Temporary acoustic speed test state
const customTestRpm = ref(1500)
const customTestPwm = ref(140)
const testDurationSec = ref<20 | 30 | 60>(30)
const testBusy = ref(false)
const testError = ref<string | null>(null)
const nowMs = ref(Date.now())
const quickPwmPresets = [80, 110, 140, 180, 220, 255]

const calibrationAvailable = computed(
  () => calibration.value.available && calibration.value.points.length >= 2,
)
const calMinRpm = computed(() =>
  calibrationAvailable.value && calibration.value.min_rpm > 0
    ? calibration.value.min_rpm
    : MIN_TARGET_RPM,
)
const calMaxRpm = computed(() =>
  calibrationAvailable.value && calibration.value.max_rpm > calMinRpm.value
    ? calibration.value.max_rpm
    : MAX_TARGET_RPM,
)
const quickRpmPresets = computed(() => {
  if (calibration.value.source === 'preset_ts466c') {
    return [900, 1200, 1500, 1800, 2100, 2500]
  }
  const min = calMinRpm.value
  const max = calMaxRpm.value
  const steps = 5
  const out: number[] = []
  for (let i = 0; i <= steps; i++) {
    const v = Math.round((min + ((max - min) * i) / steps) / 50) * 50
    if (out.length === 0 || out[out.length - 1] !== v) out.push(v)
  }
  return out
})

interface ReloadTracker {
  status: 'idle' | 'waiting' | 'confirmed' | 'timeout'
  expectedSec: number
  remainingSec: number
  elapsedSec: number
  logCursor: number
  savedMode: FanMode
  prevMode: FanMode
  savedFixedPwm: number
  confirmSource: 'log' | 'telemetry' | null
  confirmDetail: string
  hostBackup: HostBackupStatus | null
  lines: string[]
  expanded: boolean
}

const reload = ref<ReloadTracker>({
  status: 'idle',
  expectedSec: 5,
  remainingSec: 0,
  elapsedSec: 0,
  logCursor: 0,
  savedMode: 'auto',
  prevMode: 'auto',
  savedFixedPwm: 120,
  confirmSource: null,
  confirmDetail: '',
  hostBackup: null,
  lines: [],
  expanded: false,
})

const hostBackupBadge = computed(() => {
  const hb = hostBackup.value
  switch (hb.status) {
    case 'synced':
      return { text: '✓ 宿主机已同步备份', cls: 'qb-tag-ok' }
    case 'skipped_identical':
      return { text: '✓ 宿主机备份已一致', cls: 'qb-tag-ok' }
    case 'warn_dir_missing':
    case 'warn_sync_failed':
      return { text: '▲ 宿主机备份告警', cls: 'qb-tag-warn' }
    default:
      return null
  }
})

const testDrawerOpen = ref(false)
const showCalibration = ref(false)

const CAL_W = 520
const CAL_H = 135
const CAL_PAD = { left: 42, right: 16, top: 14, bottom: 24 }
const CAL_PW = CAL_W - CAL_PAD.left - CAL_PAD.right
const CAL_PH = CAL_H - CAL_PAD.top - CAL_PAD.bottom

const rawCalPoints = computed(() =>
  calibration.value.raw_measured.length ? calibration.value.raw_measured : calPoints.value,
)

const calYBounds = computed(() => {
  const rpms = rawCalPoints.value.map((d) => d.rpm)
  const minVal = rpms.length ? Math.min(...rpms) : 600
  const maxVal = rpms.length ? Math.max(...rpms) : 2600
  const low = Math.max(0, Math.floor((minVal - 150) / 100) * 100)
  const high = Math.ceil((maxVal + 150) / 100) * 100
  return { low, high: Math.max(low + 400, high) }
})

const calYTicks = computed(() => {
  const { low, high } = calYBounds.value
  return [0, 1, 2, 3].map((i) => Math.round((low + ((high - low) * i) / 3) / 50) * 50)
})

const hasNonMonotonicZone = computed(
  () => calibrationAvailable.value && rawCalPoints.value.some((p) => p.pwm < calibration.value.min_pwm),
)

function calX(pwm: number): number {
  return CAL_PAD.left + ((pwm - 30) / 230) * CAL_PW
}

function calY(rpm: number): number {
  const { low, high } = calYBounds.value
  return CAL_PAD.top + CAL_PH - ((rpm - low) / (high - low)) * CAL_PH
}

const rawCalPolyline = computed(() =>
  rawCalPoints.value.map((d) => `${calX(d.pwm).toFixed(1)},${calY(d.rpm).toFixed(1)}`).join(' '),
)

const ctlCalPolyline = computed(() =>
  calPoints.value.map((d) => `${calX(d.pwm).toFixed(1)},${calY(d.rpm).toFixed(1)}`).join(' '),
)

function voteBarPct(key: CurveChannelKey): number {
  const pwm = evalSummary.value?.perChannel[key] ?? 0
  if (pwm <= 0) return 0
  if (calibrationAvailable.value) {
    const rpm = pwmToRpm(pwm, calPoints.value)
    const span = Math.max(100, calMaxRpm.value - calMinRpm.value + 200)
    return Math.max(4, Math.min(100, ((rpm - (calMinRpm.value - 200)) / span) * 100))
  }
  return Math.max(4, Math.min(100, (pwm / 255) * 100))
}

let reloadTimer: number | null = null
let fallbackPollTimer: number | null = null
let clockTimer: number | null = null
let stopLogSub: (() => void) | null = null
let stopConfSub: (() => void) | null = null
let stopTestSub: (() => void) | null = null

const calPoints = computed(() =>
  calibration.value.points.length >= 2 ? calibration.value.points : DEFAULT_CALIBRATION_POINTS,
)

const isReadOnly = computed(() => !fanWritable.value || (meta.value !== null && !meta.value.writable))

const testRemainingSec = computed(() => {
  if (!activeFanTest.value.active) return 0
  if (activeFanTest.value.phase !== 'running' || !activeFanTest.value.expires_at) {
    return activeFanTest.value.duration_sec ?? testDurationSec.value
  }
  return Math.max(0, Math.ceil((activeFanTest.value.expires_at - nowMs.value) / 1000))
})

const testWaitElapsedSec = computed(() => {
  if (!activeFanTest.value.active || !activeFanTest.value.started_at) return 0
  return Math.max(0, Math.round((nowMs.value - activeFanTest.value.started_at) / 100) / 10)
})

const testCountdownPct = computed(() => {
  if (!activeFanTest.value.active || activeFanTest.value.phase !== 'running') return 0
  const total = Math.max(1, activeFanTest.value.duration_sec ?? 30)
  return Math.max(0, Math.min(100, (testRemainingSec.value / total) * 100))
})

const reloadProgressPct = computed(() => {
  if (reload.value.status === 'confirmed') return 100
  if (reload.value.status === 'waiting') {
    const target = Math.max(2, reload.value.expectedSec)
    return Math.min(92, Math.max(12, Math.round((reload.value.elapsedSec / target) * 90)))
  }
  return 0
})

// Effective PWM configuration reflecting the currently active editing unit.
const effectiveDraft = computed<FanConfig | null>(() => {
  if (!draft.value) return null
  if (unit.value === 'rpm' && rpmDraft.value) {
    return syncPwmFromRpmView(draft.value, rpmDraft.value, calPoints.value)
  }
  return draft.value
})

const isDirty = computed(() => {
  if (!original.value || !draft.value) return false
  if (unit.value === 'rpm' && originalRpm.value && rpmDraft.value) {
    const scalarChanged =
      original.value.mode !== draft.value.mode ||
      original.value.interval !== draft.value.interval ||
      original.value.disk_interval !== draft.value.disk_interval ||
      original.value.down_step !== draft.value.down_step ||
      original.value.hysteresis !== draft.value.hysteresis
    if (scalarChanged) return true
    return JSON.stringify(originalRpm.value) !== JSON.stringify(rpmDraft.value)
  }
  return JSON.stringify(original.value) !== JSON.stringify(draft.value)
})

const validationErrors = computed(() => {
  if (!draft.value) return {} as Record<string, string>
  if (unit.value === 'rpm' && calibrationAvailable.value && rpmDraft.value) {
    return validateRpmDraft(draft.value, rpmDraft.value, calMinRpm.value, calMaxRpm.value)
  }
  return validateFanConfig(draft.value)
})

const hasValidationErrors = computed(() => Object.keys(validationErrors.value).length > 0)

const activeChannelMeta = computed(
  () => CHANNEL_DEFS.find((c) => c.key === activeChannel.value) ?? CHANNEL_DEFS[0],
)

const activePoints = computed<CurvePoint[]>(() => {
  if (!effectiveDraft.value) return []
  return effectiveDraft.value.curves[activeChannel.value]
})

const activeRpmPoints = computed<CurvePointRPM[]>(() => {
  if (!rpmDraft.value) return []
  return rpmDraft.value.curves[activeChannel.value]
})

const activeChannelEnabled = computed(() =>
  unit.value === 'rpm' ? activeRpmPoints.value.length > 0 : activePoints.value.length > 0,
)

const activeChannelTemp = computed(() =>
  getChannelTemp(latest.value?.temperatures, activeChannel.value),
)

const activeChannelError = computed(
  () => validationErrors.value[`curves.${activeChannel.value}`] ?? null,
)

const evalSummary = computed(() => {
  if (!effectiveDraft.value) return null
  return evalAllChannels(effectiveDraft.value, latest.value?.temperatures)
})

const dominantLabel = computed(() => {
  const key = evalSummary.value?.dominantChannel
  if (!key) return null
  return CHANNEL_DEFS.find((c) => c.key === key)?.label ?? key
})

function switchUnit(next: SpeedUnit) {
  if (unit.value === next || !draft.value || !rpmDraft.value) return
  if (next === 'rpm' && !calibrationAvailable.value) return
  if (next === 'pwm') {
    draft.value = syncPwmFromRpmView(draft.value, rpmDraft.value, calPoints.value)
    customTestPwm.value = rpmToPwm(customTestRpm.value, calPoints.value)
  } else {
    rpmDraft.value = syncRpmViewFromPwm(draft.value, calPoints.value)
    customTestRpm.value = pwmToRpm(customTestPwm.value, calPoints.value)
  }
  unit.value = next
}

function clearReloadTimers() {
  if (reloadTimer !== null) {
    window.clearInterval(reloadTimer)
    reloadTimer = null
  }
  if (fallbackPollTimer !== null) {
    window.clearTimeout(fallbackPollTimer)
    fallbackPollTimer = null
  }
}

async function loadConfig() {
  loading.value = true
  loadError.value = null
  conflictNotice.value = false
  externalUpdateNotice.value = false
  try {
    const res = await fetchFanConfig()
    const { meta: m, calibration: cal, rpm_view: rv, test: tSt, host_backup: hb, ...cfg } = res
    original.value = cloneFanConfig(cfg)
    draft.value = cloneFanConfig(cfg)
    originalRpm.value = cloneRpmView(rv)
    rpmDraft.value = cloneRpmView(rv)
    meta.value = m
    if (cal) {
      calibration.value = cal
    }
    if (!cal?.available) {
      unit.value = 'pwm'
      showCalibration.value = false
    } else if (!unitInitialized) {
      unit.value = 'rpm'
      customTestRpm.value = Math.min(cal.max_rpm, Math.max(cal.min_rpm, 1500))
    }
    unitInitialized = true
    if (tSt) {
      setFanTestStatus(tSt)
    }
    if (hb) {
      hostBackup.value = hb
    }
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : '加载 fan.conf 失败'
  } finally {
    loading.value = false
  }
}

function resetDraft() {
  if (!original.value || !originalRpm.value) return
  draft.value = cloneFanConfig(original.value)
  rpmDraft.value = cloneRpmView(originalRpm.value)
  saveError.value = null
  conflictNotice.value = false
}

function setMode(mode: FanMode) {
  if (!draft.value || isReadOnly.value) return
  draft.value.mode = mode
}

function updateActivePoints(pts: CurvePoint[]) {
  if (!draft.value || !rpmDraft.value || isReadOnly.value) return
  draft.value.curves[activeChannel.value] = pts
  rpmDraft.value.curves[activeChannel.value] = pts.map((p) => ({
    temp: p.temp,
    rpm: pwmToRpm(p.pwm, calPoints.value),
    pwm: p.pwm,
  }))
}

function updateActiveRpmPoints(pts: CurvePointRPM[]) {
  if (!draft.value || !rpmDraft.value || isReadOnly.value) return
  rpmDraft.value.curves[activeChannel.value] = pts
  draft.value.curves[activeChannel.value] = pts.map((p) => ({
    temp: p.temp,
    pwm: rpmToPwm(p.rpm, calPoints.value),
  }))
}

function toggleActiveChannel() {
  if (!draft.value || !rpmDraft.value || isReadOnly.value) return
  const key = activeChannel.value
  if (unit.value === 'rpm') {
    const current = rpmDraft.value.curves[key]
    if (current.length > 0) {
      stashedRpmCurves.value[key] = current.map((p) => ({ ...p }))
      updateActiveRpmPoints([])
    } else {
      const restored = stashedRpmCurves.value[key]
      updateActiveRpmPoints(
        restored && restored.length > 0
          ? restored.map((p) => ({ ...p }))
          : [
              { temp: 50, rpm: Math.max(MIN_TARGET_RPM, rpmDraft.value.min_rpm) },
              { temp: 75, rpm: 2000 },
            ],
      )
    }
    return
  }

  const current = draft.value.curves[key]
  if (current.length > 0) {
    stashedCurves.value[key] = current.map((p) => ({ ...p }))
    updateActivePoints([])
  } else {
    const restored = stashedCurves.value[key]
    updateActivePoints(
      restored && restored.length > 0
        ? restored.map((p) => ({ ...p }))
        : [
            { temp: 50, pwm: Math.max(MIN_SAFE_PWM, draft.value.min_pwm) },
            { temp: 75, pwm: 200 },
          ],
    )
  }
}

function addPoint() {
  if (!draft.value || !rpmDraft.value || isReadOnly.value) return
  if (unit.value === 'rpm') {
    const pts = rpmDraft.value.curves[activeChannel.value].map((p) => ({ ...p }))
    if (pts.length === 0) {
      pts.push({ temp: 55, rpm: Math.max(MIN_TARGET_RPM, rpmDraft.value.min_rpm) })
    } else {
      const last = pts[pts.length - 1]
      const nextTemp = Math.min(105, last.temp + 5)
      if (nextTemp > last.temp) {
        pts.push({ temp: nextTemp, rpm: Math.min(MAX_TARGET_RPM, last.rpm + 200) })
      } else {
        let bestIdx = -1
        let bestGap = 1
        for (let i = 0; i < pts.length - 1; i++) {
          const gap = pts[i + 1].temp - pts[i].temp
          if (gap > bestGap) {
            bestGap = gap
            bestIdx = i
          }
        }
        if (bestIdx >= 0) {
          const a = pts[bestIdx]
          const b = pts[bestIdx + 1]
          pts.splice(bestIdx + 1, 0, {
            temp: Math.floor((a.temp + b.temp) / 2),
            rpm: Math.round((a.rpm + b.rpm) / 2),
          })
        }
      }
    }
    updateActiveRpmPoints(pts)
    return
  }

  const pts = draft.value.curves[activeChannel.value].map((p) => ({ ...p }))
  if (pts.length === 0) {
    pts.push({ temp: 55, pwm: Math.max(MIN_SAFE_PWM, draft.value.min_pwm) })
  } else {
    const last = pts[pts.length - 1]
    const nextTemp = Math.min(105, last.temp + 5)
    if (nextTemp > last.temp) {
      pts.push({ temp: nextTemp, pwm: Math.min(MAX_SAFE_PWM, last.pwm + 20) })
    } else {
      let bestIdx = -1
      let bestGap = 1
      for (let i = 0; i < pts.length - 1; i++) {
        const gap = pts[i + 1].temp - pts[i].temp
        if (gap > bestGap) {
          bestGap = gap
          bestIdx = i
        }
      }
      if (bestIdx >= 0) {
        const a = pts[bestIdx]
        const b = pts[bestIdx + 1]
        pts.splice(bestIdx + 1, 0, {
          temp: Math.floor((a.temp + b.temp) / 2),
          pwm: Math.round((a.pwm + b.pwm) / 2),
        })
      }
    }
  }
  updateActivePoints(pts)
}

function removePointAt(idx: number) {
  if (!draft.value || !rpmDraft.value || isReadOnly.value) return
  if (unit.value === 'rpm') {
    updateActiveRpmPoints(rpmDraft.value.curves[activeChannel.value].filter((_, i) => i !== idx))
  } else {
    updateActivePoints(draft.value.curves[activeChannel.value].filter((_, i) => i !== idx))
  }
}

async function runSpeedTest(opts: { rpm?: number; pwm?: number; label: string }) {
  if (isReadOnly.value || testBusy.value) return
  testDrawerOpen.value = true
  testBusy.value = true
  testError.value = null
  try {
    const st = await startFanTest({
      rpm: opts.rpm,
      pwm: opts.pwm,
      duration_sec: testDurationSec.value,
      label: opts.label,
    })
    setFanTestStatus(st)
  } catch (err) {
    testError.value = err instanceof Error ? err.message : '启动临时试速失败'
  } finally {
    testBusy.value = false
  }
}

function runCustomTest() {
  if (unit.value === 'rpm') {
    void runSpeedTest({
      rpm: customTestRpm.value,
      label: `自定义 ${customTestRpm.value} RPM`,
    })
  } else {
    void runSpeedTest({
      pwm: customTestPwm.value,
      label: `自定义 PWM ${customTestPwm.value}`,
    })
  }
}

function runPresetRpmTest(rpm: number) {
  customTestRpm.value = rpm
  customTestPwm.value = rpmToPwm(rpm, calPoints.value)
  void runSpeedTest({
    rpm,
    label: `快捷档位 ${rpm} RPM`,
  })
}

function runPresetPwmTest(pwm: number) {
  customTestPwm.value = pwm
  if (calibrationAvailable.value) {
    customTestRpm.value = pwmToRpm(pwm, calPoints.value)
  }
  void runSpeedTest({
    pwm,
    label: `快捷档位 PWM ${pwm}`,
  })
}

async function handleStopTest() {
  if (testBusy.value) return
  testBusy.value = true
  testError.value = null
  try {
    const st = await stopFanTest()
    setFanTestStatus(st)
  } catch (err) {
    testError.value = err instanceof Error ? err.message : '停止试速失败'
  } finally {
    testBusy.value = false
  }
}

async function handleSave(forceOverwrite = false) {
  if (!draft.value || !rpmDraft.value || isReadOnly.value || hasValidationErrors.value) return
  saving.value = true
  saveError.value = null
  conflictNotice.value = false
  clearReloadTimers()

  try {
    const prevMode: FanMode = original.value?.mode ?? 'auto'
    const expectedMtime = forceOverwrite ? undefined : meta.value?.mtime
    const res = await saveFanConfig(draft.value, {
      inputUnit: unit.value,
      rpmView: rpmDraft.value,
      expectedMtime,
    })

    original.value = cloneFanConfig(res.applied_config)
    draft.value = cloneFanConfig(res.applied_config)
    originalRpm.value = cloneRpmView(res.rpm_view)
    rpmDraft.value = cloneRpmView(res.rpm_view)

    if (meta.value) {
      meta.value = {
        ...meta.value,
        mtime: res.mtime,
      }
    }
    externalUpdateNotice.value = false

    const startedAt = Date.now()
    const expectedSec = Math.max(2, res.expected_reload_sec)
    const waitLimit = Math.max(6, expectedSec + 5)
    reload.value = {
      status: 'waiting',
      expectedSec,
      remainingSec: waitLimit,
      elapsedSec: 0,
      logCursor: res.log_cursor,
      savedMode: res.applied_config.mode,
      prevMode,
      savedFixedPwm: res.applied_config.fixed_pwm,
      confirmSource: null,
      confirmDetail: '',
      hostBackup: null,
      lines: [],
      expanded: false,
    }

    reloadTimer = window.setInterval(() => {
      const elapsed = Math.round((Date.now() - startedAt) / 100) / 10
      reload.value.elapsedSec = elapsed
      const left = Math.max(0, Math.ceil(waitLimit - elapsed))
      reload.value.remainingSec = left
      if (left <= 0 && reload.value.status === 'waiting') {
        reload.value.status = 'timeout'
        clearReloadTimers()
      }
    }, 250)

    fallbackPollTimer = window.setTimeout(async () => {
      if (reload.value.status !== 'waiting') return
      try {
        const logRes = await fetchFanLogs(50, res.log_cursor)
        if (logRes.available && logRes.lines.length > 0) {
          reload.value.lines = logRes.lines
          if (logRes.host_backup) {
            reload.value.hostBackup = logRes.host_backup
            hostBackup.value = logRes.host_backup
          }
          reload.value.status = 'confirmed'
          reload.value.confirmSource = 'log'
          reload.value.confirmDetail = '宿主机日志已确认重载'
          reload.value.elapsedSec = Math.round((Date.now() - startedAt) / 100) / 10
          clearReloadTimers()
        }
      } catch {
        // ignore fallback error
      }
    }, Math.min(waitLimit - 1, expectedSec + 1) * 1000)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'CONFLICT_MTIME') {
      conflictNotice.value = true
      saveError.value = err.message
    } else {
      saveError.value = err instanceof Error ? err.message : '保存 fan.conf 失败'
    }
  } finally {
    saving.value = false
  }
}

// Hardware telemetry fallback confirmation when host log isn't mounted or emits lazily.
watch(latest, (snap) => {
  if (!snap || reload.value.status !== 'waiting' || reload.value.elapsedSec < 0.8) return
  const r = reload.value
  if (r.savedMode === 'ec' && snap.fan.pwm_enable === 2) {
    r.status = 'confirmed'
    r.confirmSource = 'telemetry'
    r.confirmDetail = '硬件控制权已切至 EC 原厂 (pwm1_enable=2)'
    clearReloadTimers()
  } else if (
    r.savedMode === 'fixed' &&
    snap.fan.pwm_enable === 1 &&
    snap.fan.pwm !== null &&
    Math.abs(snap.fan.pwm - r.savedFixedPwm) <= 4
  ) {
    r.status = 'confirmed'
    r.confirmSource = 'telemetry'
    r.confirmDetail = `硬件输出已切至 PWM ${snap.fan.pwm} · 实测 ${snap.fan.rpm ?? '--'} RPM`
    clearReloadTimers()
  } else if (r.savedMode === 'auto' && r.prevMode === 'ec' && snap.fan.pwm_enable === 1) {
    r.status = 'confirmed'
    r.confirmSource = 'telemetry'
    r.confirmDetail = '宿主机脚本已重新接管 (pwm1_enable=1)'
    clearReloadTimers()
  }
})

function dismissReloadBanner() {
  clearReloadTimers()
  reload.value.status = 'idle'
}

onMounted(() => {
  void loadConfig()

  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 500)

  stopLogSub = onFanLogAppend((evt) => {
    const hb = evt.host_backup ?? null
    if (hb) {
      hostBackup.value = hb
    }
    if (reload.value.status === 'waiting' && evt.lines.length > 0) {
      reload.value.lines = [...reload.value.lines, ...evt.lines]
      if (hb) {
        reload.value.hostBackup = hb
      }
      reload.value.status = 'confirmed'
      reload.value.confirmSource = 'log'
      reload.value.confirmDetail = '宿主机日志已确认重载'
      clearReloadTimers()
    } else if (reload.value.status === 'confirmed' && reload.value.lines.length < 10) {
      reload.value.lines = [...reload.value.lines, ...evt.lines].slice(0, 10)
      if (hb) {
        reload.value.hostBackup = hb
      }
    }
  })

  stopConfSub = onFanConfigUpdated((evt) => {
    if (meta.value && evt.mtime === meta.value.mtime) return
    if (!isDirty.value) {
      void loadConfig()
    } else {
      externalUpdateNotice.value = true
    }
  })

  stopTestSub = onFanTestUpdated((st) => {
    if (!st.active && st.restored_mtime && meta.value) {
      meta.value = { ...meta.value, mtime: st.restored_mtime }
    }
  })
})

onUnmounted(() => {
  clearReloadTimers()
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
  }
  stopLogSub?.()
  stopConfSub?.()
  stopTestSub?.()
})
</script>

<template>
  <div class="flex flex-col gap-3.5">
    <AlertBanners show-read-only />

    <div
      v-if="loading"
      class="qb-panel p-8 text-center text-xs text-[var(--qb-text-3)]"
    >
      正在加载 <code>fan.conf</code> 配置...
    </div>

    <div v-else-if="loadError" role="alert" class="qb-notice qb-notice-rose">
      <span>▲ {{ loadError }}</span>
      <button type="button" class="qb-btn qb-btn-xs" @click="loadConfig">
        重试加载
      </button>
    </div>

    <template v-else-if="draft && rpmDraft && effectiveDraft">
      <!-- Sticky Minimalist Toolbar -->
      <section
        class="sticky top-12 z-12 flex flex-wrap items-center justify-between gap-2.5 rounded-[var(--qb-radius-md)] border border-[var(--qb-border)] bg-[var(--qb-bg-surface)] px-3.5 py-2.5"
      >
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11.5px] text-[var(--qb-text-3)]">模式</span>
            <div class="qb-seg" role="group" aria-label="运行模式">
              <button
                type="button"
                :disabled="isReadOnly"
                :class="{ 'is-active': draft.mode === 'auto' }"
                @click="setMode('auto')"
              >
                自动曲线<span class="hidden sm:inline"> auto</span>
              </button>
              <button
                type="button"
                :disabled="isReadOnly"
                :class="{ 'is-active': draft.mode === 'fixed' }"
                @click="setMode('fixed')"
              >
                固定转速<span class="hidden sm:inline"> fixed</span>
              </button>
              <button
                type="button"
                :disabled="isReadOnly"
                :class="{ 'is-active': draft.mode === 'ec' }"
                @click="setMode('ec')"
              >
                EC 原厂<span class="hidden sm:inline"> ec</span>
              </button>
            </div>
          </div>

          <div class="flex items-center gap-1.5">
            <span class="text-[11.5px] text-[var(--qb-text-3)]">单位</span>
            <div class="qb-seg" role="group" aria-label="调速单位">
              <button
                type="button"
                :disabled="!calibrationAvailable"
                :title="calibrationAvailable ? '按校准后的转速 (RPM) 编辑' : '当前机型未配置风扇校准表，可通过 Q8528_FAN_CALIBRATION 配置'"
                :class="{ 'is-active': unit === 'rpm' }"
                @click="switchUnit('rpm')"
              >
                RPM
              </button>
              <button
                type="button"
                :class="{ 'is-active': unit === 'pwm' }"
                @click="switchUnit('pwm')"
              >
                PWM
              </button>
            </div>
          </div>

          <button
            type="button"
            class="qb-btn qb-btn-sm"
            :class="testDrawerOpen || activeFanTest.active ? 'qb-btn-purple' : ''"
            @click="testDrawerOpen = !testDrawerOpen"
          >
            {{
              activeFanTest.active
                ? `● 试速中 ${activeFanTest.target_rpm ? `${activeFanTest.target_rpm} RPM` : `PWM ${activeFanTest.target_pwm}`}`
                : '▶ 听噪试速'
            }}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <span
            v-if="hostBackupBadge"
            class="qb-tag"
            :class="hostBackupBadge.cls"
            :title="hostBackup.line || hostBackup.message"
          >
            {{ hostBackupBadge.text }}
          </span>
          <span v-if="isDirty" class="qb-tag qb-tag-warn">● 未保存</span>
          <button
            type="button"
            :disabled="!isDirty || saving"
            class="qb-btn qb-btn-sm"
            @click="resetDraft"
          >
            还原
          </button>
          <button
            type="button"
            :disabled="isReadOnly || !isDirty || hasValidationErrors || saving"
            class="qb-btn qb-btn-sm qb-btn-primary"
            @click="handleSave(false)"
          >
            {{ saving ? '写入中...' : reload.status === 'waiting' ? '热加载中...' : '保存并应用' }}
          </button>
        </div>
      </section>

      <!-- Contextual Collapsible Acoustic Speed Test Drawer -->
      <section
        v-if="testDrawerOpen || activeFanTest.active"
        class="flex flex-col gap-2.5 rounded-[var(--qb-radius-md)] border border-[var(--qb-purple-border)] bg-[var(--qb-bg-surface)] px-4 py-3"
      >
        <!-- Active 3-Phase Telemetry-Aware Test Banner -->
        <div
          v-if="activeFanTest.active"
          class="overflow-hidden rounded-[var(--qb-radius-sm)] border border-[var(--qb-purple-border)] bg-[var(--qb-purple-soft)]"
        >
          <div class="flex flex-wrap items-center justify-between gap-2.5 px-3 py-2.5 text-xs">
            <div class="flex flex-col gap-1">
              <div class="flex flex-wrap items-center gap-2 tabular-nums">
                <span
                  class="qb-dot qb-dot-purple"
                  :class="activeFanTest.phase !== 'running' ? 'animate-pulse' : ''"
                  aria-hidden="true"
                ></span>
                <strong style="color: var(--qb-purple)">
                  <template v-if="activeFanTest.phase === 'waiting_host'">
                    等待宿主机切速（已等 {{ testWaitElapsedSec.toFixed(1) }}s · 预计 ≤ {{ activeFanTest.expected_apply_sec ?? 5 }}s）
                  </template>
                  <template v-else-if="activeFanTest.phase === 'ramping'">
                    宿主机已下发 PWM {{ activeFanTest.target_pwm }}，转速稳定中...
                  </template>
                  <template v-else>
                    {{ activeFanTest.apply_timed_out ? '已进入倒计时' : '已到达目标转速，请试听噪声' }} · 剩余 {{ testRemainingSec }}s 自动恢复
                  </template>
                </strong>
                <span v-if="activeFanTest.label" class="qb-badge-xs">
                  {{ activeFanTest.label }}
                </span>
              </div>
              <div class="qb-mono tabular-nums flex flex-wrap gap-x-3 gap-y-0.5 text-[11.5px] text-[var(--qb-text-2)]">
                <span>
                  目标
                  <template v-if="activeFanTest.target_rpm">
                    {{ activeFanTest.target_rpm }} RPM (PWM {{ activeFanTest.target_pwm }} · {{ pwmToPercent(activeFanTest.target_pwm ?? 0) }}%)
                  </template>
                  <template v-else>
                    PWM {{ activeFanTest.target_pwm }} ({{ pwmToPercent(activeFanTest.target_pwm ?? 0) }}%)
                  </template>
                </span>
                <span>实测 {{ latest?.fan.rpm ?? '--' }} RPM (PWM {{ latest?.fan.pwm ?? '--' }})</span>
              </div>
            </div>

            <button
              type="button"
              :disabled="testBusy"
              class="qb-btn qb-btn-sm qb-btn-purple shrink-0"
              @click="handleStopTest"
            >
              {{ activeFanTest.phase === 'running' ? '■ 立即停止并恢复' : '■ 取消试速' }}
            </button>
          </div>

          <div class="qb-bar-track rounded-none">
            <div
              v-if="activeFanTest.phase === 'running'"
              class="qb-bar-fill"
              style="background: var(--qb-purple)"
              :style="{ width: `${testCountdownPct}%` }"
            ></div>
            <div
              v-else
              class="qb-bar-fill w-1/3 animate-pulse"
              style="background: var(--qb-accent)"
            ></div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-xs font-semibold text-[var(--qb-text-1)]">临时听噪试速</span>
          <div class="flex items-center gap-1.5 text-xs">
            <span class="text-[11px] text-[var(--qb-text-3)]">时长</span>
            <div class="qb-seg" role="group" aria-label="试速时长">
              <button
                v-for="sec in ([20, 30, 60] as const)"
                :key="sec"
                type="button"
                :class="{ 'is-active': testDurationSec === sec }"
                @click="testDurationSec = sec"
              >
                {{ sec }}s
              </button>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2.5">
          <template v-if="unit === 'rpm' && calibrationAvailable">
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ calMinRpm }}</span>
            <input
              v-model.number="customTestRpm"
              type="range"
              :min="calMinRpm"
              :max="calMaxRpm"
              step="10"
              aria-label="试速目标转速"
              :disabled="isReadOnly"
              class="qb-range-purple h-1.5 min-w-[140px] flex-1"
            />
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ calMaxRpm }}</span>
            <input
              v-model.number="customTestRpm"
              type="number"
              :min="calMinRpm"
              :max="calMaxRpm"
              step="10"
              aria-label="试速目标转速数值"
              :disabled="isReadOnly"
              class="qb-num-input w-[72px]"
            />
            <span class="qb-mono tabular-nums text-[11.5px] text-[var(--qb-text-2)]">
              RPM ≈ PWM {{ rpmToPwm(customTestRpm, calPoints) }} ({{ pwmToPercent(rpmToPwm(customTestRpm, calPoints)) }}%)
            </span>
          </template>
          <template v-else>
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ MIN_SAFE_PWM }}</span>
            <input
              v-model.number="customTestPwm"
              type="range"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              step="1"
              aria-label="试速目标 PWM"
              :disabled="isReadOnly"
              class="qb-range-purple h-1.5 min-w-[140px] flex-1"
            />
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ MAX_SAFE_PWM }}</span>
            <input
              v-model.number="customTestPwm"
              type="number"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              aria-label="试速目标 PWM 数值"
              :disabled="isReadOnly"
              class="qb-num-input"
            />
            <span class="qb-mono tabular-nums text-[11.5px] text-[var(--qb-text-2)]">
              PWM ({{ pwmToPercent(customTestPwm) }}%)<template v-if="calibrationAvailable"> ≈ {{ pwmToRpm(customTestPwm, calPoints) }} RPM</template>
            </span>
          </template>

          <button
            type="button"
            :disabled="isReadOnly || testBusy"
            class="qb-btn qb-btn-sm qb-btn-purple"
            @click="runCustomTest"
          >
            {{ testBusy ? '切换中...' : '▶ 启动试速' }}
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
            <span class="text-[var(--qb-text-3)]">快捷档位：</span>
            <template v-if="unit === 'rpm' && calibrationAvailable">
              <button
                v-for="rpm in quickRpmPresets"
                :key="rpm"
                type="button"
                :disabled="isReadOnly || testBusy"
                class="qb-btn qb-btn-xs qb-mono tabular-nums"
                :class="activeFanTest.active && activeFanTest.target_rpm === rpm ? 'qb-btn-purple' : ''"
                @click="runPresetRpmTest(rpm)"
              >
                {{ rpm }}
              </button>
            </template>
            <template v-else>
              <button
                v-for="pwm in quickPwmPresets"
                :key="pwm"
                type="button"
                :disabled="isReadOnly || testBusy"
                class="qb-btn qb-btn-xs qb-mono tabular-nums"
                :class="activeFanTest.active && activeFanTest.target_pwm === pwm ? 'qb-btn-purple' : ''"
                @click="runPresetPwmTest(pwm)"
              >
                PWM {{ pwm }}
              </button>
            </template>
          </div>

          <button
            v-if="calibrationAvailable"
            type="button"
            class="qb-btn qb-btn-xs"
            @click="showCalibration = !showCalibration"
          >
            {{ showCalibration ? '收起校准图' : `查看 ${calibration.profile_name || '实测换算曲线'}` }}
          </button>
        </div>

        <p v-if="testError" role="alert" class="text-xs" style="color: var(--qb-rose)">
          ▲ {{ testError }}
        </p>
      </section>

      <!-- Save Error / Conflict / External Update Notices -->
      <div v-if="saveError" role="alert" class="qb-notice qb-notice-rose">
        <span>▲ {{ saveError }}</span>
        <div v-if="conflictNotice" class="flex items-center gap-2">
          <button type="button" class="qb-btn qb-btn-xs" @click="loadConfig">
            刷新最新配置
          </button>
          <button type="button" class="qb-btn qb-btn-xs qb-btn-rose-solid" @click="handleSave(true)">
            强制覆盖保存
          </button>
        </div>
      </div>

      <div v-if="externalUpdateNotice" role="status" class="qb-notice qb-notice-amber">
        <span>ℹ 检测到宿主机或其他窗口更新了 <code>fan.conf</code>，当前编辑器保留你的未保存草稿。</span>
        <button type="button" class="qb-btn qb-btn-xs" @click="loadConfig">
          载入最新配置
        </button>
      </div>

      <!-- 3-Step Save & Host Hot-Reload Receipt -->
      <section
        v-if="reload.status !== 'idle'"
        class="qb-panel"
        :style="{
          borderColor:
            reload.status === 'confirmed'
              ? 'var(--qb-emerald-border)'
              : reload.status === 'timeout'
                ? 'var(--qb-amber-border)'
                : 'var(--qb-accent-border)',
        }"
      >
        <div class="flex flex-col gap-2 px-3.5 py-2.5 text-xs">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="qb-mono tabular-nums flex flex-wrap items-center gap-x-2 gap-y-1 text-[11.5px]">
              <span style="color: var(--qb-emerald)">✓ 1. 已原地覆写 fan.conf</span>
              <span class="text-[var(--qb-text-3)]">→</span>
              <span
                :style="{
                  color:
                    reload.status === 'confirmed'
                      ? 'var(--qb-emerald)'
                      : reload.status === 'timeout'
                        ? 'var(--qb-amber)'
                        : 'var(--qb-accent)',
                }"
              >
                <template v-if="reload.status === 'waiting'">
                  ◌ 2. 等待宿主机轮询重载（{{ reload.elapsedSec.toFixed(1) }}s / {{ reload.expectedSec }}s）
                </template>
                <template v-else-if="reload.status === 'confirmed'">
                  ✓ 2. 宿主机热加载完成 ({{ reload.elapsedSec.toFixed(1) }}s)
                </template>
                <template v-else>
                  ▲ 2. 等待超时（&gt; {{ reload.expectedSec + 5 }}s）
                </template>
              </span>
              <span class="text-[var(--qb-text-3)]">→</span>
              <span
                :style="{
                  color: reload.status === 'confirmed' ? 'var(--qb-emerald)' : 'var(--qb-text-3)',
                }"
              >
                <template v-if="reload.status === 'confirmed'">
                  ✓ 3. {{ reload.confirmDetail }}
                </template>
                <template v-else-if="reload.status === 'waiting'">
                  ○ 3. 日志 / 硬件遥测核验
                </template>
                <template v-else>
                  请检查宿主机 fan_ctrl.sh 与日志挂载
                </template>
              </span>
            </div>

            <div class="flex shrink-0 items-center gap-1.5">
              <button
                v-if="reload.lines.length > 0"
                type="button"
                class="qb-btn qb-btn-xs"
                @click="reload.expanded = !reload.expanded"
              >
                {{ reload.expanded ? '收起日志' : `查看本次日志 (${reload.lines.length})` }}
              </button>
              <RouterLink to="/logs" class="qb-btn qb-btn-xs">完整日志 →</RouterLink>
              <button
                type="button"
                class="qb-btn qb-btn-xs"
                title="收起提示"
                @click="dismissReloadBanner"
              >
                ×
              </button>
            </div>
          </div>

          <div
            v-if="reload.hostBackup"
            class="text-[11px]"
            :style="{ color: reload.hostBackup.ok ? 'var(--qb-emerald)' : 'var(--qb-amber)' }"
          >
            {{ reload.hostBackup.ok ? '✓' : '▲' }} {{ reload.hostBackup.message }}
          </div>

          <pre
            v-if="reload.expanded && reload.lines.length > 0"
            class="qb-mono overflow-x-auto rounded-[var(--qb-radius-sm)] bg-[var(--qb-terminal-bg)] p-2.5 text-[11px] leading-relaxed text-[#d4d4d8]"
          >{{ reload.lines.join('\n') }}</pre>
        </div>

        <div class="qb-bar-track rounded-none">
          <div
            class="qb-bar-fill"
            :style="{
              width: `${reload.status === 'timeout' ? 100 : reloadProgressPct}%`,
              background:
                reload.status === 'confirmed'
                  ? 'var(--qb-emerald)'
                  : reload.status === 'timeout'
                    ? 'var(--qb-amber)'
                    : 'var(--qb-accent)',
            }"
          ></div>
        </div>
      </section>

      <!-- Fixed Mode Contextual Panel -->
      <section
        v-if="draft.mode === 'fixed'"
        class="qb-panel"
        style="border-color: var(--qb-accent-border)"
      >
        <div class="qb-panel-body flex flex-col gap-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 class="qb-panel-title">固定转速设定（MODE=fixed）</h2>
              <div class="text-[11.5px] text-[var(--qb-text-3)]">
                当前模式下下方 6 路测温曲线不生效，风扇恒定保持目标值
              </div>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="qb-tag qb-tag-accent qb-mono tabular-nums">
                <template v-if="unit === 'rpm' && calibrationAvailable">
                  {{ rpmDraft.fixed_rpm }} RPM · PWM {{ effectiveDraft.fixed_pwm }} ({{ pwmToPercent(effectiveDraft.fixed_pwm) }}%)
                </template>
                <template v-else>
                  PWM {{ draft.fixed_pwm }} ({{ pwmToPercent(draft.fixed_pwm) }}%)<template v-if="calibrationAvailable"> ≈ {{ pwmToRpm(draft.fixed_pwm, calPoints) }} RPM</template>
                </template>
              </span>
              <button
                type="button"
                :disabled="isReadOnly || testBusy"
                class="qb-btn qb-btn-xs qb-btn-purple"
                @click="
                  unit === 'rpm'
                    ? runSpeedTest({ rpm: rpmDraft.fixed_rpm, label: `固定档 ${rpmDraft.fixed_rpm} RPM` })
                    : runSpeedTest({ pwm: draft.fixed_pwm, label: `固定档 PWM ${draft.fixed_pwm}` })
                "
              >
                ▶ 试速
              </button>
            </div>
          </div>

          <div v-if="unit === 'rpm' && calibrationAvailable" class="flex flex-wrap items-center gap-2.5">
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ calMinRpm }} RPM</span>
            <input
              v-model.number="rpmDraft.fixed_rpm"
              type="range"
              :min="calMinRpm"
              :max="calMaxRpm"
              step="10"
              aria-label="固定转速滑块"
              :disabled="isReadOnly"
              class="qb-range h-1.5 min-w-[140px] flex-1"
            />
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ calMaxRpm }} RPM</span>
            <input
              v-model.number="rpmDraft.fixed_rpm"
              type="number"
              :min="calMinRpm"
              :max="calMaxRpm"
              step="10"
              aria-label="固定转速数值"
              :disabled="isReadOnly"
              class="qb-num-input w-[76px]"
            />
          </div>
          <div v-else class="flex flex-wrap items-center gap-2.5">
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ MIN_SAFE_PWM }} PWM</span>
            <input
              v-model.number="draft.fixed_pwm"
              type="range"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              step="1"
              aria-label="固定 PWM 滑块"
              :disabled="isReadOnly"
              class="qb-range h-1.5 min-w-[140px] flex-1"
            />
            <span class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">{{ MAX_SAFE_PWM }} PWM</span>
            <input
              v-model.number="draft.fixed_pwm"
              type="number"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              aria-label="固定 PWM 数值"
              :disabled="isReadOnly"
              class="qb-num-input"
            />
          </div>
          <p v-if="validationErrors.fixed_rpm || validationErrors.fixed_pwm" class="text-xs" style="color: var(--qb-rose)">
            ▲ {{ validationErrors.fixed_rpm || validationErrors.fixed_pwm }}
          </p>
        </div>
      </section>

      <!-- EC Mode Contextual Banner -->
      <div v-if="draft.mode === 'ec'" class="qb-notice qb-notice-amber">
        <span>
          <strong>EC 原厂调速模式（MODE=ec）</strong>：保存后宿主机将写入 <code>pwm1_enable=2</code> 交还给主板 IT8528 EC 原厂逻辑。下方曲线仍可提前离线编辑保存。
        </span>
        <button
          type="button"
          :disabled="isReadOnly"
          class="qb-btn qb-btn-xs"
          @click="setMode('auto')"
        >
          切回自动曲线
        </button>
      </div>

      <!-- Master-Detail 3-Column 6-Channel Curve Studio -->
      <section class="fan-studio">
        <!-- Left Master Rail: 6-Channel MAX() Voting List -->
        <div class="ch-rail">
          <div class="ch-rail-head">
            <span>6 路通道投票</span>
            <span class="qb-mono">MAX()</span>
          </div>

          <button
            v-for="ch in CHANNEL_DEFS"
            :key="ch.key"
            type="button"
            class="ch-row"
            :class="{ 'is-active': activeChannel === ch.key }"
            @click="activeChannel = ch.key"
          >
            <div class="flex items-center justify-between gap-1 text-xs font-semibold text-[var(--qb-text-1)]">
              <span class="flex items-center gap-1.5 truncate">
                <span
                  class="qb-dot"
                  :class="effectiveDraft.curves[ch.key].length > 0 ? 'qb-dot-live' : 'qb-dot-muted'"
                  aria-hidden="true"
                ></span>
                <span class="truncate">{{ ch.label }}</span>
              </span>
              <span
                v-if="validationErrors[`curves.${ch.key}`]"
                class="qb-badge-xs"
                style="color: var(--qb-rose); border-color: var(--qb-rose-border)"
                title="曲线存在校验错误"
              >!</span>
              <span
                v-else-if="evalSummary?.dominantChannel === ch.key && (evalSummary?.perChannel[ch.key] ?? 0) > 0"
                class="qb-badge-xs"
                style="color: var(--qb-emerald); border-color: var(--qb-emerald-border)"
              >
                主导
              </span>
              <span v-else class="qb-mono text-[10.5px] font-normal text-[var(--qb-text-3)]">
                {{ effectiveDraft.curves[ch.key].length > 0 ? `${effectiveDraft.curves[ch.key].length}点` : '关' }}
              </span>
            </div>

            <div class="qb-mono tabular-nums flex items-center justify-between text-[11px] text-[var(--qb-text-2)]">
              <span>
                {{ getChannelTemp(latest?.temperatures, ch.key) !== null ? `${getChannelTemp(latest?.temperatures, ch.key)?.toFixed(1)}°C` : '--' }}
              </span>
              <span>
                <template v-if="effectiveDraft.curves[ch.key].length > 0">
                  <template v-if="(evalSummary?.perChannel[ch.key] ?? 0) > 0">
                    {{
                      unit === 'rpm'
                        ? `${pwmToRpm(evalSummary?.perChannel[ch.key] ?? 0, calPoints)} RPM`
                        : `PWM ${evalSummary?.perChannel[ch.key] ?? 0}`
                    }}
                  </template>
                  <template v-else>不提速</template>
                </template>
                <template v-else>未启用</template>
              </span>
            </div>

            <div class="qb-bar-track h-[3px]">
              <div
                class="qb-bar-fill"
                :style="{
                  width: `${voteBarPct(ch.key)}%`,
                  background:
                    evalSummary?.dominantChannel === ch.key && (evalSummary?.perChannel[ch.key] ?? 0) > 0
                      ? 'var(--qb-emerald)'
                      : 'var(--qb-accent)',
                }"
              ></div>
            </div>
          </button>
        </div>

        <!-- Center SVG Curve Canvas -->
        <div class="flex min-w-0 flex-col gap-2.5 p-3.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="qb-panel-title">{{ activeChannelMeta.label }} 温控曲线</h2>
                <code class="qb-mono text-[11px] text-[var(--qb-text-3)]">{{ activeChannelMeta.confKey }}</code>
                <span v-if="draft.mode !== 'auto'" class="qb-tag qb-tag-warn">
                  MODE={{ draft.mode }} 暂不生效
                </span>
              </div>
              <div class="text-[11.5px] text-[var(--qb-text-3)]">{{ activeChannelMeta.description }}</div>
            </div>

            <div v-if="evalSummary" class="qb-mono tabular-nums text-[11.5px] text-[var(--qb-text-2)]">
              综合预测：
              <strong style="color: var(--qb-emerald)">
                <template v-if="calibrationAvailable">
                  {{ pwmToRpm(evalSummary.targetPWM, calPoints) }} RPM
                </template>
                <template v-else>
                  PWM {{ evalSummary.targetPWM }} ({{ pwmToPercent(evalSummary.targetPWM) }}%)
                </template>
              </strong>
              <span>
                (<template v-if="calibrationAvailable">PWM {{ evalSummary.targetPWM }} · </template>{{ dominantLabel ? `${dominantLabel} 主导` : '安全下限' }})
              </span>
            </div>
          </div>

          <CurveEditorSvg
            :unit="unit"
            :points="activePoints"
            :rpm-points="activeRpmPoints"
            :min-pwm="effectiveDraft.min_pwm"
            :max-pwm="effectiveDraft.max_pwm"
            :min-rpm="rpmDraft.min_rpm"
            :max-rpm="rpmDraft.max_rpm"
            :calibration="calPoints"
            :current-temp="activeChannelTemp"
            :channel-label="activeChannelMeta.label"
            :test-target-rpm="activeFanTest.active ? activeFanTest.target_rpm : null"
            :test-target-pwm="activeFanTest.active ? activeFanTest.target_pwm : null"
            :disabled="isReadOnly"
            @update:points="updateActivePoints"
            @update:rpm-points="updateActiveRpmPoints"
          />
        </div>

        <!-- Right Inspector: Channel Switch + Node Table -->
        <div class="curve-inspector">
          <div class="flex flex-col gap-2.5">
            <div class="flex items-center justify-between border-b border-[var(--qb-border)] pb-2">
              <span class="text-xs font-semibold text-[var(--qb-text-1)]">节点编辑器</span>
              <ToggleSwitch
                :model-value="activeChannelEnabled"
                on-text="已启用"
                off-text="已关闭"
                :disabled="isReadOnly"
                :aria-label="`切换 ${activeChannelMeta.label} 测温通道开关`"
                @update:model-value="toggleActiveChannel"
              />
            </div>

            <div v-if="activeChannelEnabled" class="overflow-x-auto">
              <table class="qb-tbl text-[11.5px]">
                <thead>
                  <tr>
                    <th class="!px-1 !py-1.5">#</th>
                    <th class="!px-1 !py-1.5">温度</th>
                    <th class="!px-1 !py-1.5">{{ unit === 'rpm' ? 'RPM' : 'PWM' }}</th>
                    <th class="!px-1 !py-1.5 text-right">操作</th>
                  </tr>
                </thead>
                <tbody v-if="unit === 'rpm'">
                  <tr v-for="(pt, idx) in activeRpmPoints" :key="idx">
                    <td class="qb-mono !px-1 !py-1.5 text-[var(--qb-text-3)]">{{ idx + 1 }}</td>
                    <td class="!px-1 !py-1.5">
                      <input
                        v-model.number="pt.temp"
                        type="number"
                        min="0"
                        max="150"
                        :aria-label="`第 ${idx + 1} 点温度`"
                        :disabled="isReadOnly"
                        class="qb-num-input !w-[52px]"
                      />
                    </td>
                    <td class="!px-1 !py-1.5">
                      <input
                        v-model.number="pt.rpm"
                        type="number"
                        :min="calMinRpm"
                        :max="calMaxRpm"
                        step="10"
                        :aria-label="`第 ${idx + 1} 点转速`"
                        :disabled="isReadOnly"
                        class="qb-num-input !w-[66px]"
                      />
                    </td>
                    <td class="!px-1 !py-1.5 text-right whitespace-nowrap">
                      <button
                        type="button"
                        :disabled="isReadOnly || testBusy || pt.rpm < calMinRpm || pt.rpm > calMaxRpm"
                        class="qb-btn qb-btn-xs qb-btn-purple mr-1"
                        :title="`试听 ${pt.rpm} RPM`"
                        @click="runSpeedTest({ rpm: pt.rpm, label: `${activeChannelMeta.shortLabel} ${pt.temp}°C 节点` })"
                      >
                        ▶
                      </button>
                      <button
                        type="button"
                        :disabled="isReadOnly"
                        class="qb-btn qb-btn-xs"
                        title="删除节点"
                        @click="removePointAt(idx)"
                      >
                        ×
                      </button>
                    </td>
                  </tr>
                </tbody>
                <tbody v-else>
                  <tr v-for="(pt, idx) in activePoints" :key="idx">
                    <td class="qb-mono !px-1 !py-1.5 text-[var(--qb-text-3)]">{{ idx + 1 }}</td>
                    <td class="!px-1 !py-1.5">
                      <input
                        v-model.number="pt.temp"
                        type="number"
                        min="0"
                        max="150"
                        :aria-label="`第 ${idx + 1} 点温度`"
                        :disabled="isReadOnly"
                        class="qb-num-input !w-[52px]"
                      />
                    </td>
                    <td class="!px-1 !py-1.5">
                      <input
                        v-model.number="pt.pwm"
                        type="number"
                        :min="MIN_SAFE_PWM"
                        :max="MAX_SAFE_PWM"
                        :aria-label="`第 ${idx + 1} 点 PWM`"
                        :disabled="isReadOnly"
                        class="qb-num-input !w-[60px]"
                      />
                    </td>
                    <td class="!px-1 !py-1.5 text-right whitespace-nowrap">
                      <button
                        type="button"
                        :disabled="isReadOnly || testBusy || pt.pwm < MIN_SAFE_PWM || pt.pwm > MAX_SAFE_PWM"
                        class="qb-btn qb-btn-xs qb-btn-purple mr-1"
                        :title="`试听 PWM ${pt.pwm}`"
                        @click="runSpeedTest({ pwm: pt.pwm, label: `${activeChannelMeta.shortLabel} ${pt.temp}°C 节点` })"
                      >
                        ▶
                      </button>
                      <button
                        type="button"
                        :disabled="isReadOnly"
                        class="qb-btn qb-btn-xs"
                        title="删除节点"
                        @click="removePointAt(idx)"
                      >
                        ×
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <div
              v-else
              class="rounded-[var(--qb-radius-sm)] border border-dashed border-[var(--qb-border)] px-3 py-6 text-center text-xs text-[var(--qb-text-3)]"
            >
              该通道已留空<br />宿主机忽略此测温源
            </div>
          </div>

          <div class="flex flex-col gap-2 border-t border-[var(--qb-border)] pt-2.5">
            <p v-if="activeChannelError" role="alert" class="text-xs" style="color: var(--qb-rose)">
              ▲ {{ activeChannelError }}
            </p>
            <div class="flex items-center justify-between gap-2">
              <button
                type="button"
                :disabled="isReadOnly"
                class="qb-btn qb-btn-sm"
                @click="addPoint"
              >
                + 新增节点
              </button>
              <span
                v-if="!activeChannelError && activeChannelEnabled"
                class="text-[11px]"
                style="color: var(--qb-emerald)"
              >
                ✓ 严格升序有效
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- Collapsible Empirical Calibration Plot -->
      <section v-if="showCalibration && calibrationAvailable" class="qb-panel">
        <div class="qb-panel-head">
          <h3 class="qb-panel-title">{{ calibration.profile_name || '实测 PWM ↔ RPM 换算曲线' }}</h3>
          <button type="button" class="qb-btn qb-btn-xs" @click="showCalibration = false">
            收起
          </button>
        </div>
        <div class="qb-panel-body grid grid-cols-1 items-center gap-3.5 md:grid-cols-[1.35fr_1fr]">
          <svg
            :viewBox="`0 0 ${CAL_W} ${CAL_H}`"
            class="block h-auto w-full"
            role="img"
            :aria-label="`${calibration.profile_name || '风扇'} PWM 与转速实测换算曲线`"
          >
            <rect
              v-if="hasNonMonotonicZone"
              :x="CAL_PAD.left"
              :y="CAL_PAD.top"
              :width="Math.max(0, calX(calibration.min_pwm) - CAL_PAD.left)"
              :height="CAL_PH"
              fill="var(--qb-rose)"
              fill-opacity="0.10"
            />
            <text
              v-if="hasNonMonotonicZone"
              :x="CAL_PAD.left + 4"
              :y="CAL_PAD.top + 11"
              font-size="9"
              fill="var(--qb-rose)"
            >
              非单调回弹区
            </text>
            <g v-for="r in calYTicks" :key="'cr-' + r">
              <line
                :x1="CAL_PAD.left"
                :y1="calY(r)"
                :x2="CAL_W - CAL_PAD.right"
                :y2="calY(r)"
                stroke="var(--qb-border)"
              />
              <text
                :x="CAL_PAD.left - 5"
                :y="calY(r) + 3"
                text-anchor="end"
                fill="var(--qb-text-3)"
                font-size="9"
                class="qb-mono"
              >
                {{ r }}
              </text>
            </g>
            <text
              v-for="p in [40, 76, 130, 200, 255]"
              :key="'cp-' + p"
              :x="calX(p)"
              :y="CAL_H - 6"
              text-anchor="middle"
              fill="var(--qb-text-3)"
              font-size="9"
              class="qb-mono"
            >
              {{ p }}
            </text>
            <polyline
              fill="none"
              stroke="var(--qb-text-3)"
              stroke-dasharray="3 3"
              stroke-width="1.3"
              :points="rawCalPolyline"
            />
            <polyline
              fill="none"
              stroke="var(--qb-accent)"
              stroke-width="2.2"
              :points="ctlCalPolyline"
            />
            <circle
              v-for="pt in rawCalPoints"
              :key="'cd-' + pt.pwm"
              :cx="calX(pt.pwm)"
              :cy="calY(pt.rpm)"
              r="3.2"
              :fill="pt.pwm < calibration.min_pwm ? 'var(--qb-rose)' : 'var(--qb-accent)'"
            />
          </svg>

          <div class="qb-mono tabular-nums flex flex-wrap gap-1.5">
            <span
              v-for="pt in rawCalPoints"
              :key="'cb-' + pt.pwm"
              class="qb-badge-xs"
              :style="pt.pwm < calibration.min_pwm ? { color: 'var(--qb-rose)', borderColor: 'var(--qb-rose-border)' } : {}"
            >
              PWM {{ pt.pwm }} → {{ pt.rpm }}
            </span>
          </div>
        </div>
      </section>

      <!-- Bottom 3-Column Hairline Parameter Ribbon -->
      <section class="qb-ribbon param-ribbon">
        <!-- 1. Safety Bounds -->
        <div class="qb-ribbon-cell">
          <h3 class="qb-panel-title">安全边界</h3>
          <div v-if="unit === 'rpm' && calibrationAvailable" class="flex flex-col gap-2.5 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">最低转速 (RPM)</div>
                <div class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">
                  换算 MIN_PWM={{ rpmToPwm(rpmDraft.min_rpm, calPoints) }}
                </div>
              </div>
              <input
                v-model.number="rpmDraft.min_rpm"
                type="number"
                :min="calMinRpm"
                :max="calMaxRpm"
                step="10"
                :disabled="isReadOnly"
                class="qb-num-input w-[76px]"
              />
            </label>
            <p v-if="validationErrors.min_rpm" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.min_rpm }}
            </p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">最高转速 (RPM)</div>
                <div class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">
                  换算 MAX_PWM={{ rpmToPwm(rpmDraft.max_rpm, calPoints) }}
                </div>
              </div>
              <input
                v-model.number="rpmDraft.max_rpm"
                type="number"
                :min="calMinRpm"
                :max="calMaxRpm"
                step="10"
                :disabled="isReadOnly"
                class="qb-num-input w-[76px]"
              />
            </label>
            <p v-if="validationErrors.max_rpm" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.max_rpm }}
            </p>
          </div>

          <div v-else class="flex flex-col gap-2.5 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">MIN_PWM</div>
                <div class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">
                  {{ pwmToPercent(draft.min_pwm) }}%<template v-if="calibrationAvailable"> · 约 {{ pwmToRpm(draft.min_pwm, calPoints) }} RPM</template>
                </div>
              </div>
              <input
                v-model.number="draft.min_pwm"
                type="number"
                min="40"
                max="255"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.min_pwm" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.min_pwm }}
            </p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">MAX_PWM</div>
                <div class="qb-mono tabular-nums text-[11px] text-[var(--qb-text-3)]">
                  {{ pwmToPercent(draft.max_pwm) }}%<template v-if="calibrationAvailable"> · 约 {{ pwmToRpm(draft.max_pwm, calPoints) }} RPM</template>
                </div>
              </div>
              <input
                v-model.number="draft.max_pwm"
                type="number"
                min="40"
                max="255"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.max_pwm" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.max_pwm }}
            </p>
          </div>
        </div>

        <!-- 2. Smoothing & Hysteresis -->
        <div class="qb-ribbon-cell">
          <h3 class="qb-panel-title">平滑与滞回</h3>
          <div class="flex flex-col gap-2.5 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">DOWN_STEP</div>
                <div class="text-[11px] text-[var(--qb-text-3)]">每周期最大降速步长 (PWM)</div>
              </div>
              <input
                v-model.number="draft.down_step"
                type="number"
                min="1"
                max="255"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.down_step" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.down_step }}
            </p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">HYSTERESIS</div>
                <div class="text-[11px] text-[var(--qb-text-3)]">降速滞回死区 (°C)</div>
              </div>
              <input
                v-model.number="draft.hysteresis"
                type="number"
                min="0"
                max="50"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.hysteresis" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.hysteresis }}
            </p>
          </div>
        </div>

        <!-- 3. Host Polling Intervals -->
        <div class="qb-ribbon-cell">
          <h3 class="qb-panel-title">宿主机轮询周期</h3>
          <div class="flex flex-col gap-2.5 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">INTERVAL</div>
                <div class="text-[11px] text-[var(--qb-text-3)]">温控与热加载周期 (s)</div>
              </div>
              <input
                v-model.number="draft.interval"
                type="number"
                min="1"
                max="60"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.interval" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.interval }}
            </p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-[var(--qb-text-1)]">DISK_INTERVAL</div>
                <div class="text-[11px] text-[var(--qb-text-3)]">硬盘测温间隔 (s)</div>
              </div>
              <input
                v-model.number="draft.disk_interval"
                type="number"
                min="10"
                max="600"
                :disabled="isReadOnly"
                class="qb-num-input"
              />
            </label>
            <p v-if="validationErrors.disk_interval" class="text-[11px]" style="color: var(--qb-rose)">
              {{ validationErrors.disk_interval }}
            </p>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.fan-studio {
  display: grid;
  grid-template-columns: 224px minmax(0, 1fr) 290px;
  background: var(--qb-bg-surface);
  border: 1px solid var(--qb-border);
  border-radius: var(--qb-radius-md);
  overflow: hidden;
}

.ch-rail {
  border-right: 1px solid var(--qb-border);
  display: flex;
  flex-direction: column;
}

.ch-rail-head {
  padding: 10px 12px;
  border-bottom: 1px solid var(--qb-border);
  font-size: 11px;
  font-weight: 600;
  color: var(--qb-text-3);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  display: flex;
  justify-content: space-between;
}

.ch-row {
  width: 100%;
  text-align: left;
  padding: 10px 12px;
  border-bottom: 1px solid var(--qb-border);
  display: flex;
  flex-direction: column;
  gap: 5px;
  transition: background-color 120ms ease;
}

.ch-row:last-child {
  border-bottom: none;
}

.ch-row:hover {
  background: var(--qb-bg-subtle);
}

.ch-row.is-active {
  background: var(--qb-bg-active);
  box-shadow: inset 2px 0 0 var(--qb-accent);
}

.curve-inspector {
  border-left: 1px solid var(--qb-border);
  padding: 12px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 10px;
}

.param-ribbon {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

@media (max-width: 1080px) {
  .fan-studio {
    grid-template-columns: 1fr;
  }

  .ch-rail {
    border-right: none;
    border-bottom: 1px solid var(--qb-border);
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .ch-rail-head {
    grid-column: 1 / -1;
  }

  .ch-row {
    border-right: 1px solid var(--qb-border);
  }

  .curve-inspector {
    border-left: none;
    border-top: 1px solid var(--qb-border);
  }

  .param-ribbon {
    grid-template-columns: 1fr;
  }

  .param-ribbon :deep(.qb-ribbon-cell) {
    border-right: none;
    border-bottom: 1px solid var(--qb-border);
  }

  .param-ribbon :deep(.qb-ribbon-cell:last-child) {
    border-bottom: none;
  }
}

@media (max-width: 640px) {
  .ch-rail {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
