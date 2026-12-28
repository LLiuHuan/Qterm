import { TargetKind, type Status } from '../../../bindings/changeme/internal/backup/models'

export const DEVICE_NAME_MAX_BYTES = 64
export const MAX_GIST_RETENTION_KEEP = 100
export const MAX_RETENTION_KEEP = 365
export const DEFAULT_RETENTION_KEEP = 10
export const DEFAULT_ONEDRIVE_NAMESPACE = 'default'
export const CLOUD_TOKEN_MAX_BYTES = 4096
export const CLOUD_REFRESH_TOKEN_MAX_BYTES = 16384
export const CLOUD_ROOT_MAX_BYTES = 512
export const CLOUD_ROOT_SEGMENT_MAX_BYTES = 128
export const DEFAULT_ALIYUN_DRIVE_TYPE = 'resource'
export const ALIYUN_DRIVE_TYPES = ['default', 'resource', 'backup'] as const
export type AliyunDriveType = (typeof ALIYUN_DRIVE_TYPES)[number]
export const DEFAULT_ONEDRIVE_POLL_SECONDS = 5
export const MIN_ONEDRIVE_POLL_SECONDS = 1
export const MAX_ONEDRIVE_POLL_SECONDS = 60

export type DeviceNameErrorKey =
  'settings.backup.validation.deviceNameTooLong' | 'settings.backup.validation.deviceNameInvalid'

export type DeviceNameValidation = { valid: true } | { valid: false; key: DeviceNameErrorKey }

export function isWellFormedString(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index)
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(index + 1)
      if (!(next >= 0xdc00 && next <= 0xdfff)) return false
      index += 1
    } else if (code >= 0xdc00 && code <= 0xdfff) {
      return false
    }
  }
  return true
}

export function hasControlChar(value: string): boolean {
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0
    if (code <= 0x1f || (code >= 0x7f && code <= 0x9f)) return true
  }
  return false
}

export function utf8ByteLength(value: string): number {
  let bytes = 0
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0
    if (code <= 0x7f) bytes += 1
    else if (code <= 0x7ff) bytes += 2
    else if (code <= 0xffff) bytes += 3
    else bytes += 4
  }
  return bytes
}

export function validateDeviceNameInput(raw: string): DeviceNameValidation {
  const value = raw.trim()
  if (value.length === 0) return { valid: true }
  if (!isWellFormedString(value) || hasControlChar(value)) {
    return { valid: false, key: 'settings.backup.validation.deviceNameInvalid' }
  }
  if (utf8ByteLength(value) > DEVICE_NAME_MAX_BYTES) {
    return { valid: false, key: 'settings.backup.validation.deviceNameTooLong' }
  }
  return { valid: true }
}

export function normalizeOneDriveNamespace(raw: string): string {
  const value = raw.trim()
  return value === '' ? DEFAULT_ONEDRIVE_NAMESPACE : value
}

export function isValidOneDriveClientId(raw: string): boolean {
  const value = raw.trim()
  return value.length >= 1 && value.length <= 128 && /^[A-Za-z0-9._-]+$/.test(value)
}

export function isValidOneDriveNamespace(raw: string): boolean {
  return /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(normalizeOneDriveNamespace(raw))
}

export function isValidCloudIdentifier(raw: string): boolean {
  const value = raw.trim()
  return value.length >= 1 && value.length <= 128 && /^[A-Za-z0-9_-]+$/.test(value)
}

export function isValidCloudSecret(raw: string, maxBytes = CLOUD_TOKEN_MAX_BYTES): boolean {
  const value = raw.trim()
  if (value.length === 0) return false
  if (!isWellFormedString(value) || hasControlChar(value)) return false
  return utf8ByteLength(value) <= maxBytes
}

export function normalizeCloudRoot(raw: string): string {
  return raw.trim().replace(/^\/+|\/+$/g, '')
}

export function isValidCloudRoot(raw: string): boolean {
  const root = normalizeCloudRoot(raw)
  if (root.length === 0) return true
  if (root.length > CLOUD_ROOT_MAX_BYTES) return false
  if (root.startsWith('/') || root.endsWith('/')) return false
  return root.split('/').every((segment) => {
    if (segment.length === 0 || segment.length > CLOUD_ROOT_SEGMENT_MAX_BYTES) return false
    if (segment === '.' || segment === '..') return false
    return /^[A-Za-z0-9._-]+$/.test(segment)
  })
}

export function normalizeAliyunDriveType(raw: string): string {
  const value = raw.trim().toLowerCase()
  return value === '' ? DEFAULT_ALIYUN_DRIVE_TYPE : value
}

export function isValidAliyunDriveType(raw: string): boolean {
  return (ALIYUN_DRIVE_TYPES as readonly string[]).includes(normalizeAliyunDriveType(raw))
}

export function canReuseGoogleDriveCredential(
  status: Pick<Status, 'configured' | 'targetKind' | 'googleDriveTokenConfigured' | 'googleDriveClientId'>,
  clientId: string,
): boolean {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetGoogleDrive &&
    status.googleDriveTokenConfigured === true &&
    value.length > 0 &&
    value === (status.googleDriveClientId ?? '').trim()
  )
}

export function canReuseAliyunDriveCredential(
  status: Pick<Status, 'configured' | 'targetKind' | 'aliyunDriveTokenConfigured' | 'aliyunDriveClientId'>,
  clientId: string,
): boolean {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetAliyunDrive &&
    status.aliyunDriveTokenConfigured === true &&
    value.length > 0 &&
    value === (status.aliyunDriveClientId ?? '').trim()
  )
}

export function canReuseDropboxCredential(
  status: Pick<Status, 'configured' | 'targetKind' | 'dropboxTokenConfigured' | 'dropboxClientId'>,
  clientId: string,
): boolean {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetDropbox &&
    status.dropboxTokenConfigured === true &&
    value.length > 0 &&
    value === (status.dropboxClientId ?? '').trim()
  )
}

export function canReusePan123Credential(
  status: Pick<Status, 'configured' | 'targetKind' | 'pan123TokenConfigured' | 'pan123ClientId'>,
  clientId: string,
) {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetPan123 &&
    status.pan123TokenConfigured === true &&
    value.length > 0 &&
    value === (status.pan123ClientId ?? '').trim()
  )
}

export function canReuseYandexDiskCredential(
  status: Pick<Status, 'configured' | 'targetKind' | 'yandexDiskTokenConfigured' | 'yandexDiskClientId'>,
  clientId: string,
) {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetYandexDisk &&
    status.yandexDiskTokenConfigured === true &&
    value.length > 0 &&
    value === (status.yandexDiskClientId ?? '').trim()
  )
}

export function isValidS3VirtualHostEndpoint(raw: string): boolean {
  const value = raw.trim()
  if (!value) return false
  let url: URL
  try {
    url = new URL(value)
  } catch {
    return false
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return false
  if (url.username || url.password || url.search || url.hash) return false
  if (url.pathname !== '/' && url.pathname !== '') return false
  const host = url.hostname.replace(/^\[|\]$/g, '')
  if (!host || host.includes('%') || host.length > 253) return false
  if (host.includes(':') || /^\d{1,3}(?:\.\d{1,3}){3}$/.test(host)) return false
  const labels = host.split('.')
  if (labels.length < 2) return false
  return labels.every(
    (label) => label.length > 0 && label.length <= 63 && /^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$/.test(label),
  )
}

export function isValidCloudClientId(raw: string): boolean {
  return isValidOneDriveClientId(raw)
}

export function maxRetentionKeepForTarget(kind: TargetKind | string): number {
  return kind === TargetKind.TargetGitHubGist ? MAX_GIST_RETENTION_KEEP : MAX_RETENTION_KEEP
}

export function canReuseOneDriveToken(
  status: Pick<Status, 'configured' | 'targetKind' | 'oneDriveTokenConfigured' | 'oneDriveClientId'>,
  clientId: string,
): boolean {
  const value = clientId.trim()
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetOneDrive &&
    status.oneDriveTokenConfigured === true &&
    value.length > 0 &&
    value === (status.oneDriveClientId ?? '').trim()
  )
}

export function canReuseGitHubToken(
  status: Pick<Status, 'configured' | 'targetKind' | 'gitHubTokenConfigured'>,
): boolean {
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetGitHubGist &&
    status.gitHubTokenConfigured === true
  )
}

export function canReuseGiteeToken(
  status: Pick<Status, 'configured' | 'targetKind' | 'giteeTokenConfigured'>,
): boolean {
  return (
    status.configured === true &&
    status.targetKind === TargetKind.TargetGiteeSnippet &&
    status.giteeTokenConfigured === true
  )
}

export function normalizePollIntervalSeconds(value: number, fallback = DEFAULT_ONEDRIVE_POLL_SECONDS): number {
  if (!Number.isFinite(value)) return fallback
  const seconds = Math.ceil(value)
  if (seconds < MIN_ONEDRIVE_POLL_SECONDS) return MIN_ONEDRIVE_POLL_SECONDS
  if (seconds > MAX_ONEDRIVE_POLL_SECONDS) return MAX_ONEDRIVE_POLL_SECONDS
  return seconds
}

export function formatCountdown(remainingMs: number): string {
  const totalSeconds = Math.max(0, Math.floor(remainingMs / 1000))
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
}

export function safeHttpUrl(raw: string): string | null {
  try {
    const url = new URL(raw)
    if (url.protocol !== 'https:' && url.protocol !== 'http:') return null
    return url.toString()
  } catch {
    return null
  }
}

export function isValidGitRepoUrl(value: string): boolean {
  const raw = value.trim()
  if (!raw || raw.length > 2048 || /\s/.test(raw)) return false
  try {
    const url = new URL(raw)
    if (url.protocol !== 'https:' || !url.hostname || url.username || url.password || url.search || url.hash)
      return false
    if (!url.pathname || url.pathname === '/' || raw.endsWith('/')) return false
    return !url.pathname.split('/').some((seg) => seg === '.' || seg === '..' || seg.includes('\\'))
  } catch {
    return false
  }
}

export function isValidGitRepoBranch(value: string): boolean {
  const branch = value.trim()
  if (!branch || branch.length > 128 || branch.startsWith('-') || branch.endsWith('.') || branch.endsWith('/'))
    return false
  if (branch.includes('..') || branch.includes('//') || branch.endsWith('.lock')) return false
  return branch.split('/').every((seg) => {
    if (!seg || seg.startsWith('.') || seg.endsWith('.') || seg.endsWith('.lock')) return false
    return /^[A-Za-z0-9._-]+$/.test(seg)
  })
}

export function isValidGitRepoUsername(value: string): boolean {
  return /^[\x21-\x39\x3b-\x7e]{1,128}$/.test(value.trim())
}

export function normalizeGitRepoBranch(value: string): string {
  return value.trim() || 'main'
}

export function normalizeGitRepoUsername(value: string): string {
  return value.trim() || 'x-access-token'
}

export function canReuseGitRepoCredential(
  status: Pick<
    Status,
    'configured' | 'targetKind' | 'gitRepoTokenConfigured' | 'gitRepoUrl' | 'gitRepoBranch' | 'gitRepoUsername'
  >,
  repoUrl: string,
  branch: string,
  username: string,
): boolean {
  if (!status || status.configured !== true || status.targetKind !== TargetKind.TargetGitRepo) return false
  if (status.gitRepoTokenConfigured !== true) return false
  const normalizeUrl = (v: string): string => v.trim().replace(/\/+$/, '')
  return (
    normalizeUrl(repoUrl) === normalizeUrl(status.gitRepoUrl ?? '') &&
    normalizeGitRepoBranch(branch) === normalizeGitRepoBranch(status.gitRepoBranch ?? '') &&
    normalizeGitRepoUsername(username) === normalizeGitRepoUsername(status.gitRepoUsername ?? '')
  )
}
