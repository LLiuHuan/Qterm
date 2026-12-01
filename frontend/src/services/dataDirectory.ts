import type { DataDirectoryEntry, DataDirectoryInfo } from '../../bindings/changeme/internal/app/models'
import { errorMessage } from './errors'

export interface DataDirectoryGateway {
  get(): Promise<DataDirectoryInfo>
  reveal(path: string): Promise<void>
}

export const EMPTY_DATA_DIRECTORY: DataDirectoryInfo = {
  path: '',
  kind: 'default',
  portable: false,
  redirected: false,
  keyFile: '',
  entries: [],
}

function hasDesktopRuntime(): boolean {
  return Boolean((window as Window & { _wails?: { environment?: { OS?: string } } })._wails?.environment?.OS)
}

export function dataDirectoryAvailable(): boolean {
  return hasDesktopRuntime()
}

function normalizeEntries(value: unknown): DataDirectoryEntry[] {
  if (!Array.isArray(value)) return []
  return value.flatMap((item): DataDirectoryEntry[] => {
    if (!item || typeof item !== 'object') return []
    const record = item as Record<string, unknown>
    const name = typeof record.name === 'string' ? record.name : ''
    const path = typeof record.path === 'string' ? record.path : ''
    if (!name || !path) return []
    return [{ name, path, present: record.present === true }]
  })
}

export function normalizeDataDirectory(value: unknown): DataDirectoryInfo {
  if (!value || typeof value !== 'object') return { ...EMPTY_DATA_DIRECTORY }
  const record = value as Record<string, unknown>
  return {
    path: typeof record.path === 'string' ? record.path : '',
    kind: typeof record.kind === 'string' ? record.kind : 'default',
    portable: record.portable === true,
    redirected: record.redirected === true,
    markerPath: typeof record.markerPath === 'string' && record.markerPath ? record.markerPath : undefined,
    keyFile: typeof record.keyFile === 'string' ? record.keyFile : '',
    entries: normalizeEntries(record.entries),
  }
}

const wailsGateway: DataDirectoryGateway = {
  async get() {
    const service = await import('../../bindings/changeme/internal/app/service')
    return normalizeDataDirectory(await service.DataDirectory())
  },
  async reveal(path: string) {
    const service = await import('../../bindings/changeme/internal/app/service')
    const opened = await service.RevealDataDirectory(path)
    if (!opened) throw new Error('dataDirectory.revealFailed')
  },
}

const memoryGateway: DataDirectoryGateway = {
  async get() {
    return { ...EMPTY_DATA_DIRECTORY, entries: [] }
  },
  async reveal() {
    throw new Error('dataDirectory.unavailable')
  },
}

export const dataDirectory: DataDirectoryGateway = hasDesktopRuntime() ? wailsGateway : memoryGateway

export function describeDataDirectoryError(error: unknown, fallback: string): string {
  return errorMessage(error, fallback)
}
