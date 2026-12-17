import type { SessionState } from '../../services/sessions'

export interface ConnectionOverlayVisibilityInput {
  available: boolean
  state: SessionState | string

  attemptReady: boolean
  sessionReady: boolean

  dismissed: boolean

  panelOpen: boolean

  lingerActive: boolean

  silent: boolean
}

export function shouldShowConnectionOverlay(input: ConnectionOverlayVisibilityInput): boolean {
  if (!input.available) return false

  if (input.state === 'closed' || input.state === 'closing') return false
  if (input.dismissed && !input.sessionReady) return false

  if (input.silent && !input.panelOpen) return false
  if (input.panelOpen || input.lingerActive) return true
  if (input.sessionReady) return false

  return !input.attemptReady
}

export function shouldAutoOpenOverlayOnAttempt(input: { state: SessionState | string; silent: boolean }): boolean {
  if (input.state !== 'connecting' && input.state !== 'authenticating') return false
  return !input.silent
}
