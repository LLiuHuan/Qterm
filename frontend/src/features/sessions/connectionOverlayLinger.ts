import { ref, type Ref } from 'vue'

export const CONNECTION_OVERLAY_LINGER_MS = 1000

export interface ConnectionOverlayLinger {
  active: Ref<boolean>

  start: () => void

  cancel: () => void
}

export function createConnectionOverlayLinger(delayMs: number = CONNECTION_OVERLAY_LINGER_MS): ConnectionOverlayLinger {
  const active = ref(false)
  let timer: ReturnType<typeof setTimeout> | null = null

  function cancel(): void {
    if (timer !== null) {
      clearTimeout(timer)
      timer = null
    }
    active.value = false
  }

  function start(): void {
    cancel()
    active.value = true
    timer = setTimeout(() => {
      timer = null
      active.value = false
    }, delayMs)
  }

  return { active, start, cancel }
}
