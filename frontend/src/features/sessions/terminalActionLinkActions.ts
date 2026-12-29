import { toast } from '../../services/toast'
import { translate } from '../../locales'
import { writeClipboardText } from '../../services/clipboard'
import { openExternalUrl } from '../../services/externalLink'
import { terminalFileLinkTarget, type TerminalActionLink } from './terminalActionLinks'

export type TerminalActionLinkActionId =
  | 'openUrl'
  | 'copyUrl'
  | 'copyHostPort'
  | 'copySshCommand'
  | 'openInBrowser'
  | 'copyIpv4'
  | 'copyArchive'
  | 'openFile'
  | 'copyFilePath'

export interface TerminalActionLinkActionContext {
  openFile?: (link: TerminalActionLink) => void | Promise<void>
}

export interface TerminalActionLinkAction {
  id: TerminalActionLinkActionId

  labelKey: string
  run(): Promise<void>
}

async function copyWithToast(text: string, successKey: string): Promise<void> {
  try {
    await writeClipboardText(text)
    toast.success(translate(successKey))
  } catch {
    toast.error(translate('shell.terminal.copyFailed'))
  }
}

export async function copyTerminalFilePath(linkText: string): Promise<void> {
  const target = terminalFileLinkTarget(linkText)
  await copyWithToast(target?.path ?? linkText, 'shell.terminal.actionLinkCopyFilePath')
}

export function splitTerminalHostPort(text: string): { host: string; port: string } | null {
  const separator = text.lastIndexOf(':')
  if (separator <= 0 || separator === text.length - 1) return null
  const host = text.slice(0, separator)
  const port = text.slice(separator + 1)

  if (!host || host.includes(':')) return null
  if (!/^\d{1,5}$/.test(port)) return null
  const portNumber = Number(port)
  if (portNumber < 1 || portNumber > 65535) return null
  return { host, port }
}

export function terminalHostPortSshCommand(text: string): string | null {
  const parsed = splitTerminalHostPort(text)
  if (!parsed) return null
  return `ssh ${parsed.host} -p ${parsed.port}`
}

function browserUrlFor(text: string, port?: string): string {
  return port ? `http://${text}:${port}` : `http://${text}`
}

export function terminalActionLinkActions(
  link: TerminalActionLink,
  context: TerminalActionLinkActionContext = {},
): TerminalActionLinkAction[] {
  switch (link.kind) {
    case 'url':
      return [
        {
          id: 'openUrl',
          labelKey: 'shell.terminal.actionLinkMenuOpenUrl',
          run: () => openExternalUrl(link.text),
        },
        {
          id: 'copyUrl',
          labelKey: 'shell.terminal.actionLinkMenuCopyUrl',
          run: () => copyWithToast(link.text, 'shell.terminal.copySuccess'),
        },
      ]
    case 'hostPort': {
      const parsed = splitTerminalHostPort(link.text)
      const sshCommand = terminalHostPortSshCommand(link.text)
      return [
        {
          id: 'copyHostPort',
          labelKey: 'shell.terminal.actionLinkMenuCopyHostPort',
          run: () => copyWithToast(link.text, 'shell.terminal.actionLinkCopyHostPort'),
        },
        ...(sshCommand
          ? [
              {
                id: 'copySshCommand' as const,
                labelKey: 'shell.terminal.actionLinkMenuCopySshCommand',
                run: () => copyWithToast(sshCommand, 'shell.terminal.copySuccess'),
              },
            ]
          : []),
        {
          id: 'openInBrowser',
          labelKey: 'shell.terminal.actionLinkMenuOpenInBrowser',
          run: () => openExternalUrl(parsed ? browserUrlFor(parsed.host, parsed.port) : browserUrlFor(link.text)),
        },
      ]
    }
    case 'ipv4':
      return [
        {
          id: 'copyIpv4',
          labelKey: 'shell.terminal.actionLinkMenuCopyIpv4',
          run: () => copyWithToast(link.text, 'shell.terminal.actionLinkCopyIpv4'),
        },
        {
          id: 'openInBrowser',
          labelKey: 'shell.terminal.actionLinkMenuOpenInBrowser',
          run: () => openExternalUrl(browserUrlFor(link.text)),
        },
      ]
    case 'archive':
      return [
        {
          id: 'copyArchive',
          labelKey: 'shell.terminal.actionLinkMenuCopyArchive',
          run: () => copyWithToast(link.text, 'shell.terminal.actionLinkCopyArchive'),
        },
      ]
    case 'file':
      return [
        {
          id: 'openFile',
          labelKey: 'shell.terminal.actionLinkMenuOpenFile',
          run: async () => {
            if (context.openFile) {
              await context.openFile(link)
            } else {
              await copyTerminalFilePath(link.text)
            }
          },
        },
        {
          id: 'copyFilePath',
          labelKey: 'shell.terminal.actionLinkMenuCopyFilePath',
          run: () => copyTerminalFilePath(link.text),
        },
      ]
    default:
      return [
        {
          id: 'copyArchive',
          labelKey: 'shell.terminal.actionLinkMenuCopyArchive',
          run: () => copyWithToast(link.text, 'shell.terminal.actionLinkCopyArchive'),
        },
      ]
  }
}

export function hasTerminalActionLinkMenu(link: TerminalActionLink): boolean {
  return terminalActionLinkActions(link).length > 1
}

export async function runTerminalActionLinkAction(
  link: TerminalActionLink,
  actionId: TerminalActionLinkActionId,
  context: TerminalActionLinkActionContext = {},
): Promise<void> {
  const action = terminalActionLinkActions(link, context).find((candidate) => candidate.id === actionId)
  if (!action) return
  await action.run()
}

export async function activateTerminalActionLink(
  link: TerminalActionLink,
  context: TerminalActionLinkActionContext = {},
): Promise<void> {
  if (link.kind === 'file') {
    if (context.openFile) {
      await context.openFile(link)
    } else {
      await copyTerminalFilePath(link.text)
    }
    return
  }
  if (link.kind === 'url') {
    await openExternalUrl(link.text)
    return
  }
  const messageKey =
    link.kind === 'ipv4'
      ? 'shell.terminal.actionLinkCopyIpv4'
      : link.kind === 'hostPort'
        ? 'shell.terminal.actionLinkCopyHostPort'
        : 'shell.terminal.actionLinkCopyArchive'
  await copyWithToast(link.text, messageKey)
}
