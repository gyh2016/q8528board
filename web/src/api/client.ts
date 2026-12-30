import type {
  ApiErrorPayload,
  FanConfig,
  FanConfigResponse,
  FanConfigRPMView,
  FanLogsResponse,
  FanTestRequest,
  FanTestStatus,
  SaveFanConfigResponse,
  SpeedUnit,
  SystemInfo,
  TelemetrySnapshot,
} from './types'

export class ApiError extends Error {
  status: number
  code: string
  field?: string

  constructor(status: number, payload: ApiErrorPayload) {
    super(payload.message)
    this.status = status
    this.code = payload.code
    this.field = payload.field
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  })

  if (!resp.ok) {
    let payload: ApiErrorPayload = {
      code: 'HTTP_ERROR',
      message: `请求失败 (${resp.status})`,
    }
    try {
      const parsed = await resp.json()
      if (parsed?.error?.message) {
        payload = parsed.error
      }
    } catch {
      // keep generic error
    }
    throw new ApiError(resp.status, payload)
  }

  return (await resp.json()) as T
}

export function fetchSystemInfo(): Promise<SystemInfo> {
  return requestJSON<SystemInfo>('/api/v1/system/info')
}

export function fetchCurrentTelemetry(): Promise<TelemetrySnapshot> {
  return requestJSON<TelemetrySnapshot>('/api/v1/telemetry/current')
}

export async function fetchTelemetryHistory(windowSec = 900): Promise<TelemetrySnapshot[]> {
  const res = await requestJSON<{ items: TelemetrySnapshot[] }>(
    `/api/v1/telemetry/history?window=${encodeURIComponent(windowSec)}`,
  )
  return res.items ?? []
}

export function fetchFanConfig(): Promise<FanConfigResponse> {
  return requestJSON<FanConfigResponse>('/api/v1/fan/config')
}

export interface SaveFanConfigOptions {
  inputUnit?: SpeedUnit
  rpmView?: FanConfigRPMView
  expectedMtime?: number
}

export function saveFanConfig(
  cfg: FanConfig,
  options?: SaveFanConfigOptions,
): Promise<SaveFanConfigResponse> {
  const payload: Record<string, unknown> = { ...cfg }
  if (options?.expectedMtime !== undefined) {
    payload.expected_mtime = options.expectedMtime
  }
  if (options?.inputUnit === 'rpm' && options.rpmView) {
    payload.input_unit = 'rpm'
    payload.fixed_rpm = options.rpmView.fixed_rpm
    payload.min_rpm = options.rpmView.min_rpm
    payload.max_rpm = options.rpmView.max_rpm
    payload.curves_rpm = options.rpmView.curves
  } else {
    payload.input_unit = 'pwm'
  }
  return requestJSON<SaveFanConfigResponse>('/api/v1/fan/config', {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

export function fetchFanTest(): Promise<FanTestStatus> {
  return requestJSON<FanTestStatus>('/api/v1/fan/test')
}

export function startFanTest(req: FanTestRequest): Promise<FanTestStatus> {
  return requestJSON<FanTestStatus>('/api/v1/fan/test', {
    method: 'POST',
    body: JSON.stringify(req),
  })
}

export function stopFanTest(): Promise<FanTestStatus> {
  return requestJSON<FanTestStatus>('/api/v1/fan/test', {
    method: 'DELETE',
  })
}

export function fetchFanLogs(lines = 100, afterOffset?: number): Promise<FanLogsResponse> {
  const params = new URLSearchParams({ lines: String(lines) })
  if (afterOffset !== undefined) {
    params.set('after_offset', String(afterOffset))
  }
  return requestJSON<FanLogsResponse>(`/api/v1/fan/logs?${params.toString()}`)
}
