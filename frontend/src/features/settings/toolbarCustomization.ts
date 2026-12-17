import { reactive } from 'vue'
import type { Component } from 'vue'
import {
  Activity,
  AppWindow,
  Braces,
  Eye,
  FolderOpen,
  FolderPlus,
  FolderUp,
  Gauge,
  History,
  KeyRound,
  Layers,
  LocateFixed,
  LockKeyhole,
  Network,
  Palette,
  PanelLeft,
  PlugZap,
  RefreshCw,
  Route,
  Server,
  Settings,
  Sparkles,
  SquareTerminal,
  Sun,
  Terminal,
  Trash2,
  Undo2,
  Upload,
} from '@lucide/vue'
import { DockerIcon, ExportIcon, ImportIcon } from '../../components/common/icon'
import type { ToolbarId, ToolbarVisibility } from './settingsStore'

export interface ToolbarItemDefinition {
  id: string

  labelKey: string

  icon: Component
}

const WINDOW_ITEMS: readonly ToolbarItemDefinition[] = [
  { id: 'navigation', labelKey: 'appearance.toolbar.item.navigation', icon: PanelLeft },
  { id: 'newTerminal', labelKey: 'shell.toolbar.newTerminal', icon: SquareTerminal },
  { id: 'localTerminal', labelKey: 'shell.toolbar.localTerminal', icon: Terminal },
  { id: 'importConfig', labelKey: 'shell.importConfig.title', icon: ImportIcon },
  { id: 'exportConfig', labelKey: 'shell.exportConfig.title', icon: ExportIcon },
  { id: 'temporaryConnection', labelKey: 'shell.toolbar.temporaryConnection', icon: PlugZap },
  { id: 'sftp', labelKey: 'shell.toolbar.sftp', icon: FolderOpen },
  { id: 'newWindow', labelKey: 'shell.toolbar.newWindow', icon: AppWindow },
  { id: 'globalAi', labelKey: 'shell.aiChat.globalEntry', icon: Sparkles },
  { id: 'lock', labelKey: 'shell.toolbar.lock', icon: LockKeyhole },
  { id: 'theme', labelKey: 'appearance.toolbar.item.theme', icon: Sun },
  { id: 'settings', labelKey: 'shell.toolbar.settings', icon: Settings },
]

const TERMINAL_ITEMS: readonly ToolbarItemDefinition[] = [
  { id: 'resources', labelKey: 'shell.toolRail.resources', icon: Activity },
  { id: 'snippets', labelKey: 'shell.toolRail.snippets', icon: Braces },
  { id: 'sftp', labelKey: 'shell.toolRail.sftp', icon: FolderOpen },
  { id: 'docker', labelKey: 'shell.docker.title', icon: DockerIcon },
  { id: 'tmux', labelKey: 'shell.tmux.title', icon: Layers },
  { id: 'tunnels', labelKey: 'shell.toolRail.tunnels', icon: Route },
  { id: 'otp', labelKey: 'shell.toolRail.otp', icon: KeyRound },
  { id: 'processes', labelKey: 'shell.monitor.tabProcesses', icon: Gauge },
  { id: 'netconns', labelKey: 'shell.monitor.net.title', icon: Network },
  { id: 'services', labelKey: 'shell.services.title', icon: Server },
  { id: 'ai', labelKey: 'shell.aiChat.title', icon: Sparkles },
  { id: 'history', labelKey: 'shell.toolRail.history', icon: History },
  { id: 'themes', labelKey: 'shell.toolRail.theme', icon: Palette },
]

const SFTP_ITEMS: readonly ToolbarItemDefinition[] = [
  { id: 'parentDirectory', labelKey: 'sftp.ui.parentDirectory', icon: Undo2 },
  { id: 'refresh', labelKey: 'sftp.ui.refreshDirectory', icon: RefreshCw },
  { id: 'toggleHidden', labelKey: 'sftp.ui.showHidden', icon: Eye },
  { id: 'directoryFollow', labelKey: 'sftp.ui.directoryFollowEnable', icon: LocateFixed },
  { id: 'uploadFile', labelKey: 'sftp.ui.uploadFile', icon: Upload },
  { id: 'uploadFolder', labelKey: 'sftp.ui.uploadFolder', icon: FolderUp },
  { id: 'createFolder', labelKey: 'sftp.ui.createFolder', icon: FolderPlus },
  { id: 'delete', labelKey: 'sftp.ui.deleteSelected', icon: Trash2 },
]

export const TOOLBAR_ITEMS: Record<ToolbarId, readonly ToolbarItemDefinition[]> = {
  window: WINDOW_ITEMS,
  terminal: TERMINAL_ITEMS,
  sftp: SFTP_ITEMS,
}

export const toolbarVisibility = reactive<ToolbarVisibility>({})

export function applyToolbarVisibility(value: ToolbarVisibility | undefined): void {
  for (const key of Object.keys(toolbarVisibility) as ToolbarId[]) {
    if (!value || !(key in value)) delete toolbarVisibility[key]
  }
  if (!value) return
  for (const key of Object.keys(value) as ToolbarId[]) {
    const ids = value[key]
    if (!ids || ids.length === 0) {
      delete toolbarVisibility[key]
      continue
    }
    toolbarVisibility[key] = [...ids]
  }
}

export function isToolbarItemVisible(toolbar: ToolbarId, itemId: string): boolean {
  const hidden = toolbarVisibility[toolbar]
  return !hidden || !hidden.includes(itemId)
}

export function toolbarItemCount(toolbar: ToolbarId): { enabled: number; total: number } {
  const total = TOOLBAR_ITEMS[toolbar].length
  const hidden = toolbarVisibility[toolbar]
  const hiddenCount = hidden ? hidden.filter((id) => TOOLBAR_ITEMS[toolbar].some((item) => item.id === id)).length : 0
  return { enabled: total - hiddenCount, total }
}
