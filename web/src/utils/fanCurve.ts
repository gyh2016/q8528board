import type {
  CalibrationPoint,
  CurveChannelKey,
  CurvePoint,
  FanConfig,
  FanConfigRPMView,
  Temperatures,
} from '../api/types'

export const MIN_SAFE_PWM = 40
export const MAX_SAFE_PWM = 255
export const MIN_TARGET_RPM = 900
export const MAX_TARGET_RPM = 2500
export const CURVE_REGEX = /^[0-9]+:[0-9]+(,[0-9]+:[0-9]+)*$/

// Mirrors backend internal/fanconf/calibration.go ControlCalibration for instant UI previews
// while authoritative RPM->PWM conversion on save/test runs on the Go backend.
export const DEFAULT_CALIBRATION_POINTS: CalibrationPoint[] = [
  { pwm: 76, rpm: 900 },
  { pwm: 100, rpm: 1168 },
  { pwm: 130, rpm: 1464 },
  { pwm: 160, rpm: 1749 },
  { pwm: 200, rpm: 2102 },
  { pwm: 230, rpm: 2332 },
  { pwm: 255, rpm: 2500 },
]

export function rpmToPwm(rpm: number, pts: CalibrationPoint[] = DEFAULT_CALIBRATION_POINTS): number {
  const curve = pts.length >= 2 ? pts : DEFAULT_CALIBRATION_POINTS
  if (rpm <= curve[0].rpm) return curve[0].pwm
  const last = curve[curve.length - 1]
  if (rpm >= last.rpm) return last.pwm
  for (let i = 0; i < curve.length - 1; i++) {
    const a = curve[i]
    const b = curve[i + 1]
    if (rpm >= a.rpm && rpm <= b.rpm) {
      const span = b.rpm - a.rpm
      if (span <= 0) return b.pwm
      return Math.round(a.pwm + ((rpm - a.rpm) / span) * (b.pwm - a.pwm))
    }
  }
  return last.pwm
}

export function pwmToRpm(pwm: number, pts: CalibrationPoint[] = DEFAULT_CALIBRATION_POINTS): number {
  const curve = pts.length >= 2 ? pts : DEFAULT_CALIBRATION_POINTS
  if (pwm <= curve[0].pwm) return curve[0].rpm
  const last = curve[curve.length - 1]
  if (pwm >= last.pwm) return last.rpm
  for (let i = 0; i < curve.length - 1; i++) {
    const a = curve[i]
    const b = curve[i + 1]
    if (pwm >= a.pwm && pwm <= b.pwm) {
      const span = b.pwm - a.pwm
      if (span <= 0) return b.rpm
      return Math.round(a.rpm + ((pwm - a.pwm) / span) * (b.rpm - a.rpm))
    }
  }
  return last.rpm
}

export interface ChannelMeta {
  key: CurveChannelKey
  confKey: string
  label: string
  shortLabel: string
  liveSupported: boolean
  description: string
}

export const CHANNEL_DEFS: ChannelMeta[] = [
  {
    key: 'cpu_pkg',
    confKey: 'CURVE_CPU_PKG',
    label: 'CPU 封装',
    shortLabel: 'CPU 封装',
    liveSupported: true,
    description: 'coretemp temp1_input',
  },
  {
    key: 'sys',
    confKey: 'CURVE_SYS',
    label: '主板 SYS',
    shortLabel: '主板',
    liveSupported: true,
    description: 'qnap8528 temp1_input',
  },
  {
    key: 'cpu_max',
    confKey: 'CURVE_CPU_MAX',
    label: 'CPU 最高核',
    shortLabel: 'CPU 核心',
    liveSupported: true,
    description: 'coretemp temp2~5 最大值',
  },
  {
    key: 'case',
    confKey: 'CURVE_CASE',
    label: '机箱 CASE',
    shortLabel: '机箱',
    liveSupported: true,
    description: 'qnap8528 temp6_input',
  },
  {
    key: 'hdd_max',
    confKey: 'CURVE_HDD_MAX',
    label: '机械盘最高',
    shortLabel: 'HDD',
    liveSupported: false,
    description: '预留：接入低频盘温采集后自动显示落点',
  },
  {
    key: 'nvme_max',
    confKey: 'CURVE_NVME_MAX',
    label: 'NVMe 最高',
    shortLabel: 'NVMe',
    liveSupported: false,
    description: '预留：接入低频盘温采集后自动显示落点',
  },
]

export function getChannelTemp(temps: Temperatures | null | undefined, key: CurveChannelKey): number | null {
  if (!temps) return null
  switch (key) {
    case 'cpu_pkg':
      return temps.cpu_pkg
    case 'sys':
      return temps.sys
    case 'cpu_max':
      return temps.cpu_max
    case 'case':
      return temps.case
    case 'hdd_max':
      return temps.hdd_max
    case 'nvme_max':
      return temps.nvme_max
  }
}

/**
 * Piecewise-linear curve evaluation matching host fan_ctrl.sh:
 * - below first point -> 0 (no boost)
 * - between points -> linear interpolation
 * - above last point -> hold last PWM
 */
export function evalCurve(points: CurvePoint[], temp: number | null): number {
  if (!points || points.length === 0 || temp === null || Number.isNaN(temp)) {
    return 0
  }
  const first = points[0]
  if (temp < first.temp) {
    return 0
  }
  const last = points[points.length - 1]
  if (temp >= last.temp) {
    return last.pwm
  }
  for (let i = 0; i < points.length - 1; i++) {
    const a = points[i]
    const b = points[i + 1]
    if (temp >= a.temp && temp <= b.temp) {
      const span = b.temp - a.temp
      if (span <= 0) return b.pwm
      const ratio = (temp - a.temp) / span
      return Math.round(a.pwm + ratio * (b.pwm - a.pwm))
    }
  }
  return last.pwm
}

export interface EvalAllResult {
  perChannel: Record<CurveChannelKey, number>
  dominantChannel: CurveChannelKey | null
  rawMaxPWM: number
  targetPWM: number
}

export function evalAllChannels(cfg: FanConfig, temps: Temperatures | null | undefined): EvalAllResult {
  const perChannel: Record<CurveChannelKey, number> = {
    cpu_pkg: 0,
    sys: 0,
    cpu_max: 0,
    case: 0,
    hdd_max: 0,
    nvme_max: 0,
  }

  let rawMaxPWM = 0
  let dominantChannel: CurveChannelKey | null = null

  for (const ch of CHANNEL_DEFS) {
    const pts = cfg.curves[ch.key]
    const t = getChannelTemp(temps, ch.key)
    const pwm = evalCurve(pts, t)
    perChannel[ch.key] = pwm
    if (pwm > rawMaxPWM) {
      rawMaxPWM = pwm
      dominantChannel = ch.key
    }
  }

  let targetPWM = rawMaxPWM
  if (targetPWM < cfg.min_pwm) targetPWM = cfg.min_pwm
  if (targetPWM > cfg.max_pwm) targetPWM = cfg.max_pwm
  if (targetPWM < MIN_SAFE_PWM) targetPWM = MIN_SAFE_PWM

  return {
    perChannel,
    dominantChannel,
    rawMaxPWM,
    targetPWM,
  }
}

export function formatCurve(points: CurvePoint[]): string {
  return points.map((p) => `${p.temp}:${p.pwm}`).join(',')
}

export function pwmToPercent(pwm: number): number {
  return Math.round((pwm / 255) * 1000) / 10
}

export function validateFanConfig(cfg: FanConfig): Record<string, string> {
  const errs: Record<string, string> = {}

  if (!['auto', 'fixed', 'ec'].includes(cfg.mode)) {
    errs.mode = '运行模式必须为 auto / fixed / ec'
  }
  if (!Number.isInteger(cfg.fixed_pwm) || cfg.fixed_pwm < MIN_SAFE_PWM || cfg.fixed_pwm > MAX_SAFE_PWM) {
    errs.fixed_pwm = 'FIXED_PWM 必须在 40~255 之间（严禁低于 40 防停转）'
  }
  if (!Number.isInteger(cfg.interval) || cfg.interval < 1 || cfg.interval > 60) {
    errs.interval = 'INTERVAL 必须在 1~60 秒之间'
  }
  if (!Number.isInteger(cfg.disk_interval) || cfg.disk_interval < 10 || cfg.disk_interval > 600) {
    errs.disk_interval = 'DISK_INTERVAL 必须在 10~600 秒之间'
  }
  if (!Number.isInteger(cfg.min_pwm) || cfg.min_pwm < MIN_SAFE_PWM || cfg.min_pwm > MAX_SAFE_PWM) {
    errs.min_pwm = 'MIN_PWM 必须在 40~255 之间'
  }
  if (!Number.isInteger(cfg.max_pwm) || cfg.max_pwm < MIN_SAFE_PWM || cfg.max_pwm > MAX_SAFE_PWM) {
    errs.max_pwm = 'MAX_PWM 必须在 40~255 之间'
  } else if (cfg.min_pwm > cfg.max_pwm) {
    errs.max_pwm = 'MAX_PWM 不能小于 MIN_PWM'
  }
  if (!Number.isInteger(cfg.down_step) || cfg.down_step < 1 || cfg.down_step > 255) {
    errs.down_step = 'DOWN_STEP 必须在 1~255 之间'
  }
  if (!Number.isInteger(cfg.hysteresis) || cfg.hysteresis < 0 || cfg.hysteresis > 50) {
    errs.hysteresis = 'HYSTERESIS 必须在 0~50°C 之间'
  }

  for (const ch of CHANNEL_DEFS) {
    const pts = cfg.curves[ch.key]
    const field = `curves.${ch.key}`
    if (!pts || pts.length === 0) continue

    for (let i = 0; i < pts.length; i++) {
      const pt = pts[i]
      if (!Number.isInteger(pt.temp) || pt.temp < 0 || pt.temp > 150) {
        errs[field] = `${ch.confKey} 第 ${i + 1} 点温度需为 0~150 整数`
        break
      }
      if (!Number.isInteger(pt.pwm) || pt.pwm < MIN_SAFE_PWM || pt.pwm > MAX_SAFE_PWM) {
        errs[field] = `${ch.confKey} 第 ${i + 1} 点 PWM 需在 40~255 之间`
        break
      }
      if (i > 0 && pt.temp <= pts[i - 1].temp) {
        errs[field] = `${ch.confKey} 温度必须严格升序（第 ${i + 1} 点 ${pt.temp}°C ≤ 第 ${i} 点 ${pts[i - 1].temp}°C）`
        break
      }
    }

    if (!errs[field] && !CURVE_REGEX.test(formatCurve(pts))) {
      errs[field] = `${ch.confKey} 格式不符合宿主机正则要求`
    }
  }

  return errs
}

export function cloneFanConfig(cfg: FanConfig): FanConfig {
  return {
    ...cfg,
    curves: {
      cpu_pkg: cfg.curves.cpu_pkg.map((p) => ({ ...p })),
      sys: cfg.curves.sys.map((p) => ({ ...p })),
      cpu_max: cfg.curves.cpu_max.map((p) => ({ ...p })),
      case: cfg.curves.case.map((p) => ({ ...p })),
      hdd_max: cfg.curves.hdd_max.map((p) => ({ ...p })),
      nvme_max: cfg.curves.nvme_max.map((p) => ({ ...p })),
    },
  }
}

export function cloneRpmView(view: FanConfigRPMView): FanConfigRPMView {
  return {
    fixed_rpm: view.fixed_rpm,
    min_rpm: view.min_rpm,
    max_rpm: view.max_rpm,
    curves: {
      cpu_pkg: view.curves.cpu_pkg.map((p) => ({ ...p })),
      sys: view.curves.sys.map((p) => ({ ...p })),
      cpu_max: view.curves.cpu_max.map((p) => ({ ...p })),
      case: view.curves.case.map((p) => ({ ...p })),
      hdd_max: view.curves.hdd_max.map((p) => ({ ...p })),
      nvme_max: view.curves.nvme_max.map((p) => ({ ...p })),
    },
  }
}

export function syncPwmFromRpmView(
  base: FanConfig,
  rpmView: FanConfigRPMView,
  cal: CalibrationPoint[] = DEFAULT_CALIBRATION_POINTS,
): FanConfig {
  const mapCurve = (pts: { temp: number; rpm: number }[]): CurvePoint[] =>
    pts.map((p) => ({ temp: p.temp, pwm: rpmToPwm(p.rpm, cal) }))
  return {
    ...base,
    fixed_pwm: rpmToPwm(rpmView.fixed_rpm, cal),
    min_pwm: rpmToPwm(rpmView.min_rpm, cal),
    max_pwm: rpmToPwm(rpmView.max_rpm, cal),
    curves: {
      cpu_pkg: mapCurve(rpmView.curves.cpu_pkg),
      sys: mapCurve(rpmView.curves.sys),
      cpu_max: mapCurve(rpmView.curves.cpu_max),
      case: mapCurve(rpmView.curves.case),
      hdd_max: mapCurve(rpmView.curves.hdd_max),
      nvme_max: mapCurve(rpmView.curves.nvme_max),
    },
  }
}

export function syncRpmViewFromPwm(
  cfg: FanConfig,
  cal: CalibrationPoint[] = DEFAULT_CALIBRATION_POINTS,
): FanConfigRPMView {
  const mapCurve = (pts: CurvePoint[]) =>
    pts.map((p) => ({ temp: p.temp, rpm: pwmToRpm(p.pwm, cal), pwm: p.pwm }))
  return {
    fixed_rpm: pwmToRpm(cfg.fixed_pwm, cal),
    min_rpm: pwmToRpm(cfg.min_pwm, cal),
    max_rpm: pwmToRpm(cfg.max_pwm, cal),
    curves: {
      cpu_pkg: mapCurve(cfg.curves.cpu_pkg),
      sys: mapCurve(cfg.curves.sys),
      cpu_max: mapCurve(cfg.curves.cpu_max),
      case: mapCurve(cfg.curves.case),
      hdd_max: mapCurve(cfg.curves.hdd_max),
      nvme_max: mapCurve(cfg.curves.nvme_max),
    },
  }
}

export function validateRpmDraft(
  cfg: FanConfig,
  rpmView: FanConfigRPMView,
): Record<string, string> {
  const errs: Record<string, string> = {}

  if (!['auto', 'fixed', 'ec'].includes(cfg.mode)) {
    errs.mode = '运行模式必须为 auto / fixed / ec'
  }
  if (!Number.isInteger(rpmView.fixed_rpm) || rpmView.fixed_rpm < MIN_TARGET_RPM || rpmView.fixed_rpm > MAX_TARGET_RPM) {
    errs.fixed_rpm = `固定转速必须在 ${MIN_TARGET_RPM}~${MAX_TARGET_RPM} RPM 之间`
  }
  if (!Number.isInteger(cfg.interval) || cfg.interval < 1 || cfg.interval > 60) {
    errs.interval = 'INTERVAL 必须在 1~60 秒之间'
  }
  if (!Number.isInteger(cfg.disk_interval) || cfg.disk_interval < 10 || cfg.disk_interval > 600) {
    errs.disk_interval = 'DISK_INTERVAL 必须在 10~600 秒之间'
  }
  if (!Number.isInteger(rpmView.min_rpm) || rpmView.min_rpm < MIN_TARGET_RPM || rpmView.min_rpm > MAX_TARGET_RPM) {
    errs.min_rpm = `最低转速必须在 ${MIN_TARGET_RPM}~${MAX_TARGET_RPM} RPM 之间`
  }
  if (!Number.isInteger(rpmView.max_rpm) || rpmView.max_rpm < MIN_TARGET_RPM || rpmView.max_rpm > MAX_TARGET_RPM) {
    errs.max_rpm = `最高转速必须在 ${MIN_TARGET_RPM}~${MAX_TARGET_RPM} RPM 之间`
  } else if (rpmView.min_rpm > rpmView.max_rpm) {
    errs.max_rpm = '最高转速不能低于最低转速'
  }
  if (!Number.isInteger(cfg.down_step) || cfg.down_step < 1 || cfg.down_step > 255) {
    errs.down_step = 'DOWN_STEP 必须在 1~255 之间'
  }
  if (!Number.isInteger(cfg.hysteresis) || cfg.hysteresis < 0 || cfg.hysteresis > 50) {
    errs.hysteresis = 'HYSTERESIS 必须在 0~50°C 之间'
  }

  for (const ch of CHANNEL_DEFS) {
    const pts = rpmView.curves[ch.key]
    const field = `curves.${ch.key}`
    if (!pts || pts.length === 0) continue

    for (let i = 0; i < pts.length; i++) {
      const pt = pts[i]
      if (!Number.isInteger(pt.temp) || pt.temp < 0 || pt.temp > 150) {
        errs[field] = `${ch.confKey} 第 ${i + 1} 点温度需为 0~150 整数`
        break
      }
      if (!Number.isInteger(pt.rpm) || pt.rpm < MIN_TARGET_RPM || pt.rpm > MAX_TARGET_RPM) {
        errs[field] = `${ch.confKey} 第 ${i + 1} 点转速需在 ${MIN_TARGET_RPM}~${MAX_TARGET_RPM} RPM 之间`
        break
      }
      if (i > 0 && pt.temp <= pts[i - 1].temp) {
        errs[field] = `${ch.confKey} 温度必须严格升序（第 ${i + 1} 点 ${pt.temp}°C ≤ 第 ${i} 点 ${pts[i - 1].temp}°C）`
        break
      }
    }
  }

  return errs
}
