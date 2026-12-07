export interface Event {
  sessionId: string

  seq: number

  at: number
  stage: Stage
  status: Status

  hopIndex: number

  label?: string

  detail?: string

  durationMs?: number
}

export enum Stage {
  $zero = '',

  StageSession = 'session',

  StageRoute = 'route',

  StageProxy = 'proxy',

  StageTCP = 'tcp',

  StageHostKey = 'hostkey',

  StageAuth = 'auth',

  StagePTY = 'pty',

  StageShell = 'shell',

  StageSFTP = 'sftp',
}

export enum Status {
  $zero = '',

  StatusStarted = 'started',

  StatusOK = 'ok',

  StatusFailed = 'failed',

  StatusWaiting = 'waiting',

  StatusSkipped = 'skipped',
}
