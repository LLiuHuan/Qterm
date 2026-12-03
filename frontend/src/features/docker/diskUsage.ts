import type { DockerDiskUsageEntry } from '../../services/docker'

export interface DockerDiskUsageState {
  entries: DockerDiskUsageEntry[]

  loading: boolean

  failed: boolean

  available: boolean
}

export function emptyDiskUsageState(): DockerDiskUsageState {
  return { entries: [], loading: false, failed: false, available: false }
}
