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

// Default to RPM editing (900..2500); backend converts RPM -> PWM on save & acoustic test.
const unit = ref<SpeedUnit>('rpm')
const calibration = ref<CalibrationInfo>({
  min_rpm: MIN_TARGET_RPM,
  max_rpm: MAX_TARGET_RPM,
  min_pwm: 76,
  max_pwm: 255,
  points: DEFAULT_CALIBRATION_POINTS,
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
  message: '由宿主机热加载后自动同步至 /volume1/Backup/qnap8528/fan.conf',
})

const activeChannel = ref<CurveChannelKey>('cpu_pkg')
const stashedCurves = ref<Partial<Record<CurveChannelKey, CurvePoint[]>>>({})
const stashedRpmCurves = ref<Partial<Record<CurveChannelKey, CurvePointRPM[]>>>({})

// Temporary acoustic speed test state
const customTestRpm = ref(1500)
const customTestPwm = ref(134)
const testDurationSec = ref<20 | 30 | 60>(30)
const testBusy = ref(false)
const testError = ref<string | null>(null)
const nowMs = ref(Date.now())
const quickRpmPresets = [900, 1200, 1500, 1800, 2100, 2500]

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

function parseHostBackupLog(lines: string[]): HostBackupStatus | null {
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i]
    if (line.includes('Synced fan.conf to')) {
      return {
        status: 'synced',
        ok: true,
        message: '宿主机已自动同步备份至 /volume1/Backup/qnap8528/fan.conf',
        line,
      }
    }
    if (line.includes('Backup fan.conf already identical, skipped copy')) {
      return {
        status: 'skipped_identical',
        ok: true,
        message: '宿主机备份内容已一致，跳过重复复制',
        line,
      }
    }
    if (line.includes('missing, skipped sync')) {
      return {
        status: 'warn_dir_missing',
        ok: false,
        message: '宿主机告警：备份目录 /volume1/Backup/qnap8528 不存在，已跳过同步',
        line,
      }
    }
    if (line.includes('Failed to sync fan.conf')) {
      return {
        status: 'warn_sync_failed',
        ok: false,
        message: '宿主机告警：同步备份至 /volume1/Backup/qnap8528/fan.conf 失败',
        line,
      }
    }
  }
  return null
}

const hostBackupBadge = computed(() => {
  const hb = hostBackup.value
  switch (hb.status) {
    case 'synced':
      return {
        text: '✓ 宿主机已同步备份',
        cls: 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
      }
    case 'skipped_identical':
      return {
        text: '✓ 宿主机备份已一致',
        cls: 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
      }
    case 'warn_dir_missing':
    case 'warn_sync_failed':
      return {
        text: '▲ 宿主机备份告警',
        cls: 'border-amber-500/45 bg-amber-500/10 text-amber-700 dark:text-amber-300',
      }
    default:
      return {
        text: '宿主机热加载后自动备份',
        cls: 'border-slate-300 bg-slate-100 text-slate-600 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300',
      }
  }
})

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
  if (unit.value === 'rpm' && rpmDraft.value) {
    return validateRpmDraft(draft.value, rpmDraft.value)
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
    if (cal?.points?.length) {
      calibration.value = cal
    }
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
          const hb = parseHostBackupLog(logRes.lines)
          if (hb) {
            reload.value.hostBackup = hb
            hostBackup.value = hb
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
    const hb = parseHostBackupLog(evt.lines)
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
  <div class="flex flex-col gap-4">
    <AlertBanners show-read-only />

    <div
      v-if="loading"
      class="rounded-xl border border-slate-200 bg-white p-8 text-center text-sm text-slate-500 dark:border-slate-800 dark:bg-slate-900/75"
    >
      正在加载 <code>fan.conf</code> 配置...
    </div>

    <div
      v-else-if="loadError"
      class="rounded-xl border border-rose-500/40 bg-rose-500/10 p-4 text-sm text-rose-700 dark:text-rose-300"
    >
      <p class="font-medium">{{ loadError }}</p>
      <button
        type="button"
        class="mt-2 rounded-lg border border-rose-500/40 px-3 py-1 text-xs font-medium hover:bg-rose-500/15"
        @click="loadConfig"
      >
        重试加载
      </button>
    </div>

    <template v-else-if="draft && rpmDraft && effectiveDraft">
      <!-- Sticky Mode, Unit & Save Action Bar -->
      <section class="sticky top-0 z-10 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white/95 p-3.5 shadow-xs backdrop-blur-xs dark:border-slate-800 dark:bg-slate-900/95">
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-xs font-semibold text-slate-500 dark:text-slate-400">运行模式</span>
            <div class="inline-flex overflow-hidden rounded-lg border border-slate-200 text-xs dark:border-slate-700">
              <button
                type="button"
                :disabled="isReadOnly"
                class="px-2.5 py-1.5 font-medium transition disabled:cursor-not-allowed"
                :class="draft.mode === 'auto' ? 'bg-sky-500/15 text-sky-600 dark:text-sky-400' : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="setMode('auto')"
              >
                自动曲线 (auto)
              </button>
              <button
                type="button"
                :disabled="isReadOnly"
                class="border-l border-slate-200 px-2.5 py-1.5 font-medium transition disabled:cursor-not-allowed dark:border-slate-700"
                :class="draft.mode === 'fixed' ? 'bg-sky-500/15 text-sky-600 dark:text-sky-400' : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="setMode('fixed')"
              >
                固定转速 (fixed)
              </button>
              <button
                type="button"
                :disabled="isReadOnly"
                class="border-l border-slate-200 px-2.5 py-1.5 font-medium transition disabled:cursor-not-allowed dark:border-slate-700"
                :class="draft.mode === 'ec' ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300' : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="setMode('ec')"
              >
                EC 原厂 (ec)
              </button>
            </div>
          </div>

          <div class="flex items-center gap-1.5">
            <span class="text-xs text-slate-500 dark:text-slate-400">调速单位</span>
            <div class="inline-flex overflow-hidden rounded-lg border border-slate-200 text-xs dark:border-slate-700">
              <button
                type="button"
                class="px-2.5 py-1 font-medium transition"
                :class="unit === 'rpm' ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="switchUnit('rpm')"
              >
                转速 RPM
              </button>
              <button
                type="button"
                class="border-l border-slate-200 px-2.5 py-1 font-medium transition dark:border-slate-700"
                :class="unit === 'pwm' ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="switchUnit('pwm')"
              >
                占空比 PWM
              </button>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <span
            class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-[11px] font-medium"
            :class="hostBackupBadge.cls"
            :title="hostBackup.line || hostBackup.message"
          >
            {{ hostBackupBadge.text }}
          </span>
          <span
            v-if="isDirty"
            class="inline-flex items-center rounded-full border border-amber-500/40 bg-amber-500/10 px-2.5 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300"
          >
            ● 有未保存更改
          </span>
          <button
            type="button"
            :disabled="!isDirty || saving"
            class="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            @click="resetDraft"
          >
            还原
          </button>
          <button
            type="button"
            :disabled="isReadOnly || !isDirty || hasValidationErrors || saving"
            class="rounded-lg bg-sky-600 px-3.5 py-1.5 text-xs font-semibold text-white transition hover:bg-sky-500 disabled:cursor-not-allowed disabled:opacity-45"
            @click="handleSave(false)"
          >
            {{ saving ? '写入中...' : reload.status === 'waiting' ? '热加载中...' : '保存并应用' }}
          </button>
        </div>
      </section>

      <!-- Temporary Acoustic Speed Test Panel -->
      <section class="rounded-xl border border-purple-500/35 bg-white p-3.5 shadow-xs dark:border-purple-500/30 dark:bg-slate-900/75">
        <!-- Active test status banner (3 telemetry-aware phases: waiting_host -> ramping -> running) -->
        <div
          v-if="activeFanTest.active"
          class="mb-3 overflow-hidden rounded-lg border text-xs"
          :class="
            activeFanTest.phase === 'running'
              ? 'border-purple-500/50 bg-purple-500/12 text-purple-900 dark:text-purple-200'
              : 'border-sky-500/50 bg-sky-500/10 text-sky-900 dark:text-sky-200'
          "
        >
          <div class="flex flex-wrap items-center justify-between gap-2.5 px-3.5 py-2.5">
            <div class="flex flex-col gap-1">
              <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 tabular-nums">
                <template v-if="activeFanTest.phase === 'waiting_host'">
                  <span class="inline-flex items-center gap-1.5 font-semibold text-sky-700 dark:text-sky-300">
                    <span class="inline-block h-2 w-2 animate-ping rounded-full bg-sky-500"></span>
                    等待宿主机切速中（已等待 {{ testWaitElapsedSec.toFixed(1) }}s · 预计 ≤ {{ activeFanTest.expected_apply_sec ?? 5 }}s）
                  </span>
                </template>
                <template v-else-if="activeFanTest.phase === 'ramping'">
                  <span class="inline-flex items-center gap-1.5 font-semibold text-cyan-700 dark:text-cyan-300">
                    <span class="inline-block h-2 w-2 animate-pulse rounded-full bg-cyan-500"></span>
                    宿主机已下发 PWM {{ activeFanTest.target_pwm }}，风扇调速稳定中...
                  </span>
                </template>
                <template v-else>
                  <span class="inline-flex items-center gap-1.5 font-semibold text-purple-700 dark:text-purple-300">
                    <span class="inline-block h-2 w-2 rounded-full bg-purple-500"></span>
                    {{ activeFanTest.apply_timed_out ? '已进入倒计时（暂未检测到转速明显变化）' : '已到达目标转速，请试听噪声' }}
                  </span>
                </template>

                <span v-if="activeFanTest.label" class="rounded bg-slate-900/10 px-1.5 py-0.5 text-[11px] dark:bg-white/10">
                  {{ activeFanTest.label }}
                </span>
              </div>

              <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11.5px] tabular-nums">
                <span>
                  目标 <strong>{{ activeFanTest.target_rpm }} RPM</strong>
                  <span class="opacity-80">（PWM {{ activeFanTest.target_pwm }} · {{ pwmToPercent(activeFanTest.target_pwm ?? 0) }}%）</span>
                </span>
                <span>
                  当前实测 <strong>{{ latest?.fan.rpm ?? '--' }} RPM</strong>
                  <span class="opacity-80">（PWM {{ latest?.fan.pwm ?? '--' }}）</span>
                </span>
                <span v-if="activeFanTest.phase === 'running'" class="font-semibold text-amber-700 dark:text-amber-300">
                  剩余 {{ testRemainingSec }}s 自动恢复原配置
                </span>
                <span v-else class="opacity-80">
                  到达目标转速后开始 {{ activeFanTest.duration_sec ?? testDurationSec }}s 完整听噪倒计时
                </span>
              </div>
            </div>

            <button
              type="button"
              :disabled="testBusy"
              class="shrink-0 cursor-pointer rounded-lg px-3 py-1.5 text-xs font-semibold text-white transition disabled:opacity-50"
              :class="activeFanTest.phase === 'running' ? 'bg-purple-600 hover:bg-purple-500' : 'bg-sky-600 hover:bg-sky-500'"
              @click="handleStopTest"
            >
              {{ activeFanTest.phase === 'running' ? '■ 立即停止并恢复' : '■ 取消试速' }}
            </button>
          </div>

          <!-- Progress bar: pulsing bar while waiting/ramping, smooth countdown bar once running -->
          <div class="h-1 w-full bg-slate-900/10 dark:bg-white/10">
            <div
              v-if="activeFanTest.phase === 'running'"
              class="h-full bg-purple-500 transition-all duration-500"
              :style="{ width: `${testCountdownPct}%` }"
            ></div>
            <div
              v-else
              class="h-full w-1/3 animate-pulse bg-sky-500"
            ></div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">
              临时试速 / 听噪测试
            </h2>
            <p class="text-[11px] text-slate-500 dark:text-slate-400">
              临时通过 <code>fan.conf</code> 切至目标转速试听噪声（到期或点停止自动无损恢复原配置；也可直接点击下方曲线节点行的「试速」）。
            </p>
          </div>
          <div class="flex items-center gap-1.5 text-xs">
            <span class="text-slate-400">时长</span>
            <div class="inline-flex overflow-hidden rounded-lg border border-slate-200 dark:border-slate-700">
              <button
                v-for="sec in ([20, 30, 60] as const)"
                :key="sec"
                type="button"
                class="border-l border-slate-200 px-2 py-1 first:border-l-0 dark:border-slate-700"
                :class="testDurationSec === sec ? 'bg-purple-500/15 font-semibold text-purple-600 dark:text-purple-300' : 'text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'"
                @click="testDurationSec = sec"
              >
                {{ sec }}s
              </button>
            </div>
          </div>
        </div>

        <div class="mt-3 flex flex-wrap items-center gap-2.5">
          <template v-if="unit === 'rpm'">
            <span class="text-xs tabular-nums text-slate-400">{{ MIN_TARGET_RPM }}</span>
            <input
              v-model.number="customTestRpm"
              type="range"
              :min="MIN_TARGET_RPM"
              :max="MAX_TARGET_RPM"
              step="10"
              :disabled="isReadOnly"
              class="h-2 min-w-[140px] flex-1 cursor-pointer accent-purple-500 disabled:cursor-not-allowed"
            />
            <span class="text-xs tabular-nums text-slate-400">{{ MAX_TARGET_RPM }}</span>
            <input
              v-model.number="customTestRpm"
              type="number"
              :min="MIN_TARGET_RPM"
              :max="MAX_TARGET_RPM"
              step="10"
              :disabled="isReadOnly"
              class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-right text-xs font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
            />
            <span class="text-xs tabular-nums text-slate-500 dark:text-slate-400">
              RPM ≈ PWM {{ rpmToPwm(customTestRpm, calPoints) }} ({{ pwmToPercent(rpmToPwm(customTestRpm, calPoints)) }}%)
            </span>
          </template>
          <template v-else>
            <span class="text-xs tabular-nums text-slate-400">{{ MIN_SAFE_PWM }}</span>
            <input
              v-model.number="customTestPwm"
              type="range"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              step="1"
              :disabled="isReadOnly"
              class="h-2 min-w-[140px] flex-1 cursor-pointer accent-purple-500 disabled:cursor-not-allowed"
            />
            <span class="text-xs tabular-nums text-slate-400">{{ MAX_SAFE_PWM }}</span>
            <input
              v-model.number="customTestPwm"
              type="number"
              :min="MIN_SAFE_PWM"
              :max="MAX_SAFE_PWM"
              :disabled="isReadOnly"
              class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-right text-xs font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
            />
            <span class="text-xs tabular-nums text-slate-500 dark:text-slate-400">
              PWM ≈ {{ pwmToRpm(customTestPwm, calPoints) }} RPM
            </span>
          </template>

          <button
            type="button"
            :disabled="isReadOnly || testBusy"
            class="rounded-lg border border-purple-500/45 bg-purple-500/15 px-3 py-1.5 text-xs font-semibold text-purple-700 transition hover:bg-purple-500/25 disabled:cursor-not-allowed disabled:opacity-45 dark:text-purple-300"
            @click="runCustomTest"
          >
            {{ testBusy ? '切换中...' : '▶ 临时试速' }}
          </button>
        </div>

        <!-- Quick RPM Presets & Empirical Calibration Disclosure -->
        <div class="mt-2.5 flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5 text-[11px] tabular-nums">
            <span class="text-slate-400">快捷听噪：</span>
            <button
              v-for="rpm in quickRpmPresets"
              :key="rpm"
              type="button"
              :disabled="isReadOnly || testBusy"
              class="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-medium transition disabled:cursor-not-allowed disabled:opacity-45"
              :class="
                activeFanTest.active && activeFanTest.target_rpm === rpm
                  ? 'border-purple-500 bg-purple-500/20 font-semibold text-purple-700 dark:text-purple-300'
                  : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-purple-400 hover:bg-purple-500/10 hover:text-purple-700 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-200 dark:hover:border-purple-500 dark:hover:text-purple-300'
              "
              @click="runPresetRpmTest(rpm)"
            >
              <span aria-hidden="true" class="text-[9px] opacity-75">▶</span>
              {{ rpm }} RPM
            </button>
          </div>

          <details class="text-[11px] text-slate-500 dark:text-slate-400">
            <summary class="cursor-pointer select-none hover:text-slate-700 dark:hover:text-slate-200">
              TS-466C 实测换算表 (900~2500 RPM)
            </summary>
            <div class="mt-2 overflow-x-auto rounded-lg border border-slate-200 p-2 dark:border-slate-800">
              <div class="flex flex-wrap gap-2 tabular-nums">
                <span
                  v-for="pt in (calibration.raw_measured.length ? calibration.raw_measured : calPoints)"
                  :key="pt.pwm"
                  class="rounded bg-slate-100 px-2 py-0.5 dark:bg-slate-800"
                >
                  PWM {{ pt.pwm }} ({{ Math.floor((pt.pwm / 255) * 100) }}%) → <strong>{{ pt.rpm }}</strong> RPM
                </span>
              </div>
              <p class="mt-1.5 text-[10.5px] text-slate-400">
                转速模式使用 PWM 76..255 单调段自动映射至 900..2500 RPM，避开 PWM 40..75 非单调回弹区。
              </p>
            </div>
          </details>
        </div>

        <p v-if="testError" class="mt-2 text-xs text-rose-500">▲ {{ testError }}</p>
      </section>

      <!-- Save Error / Conflict / External Update Notices -->
      <div
        v-if="saveError"
        role="alert"
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-500/45 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
      >
        <span>▲ {{ saveError }}</span>
        <div v-if="conflictNotice" class="flex items-center gap-2">
          <button
            type="button"
            class="rounded-md border border-rose-500/40 px-2.5 py-1 font-medium hover:bg-rose-500/15"
            @click="loadConfig"
          >
            刷新最新配置
          </button>
          <button
            type="button"
            class="rounded-md bg-rose-600 px-2.5 py-1 font-medium text-white hover:bg-rose-500"
            @click="handleSave(true)"
          >
            强制覆盖保存
          </button>
        </div>
      </div>

      <div
        v-if="externalUpdateNotice"
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-800 dark:text-amber-300"
      >
        <span>ℹ 检测到其他窗口或宿主机更新了 <code>fan.conf</code>，当前编辑器保留你的未保存草稿。</span>
        <button
          type="button"
          class="rounded-md border border-amber-500/40 px-2.5 py-1 font-medium hover:bg-amber-500/15"
          @click="loadConfig"
        >
          载入最新配置
        </button>
      </div>

      <!-- 3-Step Save & Host Hot-Reload Progress Feedback Bar -->
      <div
        v-if="reload.status !== 'idle'"
        class="overflow-hidden rounded-xl border text-xs"
        :class="
          reload.status === 'confirmed'
            ? 'border-emerald-500/45 bg-emerald-500/10 text-emerald-900 dark:text-emerald-200'
            : reload.status === 'timeout'
              ? 'border-amber-500/45 bg-amber-500/10 text-amber-900 dark:text-amber-200'
              : 'border-sky-500/45 bg-sky-500/10 text-sky-900 dark:text-sky-200'
        "
      >
        <div class="space-y-2 px-3.5 py-3">
          <div class="flex flex-wrap items-start justify-between gap-2">
            <div class="space-y-1">
              <div class="flex flex-wrap items-center gap-2 font-semibold">
                <template v-if="reload.status === 'waiting'">
                  <span class="inline-block h-2 w-2 animate-ping rounded-full bg-sky-500"></span>
                  <span>配置已写入，正在等待宿主机按轮询周期热加载...</span>
                </template>
                <template v-else-if="reload.status === 'confirmed'">
                  <span>✓ 宿主机已热加载生效（耗时 {{ reload.elapsedSec.toFixed(1) }}s）</span>
                </template>
                <template v-else>
                  <span>▲ 配置已写入 fan.conf，但暂未收到重载确认</span>
                </template>
              </div>

              <!-- 3-step visual progress badges -->
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] tabular-nums">
                <span class="font-medium text-emerald-700 dark:text-emerald-300">
                  ✓ 1. 已原地覆写 fan.conf
                </span>
                <span class="opacity-40">→</span>
                <span
                  :class="
                    reload.status === 'confirmed'
                      ? 'font-medium text-emerald-700 dark:text-emerald-300'
                      : reload.status === 'waiting'
                        ? 'font-semibold text-sky-700 dark:text-sky-300'
                        : 'text-amber-700 dark:text-amber-300'
                  "
                >
                  <template v-if="reload.status === 'waiting'">
                    ◌ 2. 等待宿主机轮询（周期 {{ reload.expectedSec }}s · 已等 {{ reload.elapsedSec.toFixed(1) }}s）
                  </template>
                  <template v-else-if="reload.status === 'confirmed'">
                    ✓ 2. 宿主机已完成热加载
                  </template>
                  <template v-else>
                    ▲ 2. 等待超时（&gt; {{ reload.expectedSec + 5 }}s）
                  </template>
                </span>
                <span class="opacity-40">→</span>
                <span
                  :class="
                    reload.status === 'confirmed'
                      ? 'font-medium text-emerald-700 dark:text-emerald-300'
                      : 'opacity-70'
                  "
                >
                  <template v-if="reload.status === 'confirmed'">
                    ✓ 3. {{ reload.confirmDetail }}
                  </template>
                  <template v-else-if="reload.status === 'waiting'">
                    ○ 3. 日志 / 硬件遥测双重核验
                  </template>
                  <template v-else>
                    请检查宿主机 fan_ctrl.sh 与日志挂载
                  </template>
                </span>
              </div>

              <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] tabular-nums opacity-90">
                <span>
                  当前硬件实测：<strong>{{ latest?.fan.rpm ?? '--' }} RPM</strong> · PWM {{ latest?.fan.pwm ?? '--' }} ·
                  <code>pwm1_enable={{ latest?.fan.pwm_enable ?? '--' }}</code>
                </span>
                <span
                  v-if="reload.hostBackup"
                  :class="
                    reload.hostBackup.ok
                      ? 'font-medium text-emerald-700 dark:text-emerald-300'
                      : 'font-medium text-amber-700 dark:text-amber-300'
                  "
                >
                  {{ reload.hostBackup.ok ? '✓' : '▲' }} {{ reload.hostBackup.message }}
                </span>
                <span v-else class="opacity-80">
                  ℹ 备份同步由宿主机热加载后自动写入 <code>/volume1/Backup/qnap8528/fan.conf</code>
                </span>
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-2.5">
              <button
                v-if="reload.lines.length > 0"
                type="button"
                class="cursor-pointer font-medium underline"
                @click="reload.expanded = !reload.expanded"
              >
                {{ reload.expanded ? '收起本次日志' : `展开本次日志 (${reload.lines.length})` }}
              </button>
              <RouterLink to="/logs" class="font-medium underline">完整日志 →</RouterLink>
              <button
                type="button"
                class="cursor-pointer rounded px-1.5 py-0.5 opacity-60 transition hover:bg-slate-900/10 hover:opacity-100 dark:hover:bg-white/10"
                title="收起提示"
                @click="dismissReloadBanner"
              >
                ×
              </button>
            </div>
          </div>

          <pre
            v-if="reload.expanded && reload.lines.length > 0"
            class="overflow-x-auto rounded-md bg-slate-950/90 p-2.5 font-mono text-[11px] leading-relaxed text-slate-200"
          >{{ reload.lines.join('\n') }}</pre>
        </div>

        <div class="h-1 w-full bg-slate-900/10 dark:bg-white/10">
          <div
            class="h-full transition-all duration-300"
            :class="
              reload.status === 'confirmed'
                ? 'bg-emerald-500'
                : reload.status === 'timeout'
                  ? 'bg-amber-500'
                  : 'bg-sky-500'
            "
            :style="{ width: `${reload.status === 'timeout' ? 100 : reloadProgressPct}%` }"
          ></div>
        </div>
      </div>

      <!-- Fixed Mode Dedicated Slider Card -->
      <section
        v-if="draft.mode === 'fixed'"
        class="rounded-xl border border-sky-500/35 bg-white p-4 shadow-xs dark:border-sky-500/30 dark:bg-slate-900/75"
      >
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {{ unit === 'rpm' ? '固定转速设置（后台自动换算 PWM）' : '固定占空比设置（FIXED_PWM）' }}
            </h2>
            <p class="text-xs text-slate-500 dark:text-slate-400">
              <template v-if="unit === 'rpm'">
                仅 <code>MODE=fixed</code> 生效；可选范围 900~2500 RPM，保存时由后台按实测曲线换算为 <code>FIXED_PWM</code>。
              </template>
              <template v-else>
                仅 <code>MODE=fixed</code> 生效；强制下限 40 防风扇停转，严禁设为 0。
              </template>
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2 text-xs tabular-nums">
            <span class="rounded-full border border-sky-500/40 bg-sky-500/10 px-2.5 py-0.5 font-semibold text-sky-700 dark:text-sky-300">
              <template v-if="unit === 'rpm'">
                目标 {{ rpmDraft.fixed_rpm }} RPM → PWM {{ effectiveDraft.fixed_pwm }} ({{ pwmToPercent(effectiveDraft.fixed_pwm) }}%)
              </template>
              <template v-else>
                目标 PWM {{ draft.fixed_pwm }} ({{ pwmToPercent(draft.fixed_pwm) }}%) ≈ {{ pwmToRpm(draft.fixed_pwm, calPoints) }} RPM
              </template>
            </span>
            <span class="text-slate-500 dark:text-slate-400">
              当前实测 {{ latest?.fan.rpm ?? '--' }} RPM
            </span>
            <button
              type="button"
              :disabled="isReadOnly || testBusy"
              class="rounded-md border border-purple-500/40 bg-purple-500/10 px-2 py-0.5 text-[11px] font-medium text-purple-700 hover:bg-purple-500/20 disabled:opacity-45 dark:text-purple-300"
              @click="
                unit === 'rpm'
                  ? runSpeedTest({ rpm: rpmDraft.fixed_rpm, label: `固定档 ${rpmDraft.fixed_rpm} RPM` })
                  : runSpeedTest({ pwm: draft.fixed_pwm, label: `固定档 PWM ${draft.fixed_pwm}` })
              "
            >
              试速
            </button>
          </div>
        </div>

        <div v-if="unit === 'rpm'" class="flex flex-wrap items-center gap-3">
          <span class="text-xs tabular-nums text-slate-400">{{ MIN_TARGET_RPM }}</span>
          <input
            v-model.number="rpmDraft.fixed_rpm"
            type="range"
            :min="MIN_TARGET_RPM"
            :max="MAX_TARGET_RPM"
            step="10"
            :disabled="isReadOnly"
            class="h-2 flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
          />
          <span class="text-xs tabular-nums text-slate-400">{{ MAX_TARGET_RPM }}</span>
          <input
            v-model.number="rpmDraft.fixed_rpm"
            type="number"
            :min="MIN_TARGET_RPM"
            :max="MAX_TARGET_RPM"
            step="10"
            :disabled="isReadOnly"
            class="w-24 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-right text-sm font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
          />
        </div>
        <div v-else class="flex flex-wrap items-center gap-3">
          <span class="text-xs tabular-nums text-slate-400">40</span>
          <input
            v-model.number="draft.fixed_pwm"
            type="range"
            :min="MIN_SAFE_PWM"
            :max="MAX_SAFE_PWM"
            step="1"
            :disabled="isReadOnly"
            class="h-2 flex-1 cursor-pointer accent-sky-500 disabled:cursor-not-allowed"
          />
          <span class="text-xs tabular-nums text-slate-400">255</span>
          <input
            v-model.number="draft.fixed_pwm"
            type="number"
            :min="MIN_SAFE_PWM"
            :max="MAX_SAFE_PWM"
            :disabled="isReadOnly"
            class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-right text-sm font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
          />
        </div>
        <p v-if="validationErrors.fixed_rpm || validationErrors.fixed_pwm" class="mt-1.5 text-xs text-rose-500">
          {{ validationErrors.fixed_rpm || validationErrors.fixed_pwm }}
        </p>
        <div class="mt-3 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">
          ℹ <strong>固定转速模式下，下方「6 路测温曲线」不会生效</strong>；风扇将恒定保持此处设定的转速，不会随温度升降。如需按温度曲线自动调速，请切换回「自动曲线 (auto)」。
        </div>
      </section>

      <!-- EC Auto Explanation Card -->
      <section
        v-if="draft.mode === 'ec'"
        class="rounded-xl border border-amber-500/35 bg-amber-500/5 p-4 text-xs text-amber-900 dark:text-amber-200"
      >
        <strong>EC 原厂调速模式（MODE=ec）</strong>：保存后宿主机 <code>fan_ctrl.sh</code> 会向
        <code>pwm1_enable</code> 写入 <code>2</code>，将风扇控制权交还给 TS-466C 主板 IT8528 EC 固件原厂逻辑。下方曲线配置仍可提前编辑保存，切换回 <code>auto</code> 时立即生效。
      </section>

      <!-- 6-Channel Curve Workbench -->
      <section
        class="rounded-xl border bg-white p-4 shadow-xs dark:bg-slate-900/75"
        :class="draft.mode === 'auto' ? 'border-slate-200 dark:border-slate-800' : 'border-amber-500/30 dark:border-amber-500/25'"
      >
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">6 路测温曲线工作台</h2>
            <span
              v-if="draft.mode !== 'auto'"
              class="inline-flex items-center rounded-full border border-amber-500/45 bg-amber-500/12 px-2 py-0.5 text-[11px] font-semibold text-amber-700 dark:text-amber-300"
            >
              当前模式下不生效（MODE={{ draft.mode }}）
            </span>
          </div>
          <span class="text-xs text-slate-500 dark:text-slate-400">
            <template v-if="unit === 'rpm'">
              各启用通道独立插值取最大值，再经 [{{ rpmDraft.min_rpm }}, {{ rpmDraft.max_rpm }}] RPM 安全截断（保存时后台换算 PWM）
            </template>
            <template v-else>
              各启用通道独立插值取最大值，再经 [{{ effectiveDraft.min_pwm }}, {{ effectiveDraft.max_pwm }}] PWM 安全截断
            </template>
          </span>
        </div>

        <div
          v-if="draft.mode !== 'auto'"
          class="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/35 bg-amber-500/8 px-3 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <span>
            ℹ 当前选择的是 <strong>{{ draft.mode === 'fixed' ? '固定转速 (fixed)' : 'EC 原厂 (ec)' }}</strong>，下方 6 路测温曲线仅作离线编辑与保存，<strong>不参与当前实时调速</strong>。
          </span>
          <button
            type="button"
            :disabled="isReadOnly"
            class="cursor-pointer rounded-md border border-amber-500/45 px-2.5 py-0.5 font-medium transition hover:bg-amber-500/15 disabled:cursor-not-allowed disabled:opacity-45"
            @click="setMode('auto')"
          >
            切回自动曲线 (auto)
          </button>
        </div>

        <!-- 6 Channel Selector Tabs -->
        <div class="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">
          <button
            v-for="ch in CHANNEL_DEFS"
            :key="ch.key"
            type="button"
            class="flex flex-col items-start gap-0.5 rounded-lg border px-2.5 py-2 text-left text-xs transition"
            :class="
              activeChannel === ch.key
                ? 'border-sky-500 bg-sky-500/10 text-slate-900 dark:text-slate-100'
                : effectiveDraft.curves[ch.key].length > 0
                  ? 'border-slate-200 hover:border-slate-300 dark:border-slate-800 dark:hover:border-slate-700'
                  : 'border-slate-200/80 opacity-70 hover:opacity-100 dark:border-slate-800/80'
            "
            @click="activeChannel = ch.key"
          >
            <div class="flex w-full items-center justify-between gap-1 font-semibold">
              <span class="truncate">
                <span
                  :class="effectiveDraft.curves[ch.key].length > 0 ? 'text-emerald-500' : 'text-slate-400'"
                  aria-hidden="true"
                >
                  {{ effectiveDraft.curves[ch.key].length > 0 ? '●' : '○' }}
                </span>
                {{ ch.shortLabel }}
              </span>
              <span
                v-if="validationErrors[`curves.${ch.key}`]"
                class="text-rose-500"
                title="曲线存在校验错误"
              >!</span>
            </div>
            <div class="w-full truncate text-[11px] tabular-nums text-slate-500 dark:text-slate-400">
              <template v-if="getChannelTemp(latest?.temperatures, ch.key) !== null">
                {{ getChannelTemp(latest?.temperatures, ch.key)?.toFixed(1) }}°C
                <template v-if="effectiveDraft.curves[ch.key].length > 0">
                  <template v-if="unit === 'rpm'">
                    → {{ (evalSummary?.perChannel[ch.key] ?? 0) > 0 ? `${pwmToRpm(evalSummary?.perChannel[ch.key] ?? 0, calPoints)} RPM` : '不提速' }}
                  </template>
                  <template v-else>
                    → PWM {{ evalSummary?.perChannel[ch.key] ?? 0 }}
                  </template>
                </template>
                <template v-else>· 未启用</template>
              </template>
              <template v-else>
                {{ effectiveDraft.curves[ch.key].length > 0 ? `${effectiveDraft.curves[ch.key].length} 点 · 暂无盘温` : '暂无盘温 · 留空' }}
              </template>
            </div>
          </button>
        </div>

        <!-- Workbench Body: Left SVG Editor + Right Point Table -->
        <div class="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <div class="flex flex-col gap-2.5 lg:col-span-7 xl:col-span-8">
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

            <!-- Real-time 6-channel evaluation decision strip -->
            <div
              v-if="evalSummary"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs tabular-nums dark:border-slate-800 dark:bg-slate-950/60"
            >
              <span>
                <strong>{{ draft.mode === 'auto' ? '6 路综合预测：' : '曲线参考预测（当前未生效）：' }}</strong>
                <template v-if="dominantLabel">
                  由 <strong class="text-sky-600 dark:text-sky-400">{{ dominantLabel }}</strong> 主导
                </template>
                <template v-else>
                  各通道均低于首点（执行下限）
                </template>
                →
                <strong class="text-emerald-600 dark:text-emerald-400">
                  目标 {{ pwmToRpm(evalSummary.targetPWM, calPoints) }} RPM
                </strong>
                <span class="text-slate-500 dark:text-slate-400">
                  (PWM {{ evalSummary.targetPWM }} · {{ pwmToPercent(evalSummary.targetPWM) }}%)
                </span>
              </span>
              <span class="text-slate-500 dark:text-slate-400">
                当前实测 {{ latest?.fan.rpm ?? '--' }} RPM (PWM {{ latest?.fan.pwm ?? '--' }})
              </span>
            </div>
          </div>

          <!-- Right Panel: Active Channel Toggle Switch & Point Table with Per-Node Acoustic Test -->
          <div class="flex flex-col justify-between gap-3 rounded-lg border border-slate-200 p-3.5 dark:border-slate-800 lg:col-span-5 xl:col-span-4">
            <div class="space-y-3">
              <div class="flex items-start justify-between gap-2">
                <div>
                  <div class="text-sm font-semibold text-slate-900 dark:text-slate-100">
                    {{ activeChannelMeta.label }}
                  </div>
                  <div class="text-[11px] text-slate-500 dark:text-slate-400">
                    <code>{{ activeChannelMeta.confKey }}</code> · {{ activeChannelMeta.description }}
                  </div>
                </div>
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
                <table class="w-full border-collapse text-xs tabular-nums">
                  <thead>
                    <tr class="border-b border-slate-200 text-left text-[11px] text-slate-500 dark:border-slate-800 dark:text-slate-400">
                      <th class="py-1.5 pr-1.5">#</th>
                      <th class="py-1.5 pr-1.5">温度 (°C)</th>
                      <th class="py-1.5 pr-1.5">{{ unit === 'rpm' ? '转速 (RPM)' : 'PWM' }}</th>
                      <th class="py-1.5 pr-1.5">{{ unit === 'rpm' ? '换算 PWM' : '约 RPM' }}</th>
                      <th class="py-1.5 text-right">试速 / 删</th>
                    </tr>
                  </thead>
                  <tbody v-if="unit === 'rpm'">
                    <tr
                      v-for="(pt, idx) in activeRpmPoints"
                      :key="idx"
                      class="border-b border-slate-100 dark:border-slate-800/70"
                    >
                      <td class="py-1.5 pr-1.5 text-slate-400">{{ idx + 1 }}</td>
                      <td class="py-1.5 pr-1.5">
                        <input
                          v-model.number="pt.temp"
                          type="number"
                          min="0"
                          max="150"
                          :disabled="isReadOnly"
                          class="w-14 rounded-md border border-slate-200 bg-slate-50 px-1.5 py-1 text-right font-medium dark:border-slate-700 dark:bg-slate-950"
                        />
                      </td>
                      <td class="py-1.5 pr-1.5">
                        <input
                          v-model.number="pt.rpm"
                          type="number"
                          :min="MIN_TARGET_RPM"
                          :max="MAX_TARGET_RPM"
                          step="10"
                          :disabled="isReadOnly"
                          class="w-20 rounded-md border border-slate-200 bg-slate-50 px-1.5 py-1 text-right font-medium dark:border-slate-700 dark:bg-slate-950"
                        />
                      </td>
                      <td class="py-1.5 pr-1.5 text-slate-500 dark:text-slate-400">
                        {{ rpmToPwm(pt.rpm, calPoints) }}
                      </td>
                      <td class="py-1.5 text-right whitespace-nowrap">
                        <button
                          type="button"
                          :disabled="isReadOnly || testBusy || pt.rpm < MIN_TARGET_RPM || pt.rpm > MAX_TARGET_RPM"
                          class="mr-1 rounded border border-purple-500/35 bg-purple-500/10 px-1.5 py-0.5 text-[11px] font-medium text-purple-700 transition hover:bg-purple-500/20 disabled:cursor-not-allowed disabled:opacity-40 dark:text-purple-300"
                          :title="`临时试听 ${pt.rpm} RPM 噪声`"
                          @click="runSpeedTest({ rpm: pt.rpm, label: `${activeChannelMeta.shortLabel} ${pt.temp}°C 节点` })"
                        >
                          试速
                        </button>
                        <button
                          type="button"
                          :disabled="isReadOnly"
                          class="rounded px-1 py-0.5 text-slate-400 transition hover:bg-rose-500/10 hover:text-rose-500 disabled:cursor-not-allowed"
                          title="删除此节点"
                          @click="removePointAt(idx)"
                        >
                          ×
                        </button>
                      </td>
                    </tr>
                  </tbody>
                  <tbody v-else>
                    <tr
                      v-for="(pt, idx) in activePoints"
                      :key="idx"
                      class="border-b border-slate-100 dark:border-slate-800/70"
                    >
                      <td class="py-1.5 pr-1.5 text-slate-400">{{ idx + 1 }}</td>
                      <td class="py-1.5 pr-1.5">
                        <input
                          v-model.number="pt.temp"
                          type="number"
                          min="0"
                          max="150"
                          :disabled="isReadOnly"
                          class="w-14 rounded-md border border-slate-200 bg-slate-50 px-1.5 py-1 text-right font-medium dark:border-slate-700 dark:bg-slate-950"
                        />
                      </td>
                      <td class="py-1.5 pr-1.5">
                        <input
                          v-model.number="pt.pwm"
                          type="number"
                          :min="MIN_SAFE_PWM"
                          :max="MAX_SAFE_PWM"
                          :disabled="isReadOnly"
                          class="w-16 rounded-md border border-slate-200 bg-slate-50 px-1.5 py-1 text-right font-medium dark:border-slate-700 dark:bg-slate-950"
                        />
                      </td>
                      <td class="py-1.5 pr-1.5 text-slate-500 dark:text-slate-400">
                        {{ pwmToRpm(pt.pwm, calPoints) }}
                      </td>
                      <td class="py-1.5 text-right whitespace-nowrap">
                        <button
                          type="button"
                          :disabled="isReadOnly || testBusy || pt.pwm < MIN_SAFE_PWM || pt.pwm > MAX_SAFE_PWM"
                          class="mr-1 rounded border border-purple-500/35 bg-purple-500/10 px-1.5 py-0.5 text-[11px] font-medium text-purple-700 transition hover:bg-purple-500/20 disabled:cursor-not-allowed disabled:opacity-40 dark:text-purple-300"
                          :title="`临时试听 PWM ${pt.pwm} 噪声`"
                          @click="runSpeedTest({ pwm: pt.pwm, label: `${activeChannelMeta.shortLabel} ${pt.temp}°C 节点` })"
                        >
                          试速
                        </button>
                        <button
                          type="button"
                          :disabled="isReadOnly"
                          class="rounded px-1 py-0.5 text-slate-400 transition hover:bg-rose-500/10 hover:text-rose-500 disabled:cursor-not-allowed"
                          title="删除此节点"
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
                class="rounded-lg border border-dashed border-slate-200 px-3 py-5 text-center text-xs text-slate-400 dark:border-slate-800"
              >
                该通道曲线已留空（宿主机忽略此通道）。
              </div>
            </div>

            <div class="space-y-2 border-t border-slate-200 pt-2.5 dark:border-slate-800">
              <p v-if="activeChannelError" class="text-xs text-rose-500">
                ▲ {{ activeChannelError }}
              </p>
              <div class="flex items-center justify-between gap-2">
                <button
                  type="button"
                  :disabled="isReadOnly"
                  class="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                  @click="addPoint"
                >
                  + 新增节点
                </button>
                <span
                  v-if="!activeChannelError && activeChannelEnabled"
                  class="text-[11px] text-emerald-600 dark:text-emerald-400"
                >
                  {{ unit === 'rpm' ? '✓ 升序与 900~2500 校验通过' : '✓ 升序与 ≥40 校验通过' }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- Basic Parameters 3-Column Grid -->
      <section class="grid grid-cols-1 gap-3.5 md:grid-cols-3">
        <!-- Safety Bounds (adapts to RPM or PWM unit) -->
        <div class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">安全边界</h3>
          <div v-if="unit === 'rpm'" class="space-y-3 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">最低转速 (RPM)</div>
                <div class="text-[11px] tabular-nums text-slate-400">
                  900~2500 · 换算 MIN_PWM={{ rpmToPwm(rpmDraft.min_rpm, calPoints) }}
                </div>
              </div>
              <input
                v-model.number="rpmDraft.min_rpm"
                type="number"
                :min="MIN_TARGET_RPM"
                :max="MAX_TARGET_RPM"
                step="10"
                :disabled="isReadOnly"
                class="w-24 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.min_rpm" class="text-rose-500">{{ validationErrors.min_rpm }}</p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">最高转速 (RPM)</div>
                <div class="text-[11px] tabular-nums text-slate-400">
                  ≥ 最低转速 · 换算 MAX_PWM={{ rpmToPwm(rpmDraft.max_rpm, calPoints) }}
                </div>
              </div>
              <input
                v-model.number="rpmDraft.max_rpm"
                type="number"
                :min="MIN_TARGET_RPM"
                :max="MAX_TARGET_RPM"
                step="10"
                :disabled="isReadOnly"
                class="w-24 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.max_rpm" class="text-rose-500">{{ validationErrors.max_rpm }}</p>
          </div>

          <div v-else class="space-y-3 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">MIN_PWM</div>
                <div class="text-[11px] tabular-nums text-slate-400">
                  40~255 · 约 {{ pwmToRpm(draft.min_pwm, calPoints) }} RPM
                </div>
              </div>
              <input
                v-model.number="draft.min_pwm"
                type="number"
                min="40"
                max="255"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.min_pwm" class="text-rose-500">{{ validationErrors.min_pwm }}</p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">MAX_PWM</div>
                <div class="text-[11px] tabular-nums text-slate-400">
                  ≥ MIN_PWM · 约 {{ pwmToRpm(draft.max_pwm, calPoints) }} RPM
                </div>
              </div>
              <input
                v-model.number="draft.max_pwm"
                type="number"
                min="40"
                max="255"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.max_pwm" class="text-rose-500">{{ validationErrors.max_pwm }}</p>
          </div>
        </div>

        <!-- Smoothing & Hysteresis -->
        <div class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">平滑与滞回</h3>
          <div class="space-y-3 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">DOWN_STEP</div>
                <div class="text-[11px] text-slate-400">降速平滑步长 (1~255)</div>
              </div>
              <input
                v-model.number="draft.down_step"
                type="number"
                min="1"
                max="255"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.down_step" class="text-rose-500">{{ validationErrors.down_step }}</p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">HYSTERESIS</div>
                <div class="text-[11px] text-slate-400">降速滞回死区 (0~50°C)</div>
              </div>
              <input
                v-model.number="draft.hysteresis"
                type="number"
                min="0"
                max="50"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.hysteresis" class="text-rose-500">{{ validationErrors.hysteresis }}</p>
          </div>
        </div>

        <!-- Polling Intervals -->
        <div class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900/75">
          <h3 class="mb-3 text-sm font-semibold text-slate-900 dark:text-slate-100">宿主机轮询周期</h3>
          <div class="space-y-3 text-xs">
            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">INTERVAL</div>
                <div class="text-[11px] text-slate-400">温控与热加载周期 (1~60s)</div>
              </div>
              <input
                v-model.number="draft.interval"
                type="number"
                min="1"
                max="60"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.interval" class="text-rose-500">{{ validationErrors.interval }}</p>

            <label class="flex items-center justify-between gap-2">
              <div>
                <div class="font-medium text-slate-700 dark:text-slate-200">DISK_INTERVAL</div>
                <div class="text-[11px] text-slate-400">硬盘测温周期 (10~600s)</div>
              </div>
              <input
                v-model.number="draft.disk_interval"
                type="number"
                min="10"
                max="600"
                :disabled="isReadOnly"
                class="w-20 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-right font-semibold tabular-nums dark:border-slate-700 dark:bg-slate-950"
              />
            </label>
            <p v-if="validationErrors.disk_interval" class="text-rose-500">{{ validationErrors.disk_interval }}</p>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
