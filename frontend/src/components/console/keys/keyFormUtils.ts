import { toDateTimeLocal } from '@/utils/format'
import { decimalToQuota } from '@/utils/quota'

export const KEY_NAME_MAX_BYTES = 50
export const MAX_BATCH_TOKEN_COUNT = 20

export type KeyExpiryPresetId = '1h' | '1d' | '7d' | '1m' | '1y'

export const KEY_EXPIRY_PRESETS: readonly KeyExpiryPresetId[] = [
  '1h',
  '1d',
  '7d',
  '1m',
  '1y',
]

const textEncoder = new TextEncoder()

export function utf8ByteLength(value: string): number {
  return textEncoder.encode(value).length
}

/** Computes a local datetime-local string offset from nowMs for key expiry presets. */
export function computeKeyExpiryPreset(
  preset: KeyExpiryPresetId,
  nowMs = Date.now()
): string {
  const d = new Date(nowMs)
  switch (preset) {
    case '1h':
      d.setHours(d.getHours() + 1)
      break
    case '1d':
      d.setDate(d.getDate() + 1)
      break
    case '7d':
      d.setDate(d.getDate() + 7)
      break
    case '1m':
      d.setMonth(d.getMonth() + 1)
      break
    case '1y':
      d.setFullYear(d.getFullYear() + 1)
      break
  }
  return toDateTimeLocal(Math.floor(d.getTime() / 1000))
}

/** Truncates a string on Unicode code-point boundaries so UTF-8 length <= maxBytes. */
export function truncateUtf8Bytes(value: string, maxBytes: number): string {
  if (maxBytes <= 0) return ''
  if (utf8ByteLength(value) <= maxBytes) return value
  let result = ''
  let used = 0
  for (const ch of value) {
    const size = utf8ByteLength(ch)
    if (used + size > maxBytes) break
    result += ch
    used += size
  }
  return result
}

const SUFFIX_ALPHABET = 'abcdefghijklmnopqrstuvwxyz0123456789'

export function generateBatchSuffix(length = 6): string {
  const bytes = new Uint8Array(length)
  if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
    crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < length; i++) {
      bytes[i] = Math.floor(Math.random() * 256)
    }
  }
  let out = ''
  for (let i = 0; i < length; i++) {
    out += SUFFIX_ALPHABET[bytes[i]! % SUFFIX_ALPHABET.length]
  }
  return out
}

/**
 * Builds a token name for batch creation while strictly enforcing the 50-byte
 * UTF-8 backend limit on every generated item.
 */
export function buildBatchTokenName(
  baseName: string,
  index: number,
  suffix = generateBatchSuffix()
): string {
  const trimmed = baseName.trim()
  if (index === 0) return trimmed
  const tail = `-${suffix}`
  const maxPrefixBytes = Math.max(0, KEY_NAME_MAX_BYTES - utf8ByteLength(tail))
  const prefix = truncateUtf8Bytes(trimmed || 'key', maxPrefixBytes)
  return `${prefix}${tail}`
}

export interface LoadedQuotaSnapshot {
  amount: string
  quota: number
}

export type QuotaParseResult =
  { ok: true; quota: number } | { ok: false; errorKey: string }

/**
 * Parses the token quota field according to the site's quota display mode.
 * - TOKENS mode: exact non-negative safe integer.
 * - USD/CNY/CUSTOM modes: exact USD decimal via decimalToQuota, preserving
 *   loadedQuota.quota verbatim when the user leaves the field untouched.
 */
export function parseTokenQuotaInput(
  raw: string,
  displayType: string,
  loadedQuota: LoadedQuotaSnapshot | null
): QuotaParseResult {
  if (loadedQuota && loadedQuota.amount === raw) {
    if (Number.isSafeInteger(loadedQuota.quota) && loadedQuota.quota >= 0) {
      return { ok: true, quota: loadedQuota.quota }
    }
    return { ok: false, errorKey: 'keys.quotaInvalid' }
  }
  const trimmed = raw.trim()
  if (displayType === 'TOKENS') {
    if (!trimmed) return { ok: true, quota: 0 }
    if (!/^\d+$/.test(trimmed)) {
      return { ok: false, errorKey: 'keys.quotaTokensInvalid' }
    }
    const parsed = Number(trimmed)
    if (!Number.isSafeInteger(parsed) || parsed < 0) {
      return { ok: false, errorKey: 'keys.quotaInvalid' }
    }
    return { ok: true, quota: parsed }
  }
  if (!trimmed) return { ok: true, quota: 0 }
  if (trimmed.startsWith('-')) {
    return { ok: false, errorKey: 'keys.quotaInvalid' }
  }
  try {
    const parsed = Number(decimalToQuota(trimmed))
    if (!Number.isSafeInteger(parsed) || parsed < 0) {
      return { ok: false, errorKey: 'keys.quotaInvalid' }
    }
    return { ok: true, quota: parsed }
  } catch {
    return { ok: false, errorKey: 'keys.quotaInvalid' }
  }
}
