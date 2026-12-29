// eslint-disable-next-line @typescript-eslint/ban-ts-comment
// @ts-ignore: Unused imports
import * as ai$0 from '../ai/models.js'
// eslint-disable-next-line @typescript-eslint/ban-ts-comment
// @ts-ignore: Unused imports
import * as hostimport$0 from '../hostimport/models.js'
// eslint-disable-next-line @typescript-eslint/ban-ts-comment
// @ts-ignore: Unused imports
import * as mcpaccess$0 from '../mcpaccess/models.js'
// eslint-disable-next-line @typescript-eslint/ban-ts-comment
// @ts-ignore: Unused imports
import * as model$0 from '../model/models.js'

export interface AIBackgroundCommandResult {
  output: string
  exitCode: number
}

export interface AIChatInput {
  providerId: string
  type: ai$0.ProviderType
  baseUrl: string
  model: string
  messages: ai$0.Message[] | null

  contextText: string
}

export interface AIChatResult {
  reply: string

  errorKey?: string

  errorDetail?: string
}

export interface AIChatStreamPollResult {
  content: string

  reasoning: string
  usage?: AIUsage | null
  done: boolean
  errorKey?: string
  errorDetail?: string
}

export interface AIChatStreamResult {
  streamId: string
  errorKey?: string

  context: ai$0.ContextBreakdown
}

export interface AIConversationCompaction {
  compacted: boolean
  reason?: string
  summary?: string
  keptMessages?: ai$0.Message[] | null
  beforeBytes: number
  afterBytes: number
}

export interface AIModelListInput {
  providerId: string
  type: ai$0.ProviderType
  baseUrl: string
}

export interface AIProviderPreviewInput {
  providerId: string
  type: ai$0.ProviderType
  baseUrl: string
  model: string
  draftKey: string
}

export interface AIUsage {
  inputTokens?: number | null
  outputTokens?: number | null
  totalTokens?: number | null
  cacheReadTokens?: number | null
  cacheWriteTokens?: number | null
}

export interface AdHocSessionInput {
  protocol: string

  address: string
  username: string

  port: number

  password: string
}

export interface DataDirectoryEntry {
  name: string
  path: string
  present: boolean
}

export interface DataDirectoryInfo {
  path: string
  kind: string
  portable: boolean
  redirected: boolean
  markerPath?: string
  keyFile: string
  entries: DataDirectoryEntry[] | null
}

export interface DebugLogStatus {
  mode: string
  path: string
  sizeBytes: number
  limitBytes: number
  dropped: number
  present: boolean
}

export interface HostImportSourceInfo {
  id: string

  label: string

  defaultPath: string

  pathKind: string

  detected: boolean
}

export interface ImportHostsInput {
  entries: hostimport$0.Entry[] | null
}

export interface ImportHostsResult {
  created: number
  failed: number
}

export interface LegacyDataSnapshot {
  available: boolean

  pending: boolean

  staged: boolean

  dataRoot: string
  legacyRoot: string

  totalSize: number

  mode: string

  redirected: boolean
}

export interface MCPAccessHostOption {
  id: string
  name: string
  address: string
  protocol: string

  icon: string
}

export interface MCPAccessState {
  settings: mcpaccess$0.Settings
  audit: mcpaccess$0.AuditEntry[] | null
  hosts: MCPAccessHostOption[] | null
  tools: MCPAccessToolOption[] | null
  pending: mcpaccess$0.PendingApproval[] | null
}

export interface MCPAccessToolOption {
  name: string
  readOnly: boolean
}

export interface MCPHTTPSettings {
  enabled: boolean
  port: number
}

export interface MCPHTTPState {
  enabled: boolean
  running: boolean
  port: number
  endpoint: string
  token: string
  error?: string
}

export interface OpenSerialSessionInput {
  device: string

  baud: number
}

export interface RecordingDeleteResult {
  opaqueId: string
  alreadyDeleted: boolean
  tombstoneWritten: boolean
  tombstoneReused: boolean
  manifestDeleted: boolean
  objectsDeleted: number
  pendingCleanup: boolean
}

export interface RecordingDownloadResult {
  recording: model$0.TerminalRecording
  created: boolean
}

export interface RecordingSettings {
  configured: string

  effective: string

  default: string
}

export interface RecordingSyncConfigureInput {
  enabled: boolean
}

export interface RecordingSyncResult {
  uploaded: number
  skipped: number
  failed: number
  remaining: number
  remoteCount: number
  tombstones: number
}

export interface RecordingSyncStatus {
  version: number
  enabled: boolean
  e2eConfigured: boolean
  e2eEnabled: boolean
  e2eDeviceRevoked: boolean
  e2eReady: boolean
  targetKind?: string
  targetUnsupported: boolean
  targetMismatch: boolean
  deviceId?: string
  deviceName?: string
  uploaded: number
  remoteCount: number
  lastSyncAt?: string | null
  lastAttemptAt?: string | null
  lastErrorKey?: string
}

export interface RecordingUploadResult {
  recording: RemoteRecordingInfo
  created: boolean
}

export interface RemoteHistory {
  entries: RemoteHistoryEntry[] | null

  truncated: boolean

  home?: string
}

export interface RemoteHistoryEntry {
  shell: string

  command: string

  timestamp: number

  source: string
}

export interface RemoteRecordingInfo {
  opaqueId: string
  originalBytes: number
  createdAt: string
  startedAt: string
  endedAt: string
  hostName: string
  address: string
  note: string
}

export interface SerialPortInfo {
  name: string
}

export interface TrayMenuState {
  ready: boolean
  locked: boolean
  newLocalLabel: string
  showLabel: string
  settingsLabel: string
  quitLabel: string
}
