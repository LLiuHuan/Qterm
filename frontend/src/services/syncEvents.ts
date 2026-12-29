import { hasWailsRuntime } from './runtime'

export const SYNC_RESULT_EVENT = 'qterm:sync-result'

export function connectSyncResult(handler: (conflicts: number | null) => void): () => void {
  let disposed = false
  let stop: (() => void) | undefined
  void import('@wailsio/runtime')
    .then(({ Events }) => {
      if (disposed || !hasWailsRuntime()) return
      stop = Events.On(SYNC_RESULT_EVENT, (event: { data?: { conflicts?: unknown } }) => {
        const count = event.data?.conflicts
        handler(typeof count === 'number' && Number.isSafeInteger(count) && count >= 0 ? count : null)
      })
    })
    .catch(() => {})
  return () => {
    disposed = true
    stop?.()
  }
}
