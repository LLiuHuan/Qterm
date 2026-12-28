export const SYNC_QR_MAX_BYTES = 8 * 1024 * 1024
export const SYNC_QR_MAX_PIXELS = 16_000_000

export const SYNC_INVITE_CODE_PATTERN = /^QTSYNC-[0-9A-F]{8}-[A-Z2-7]{26}$/

export function parseSyncInviteCode(value: string): string {
  const code = value.trim().toUpperCase()
  if (!SYNC_INVITE_CODE_PATTERN.test(code)) throw new Error('sync_qr_invalid_code')
  return code
}

export async function decodeSyncQrImage(file: Blob): Promise<string> {
  if (file.size > SYNC_QR_MAX_BYTES) throw new Error('sync_qr_image_too_large')

  const bitmap: ImageBitmap | HTMLImageElement =
    typeof globalThis.createImageBitmap === 'function' ? await createImageBitmap(file) : await loadImageFallback(file)
  try {
    const width = 'naturalWidth' in bitmap ? bitmap.naturalWidth : bitmap.width
    const height = 'naturalHeight' in bitmap ? bitmap.naturalHeight : bitmap.height
    if (width <= 0 || height <= 0) throw new Error('sync_qr_image_unreadable')
    const pixels = width * height
    if (pixels > SYNC_QR_MAX_PIXELS) throw new Error('sync_qr_image_too_large')
    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const context = canvas.getContext('2d', { willReadFrequently: true })
    if (!context) throw new Error('sync_qr_image_unreadable')
    context.drawImage(bitmap, 0, 0)
    const image = context.getImageData(0, 0, width, height)
    const { default: jsQR } = await import('jsqr')
    let data = ''
    try {
      data = jsQR(image.data, image.width, image.height)?.data ?? ''
    } catch {
      throw new Error('sync_qr_decode_failed')
    }
    if (!data) throw new Error('sync_qr_not_found')
    return data
  } finally {
    if ('close' in bitmap) bitmap.close()
  }
}

export async function decodeSyncInviteQrImage(file: Blob): Promise<string> {
  return parseSyncInviteCode(await decodeSyncQrImage(file))
}

async function loadImageFallback(file: Blob): Promise<HTMLImageElement> {
  const url = URL.createObjectURL(file)
  try {
    const image = await new Promise<HTMLImageElement>((resolve, reject) => {
      const element = new Image()
      element.onload = () => resolve(element)
      element.onerror = () => reject(new Error('sync_qr_image_unreadable'))
      element.src = url
    })
    return image
  } finally {
    URL.revokeObjectURL(url)
  }
}
