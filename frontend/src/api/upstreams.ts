import { api } from './client'
import {
  parseAnimalIdentityFields,
  type AnimalIdentityFields,
  type ChannelIdentityUpdate,
} from './channelIdentities'
import {
  invalidResponse,
  isRecord,
  parseStringArray,
  requiredBoolean,
  requiredStrictInteger,
  requiredStrictNumber,
  requiredString,
} from './contracts'
import { ApiError } from './types'
import { isSignedDecimal } from '@/features/upstreams/lib/billingFormat'
import { isDecimal } from '@/utils/decimal'

export type UpstreamPlatform = 'newapi' | 'sub2api'
export const UPSTREAM_PLATFORMS: readonly UpstreamPlatform[] = [
  'sub2api',
  'newapi',
]

export interface UpstreamGroup {
  /** Sub2API group ID; NewAPI groups are keyed by name only. */
  id: number | null
  name: string
  platform: string
  /** Decimal text, NewAPI's "auto" sentinel, or "" when the upstream gave none. */
  ratio: string
}

export interface UpstreamSubscription {
  id: number
  upstream_group_id: number
  status: string
  /** Remote time text, passed through as the upstream sent it. */
  expires_at: string
}

/** NewAPI display settings; absent fields are null (old snapshots, Sub2API). */
export interface UpstreamQuotaDisplay {
  quota_per_unit: number | null
  quota_display_type: string
  usd_exchange_rate: number | null
  custom_currency_symbol: string
  custom_currency_exchange_rate: number | null
}

export interface UpstreamSiteMeta extends UpstreamQuotaDisplay {
  username: string
  /** Sub2API: USD balance. NewAPI: raw quota units. */
  balance: string
  upstream_group: string
  site_name: string
  site_logo: string
}

export interface UpstreamCapabilities extends UpstreamQuotaDisplay {
  platform: UpstreamPlatform
  version: string
  site_name: string
  site_logo: string
  captcha_enabled: boolean
  turnstile_enabled: boolean
  password_login_available: boolean
  legacy_newapi: boolean
  totp_enabled: boolean | null
}

export interface UpstreamAccountIdentity extends AnimalIdentityFields {
  account_id: number
  source: 'upstream'
}

export interface UpstreamAccount {
  id: number
  name: string
  platform: UpstreamPlatform
  base_url: string
  has_proxy: boolean
  status: string
  last_error: string
  default_recharge_price_cny?: string
  last_sync_at: number
  next_sync_at: number
  upstream_groups: UpstreamGroup[]
  subscriptions: UpstreamSubscription[]
  site_meta: UpstreamSiteMeta
  identity: UpstreamAccountIdentity
}

export interface UpstreamRemoteKey {
  id: number
  name: string
  remote_key_prefix: string
  status: string
  upstream_group: string
  upstream_group_id: number
  /** Sub2API: USD limit (0 = unlimited), used USD, RFC3339 expiry or ''. */
  quota: number | null
  quota_used: number | null
  expires_at: string | null
  /** NewAPI: raw quota units and Unix expiry (-1 = never). */
  remain_quota: number | null
  used_quota: number | null
  unlimited_quota: boolean | null
  expired_time: number | null
}

export interface UpstreamBinding {
  id: number
  account_id: number
  remote_key_id: number
  channel_id: number
  channel_created_time: number
  stale: boolean
  remote_status: string
  ratio_sync_enabled: boolean
  ratio_sync_factor: string
  ratio_sync_error: string
}

export interface UpstreamAuthInput {
  account_id?: number
  platform?: UpstreamPlatform
  name?: string
  base_url?: string
  proxy_url?: string
  username?: string
  password?: string
  pat?: string
  legacy_user_id?: number
  legacy_login?: boolean
  refresh_token?: string
}

export type UpstreamAuthResult =
  | { kind: 'account'; account_id: number }
  | { kind: 'legacy_user_id'; legacy_user_id: number }
  | { kind: 'challenge'; challenge: string }

export interface UpstreamKeyInput {
  name?: string
  upstream_group?: string
  upstream_group_id?: number
  quota?: number
  expires_in_days?: number
  expires_at?: string
  expired_time?: number
  remain_quota?: number
  unlimited_quota?: boolean
}

export interface UpstreamChannelInput {
  name: string
  models: string
  base_url?: string
  model_mapping?: string
  priority?: number
  weight?: number
  max_concurrency?: number
  test_model?: string
  auto_ban?: number
  tag?: string
  remark?: string
  header_override?: string
  param_override?: string
  status_code_mapping?: string
  system_prompt?: string
  system_prompt_override?: boolean
  upstream_model_update_check_enabled?: boolean
  upstream_model_update_auto_sync_enabled?: boolean
  task_extend_plugin_keys?: string[]
}

export interface UpstreamModelFetchInput {
  group?: string
  group_id?: number
  base_url?: string
}

export type UpstreamModelSource = 'key' | 'group_catalog'

export interface UpstreamModelFetchResult {
  models: string[]
  source: UpstreamModelSource
  truncated: boolean
}

export interface UpstreamBindingUpdate {
  ratio_sync_enabled?: boolean
  ratio_sync_factor?: string
}

export interface UpstreamEndpointUpdate {
  base_url?: string
  proxy_url?: string
}

export type UpstreamBillingStatus =
  'ok' | 'explained' | 'abnormal' | 'unknown' | 'accepted'

export interface UpstreamBillingDay {
  day: string
  actual_cost: string
  expected_cost: string | null
  difference: string | null
  requests: number
  status: UpstreamBillingStatus
  billed: boolean
  final: boolean
  partial: boolean
  reasons: string[]
}

export interface UpstreamBillingOverview {
  account_id: number
  currency: string
  syncing: boolean
  last_sync_at: number
  sync_error: string
  balance: string | null
  balance_at: number
  days: UpstreamBillingDay[]
}

export interface UpstreamBillingModelRow {
  channel_id: number
  channel_name: string
  upstream_model: string
  site_model: string
  upstream_requests: number
  site_requests: number
  actual_cost: string
  expected_cost: string | null
  difference: string | null
  status: UpstreamBillingStatus
  reasons: string[]
}

export interface UpstreamBillingDetail {
  account_id: number
  day: string
  currency: string
  final: boolean
  partial: boolean
  models: UpstreamBillingModelRow[]
}

export interface UpstreamBillingSyncResult {
  task_id: string
  created: boolean
}

const root = '/api/admin/upstreams'
// Remote calls can chain several upstream requests in one local request.
const REMOTE_TIMEOUT_MS = 120_000
const MAX_BINDING_QUERY_IDS = 500
const NUMBER_TEXT = /^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/

/** Keeps the business code and, for 429 answers, the Retry-After seconds. */
export class UpstreamRequestError extends ApiError {
  readonly retryAfter: number | null

  constructor(source: ApiError, retryAfter: number | null) {
    super(source.message, {
      status: source.status,
      code: source.code,
      business: source.business,
      data: source.data,
      envelope: source.envelope,
      cause: source.cause ?? source,
    })
    this.name = 'UpstreamRequestError'
    this.retryAfter = retryAfter
  }
}

function headerValue(headers: unknown, name: string): unknown {
  if (!headers || typeof headers !== 'object') return undefined
  const getter = (headers as { get?: unknown }).get
  if (typeof getter === 'function') return getter.call(headers, name)
  return (headers as Record<string, unknown>)[name]
}

function retryAfterOf(error: ApiError): number | null {
  if (error.status !== 429) return null
  const response = (error.cause as { response?: { headers?: unknown } })
    ?.response
  const value = headerValue(response?.headers, 'retry-after')
  const text = Array.isArray(value) ? value[0] : value
  if (typeof text !== 'string' || !/^\d+$/.test(text.trim())) return null
  return Number(text.trim())
}

async function call<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task()
  } catch (error) {
    if (error instanceof ApiError && !(error instanceof UpstreamRequestError))
      throw new UpstreamRequestError(error, retryAfterOf(error))
    throw error
  }
}

function positiveId(value: number, endpoint: string): number {
  if (!Number.isSafeInteger(value) || value <= 0)
    throw new RangeError(`Invalid id for ${endpoint}`)
  return value
}

function requireNull(value: unknown, endpoint: string): void {
  if (value !== null) invalidResponse(endpoint)
}

function requiredId(value: unknown, endpoint: string): number {
  const id = requiredStrictInteger(value, endpoint)
  if (id <= 0) invalidResponse(endpoint)
  return id
}

function requiredTime(value: unknown, endpoint: string): number {
  const time = requiredStrictInteger(value, endpoint)
  if (time < 0) invalidResponse(endpoint)
  return time
}

function numberText(value: unknown, endpoint: string, allowAuto = false) {
  const text = requiredString(value, endpoint)
  if (text === '' || (allowAuto && text === 'auto')) return text
  if (!NUMBER_TEXT.test(text)) invalidResponse(endpoint)
  return text
}

function optionalText(value: unknown, endpoint: string): string {
  return value === undefined ? '' : requiredString(value, endpoint)
}

function requiredArray(value: unknown, endpoint: string): unknown[] {
  if (!Array.isArray(value)) invalidResponse(endpoint)
  return value
}

function parsePlatform(value: unknown, endpoint: string): UpstreamPlatform {
  if (value !== 'newapi' && value !== 'sub2api') invalidResponse(endpoint)
  return value
}

function parseGroup(value: unknown, endpoint: string): UpstreamGroup {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    id: value.id === undefined ? null : requiredId(value.id, endpoint),
    name: requiredString(value.name, endpoint),
    platform: optionalText(value.platform, endpoint),
    ratio: numberText(value.ratio, endpoint, true),
  }
}
function nonNegativeInteger(value: unknown, endpoint: string): number {
  const number = requiredStrictInteger(value, endpoint)
  if (number < 0) invalidResponse(endpoint)
  return number
}

function parseSubscription(
  value: unknown,
  endpoint: string
): UpstreamSubscription {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    id: requiredId(value.id, endpoint),
    upstream_group_id: nonNegativeInteger(value.upstream_group_id, endpoint),
    status: requiredString(value.status, endpoint),
    expires_at: requiredString(value.expires_at, endpoint),
  }
}

function optionalPositive(value: unknown, endpoint: string): number | null {
  if (value === undefined) return null
  const number = requiredStrictNumber(value, endpoint)
  if (number <= 0) invalidResponse(endpoint)
  return number
}

function optionalNonNegative(value: unknown, endpoint: string): number | null {
  if (value === undefined) return null
  const number = requiredStrictNumber(value, endpoint)
  if (number < 0) invalidResponse(endpoint)
  return number
}

function optionalInteger(value: unknown, endpoint: string): number | null {
  return value === undefined ? null : requiredStrictInteger(value, endpoint)
}

function optionalBoolean(value: unknown, endpoint: string): boolean | null {
  return value === undefined ? null : requiredBoolean(value, endpoint)
}

function parseQuotaDisplay(
  value: Record<string, unknown>,
  endpoint: string
): UpstreamQuotaDisplay {
  return {
    quota_per_unit: optionalPositive(value.quota_per_unit, endpoint),
    quota_display_type: optionalText(value.quota_display_type, endpoint),
    usd_exchange_rate: optionalPositive(value.usd_exchange_rate, endpoint),
    custom_currency_symbol: optionalText(
      value.custom_currency_symbol,
      endpoint
    ),
    custom_currency_exchange_rate: optionalPositive(
      value.custom_currency_exchange_rate,
      endpoint
    ),
  }
}

function parseSiteMeta(value: unknown, endpoint: string): UpstreamSiteMeta {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    username: optionalText(value.username, endpoint),
    balance:
      value.balance === undefined ? '' : numberText(value.balance, endpoint),
    upstream_group: optionalText(value.upstream_group, endpoint),
    site_name: optionalText(value.site_name, endpoint),
    site_logo: optionalText(value.site_logo, endpoint),
    ...parseQuotaDisplay(value, endpoint),
  }
}

export function parseUpstreamCapabilities(
  value: unknown,
  endpoint: string
): UpstreamCapabilities {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    platform: parsePlatform(value.platform, endpoint),
    version: requiredString(value.version, endpoint),
    site_name: requiredString(value.site_name, endpoint),
    site_logo: optionalText(value.site_logo, endpoint),
    captcha_enabled: requiredBoolean(value.captcha_enabled, endpoint),
    turnstile_enabled: requiredBoolean(value.turnstile_enabled, endpoint),
    password_login_available: requiredBoolean(
      value.password_login_available,
      endpoint
    ),
    totp_enabled: optionalBoolean(value.totp_enabled, endpoint),
    legacy_newapi: optionalBoolean(value.legacy_newapi, endpoint) ?? false,
    ...parseQuotaDisplay(value, endpoint),
  }
}

export function parseUpstreamAccountIdentity(
  value: unknown,
  endpoint = root,
  expectedAccountId?: number
): UpstreamAccountIdentity {
  if (!isRecord(value)) invalidResponse(endpoint)
  const accountId = requiredId(value.account_id, endpoint)
  if (expectedAccountId !== undefined && accountId !== expectedAccountId) {
    invalidResponse(endpoint)
  }
  if (value.source !== 'upstream') invalidResponse(endpoint)
  return {
    account_id: accountId,
    source: 'upstream',
    ...parseAnimalIdentityFields(value, endpoint),
  }
}

export function parseUpstreamAccount(
  value: unknown,
  endpoint = root
): UpstreamAccount {
  if (!isRecord(value)) invalidResponse(endpoint)
  const id = requiredId(value.id, endpoint)
  return {
    id,
    name: requiredString(value.name, endpoint),
    platform: parsePlatform(value.platform, endpoint),
    base_url: requiredString(value.base_url, endpoint),
    has_proxy: requiredBoolean(value.has_proxy, endpoint),
    status: requiredString(value.status, endpoint, false),
    last_error: requiredString(value.last_error, endpoint),
    default_recharge_price_cny: optionalText(
      value.default_recharge_price_cny,
      endpoint
    ),
    last_sync_at: requiredTime(value.last_sync_at, endpoint),
    next_sync_at: requiredTime(value.next_sync_at, endpoint),
    upstream_groups: requiredArray(value.upstream_groups, endpoint).map(
      (item) => parseGroup(item, endpoint)
    ),
    subscriptions: requiredArray(value.subscriptions, endpoint).map((item) =>
      parseSubscription(item, endpoint)
    ),
    site_meta: parseSiteMeta(value.site_meta, endpoint),
    identity: parseUpstreamAccountIdentity(value.identity, endpoint, id),
  }
}

export function parseUpstreamRemoteKey(
  value: unknown,
  endpoint: string
): UpstreamRemoteKey {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    id: requiredId(value.id, endpoint),
    name: requiredString(value.name, endpoint),
    remote_key_prefix: requiredString(value.remote_key_prefix, endpoint),
    status: requiredString(value.status, endpoint, false),
    upstream_group: requiredString(value.upstream_group, endpoint),
    upstream_group_id: nonNegativeInteger(value.upstream_group_id, endpoint),
    quota: optionalNonNegative(value.quota, endpoint),
    quota_used: optionalNonNegative(value.quota_used, endpoint),
    expires_at:
      value.expires_at === undefined
        ? null
        : requiredString(value.expires_at, endpoint),
    remain_quota: optionalInteger(value.remain_quota, endpoint),
    used_quota: optionalInteger(value.used_quota, endpoint),
    unlimited_quota: optionalBoolean(value.unlimited_quota, endpoint),
    expired_time: optionalInteger(value.expired_time, endpoint),
  }
}

export function parseUpstreamBinding(
  value: unknown,
  endpoint: string
): UpstreamBinding {
  if (!isRecord(value)) invalidResponse(endpoint)
  const factor = requiredString(value.ratio_sync_factor, endpoint)
  if (!isDecimal(factor)) invalidResponse(endpoint)
  return {
    id: requiredId(value.id, endpoint),
    account_id: requiredId(value.account_id, endpoint),
    remote_key_id: requiredId(value.remote_key_id, endpoint),
    channel_id: requiredId(value.channel_id, endpoint),
    channel_created_time: requiredTime(value.channel_created_time, endpoint),
    stale: requiredBoolean(value.stale, endpoint),
    remote_status: requiredString(value.remote_status, endpoint),
    ratio_sync_enabled: requiredBoolean(value.ratio_sync_enabled, endpoint),
    ratio_sync_factor: factor,
    ratio_sync_error: requiredString(value.ratio_sync_error, endpoint),
  }
}

function parseAuthResult(value: unknown, endpoint: string): UpstreamAuthResult {
  if (!isRecord(value)) invalidResponse(endpoint)
  const keys = Object.keys(value)
  if (keys.length !== 1) invalidResponse(endpoint)
  if (keys[0] === 'account_id')
    return {
      kind: 'account',
      account_id: requiredId(value.account_id, endpoint),
    }
  if (keys[0] === 'legacy_user_id')
    return {
      kind: 'legacy_user_id',
      legacy_user_id: requiredId(value.legacy_user_id, endpoint),
    }
  if (keys[0] === 'challenge')
    return {
      kind: 'challenge',
      challenge: requiredString(value.challenge, endpoint, false),
    }
  invalidResponse(endpoint)
}

function parseChannelResult(value: unknown, endpoint: string): number {
  if (!isRecord(value)) invalidResponse(endpoint)
  return requiredId(value.channel_id, endpoint)
}

const BILLING_STATUSES = new Set<UpstreamBillingStatus>([
  'ok',
  'explained',
  'abnormal',
  'unknown',
  'accepted',
])

const BILLING_DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/

function isValidBillingDay(value: string): boolean {
  const match = BILLING_DAY_RE.exec(value)
  if (!match) return false
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  const date = new Date(Date.UTC(year, month - 1, day))
  return (
    date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
  )
}

function requiredBillingDay(value: unknown, endpoint: string): string {
  const text = requiredString(value, endpoint, false)
  if (!isValidBillingDay(text)) invalidResponse(endpoint)
  return text
}

function requiredDecimalText(value: unknown, endpoint: string): string {
  const text = requiredString(value, endpoint, false)
  if (!isSignedDecimal(text)) invalidResponse(endpoint)
  return text
}

function nullableDecimalText(value: unknown, endpoint: string): string | null {
  if (value === null) return null
  return requiredDecimalText(value, endpoint)
}

function parseBillingStatus(
  value: unknown,
  endpoint: string
): UpstreamBillingStatus {
  const text = requiredString(value, endpoint, false)
  if (!BILLING_STATUSES.has(text as UpstreamBillingStatus)) {
    invalidResponse(endpoint)
  }
  return text as UpstreamBillingStatus
}

function parseBillingDay(value: unknown, endpoint: string): UpstreamBillingDay {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    day: requiredBillingDay(value.day, endpoint),
    actual_cost: requiredDecimalText(value.actual_cost, endpoint),
    expected_cost: nullableDecimalText(value.expected_cost, endpoint),
    difference: nullableDecimalText(value.difference, endpoint),
    requests: nonNegativeInteger(value.requests, endpoint),
    status: parseBillingStatus(value.status, endpoint),
    billed: requiredBoolean(value.billed, endpoint),
    final: requiredBoolean(value.final, endpoint),
    partial: requiredBoolean(value.partial, endpoint),
    reasons: parseStringArray(value.reasons, endpoint),
  }
}

function parseBillingModelRow(
  value: unknown,
  endpoint: string
): UpstreamBillingModelRow {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    channel_id: nonNegativeInteger(value.channel_id, endpoint),
    channel_name: requiredString(value.channel_name, endpoint),
    upstream_model: requiredString(value.upstream_model, endpoint),
    site_model: requiredString(value.site_model, endpoint),
    upstream_requests: nonNegativeInteger(value.upstream_requests, endpoint),
    site_requests: nonNegativeInteger(value.site_requests, endpoint),
    actual_cost: requiredDecimalText(value.actual_cost, endpoint),
    expected_cost: nullableDecimalText(value.expected_cost, endpoint),
    difference: nullableDecimalText(value.difference, endpoint),
    status: parseBillingStatus(value.status, endpoint),
    reasons: parseStringArray(value.reasons, endpoint),
  }
}

export function parseUpstreamBillingOverview(
  value: unknown,
  endpoint = root,
  expectedAccountId?: number
): UpstreamBillingOverview {
  if (!isRecord(value)) invalidResponse(endpoint)
  const accountId = requiredId(value.account_id, endpoint)
  if (expectedAccountId !== undefined && accountId !== expectedAccountId) {
    invalidResponse(endpoint)
  }
  return {
    account_id: accountId,
    currency: requiredString(value.currency, endpoint),
    syncing: requiredBoolean(value.syncing, endpoint),
    last_sync_at: requiredTime(value.last_sync_at, endpoint),
    sync_error: requiredString(value.sync_error, endpoint),
    balance: nullableDecimalText(value.balance, endpoint),
    balance_at: requiredTime(value.balance_at, endpoint),
    days: requiredArray(value.days, endpoint).map((item) =>
      parseBillingDay(item, endpoint)
    ),
  }
}

export function parseUpstreamBillingDetail(
  value: unknown,
  endpoint = root,
  expectedAccountId?: number,
  expectedDay?: string
): UpstreamBillingDetail {
  if (!isRecord(value)) invalidResponse(endpoint)
  const accountId = requiredId(value.account_id, endpoint)
  if (expectedAccountId !== undefined && accountId !== expectedAccountId) {
    invalidResponse(endpoint)
  }
  const day = requiredBillingDay(value.day, endpoint)
  if (expectedDay !== undefined && day !== expectedDay) {
    invalidResponse(endpoint)
  }
  return {
    account_id: accountId,
    day,
    currency: requiredString(value.currency, endpoint),
    final: requiredBoolean(value.final, endpoint),
    partial: requiredBoolean(value.partial, endpoint),
    models: requiredArray(value.models, endpoint).map((item) =>
      parseBillingModelRow(item, endpoint)
    ),
  }
}

export function parseUpstreamModelFetchResult(
  value: unknown,
  endpoint = root
): UpstreamModelFetchResult {
  if (!isRecord(value)) invalidResponse(endpoint)
  const source = value.source
  if (source !== 'key' && source !== 'group_catalog') {
    invalidResponse(endpoint)
  }
  return {
    models: parseStringArray(value.models, endpoint),
    source,
    truncated: requiredBoolean(value.truncated, endpoint),
  }
}

export function parseUpstreamBillingSyncResult(
  value: unknown,
  endpoint = root
): UpstreamBillingSyncResult {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    task_id: requiredString(value.task_id, endpoint, false),
    created: requiredBoolean(value.created, endpoint),
  }
}

function list<T>(
  value: unknown,
  endpoint: string,
  parse: (item: unknown, endpoint: string) => T
): T[] {
  return requiredArray(value, endpoint).map((item) => parse(item, endpoint))
}

const remote = (signal?: AbortSignal) => ({
  signal,
  timeoutMs: REMOTE_TIMEOUT_MS,
})

function accountPath(id: number, suffix = ''): string {
  return `${root}/${positiveId(id, root)}${suffix}`
}

function keyPath(id: number, keyId: number, suffix = ''): string {
  return accountPath(id, `/keys/${positiveId(keyId, root)}${suffix}`)
}

function bindingPath(id: number, channelId: number): string {
  return accountPath(id, `/bindings/${positiveId(channelId, root)}`)
}

async function mutate(
  method: 'post' | 'patch' | 'delete',
  url: string,
  body?: unknown,
  signal?: AbortSignal
): Promise<void> {
  const value = await call(() => {
    if (method === 'delete')
      return api.delete<unknown>(url, undefined, { signal })
    if (method === 'patch') return api.patch<unknown>(url, body, { signal })
    return api.post<unknown>(url, body, remote(signal))
  })
  requireNull(value, url)
}

export const upstreamsApi = {
  async list(signal?: AbortSignal): Promise<UpstreamAccount[]> {
    const value = await call(() =>
      api.get<unknown>(root, undefined, { signal })
    )
    return list(value, root, parseUpstreamAccount)
  },
  async get(id: number, signal?: AbortSignal): Promise<UpstreamAccount> {
    const url = accountPath(id)
    const value = await call(() => api.get<unknown>(url, undefined, { signal }))
    return parseUpstreamAccount(value, url)
  },
  async getIdentity(
    id: number,
    signal?: AbortSignal
  ): Promise<UpstreamAccountIdentity> {
    const url = accountPath(id, '/identity')
    const value = await call(() => api.get<unknown>(url, undefined, { signal }))
    return parseUpstreamAccountIdentity(value, url, id)
  },
  async updateIdentity(
    id: number,
    input: ChannelIdentityUpdate,
    signal?: AbortSignal
  ): Promise<UpstreamAccountIdentity> {
    const url = accountPath(id, '/identity')
    const value = await call(() => api.put<unknown>(url, input, { signal }))
    return parseUpstreamAccountIdentity(value, url, id)
  },
  async resetIdentity(
    id: number,
    signal?: AbortSignal
  ): Promise<UpstreamAccountIdentity> {
    const url = accountPath(id, '/identity')
    const value = await call(() =>
      api.delete<unknown>(url, undefined, { signal })
    )
    return parseUpstreamAccountIdentity(value, url, id)
  },
  async probe(
    input: { platform: UpstreamPlatform; base_url: string; proxy_url?: string },
    signal?: AbortSignal
  ): Promise<UpstreamCapabilities> {
    const url = `${root}/probe`
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseUpstreamCapabilities(value, url)
  },
  async auth(
    input: UpstreamAuthInput,
    signal?: AbortSignal
  ): Promise<UpstreamAuthResult> {
    const url = `${root}/auth`
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseAuthResult(value, url)
  },
  async verify(
    input: { challenge: string; code: string },
    signal?: AbortSignal
  ): Promise<UpstreamAuthResult> {
    const url = `${root}/auth/verify`
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseAuthResult(value, url)
  },
  update(
    id: number,
    input: {
      name?: string
      enabled?: boolean
      default_recharge_price_cny?: string
    },
    signal?: AbortSignal,
    force = false
  ) {
    const url = force ? `${accountPath(id)}?force=1` : accountPath(id)
    return mutate('patch', url, input, signal)
  },
  updateEndpoint(
    id: number,
    input: UpstreamEndpointUpdate,
    signal?: AbortSignal
  ) {
    return mutate('patch', accountPath(id, '/endpoint'), input, signal)
  },
  remove(id: number, signal?: AbortSignal) {
    return mutate('delete', accountPath(id), undefined, signal)
  },
  sync(id: number, signal?: AbortSignal) {
    return mutate('post', accountPath(id, '/sync'), undefined, signal)
  },
  async keys(id: number, signal?: AbortSignal): Promise<UpstreamRemoteKey[]> {
    const url = accountPath(id, '/keys')
    const value = await call(() => api.get<unknown>(url, undefined, { signal }))
    return list(value, url, parseUpstreamRemoteKey)
  },
  async createKey(
    id: number,
    input: UpstreamKeyInput,
    signal?: AbortSignal
  ): Promise<UpstreamRemoteKey> {
    const url = accountPath(id, '/keys')
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseUpstreamRemoteKey(value, url)
  },
  updateKey(
    id: number,
    keyId: number,
    input: UpstreamKeyInput,
    signal?: AbortSignal
  ) {
    return mutate('patch', keyPath(id, keyId), input, signal)
  },
  setKeyEnabled(
    id: number,
    keyId: number,
    enabled: boolean,
    signal?: AbortSignal
  ) {
    return mutate('patch', keyPath(id, keyId, '/status'), { enabled }, signal)
  },
  removeKey(id: number, keyId: number, signal?: AbortSignal) {
    return mutate('delete', keyPath(id, keyId), undefined, signal)
  },
  async bindings(id: number, signal?: AbortSignal): Promise<UpstreamBinding[]> {
    const url = accountPath(id, '/bindings')
    const value = await call(() => api.get<unknown>(url, undefined, { signal }))
    return list(value, url, parseUpstreamBinding)
  },
  /** Bindings for visible channels; callers pass at most 500 positive IDs. */
  async bindingsForChannels(
    channelIds: number[],
    signal?: AbortSignal
  ): Promise<UpstreamBinding[]> {
    const ids = [...new Set(channelIds)]
    if (!ids.length) return []
    if (ids.length > MAX_BINDING_QUERY_IDS)
      throw new RangeError('Too many channel ids')
    ids.forEach((id) => positiveId(id, root))
    const url = `${root}/bindings`
    const value = await call(() =>
      api.get<unknown>(url, { channel_ids: ids.join(',') }, { signal })
    )
    return list(value, url, parseUpstreamBinding)
  },
  bindChannel(
    id: number,
    keyId: number,
    channelId: number,
    signal?: AbortSignal
  ) {
    return mutate(
      'post',
      keyPath(id, keyId, '/bind'),
      { channel_id: positiveId(channelId, root) },
      signal
    )
  },
  async fetchModels(
    id: number,
    input?: UpstreamModelFetchInput,
    signal?: AbortSignal
  ): Promise<UpstreamModelFetchResult> {
    const url = accountPath(id, '/models')
    const value = await call(() =>
      api.post<unknown>(url, input ?? {}, remote(signal))
    )
    return parseUpstreamModelFetchResult(value, url)
  },
  async fetchModelsForKey(
    id: number,
    keyId: number,
    input?: Pick<UpstreamModelFetchInput, 'base_url'>,
    signal?: AbortSignal
  ): Promise<UpstreamModelFetchResult> {
    const url = keyPath(id, keyId, '/models')
    const value = await call(() =>
      api.post<unknown>(url, input ?? {}, remote(signal))
    )
    return parseUpstreamModelFetchResult(value, url)
  },
  async createChannelFromKey(
    id: number,
    keyId: number,
    input: UpstreamChannelInput,
    signal?: AbortSignal
  ): Promise<number> {
    const url = keyPath(id, keyId, '/channel')
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseChannelResult(value, url)
  },
  async createKeyAndChannel(
    id: number,
    input: UpstreamChannelInput & { new_key: UpstreamKeyInput },
    signal?: AbortSignal
  ): Promise<number> {
    const url = accountPath(id, '/channels')
    const value = await call(() =>
      api.post<unknown>(url, input, remote(signal))
    )
    return parseChannelResult(value, url)
  },
  updateBinding(
    id: number,
    channelId: number,
    input: UpstreamBindingUpdate,
    signal?: AbortSignal,
    force = false
  ) {
    const url = force
      ? `${bindingPath(id, channelId)}?force=1`
      : bindingPath(id, channelId)
    return mutate('patch', url, input, signal)
  },
  reverifyBinding(id: number, channelId: number, signal?: AbortSignal) {
    return mutate(
      'post',
      `${bindingPath(id, channelId)}/reverify`,
      undefined,
      signal
    )
  },
  unbind(id: number, channelId: number, signal?: AbortSignal) {
    return mutate('delete', bindingPath(id, channelId), undefined, signal)
  },
  async billing(
    id: number,
    days = 7,
    signal?: AbortSignal
  ): Promise<UpstreamBillingOverview> {
    if (!Number.isSafeInteger(days) || days <= 0) {
      throw new RangeError('Invalid billing days')
    }
    const url = accountPath(id, '/billing')
    const value = await call(() => api.get<unknown>(url, { days }, { signal }))
    return parseUpstreamBillingOverview(value, url, id)
  },
  async billingDetail(
    id: number,
    day: string,
    signal?: AbortSignal
  ): Promise<UpstreamBillingDetail> {
    if (!isValidBillingDay(day)) {
      throw new RangeError('Invalid billing day')
    }
    const url = accountPath(id, '/billing/detail')
    const value = await call(() => api.get<unknown>(url, { day }, { signal }))
    return parseUpstreamBillingDetail(value, url, id, day)
  },
  async syncBilling(
    id: number,
    signal?: AbortSignal
  ): Promise<UpstreamBillingSyncResult> {
    const url = accountPath(id, '/billing/sync')
    const value = await call(() =>
      api.post<unknown>(url, undefined, remote(signal))
    )
    return parseUpstreamBillingSyncResult(value, url)
  },
}
