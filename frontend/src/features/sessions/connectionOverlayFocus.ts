import { ref } from 'vue'

const connectionOverlayOwner = ref<string | null>(null)

export function claimConnectionOverlay(sessionId: string): void {
  if (connectionOverlayOwner.value === sessionId) return
  connectionOverlayOwner.value = sessionId
}

export function releaseConnectionOverlay(sessionId: string): void {
  if (connectionOverlayOwner.value !== sessionId) return
  connectionOverlayOwner.value = null
}

export function isConnectionOverlayOwner(sessionId: string): boolean {
  return connectionOverlayOwner.value === sessionId
}
