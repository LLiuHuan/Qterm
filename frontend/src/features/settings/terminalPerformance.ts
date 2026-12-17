import { computed, ref } from 'vue'
import { loadSettings } from './settingsStore'

let bound: { terminalLowLatency?: boolean } | null = null

const detached = ref(loadSettings().terminalLowLatency === true)

export const terminalLowLatencyEnabled = computed(() => (bound ? bound.terminalLowLatency === true : detached.value))

export function bindTerminalPerformance(settings: { terminalLowLatency?: boolean }): void {
  bound = settings
  detached.value = settings.terminalLowLatency === true
}
