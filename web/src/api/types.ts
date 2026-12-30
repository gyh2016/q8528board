export type FanMode = 'auto' | 'fixed' | 'ec'
export type SpeedUnit = 'rpm' | 'pwm'

export type CurveChannelKey =
  | 'cpu_pkg'
  | 'sys'
  | 'cpu_max'
  | 'case'
  | 'hdd_max'
  | 'nvme_max'

export interface CurvePoint {
  temp: number
  pwm: number
}

export interface CurvePointRPM {
  temp: number
  rpm: number
  pwm?: number
}

export interface FanCurves {
  cpu_pkg: CurvePoint[]
  sys: CurvePoint[]
  cpu_max: CurvePoint[]
  case: CurvePoint[]
  hdd_max: CurvePoint[]
  nvme_max: CurvePoint[]
}

export interface FanCurvesRPM {
  cpu_pkg: CurvePointRPM[]
  sys: CurvePointRPM[]
  cpu_max: CurvePointRPM[]
  case: CurvePointRPM[]
  hdd_max: CurvePointRPM[]
  nvme_max: CurvePointRPM[]
}

export interface CalibrationPoint {
  pwm: number
  rpm: number
}

export interface CalibrationInfo {
  min_rpm: number
  max_rpm: number
  min_pwm: number
  max_pwm: number
  points: CalibrationPoint[]
  raw_measured: CalibrationPoint[]
}

export interface FanConfigRPMView {
  fixed_rpm: number
  min_rpm: number
  max_rpm: number
  curves: FanCurvesRPM
}

export type FanTestPhase = 'idle' | 'waiting_host' | 'ramping' | 'running'

export interface FanTestStatus {
  active: boolean
  phase?: FanTestPhase
  target_rpm?: number
  target_pwm?: number
  duration_sec?: number
  expected_apply_sec?: number
  remaining_sec?: number
  started_at?: number
  applied_at?: number
  expires_at?: number
  apply_timed_out?: boolean
  restored_mtime?: number
  label?: string
  log_cursor?: number
  restore_error?: string
}

export interface FanTestRequest {
  rpm?: number
  pwm?: number
  duration_sec?: number
  label?: string
}

export interface FanConfig {
  mode: FanMode
  fixed_pwm: number
  interval: number
  disk_interval: number
  min_pwm: number
  max_pwm: number
  down_step: number
  hysteresis: number
  curves: FanCurves
}

export interface FanConfigMeta {
  mtime: number
  writable: boolean
}

export type HostBackupSyncCode =
  | 'unknown'
  | 'synced'
  | 'skipped_identical'
  | 'warn_dir_missing'
  | 'warn_sync_failed'

export interface HostBackupStatus {
  status: HostBackupSyncCode
  ok: boolean
  message: string
  line?: string
}

export interface FanConfigResponse extends FanConfig {
  meta: FanConfigMeta
  calibration: CalibrationInfo
  rpm_view: FanConfigRPMView
  test: FanTestStatus
  host_backup: HostBackupStatus
}

export interface SaveFanConfigResponse {
  saved: boolean
  mtime: number
  expected_reload_sec: number
  log_cursor: number
  applied_config: FanConfig
  rpm_view: FanConfigRPMView
}

export interface Temperatures {
  cpu_pkg: number | null
  cpu_cores: number[]
  cpu_max: number | null
  sys: number | null
  case: number | null
  hdd_max: number | null
  nvme_max: number | null
}

export interface FanTelemetry {
  rpm: number | null
  pwm: number | null
  pwm_percent: number | null
  pwm_enable: number | null
  control_mode: 'host_script' | 'ec_auto' | 'unknown'
  fault: boolean | null
}

export interface CPUTelemetry {
  package_throttle_count: number | null
}

export interface TelemetrySnapshot {
  ts: number
  temperatures: Temperatures
  fan: FanTelemetry
  cpu: CPUTelemetry
}

export interface ModuleStatus {
  enabled: boolean
  ready?: boolean
  writable?: boolean
}

export interface SystemModules {
  telemetry: ModuleStatus
  fan: ModuleStatus
  leds: ModuleStatus
  hardware: ModuleStatus
  disks: ModuleStatus
  buttons: ModuleStatus
}

export interface SensorCapabilities {
  coretemp_detected: boolean
  qnap8528_hwmon_detected: boolean
  fan_fault_supported: boolean
  pwm_enable_supported: boolean
  throttle_count_supported: boolean
  fan_log_readable: boolean
}

export interface SystemInfo {
  app: string
  version: string
  mode: 'live' | 'mock' | string
  poll_interval_ms: number
  history_window_sec: number
  modules: SystemModules
  sensors: SensorCapabilities
}

export interface FanLogsResponse {
  available: boolean
  offset: number
  lines: string[]
}

export interface FanConfigUpdatedEvent {
  mtime: number
  mode: FanMode
}

export interface FanLogAppendEvent {
  offset: number
  lines: string[]
}

export interface ApiErrorPayload {
  code: string
  message: string
  field?: string
}
