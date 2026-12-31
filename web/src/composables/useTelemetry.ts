import { ref } from 'vue'
import {
  fetchCurrentTelemetry,
  fetchDisks,
  fetchFanTest,
  fetchLEDs,
  fetchTelemetryHistory,
} from '../api/client'
import type {
  DisksSnapshot,
  FanConfigUpdatedEvent,
  FanLogAppendEvent,
  FanTestStatus,
  LEDSnapshot,
  TelemetrySnapshot,
} from '../api/types'

export type ConnectionState = 'connecting' | 'connected' | 'reconnecting'

const MAX_POINTS = 600

const latest = ref<TelemetrySnapshot | null>(null)
const history = ref<TelemetrySnapshot[]>([])
const connectionState = ref<ConnectionState>('connecting')
const lastConfigEvent = ref<FanConfigUpdatedEvent | null>(null)
const activeFanTest = ref<FanTestStatus>({ active: false })
const ledSnapshot = ref<LEDSnapshot | null>(null)
const disksSnapshot = ref<DisksSnapshot | null>(null)

type LogListener = (evt: FanLogAppendEvent) => void
type ConfigListener = (evt: FanConfigUpdatedEvent) => void
type TestListener = (evt: FanTestStatus) => void

const logListeners = new Set<LogListener>()
const configListeners = new Set<ConfigListener>()
const testListeners = new Set<TestListener>()

let started = false
let eventSource: EventSource | null = null

export function setFanTestStatus(st: FanTestStatus) {
  activeFanTest.value = st
  testListeners.forEach((fn) => fn(st))
}

export function setLEDSnapshot(snap: LEDSnapshot) {
  ledSnapshot.value = snap
}

export function setDisksSnapshot(snap: DisksSnapshot) {
  disksSnapshot.value = snap
}

function pushSnapshot(snap: TelemetrySnapshot) {
  latest.value = snap
  const arr = history.value
  if (arr.length > 0 && arr[arr.length - 1].ts === snap.ts) {
    arr[arr.length - 1] = snap
    return
  }
  const next = [...arr, snap]
  if (next.length > MAX_POINTS) {
    next.splice(0, next.length - MAX_POINTS)
  }
  history.value = next
}

async function initStream() {
  if (started) return
  started = true
  connectionState.value = 'connecting'

  try {
    const [items, testSt, ledSt, diskSt] = await Promise.all([
      fetchTelemetryHistory(900),
      fetchFanTest().catch(() => ({ active: false } as FanTestStatus)),
      fetchLEDs().catch(() => null),
      fetchDisks().catch(() => null),
    ])
    activeFanTest.value = testSt
    if (ledSt) ledSnapshot.value = ledSt
    if (diskSt) disksSnapshot.value = diskSt
    if (items.length > 0) {
      history.value = items.slice(-MAX_POINTS)
      latest.value = items[items.length - 1]
    } else {
      const cur = await fetchCurrentTelemetry()
      pushSnapshot(cur)
    }
  } catch {
    // SSE loop will populate once backend is reachable
  }

  connectSSE()
}

function connectSSE() {
  if (typeof EventSource === 'undefined') return
  if (eventSource) {
    eventSource.close()
  }

  const es = new EventSource('/api/v1/events')
  eventSource = es

  es.onopen = () => {
    connectionState.value = 'connected'
  }

  es.onerror = () => {
    connectionState.value = 'reconnecting'
  }

  es.addEventListener('telemetry', (e) => {
    connectionState.value = 'connected'
    try {
      const snap = JSON.parse((e as MessageEvent).data) as TelemetrySnapshot
      pushSnapshot(snap)
    } catch {
      // ignore malformed frame
    }
  })

  es.addEventListener('fan_config_updated', (e) => {
    try {
      const evt = JSON.parse((e as MessageEvent).data) as FanConfigUpdatedEvent
      lastConfigEvent.value = evt
      configListeners.forEach((fn) => fn(evt))
    } catch {
      // ignore
    }
  })

  es.addEventListener('fan_log_append', (e) => {
    try {
      const evt = JSON.parse((e as MessageEvent).data) as FanLogAppendEvent
      logListeners.forEach((fn) => fn(evt))
    } catch {
      // ignore
    }
  })

  es.addEventListener('fan_test_updated', (e) => {
    try {
      const st = JSON.parse((e as MessageEvent).data) as FanTestStatus
      setFanTestStatus(st)
    } catch {
      // ignore
    }
  })

  es.addEventListener('led_updated', (e) => {
    try {
      const snap = JSON.parse((e as MessageEvent).data) as LEDSnapshot
      ledSnapshot.value = snap
    } catch {
      // ignore
    }
  })

  es.addEventListener('disks_updated', (e) => {
    try {
      const snap = JSON.parse((e as MessageEvent).data) as DisksSnapshot
      disksSnapshot.value = snap
    } catch {
      // ignore
    }
  })
}

export function onFanLogAppend(fn: LogListener): () => void {
  logListeners.add(fn)
  return () => logListeners.delete(fn)
}

export function onFanConfigUpdated(fn: ConfigListener): () => void {
  configListeners.add(fn)
  return () => configListeners.delete(fn)
}

export function onFanTestUpdated(fn: TestListener): () => void {
  testListeners.add(fn)
  return () => testListeners.delete(fn)
}

export function useTelemetry() {
  if (!started) {
    void initStream()
  }

  return {
    latest,
    history,
    connectionState,
    lastConfigEvent,
    activeFanTest,
    ledSnapshot,
    disksSnapshot,
  }
}
