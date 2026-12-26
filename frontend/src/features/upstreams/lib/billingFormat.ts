/**
 * Exact decimal formatting and aggregation for upstream billing reconciliation.
 * All arithmetic stays on strings and BigInt so large values or small fractions
 * never pass through binary floating point.
 */

const SIGNED_DECIMAL_RE = /^-?(?:0|[1-9]\d*)(?:\.\d+)?$/

const CURRENCY_PREFIX: Record<string, string> = {
  USD: '$',
  CNY: '¥',
  EUR: '€',
  GBP: '£',
  JPY: '¥',
}

export function isSignedDecimal(value: unknown): value is string {
  return (
    typeof value === 'string' &&
    SIGNED_DECIMAL_RE.test(value) &&
    value.length <= 128
  )
}

interface DecimalParts {
  negative: boolean
  coefficient: bigint
  scale: number
}

function parseSigned(value: string): DecimalParts {
  const trimmed = value.trim()
  if (!isSignedDecimal(trimmed)) {
    throw new RangeError(`Invalid signed decimal: ${value}`)
  }
  const negative = trimmed.startsWith('-')
  const unsigned = negative ? trimmed.slice(1) : trimmed
  const [whole = '0', fraction = ''] = unsigned.split('.')
  const coefficient = BigInt(whole + fraction)
  return {
    negative: negative && coefficient !== 0n,
    coefficient,
    scale: fraction.length,
  }
}

function toSignedBigInt(parts: DecimalParts): bigint {
  return parts.negative ? -parts.coefficient : parts.coefficient
}

function renderSigned(value: bigint, scale: number): string {
  const negative = value < 0n
  const abs = negative ? -value : value
  if (scale <= 0) {
    return (negative ? '-' : '') + abs.toString()
  }
  const digits = abs.toString().padStart(scale + 1, '0')
  const whole = digits.slice(0, -scale)
  const fraction = digits.slice(-scale).replace(/0+$/, '')
  const body = fraction ? `${whole}.${fraction}` : whole
  return (negative && abs !== 0n ? '-' : '') + body
}

/** Exact decimal addition supporting negative values. */
export function addSignedDecimal(left: string, right: string): string {
  const a = parseSigned(left)
  const b = parseSigned(right)
  const scale = Math.max(a.scale, b.scale)
  const sum =
    toSignedBigInt(a) * 10n ** BigInt(scale - a.scale) +
    toSignedBigInt(b) * 10n ** BigInt(scale - b.scale)
  return renderSigned(sum, scale)
}

/** Returns -1 for negative, 0 for zero, 1 for positive without JS Number. */
export function signedDecimalSign(value: string | null): -1 | 0 | 1 {
  if (value === null) return 0
  const parsed = parseSigned(value)
  if (parsed.coefficient === 0n) return 0
  return parsed.negative ? -1 : 1
}

function groupThousands(whole: string): string {
  return whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

function formatMagnitude(
  coefficient: bigint,
  scale: number,
  minFractionDigits: number,
  maxFractionDigits: number
): string {
  let scaled = coefficient
  let effectiveScale = scale

  if (effectiveScale > maxFractionDigits) {
    const drop = effectiveScale - maxFractionDigits
    const divisor = 10n ** BigInt(drop)
    const half = divisor / 2n
    scaled = (scaled + half) / divisor
    effectiveScale = maxFractionDigits
  }

  const rawDigits = scaled.toString().padStart(effectiveScale + 1, '0')
  const whole = effectiveScale ? rawDigits.slice(0, -effectiveScale) : rawDigits
  let fraction = effectiveScale ? rawDigits.slice(-effectiveScale) : ''

  // Trim trailing zeros beyond minFractionDigits while keeping significant precision.
  while (fraction.length > minFractionDigits && fraction.endsWith('0')) {
    fraction = fraction.slice(0, -1)
  }
  if (fraction.length < minFractionDigits) {
    fraction = fraction.padEnd(minFractionDigits, '0')
  }

  const grouped = groupThousands(whole)
  return fraction ? `${grouped}.${fraction}` : grouped
}

function applyCurrency(
  signPrefix: string,
  magnitude: string,
  currency: string
): string {
  const code = currency.trim().toUpperCase()
  const symbol = CURRENCY_PREFIX[code]
  if (symbol) return `${signPrefix}${symbol}${magnitude}`
  if (code) return `${signPrefix}${magnitude} ${code}`
  return `${signPrefix}${magnitude}`
}

export interface BillingAmountOptions {
  signed?: boolean
  minFractionDigits?: number
  maxFractionDigits?: number
}

/**
 * Formats a decimal billing amount or balance string with currency symbol.
 * Null renders as an em dash. Preserves up to 6 significant decimal digits
 * by default while rounding half-up only beyond maxFractionDigits.
 */
export function formatBillingAmount(
  value: string | null,
  currency: string,
  options: BillingAmountOptions = {}
): string {
  if (value === null) return '—'
  const {
    signed = false,
    minFractionDigits = 2,
    maxFractionDigits = 6,
  } = options
  const parsed = parseSigned(value)
  const magnitude = formatMagnitude(
    parsed.coefficient,
    parsed.scale,
    minFractionDigits,
    maxFractionDigits
  )
  const isZeroAfterRounding = /^0(?:\.0+)?$/.test(magnitude.replaceAll(',', ''))
  let signPrefix = ''
  if (!isZeroAfterRounding) {
    if (parsed.negative) signPrefix = '-'
    else if (signed) signPrefix = '+'
  }
  return applyCurrency(signPrefix, magnitude, currency)
}

/** Exact raw string with currency for tooltips / title attributes. */
export function rawBillingAmountTitle(
  value: string | null,
  currency: string
): string {
  if (value === null) return ''
  const code = currency.trim().toUpperCase()
  return code ? `${value} ${code}` : value
}
