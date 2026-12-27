import type {
  UpstreamAccount,
  UpstreamGroup,
  UpstreamKeyInput,
  UpstreamPlatform,
  UpstreamRemoteKey,
  UpstreamSiteMeta,
} from '@/api/upstreams'
import type { ChannelUpstreamRatio } from '@/api/channelUpstreamRatio'
import type { SelectOption } from '@/components/common/FilterSelect.vue'
import { isValidChannelRatio } from '@/utils/channelRatio'
import { isDecimal, multiplyDecimal } from '@/utils/decimal'
import { fromDateTimeLocal, toDateTimeLocal } from '@/utils/format'
import { utf8Bytes } from './upstreamText'

export const KEEP_GROUP = '__keep__'
export const NEWAPI_NAME_MAX_BYTES = 50
export const RATIO_FACTOR_PRESETS = ['1', '1.1', '1.2', '1.5'] as const
export const SUB2API_EXPIRY_DAY_PRESETS = [7, 30, 90] as const
export const NEWAPI_EXPIRY_DAY_PRESETS = [7, 30, 365] as const

export type ExpiryMode = 'keep' | 'never' | 'date' | 'days'
export type QuotaMode = 'keep' | 'unlimited' | 'limited'

export interface KeyForm {
  name: string
  /** NewAPI group name or Sub2API group ID text; '' = account default. */
  group: string
  expiryMode: ExpiryMode
  expiresAt: string
  days: string
  quotaMode: QuotaMode
  quota: string
}

export type KeyInputResult =
  | { input: UpstreamKeyInput }
  | { error: string; values?: Record<string, unknown> }

export type RatioPreviewSource =
  'channel_effective' | 'channel_manual' | 'group_estimate'

export type RatioPreviewResult =
  | {
      kind: 'computed'
      source: RatioPreviewSource
      upstream: string
      factor: string
      target: string
    }
  | {
      kind: 'out_of_range'
      source: RatioPreviewSource
      upstream: string
      factor: string
    }
  | { kind: 'auto' }
  | { kind: 'unknown' }

type Translate = (key: string, values?: Record<string, unknown>) => string

function parseDecimalParts(value: string): {
  coefficient: bigint
  scale: number
} {
  const [whole = '0', fraction = ''] = value.split('.')
  return { coefficient: BigInt(whole + fraction), scale: fraction.length }
}

function renderTrimmedDecimal(coefficient: bigint, scale: number): string {
  if (scale <= 0) return coefficient.toString()
  const digits = coefficient.toString().padStart(scale + 1, '0')
  return (
    `${digits.slice(0, -scale)}.${digits.slice(-scale)}`.replace(
      /\.?0+$/,
      ''
    ) || '0'
  )
}

/** Half-up decimal rounding for non-negative decimal strings (matches Go decimal.Round). */
export function roundDecimalHalfUp(value: string, places: number): string {
  const { coefficient, scale } = parseDecimalParts(value)
  if (scale <= places) return renderTrimmedDecimal(coefficient, scale)
  const drop = scale - places
  const divisor = 10n ** BigInt(drop)
  const rounded = (coefficient + divisor / 2n) / divisor
  return renderTrimmedDecimal(rounded, places)
}

function numberToDecimalString(value: number): string | null {
  if (!Number.isFinite(value) || value <= 0) return null
  const text = String(value)
  if (isDecimal(text)) return text
  const match = /^(\d+)(?:\.(\d+))?[eE]([+-]?\d+)$/.exec(text)
  if (!match) return null
  const digits = match[1]! + (match[2] ?? '')
  const exp = Number(match[3]) - (match[2]?.length ?? 0)
  if (exp >= 0) return digits + '0'.repeat(exp)
  const scale = -exp
  const padded = digits.padStart(scale + 1, '0')
  return (
    `${padded.slice(0, -scale)}.${padded.slice(-scale)}`.replace(
      /\.?0+$/,
      ''
    ) || '0'
  )
}

export function defaultKeyForm(
  platform: UpstreamPlatform,
  key: UpstreamRemoteKey | null
): KeyForm {
  return {
    name: key?.name ?? '',
    group: key ? KEEP_GROUP : '',
    expiryMode: key ? 'keep' : 'never',
    expiresAt: '',
    days: platform === 'sub2api' ? '30' : '',
    quotaMode: key ? 'keep' : 'unlimited',
    quota: '',
  }
}

export function expiryModes(
  platform: UpstreamPlatform,
  editing: boolean
): ExpiryMode[] {
  if (editing) return ['keep', 'never', 'date']
  return platform === 'sub2api' ? ['never', 'days'] : ['never', 'date']
}

export function quotaModes(editing: boolean): QuotaMode[] {
  return editing ? ['keep', 'unlimited', 'limited'] : ['unlimited', 'limited']
}

export function formatGroupOptionLabel(
  group: UpstreamGroup,
  t: Translate
): string {
  const parts: string[] = [group.name]
  if (group.ratio === 'auto') parts.push(t('upstreams.detail.ratioAuto'))
  else if (group.ratio) parts.push(`${group.ratio}×`)
  const main = parts.join(' · ')
  return group.platform ? `${main} (${group.platform})` : main
}

export function groupOptions(
  account: UpstreamAccount,
  editing: boolean,
  t: Translate
): SelectOption[] {
  const defaultLabel = account.site_meta.upstream_group
    ? t('upstreams.keyForm.defaultGroupNamed', {
        name: account.site_meta.upstream_group,
      })
    : t('upstreams.keyForm.defaultGroup')
  const first = editing
    ? { value: KEEP_GROUP, label: t('upstreams.keyForm.keepGroup') }
    : { value: '', label: defaultLabel }
  const groups =
    account.platform === 'sub2api'
      ? account.upstream_groups
          .filter((group) => group.id !== null)
          .map((group) => ({
            value: String(group.id),
            label: formatGroupOptionLabel(group, t),
          }))
      : account.upstream_groups.map((group) => ({
          value: group.name,
          label: formatGroupOptionLabel(group, t),
        }))
  return [first, ...groups]
}

/**
 * Resolves the upstream group metadata for an existing key or new key draft.
 * For Sub2API, an explicit group ID is matched strictly by ID (matching backend
 * CreateManagedChannel) and never falls back to a same-name group with a
 * different ID or to the account default group.
 */
export function resolveKeyGroup(
  account: UpstreamAccount,
  remoteKey: UpstreamRemoteKey | null,
  draftGroup = ''
): UpstreamGroup | null {
  if (account.platform === 'sub2api') {
    const id = remoteKey ? remoteKey.upstream_group_id : Number(draftGroup)
    if (Number.isInteger(id) && id > 0) {
      return account.upstream_groups.find((item) => item.id === id) ?? null
    }
    const name = remoteKey?.upstream_group || account.site_meta.upstream_group
    return name
      ? (account.upstream_groups.find((item) => item.name === name) ?? null)
      : null
  }
  const name = remoteKey
    ? remoteKey.upstream_group || account.site_meta.upstream_group
    : draftGroup && draftGroup !== KEEP_GROUP
      ? draftGroup
      : account.site_meta.upstream_group
  if (!name) return null
  return account.upstream_groups.find((item) => item.name === name) ?? null
}

const BOUNDED_RATIO_PATTERN =
  /^([+-]?)(?:(\d+)(?:\.(\d*))?|\.(\d+))(?:[eE]([+-]?\d+))?$/
const INT32_MIN = -2147483648n
const INT32_MAX = 2147483647n

/**
 * Mirrors backend model.ParseBoundedRatio + IsPositive():
 * - accepts plain decimals and scientific notation with len <= 64;
 * - parses exact decimal digits without JS Number conversion;
 * - enforces shopspring/decimal Exponent() within [-18, 18] and value > 0;
 * - returns a canonical plain decimal string for exact arithmetic.
 */
export function normalizeBoundedPositiveRatio(raw: string): string | null {
  if (raw.length === 0 || raw.length > 64) return null
  const match = BOUNDED_RATIO_PATTERN.exec(raw)
  if (!match) return null
  const [, sign, whole = '', frac1 = '', frac2 = '', expText] = match
  if (sign === '-') return null
  const fraction = frac1 || frac2
  let expInt = 0n
  if (expText !== undefined) {
    expInt = BigInt(expText)
    if (expInt < INT32_MIN || expInt > INT32_MAX) return null
  }
  const exp = expInt - BigInt(fraction.length)
  if (exp < -18n || exp > 18n) return null
  const coefficient = BigInt(whole + fraction)
  if (coefficient <= 0n) return null
  const expNum = Number(exp)
  if (expNum >= 0) return coefficient.toString() + '0'.repeat(expNum)
  return renderTrimmedDecimal(coefficient, -expNum)
}

function evaluateBoundedRatio(
  source: RatioPreviewSource,
  upstreamRaw: string,
  factorRaw: string
): RatioPreviewResult {
  const upstream = normalizeBoundedPositiveRatio(upstreamRaw)
  const factor = factorRaw.trim()
  if (!upstream || !isValidChannelRatio(factor)) {
    return { kind: 'unknown' }
  }
  // Mirror backend upstreamTargetRatio: round(upstream * factor, 8) before checking (0, 1000].
  const rounded = roundDecimalHalfUp(multiplyDecimal(upstream, factor), 8)
  if (!isValidChannelRatio(rounded)) {
    return { kind: 'out_of_range', source, upstream, factor }
  }
  return { kind: 'computed', source, upstream, factor, target: rounded }
}

export interface RatioPreviewOptions {
  platform?: UpstreamPlatform
  channelRatio?: ChannelUpstreamRatio | null
}

/**
 * Computes a preview of upstream_ratio × factor for ratio-sync forms.
 * - Preserved manual ratios apply on both Sub2API and NewAPI.
 * - Live non-stale auto effective_ratio applies on Sub2API only when
 *   effective_ratio is explicitly populated (never falling back to base ratio);
 *   NewAPI binding recomputes auto ratios from the bound key's group, so pre-bind
 *   auto channel ratios are not reused there.
 * - Otherwise falls back to an explicitly labelled group snapshot estimate.
 *   Only NewAPI treats a group named "auto" specially (matching backend
 *   managedRatioRecord); Sub2API groups named "auto" use their numeric ratio.
 */
export function previewUpstreamRatio(
  group: UpstreamGroup | null,
  factorRaw: string,
  options?: RatioPreviewOptions
): RatioPreviewResult {
  const channelRatio = options?.channelRatio
  const platform = options?.platform
  if (channelRatio && !channelRatio.stale) {
    if (channelRatio.mode === 'manual') {
      const manual = (
        channelRatio.effective_ratio ||
        channelRatio.ratio ||
        ''
      ).trim()
      if (manual) {
        return evaluateBoundedRatio('channel_manual', manual, factorRaw)
      }
    } else if (platform !== 'newapi' && channelRatio.status === 'ok') {
      const effective = channelRatio.effective_ratio.trim()
      if (effective) {
        return evaluateBoundedRatio('channel_effective', effective, factorRaw)
      }
    }
  }
  if (!group) return { kind: 'unknown' }
  if (
    (platform === 'newapi' && group.name === 'auto') ||
    group.ratio.trim() === 'auto'
  ) {
    return { kind: 'auto' }
  }
  return evaluateBoundedRatio('group_estimate', group.ratio.trim(), factorRaw)
}

/** Shared client-side ratio sync validation for create and bind channel forms. */
export function validateUpstreamRatioSync(params: {
  enabled: boolean
  canSync: boolean
  loadingRatio?: boolean
  factor: string
  preview: RatioPreviewResult
  t: Translate
}): string | null {
  if (!params.enabled) return null
  if (!params.canSync) {
    return params.t('upstreams.channelForm.ratioSyncNoPermission')
  }
  if (params.loadingRatio) {
    return params.t('upstreams.channelForm.ratioLoading')
  }
  if (!isValidChannelRatio(params.factor.trim())) {
    return params.t('upstreams.channelForm.factorInvalid')
  }
  if (params.preview.kind === 'out_of_range') {
    return params.t('upstreams.channelForm.ratioPreviewOutOfRange')
  }
  return null
}

const CURRENCY_SYMBOLS: Record<string, string> = { USD: '$', CNY: '¥' }

/**
 * Converts a raw NewAPI integer quota input using the upstream's display settings
 * with a single half-up rounding pass at 2 decimal places (no double rounding).
 * Leading zeros (e.g. "00", "0123") are normalized before decimal arithmetic.
 */
export function previewNewapiQuotaAmount(
  rawQuota: string,
  meta?: UpstreamSiteMeta
): string | null {
  if (!meta) return null
  const trimmed = rawQuota.trim()
  if (!/^\d{1,15}$/.test(trimmed)) return null
  const normalizedQuota = BigInt(trimmed).toString()
  const perUnit = meta.quota_per_unit
  const mode = meta.quota_display_type
  if (!perUnit || !['USD', 'CNY', 'CUSTOM'].includes(mode)) return null
  const rate =
    mode === 'USD'
      ? 1
      : mode === 'CNY'
        ? meta.usd_exchange_rate
        : meta.custom_currency_exchange_rate
  if (!rate) return null
  const perUnitStr = numberToDecimalString(perUnit)
  const rateStr = numberToDecimalString(rate)
  if (!perUnitStr || !rateStr) return null

  // Exact rational value: (normalizedQuota * rate) / perUnit, rounded half-up once to 2 decimals.
  const numeratorDec = parseDecimalParts(
    multiplyDecimal(normalizedQuota, rateStr)
  )
  const denominatorDec = parseDecimalParts(perUnitStr)
  if (denominatorDec.coefficient === 0n) return null

  const scaleShift = 2 + denominatorDec.scale - numeratorDec.scale
  let num = numeratorDec.coefficient
  let den = denominatorDec.coefficient
  if (scaleShift >= 0) num *= 10n ** BigInt(scaleShift)
  else den *= 10n ** BigInt(-scaleShift)

  const cents = (num + den / 2n) / den
  const digits = cents.toString().padStart(3, '0')
  const value = `${digits.slice(0, -2)}.${digits.slice(-2)}`
  const symbol =
    mode === 'CUSTOM'
      ? meta.custom_currency_symbol || '¤'
      : CURRENCY_SYMBOLS[mode]
  return `${symbol}${value}`
}

/** Builds a future datetime-local string offset by whole days from nowMs. */
export function presetExpiryDateTimeLocal(
  days: number,
  nowMs = Date.now()
): string {
  const epochSec = Math.floor(nowMs / 1000) + days * 86_400
  return toDateTimeLocal(epochSec)
}

/** Computes the effective base URL used when creating a managed channel. */
export function effectiveChannelBaseUrl(
  account: UpstreamAccount,
  groupPlatform: string | null,
  customBaseUrl: string
): string {
  const trimmed = customBaseUrl.trim()
  if (trimmed) return trimmed
  if (account.platform === 'sub2api') {
    if (groupPlatform === 'antigravity') {
      return `${account.base_url.replace(/\/+$/, '')}/antigravity`
    }
    if (
      groupPlatform &&
      ['openai', 'anthropic', 'gemini', 'composite'].includes(groupPlatform)
    ) {
      return account.base_url
    }
    return ''
  }
  return account.base_url
}

function nameError(
  platform: UpstreamPlatform,
  name: string
): KeyInputResult | null {
  if (!name) return { error: 'upstreams.keyForm.nameRequired' }
  const bytes = utf8Bytes(name)
  if (platform === 'newapi' && bytes > NEWAPI_NAME_MAX_BYTES)
    return { error: 'upstreams.keyForm.nameTooLong', values: { bytes } }
  return null
}

function futureSeconds(value: string): number | null {
  const seconds = fromDateTimeLocal(value)
  return seconds !== null && seconds > Date.now() / 1000 ? seconds : null
}

function applyExpiry(
  platform: UpstreamPlatform,
  form: KeyForm,
  input: UpstreamKeyInput
): string | null {
  if (form.expiryMode === 'keep') return null
  if (form.expiryMode === 'days') {
    if (!/^[1-9]\d{0,4}$/.test(form.days.trim()))
      return 'upstreams.keyForm.daysInvalid'
    input.expires_in_days = Number(form.days.trim())
    return null
  }
  if (form.expiryMode === 'never') {
    if (platform === 'newapi') input.expired_time = -1
    else input.expires_at = ''
    return null
  }
  const seconds = futureSeconds(form.expiresAt)
  if (seconds === null) return 'upstreams.keyForm.expiryInvalid'
  if (platform === 'newapi') input.expired_time = seconds
  else
    input.expires_at = new Date(seconds * 1000)
      .toISOString()
      .replace(/\.\d{3}Z$/, 'Z')
  return null
}

function applyQuota(
  platform: UpstreamPlatform,
  form: KeyForm,
  editing: boolean,
  input: UpstreamKeyInput
): string | null {
  if (form.quotaMode === 'keep') return null
  const text = form.quota.trim()
  if (platform === 'newapi') {
    input.unlimited_quota = form.quotaMode === 'unlimited'
    if (form.quotaMode === 'unlimited') return null
    if (!/^\d{1,15}$/.test(text)) return 'upstreams.keyForm.quotaInvalid'
    input.remain_quota = Number(text)
    return null
  }
  if (form.quotaMode === 'unlimited') {
    // Sub2API reads a quota of 0 as unlimited; a new key is unlimited by default.
    if (editing) input.quota = 0
    return null
  }
  const quota = Number(text)
  if (!/^\d+(?:\.\d+)?$/.test(text) || !Number.isFinite(quota))
    return 'upstreams.keyForm.sub2apiQuotaInvalid'
  input.quota = quota
  return null
}

/** Builds the KeyInput; on edit only changed or explicitly chosen fields. */
export function buildKeyInput(
  platform: UpstreamPlatform,
  form: KeyForm,
  key: UpstreamRemoteKey | null
): KeyInputResult {
  const input: UpstreamKeyInput = {}
  const name = form.name.trim()
  if (!key || name !== key.name) {
    const invalid = nameError(platform, name)
    if (invalid) return invalid
    input.name = name
  }
  if (form.group && form.group !== KEEP_GROUP) {
    if (platform === 'newapi') input.upstream_group = form.group
    else input.upstream_group_id = Number(form.group)
  }
  const expiryError = applyExpiry(platform, form, input)
  if (expiryError) return { error: expiryError }
  const quotaError = applyQuota(platform, form, key !== null, input)
  if (quotaError) return { error: quotaError }
  return { input }
}
