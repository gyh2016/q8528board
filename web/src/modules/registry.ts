import type { RouteRecordRaw } from 'vue-router'
import type { SystemModules } from '../api/types'

export interface BoardModuleDef {
  id: 'overview' | 'fan' | 'logs' | 'leds' | 'hardware'
  capabilityKey: keyof SystemModules
  label: string
  shortLabel: string
  path: string
  phase: 1 | 2
  implemented: boolean
}

/**
 * Configuration-driven module registry.
 * Phase 1 activates overview, fan, and logs; Phase 2+ modules (leds, hardware)
 * automatically appear in navigation once implemented and enabled by /api/v1/system/info.
 */
export const BOARD_MODULES: BoardModuleDef[] = [
  {
    id: 'overview',
    capabilityKey: 'telemetry',
    label: '监控概览',
    shortLabel: '概览',
    path: '/',
    phase: 1,
    implemented: true,
  },
  {
    id: 'fan',
    capabilityKey: 'fan',
    label: '风扇与温控',
    shortLabel: '温控',
    path: '/fan',
    phase: 1,
    implemented: true,
  },
  {
    id: 'logs',
    capabilityKey: 'fan',
    label: '温控日志',
    shortLabel: '日志',
    path: '/logs',
    phase: 1,
    implemented: true,
  },
  // Phase 2 hardware & LED modules
  {
    id: 'leds',
    capabilityKey: 'leds',
    label: '灯光控制',
    shortLabel: '灯光',
    path: '/leds',
    phase: 2,
    implemented: true,
  },
  {
    id: 'hardware',
    capabilityKey: 'hardware',
    label: '硬件信息',
    shortLabel: '硬件',
    path: '/hardware',
    phase: 2,
    implemented: true,
  },
]

export function getActiveModules(modules: SystemModules | null | undefined): BoardModuleDef[] {
  return BOARD_MODULES.filter((m) => {
    if (!m.implemented) return false
    if (!modules) return true
    return modules[m.capabilityKey]?.enabled ?? false
  })
}

export const APP_ROUTES: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'overview',
    component: () => import('../views/OverviewView.vue'),
  },
  {
    path: '/fan',
    name: 'fan',
    component: () => import('../views/FanControlView.vue'),
  },
  {
    path: '/leds',
    name: 'leds',
    component: () => import('../views/LedsView.vue'),
  },
  {
    path: '/hardware',
    name: 'hardware',
    component: () => import('../views/HardwareView.vue'),
  },
  {
    path: '/logs',
    name: 'logs',
    component: () => import('../views/LogsView.vue'),
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: '/',
  },
]
