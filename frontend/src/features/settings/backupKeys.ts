import { hasControlChar, isWellFormedString, utf8ByteLength } from './cloudBackup'

export const PASSWORD_MIN_RUNES = 12
export const PASSWORD_MAX_RUNES = 128
export const PASSWORD_MAX_BYTES = 512
export const PASSWORD_MIN_DISTINCT_RUNES = 5

export type PasswordErrorKey =
  | 'settings.backup.validation.newPasswordRequired'
  | 'settings.backup.validation.passwordTooShort'
  | 'settings.backup.validation.passwordTooLong'
  | 'settings.backup.validation.passwordTooWeak'
  | 'settings.backup.validation.passwordControl'
  | 'settings.backup.validation.passwordEdgeSpace'
  | 'settings.backup.validation.passwordNotWellFormed'
  | 'settings.backup.validation.passwordConfirmRequired'
  | 'settings.backup.validation.passwordMismatch'

export type PasswordValidation = { valid: true } | { valid: false; key: PasswordErrorKey }

export function validateBackupPassword(password: string): PasswordValidation {
  if (password.length === 0) return { valid: false, key: 'settings.backup.validation.newPasswordRequired' }
  if (!isWellFormedString(password)) {
    return { valid: false, key: 'settings.backup.validation.passwordNotWellFormed' }
  }
  if (utf8ByteLength(password) > PASSWORD_MAX_BYTES) {
    return { valid: false, key: 'settings.backup.validation.passwordTooLong' }
  }
  if (hasControlChar(password)) return { valid: false, key: 'settings.backup.validation.passwordControl' }
  const runes = Array.from(password)
  if (/^\s|\s$/u.test(password)) {
    return { valid: false, key: 'settings.backup.validation.passwordEdgeSpace' }
  }
  if (runes.length < PASSWORD_MIN_RUNES) return { valid: false, key: 'settings.backup.validation.passwordTooShort' }
  if (runes.length > PASSWORD_MAX_RUNES) return { valid: false, key: 'settings.backup.validation.passwordTooLong' }
  if (new Set(runes).size < PASSWORD_MIN_DISTINCT_RUNES) {
    return { valid: false, key: 'settings.backup.validation.passwordTooWeak' }
  }
  return { valid: true }
}

export function passwordConfirmError(password: string, confirmation: string): PasswordErrorKey | null {
  if (confirmation.length === 0) return 'settings.backup.validation.passwordConfirmRequired'
  if (confirmation !== password) return 'settings.backup.validation.passwordMismatch'
  return null
}
