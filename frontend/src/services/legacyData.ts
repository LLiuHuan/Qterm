import { createRuntimeGateway, hasWailsRuntime } from './runtime'

export type LegacyDataMode = '' | 'pending' | 'imported' | 'adopted' | 'skipped'

export interface LegacyDataStatus {
  available: boolean

  pending: boolean

  staged: boolean
  dataRoot: string
  legacyRoot: string
  totalSize: number
  mode: LegacyDataMode

  redirected: boolean
}

export interface LegacyDataGateway {
  status(): Promise<LegacyDataStatus>

  import(): Promise<LegacyDataStatus>

  adopt(): Promise<LegacyDataStatus>

  skip(): Promise<LegacyDataStatus>
  subscribe(listener: (status: LegacyDataStatus) => void): () => void
}

const EMPTY_STATUS: LegacyDataStatus = {
  available: false,
  pending: false,
  staged: false,
  dataRoot: '',
  legacyRoot: '',
  totalSize: 0,
  mode: '',
  redirected: false,
}

function toStringValue(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function toNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

function toMode(value: unknown): LegacyDataMode {
  const mode = toStringValue(value)
  return mode === 'pending' || mode === 'imported' || mode === 'adopted' || mode === 'skipped' ? mode : ''
}

export function normalizeStatus(value: unknown): LegacyDataStatus {
  if (!value || typeof value !== 'object') return { ...EMPTY_STATUS }
  const source = value as Record<string, unknown>
  return {
    available: source.available === true,
    pending: source.pending === true,
    staged: source.staged === true,
    dataRoot: toStringValue(source.dataRoot),
    legacyRoot: toStringValue(source.legacyRoot),
    totalSize: toNumber(source.totalSize),
    mode: toMode(source.mode),
    redirected: source.redirected === true,
  }
}

const wailsGateway: LegacyDataGateway = {
  async status() {
    const { LegacyDataState } = await import('../../bindings/changeme/internal/app/service')
    return normalizeStatus(await LegacyDataState())
  },
  async import() {
    const { LegacyDataImport } = await import('../../bindings/changeme/internal/app/service')
    return normalizeStatus(await LegacyDataImport())
  },
  async adopt() {
    const { LegacyDataAdopt } = await import('../../bindings/changeme/internal/app/service')
    return normalizeStatus(await LegacyDataAdopt())
  },
  async skip() {
    const { LegacyDataSkip } = await import('../../bindings/changeme/internal/app/service')
    return normalizeStatus(await LegacyDataSkip())
  },
  subscribe(listener) {
    if (!hasWailsRuntime()) return () => {}
    let stop: (() => void) | undefined
    let cancelled = false
    void import('@wailsio/runtime').then(({ Events }) => {
      if (cancelled) return
      stop = Events.On('legacyData:status', (event: { data?: unknown }) => {
        listener(normalizeStatus(event?.data))
      })
    })
    return () => {
      cancelled = true
      stop?.()
    }
  },
}

const memoryGateway: LegacyDataGateway = {
  async status() {
    return { ...EMPTY_STATUS }
  },
  async import() {
    throw new Error('legacydata.portableOnly')
  },
  async adopt() {
    throw new Error('legacydata.portableOnly')
  },
  async skip() {
    throw new Error('legacydata.portableOnly')
  },
  subscribe() {
    return () => {}
  },
}

export function legacyDataAvailable(): boolean {
  return hasWailsRuntime()
}

export const legacyData: LegacyDataGateway = createRuntimeGateway(
  () => wailsGateway,
  () => memoryGateway,
)
