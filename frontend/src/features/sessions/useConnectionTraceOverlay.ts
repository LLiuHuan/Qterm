import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import type { SessionState } from '../../services/sessions'
import { setConnectionOverlayVisible } from './connectionOverlay'
import { claimConnectionOverlay, isConnectionOverlayOwner, releaseConnectionOverlay } from './connectionOverlayFocus'
import { createConnectionOverlayLinger, type ConnectionOverlayLinger } from './connectionOverlayLinger'
import { shouldAutoOpenOverlayOnAttempt, shouldShowConnectionOverlay } from './connectionOverlayVisibility'

export interface ConnectionTraceOverlaySources {
  sessionId: () => string
  state: () => SessionState | string
  active: () => boolean
  silentReconnect: () => boolean
  sessionReady: () => boolean
  available: () => boolean
}

export interface ConnectionTraceOverlayHooks {
  onSessionChange?: (sessionId: string, previousId: string) => void

  onReadyChange?: (ready: boolean, wasReady: boolean) => void
}

export interface ConnectionTraceOverlay {
  panelOpen: Ref<boolean>

  logOpen: Ref<boolean>

  attemptReady: Ref<boolean>

  dismissed: Ref<boolean>

  linger: ConnectionOverlayLinger

  visible: ComputedRef<boolean>

  modalVisible: ComputedRef<boolean>

  dismiss: () => void

  reopen: () => void
}

export function useConnectionTraceOverlay(
  sources: ConnectionTraceOverlaySources,
  hooks: ConnectionTraceOverlayHooks = {},
): ConnectionTraceOverlay {
  const panelOpen = ref(false)
  const logOpen = ref(false)
  const dismissed = ref(false)
  const attemptReady = ref(false)
  const linger = createConnectionOverlayLinger()

  const visible = computed(() =>
    shouldShowConnectionOverlay({
      available: sources.available(),
      state: sources.state(),
      attemptReady: attemptReady.value,
      sessionReady: sources.sessionReady(),
      dismissed: dismissed.value,
      panelOpen: panelOpen.value,
      lingerActive: linger.active.value,
      silent: sources.silentReconnect(),
    }),
  )
  const modalVisible = computed(() => visible.value && isConnectionOverlayOwner(sources.sessionId()))

  function dismiss(): void {
    linger.cancel()
    panelOpen.value = false
    dismissed.value = true
  }

  function reopen(): void {
    linger.cancel()
    dismissed.value = false
    panelOpen.value = true
    logOpen.value = false
    claimConnectionOverlay(sources.sessionId())
  }

  watch(
    () => [visible.value, sources.active()] as const,
    ([wants, active]) => {
      const sessionId = sources.sessionId()
      if (!wants) {
        releaseConnectionOverlay(sessionId)
        return
      }
      if (active) claimConnectionOverlay(sessionId)
    },
    { immediate: true },
  )

  watch(
    () => [sources.sessionId(), modalVisible.value] as const,
    ([sessionId, modal], previous) => {
      if (previous && previous[0] && previous[0] !== sessionId) {
        setConnectionOverlayVisible(previous[0], false)
      }
      setConnectionOverlayVisible(sessionId, modal)
    },
    { immediate: true },
  )

  function syncAttemptOpen(): void {
    const state = sources.state()
    if (state === 'connected') {
      attemptReady.value = true
      return
    }
    if (state !== 'connecting' && state !== 'authenticating') return
    attemptReady.value = false
    if (!shouldAutoOpenOverlayOnAttempt({ state, silent: sources.silentReconnect() })) return

    dismissed.value = false
    linger.cancel()
    panelOpen.value = true
    logOpen.value = false
  }

  watch(() => [sources.state(), sources.silentReconnect()] as const, syncAttemptOpen, { immediate: true })

  watch(
    sources.sessionReady,
    (ready, wasReady) => {
      if (ready) {
        attemptReady.value = true
        hooks.onReadyChange?.(true, wasReady === true)

        if (sources.available() && !dismissed.value) {
          panelOpen.value = false
          linger.start()
        } else {
          linger.cancel()
        }
        return
      }
      if (wasReady) {
        panelOpen.value = false
        linger.cancel()
      }
      hooks.onReadyChange?.(false, wasReady === true)
    },
    { immediate: true },
  )

  watch(
    () => sources.sessionId(),
    (sessionId, previousId) => {
      if (!previousId || previousId === sessionId) return
      attemptReady.value = false
      dismissed.value = false
      panelOpen.value = false
      logOpen.value = false
      linger.cancel()
      hooks.onSessionChange?.(sessionId, previousId)

      syncAttemptOpen()
    },
  )

  return { panelOpen, logOpen, attemptReady, dismissed, linger, visible, modalVisible, dismiss, reopen }
}
