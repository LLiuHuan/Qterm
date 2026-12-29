type DiagnosticsListener = (message: unknown) => void

interface DiagnosticsChannel {
  readonly hasSubscribers: boolean
  subscribe(listener: DiagnosticsListener): void
  unsubscribe(listener: DiagnosticsListener): void
  publish(message?: unknown): void
}

function createChannel(): DiagnosticsChannel {
  return {
    hasSubscribers: false,
    subscribe() {},
    unsubscribe() {},
    publish() {},
  }
}

export function channel(_name: string): DiagnosticsChannel {
  void _name
  return createChannel()
}

export function tracingChannel(_name: string): DiagnosticsChannel & {
  traceSync<T>(fn: () => T): T
  tracePromise<T>(fn: () => Promise<T>): Promise<T>
  traceCallback<T extends (...args: never[]) => unknown>(fn: T): T
} {
  void _name
  return {
    ...createChannel(),
    traceSync<T>(fn: () => T): T {
      return fn()
    },
    tracePromise<T>(fn: () => Promise<T>): Promise<T> {
      return fn()
    },
    traceCallback<T extends (...args: never[]) => unknown>(fn: T): T {
      return fn
    },
  }
}
