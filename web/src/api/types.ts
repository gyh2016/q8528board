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
  available: boolean
  source: 'preset_ts466c' | 'custom' | 'none' | string
  profile_name?: string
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
  target?: string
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

export interface ECTempChannel {
  id: string
  label: string
  temp_c: number
}

export interface FanChannel {
  id: string
  label: string
  rpm: number | null
  pwm?: number | null
  pwm_percent?: number | null
  pwm_enable?: number | null
  control_mode?: 'host_script' | 'ec_auto' | 'unknown'
  fault?: boolean | null
}

export interface Temperatures {
  cpu_pkg: number | null
  cpu_cores: number[]
  cpu_max: number | null
  sys: number | null
  case: number | null
  ec_temps?: ECTempChannel[]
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

export interface SystemTelemetry {
  cpu_usage_percent: number | null
  mem_usage_percent: number | null
  mem_used_mb: number | null
  mem_total_mb: number | null
  disk_read_mbs: number | null
  disk_write_mbs: number | null
}

export interface TelemetrySnapshot {
  ts: number
  temperatures: Temperatures
  fan: FanTelemetry
  fans?: FanChannel[]
  cpu: CPUTelemetry
  system?: SystemTelemetry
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
  cpu_sensor_driver?: string
  cpu_core_count?: number
  qnap8528_hwmon_detected: boolean
  fan_count?: number
  ec_temp_count?: number
  fan_fault_supported: boolean
  pwm_enable_supported: boolean
  throttle_count_supported: boolean
  fan_log_readable: boolean
}

export interface DeviceSummary {
  model: string
  mainboard_model?: string
  backplane_model?: string
}

export interface SystemInfo {
  app: string
  version: string
  mode: 'live' | 'mock' | string
  device?: DeviceSummary
  poll_interval_ms: number
  history_window_sec: number
  modules: SystemModules
  sensors: SensorCapabilities
}

export interface FanLogsResponse {
  available: boolean
  offset: number
  lines: string[]
  host_backup?: HostBackupStatus
}

export interface FanConfigUpdatedEvent {
  mtime: number
  mode: FanMode
}

export interface FanLogAppendEvent {
  offset: number
  lines: string[]
  host_backup?: HostBackupStatus
}

export interface ApiErrorPayload {
  code: string
  message: string
  field?: string
}

export interface VPDField {
  key: string
  label: string
  value: string
}

export interface FirmwareInfo {
  fw_version: string
  cpld_version: string
}

export interface HardwareInfo {
  available: boolean
  ec: FirmwareInfo
  mainboard: VPDField[]
  backplane: VPDField[]
  enclosure: VPDField[]
  other?: VPDField[]
  loaded_at: number
  cached: boolean
}

export type LEDKind = 'panel_brightness' | 'status' | 'usb' | 'hdd' | 'm2ssd' | 'other'

export interface LEDState {
  id: string
  node_name: string
  label: string
  kind: LEDKind
  brightness: number
  max_brightness: number
  trigger: string
  mode: string
  supported_modes: string[]
  has_bicolor: boolean
  has_timer: boolean
  delay_on_ms: number
  delay_off_ms: number
  default_blink_ms: number
  synced: boolean
}

export interface LEDSnapshot {
  available: boolean
  writable: boolean
  any_synced: boolean
  panel_brightness: number | null
  panel_max: number
  last_non_zero_brightness: number
  night_mode: boolean
  items: LEDState[]
}

export interface DiskReading {
  device: string
  kind: 'hdd' | 'nvme'
  model?: string
  temp_c: number | null
  standby: boolean
  source: string
}

export interface DisksSnapshot {
  available: boolean
  hdd_max: number | null
  nvme_max: number | null
  items: DiskReading[]
  poll_interval_sec: number
  smartctl_enabled: boolean
  sources: string[]
  warnings?: string[]
  updated_at: number
}
