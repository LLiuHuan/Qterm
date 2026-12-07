const visibleOverlays = new Set<string>()

type OverlayStateListener = (sessionId: string, visible: boolean) => void

const listeners = new Set<OverlayStateListener>()

export function setConnectionOverlayVisible(sessionId: string, visible: boolean): void {
  if (!sessionId) return
  const current = visibleOverlays.has(sessionId)
  if (current === visible) return
  if (visible) visibleOverlays.add(sessionId)
  else visibleOverlays.delete(sessionId)
  for (const listener of [...listeners]) listener(sessionId, visible)
}

export function isConnectionOverlayVisible(sessionId: string): boolean {
  return visibleOverlays.has(sessionId)
}

export function subscribeConnectionOverlayState(listener: OverlayStateListener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
