// eslint-disable-next-line no-control-regex -- ANSI 序列剥离必须匹配 ESC（\u001b）与 BEL（\u0007）
const ANSI_PATTERN = /\u001b\[[0-9;?]*[ -/]*[@-~]|\u001b\][^\u0007]*\u0007/g

const MISSING_COMMAND_PATTERNS = [
  /\b(?:trz|tsz|trzsz)(?:\.exe)?\s*:\s*(?:command\s+)?not found\b/iu,

  /\bcommand not found:\s*(?:trz|tsz|trzsz)\b/iu,

  /\b(?:trz|tsz|trzsz)(?:\.exe)?'?\s+is not recognized as an internal or external command/iu,

  /['"]?(?:trz|tsz|trzsz)(?:\.exe)?['"]?\s*不是内部或外部命令/u,
]

export function detectMissingTrzszCommand(tail: string): boolean {
  if (!tail) return false
  const plain = tail.replace(ANSI_PATTERN, '')
  return MISSING_COMMAND_PATTERNS.some((pattern) => pattern.test(plain))
}
