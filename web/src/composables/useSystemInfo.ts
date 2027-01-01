import { computed, ref } from 'vue'
import { fetchSystemInfo } from '../api/client'
import type { SystemInfo } from '../api/types'

const systemInfo = ref<SystemInfo | null>(null)
const loading = ref(false)
const error = ref<string | null>(null)

let loadedOnce = false

async function refresh() {
  loading.value = true
  error.value = null
  try {
    const info = await fetchSystemInfo()
    systemInfo.value = info
    loadedOnce = true
    const model = info.device?.model?.trim()
    if (model && typeof document !== 'undefined') {
      document.title = `Q8528Board · ${model} EC 硬件监控面板`
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : '无法连接后端服务'
  } finally {
    loading.value = false
  }
}

export function useSystemInfo() {
  if (!loadedOnce && !loading.value) {
    void refresh()
  }

  const isMock = computed(() => systemInfo.value?.mode === 'mock')
  const fanWritable = computed(() => systemInfo.value?.modules.fan.writable ?? true)
  const deviceModel = computed(() => systemInfo.value?.device?.model?.trim() || 'QNAP')
  const backplaneModel = computed(() => systemInfo.value?.device?.backplane_model?.trim() || '')

  return {
    systemInfo,
    loading,
    error,
    isMock,
    fanWritable,
    deviceModel,
    backplaneModel,
    refresh,
  }
}
