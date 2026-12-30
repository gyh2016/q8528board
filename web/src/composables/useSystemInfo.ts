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
    systemInfo.value = await fetchSystemInfo()
    loadedOnce = true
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
  const backupMounted = computed(() => systemInfo.value?.modules.fan.backup_mounted ?? false)

  return {
    systemInfo,
    loading,
    error,
    isMock,
    fanWritable,
    backupMounted,
    refresh,
  }
}
