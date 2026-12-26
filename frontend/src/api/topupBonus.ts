import { api } from './client'
import {
  invalidResponse,
  isRecord,
  requiredBoolean,
  requiredQuota,
  requiredStrictInteger,
  requiredString,
} from './contracts'
import { ApiError } from './types'
import {
  TOPUP_BONUS_HEALTH_KEYS,
  TOPUP_BONUS_MODES,
  TOPUP_BONUS_RECONCILIATION_STATES,
  TOPUP_BONUS_SELF_STATUSES,
  TOPUP_BONUS_SOURCES,
  TOPUP_BONUS_WINDOW_REASONS,
  TOPUP_BONUS_WINDOW_STATUSES,
  TOPUP_BONUS_WINDOWS,
  type TopupBonusConfig,
  type TopupBonusEstimate,
  type TopupBonusEstimateSource,
  type TopupBonusFailureStat,
  type TopupBonusHealthKey,
  type TopupBonusQuote,
  type TopupBonusReconciliationResponse,
  type TopupBonusReconciliationRow,
  type TopupBonusSelf,
  type TopupBonusSelfWindow,
  type TopupBonusSettings,
  type TopupBonusStatus,
  type TopupBonusTable,
  type TopupBonusTier,
  type TopupBonusWindow,
  type TopupBonusWindowReason,
  type TopupBonusWindowStatus,
} from '@/types/topupBonus'

const CONFIG_ENDPOINT = '/api/option/topup_bonus'
const STATUS_ENDPOINT = '/api/option/topup_bonus/status'
const ESTIMATE_ENDPOINT = '/api/option/topup_bonus/estimate'
const SELF_ENDPOINT = '/api/user/topup-bonus'
const PREVIEW_ENDPOINT = '/api/user/topup-bonus/preview'
const RECONCILIATION_ENDPOINT = '/api/option/topup_bonus/reconciliation'

// Formats from model/topup_bonus_config.go. The server stays authoritative;
// the editor mirrors them so a draft fails before it is sent.
export const RATE_PATTERN = /^(0|[1-9][0-9]*)(\.[0-9]{1,4})?$/
export const THRESHOLD_PATTERN = /^(0|[1-9][0-9]{0,17})$/

export const TOPUP_BONUS_CONFLICT = 'topup_bonus_version_conflict'

function rate(value: unknown, endpoint: string): string {
  if (typeof value !== 'string' || !RATE_PATTERN.test(value))
    invalidResponse(endpoint)
  return value
}

function oneOf<T extends string>(
  value: unknown,
  allowed: readonly T[],
  endpoint: string
): T {
  if (!(allowed as readonly unknown[]).includes(value))
    invalidResponse(endpoint)
  return value as T
}

function nullableInteger(value: unknown, endpoint: string): number | null {
  return value === null ? null : requiredStrictInteger(value, endpoint)
}

function requiredNonNegativeInteger(value: unknown, endpoint: string): number {
  const parsed = requiredStrictInteger(value, endpoint)
  if (parsed < 0) invalidResponse(endpoint)
  return parsed
}

function parseWindowState(
  value: Record<string, unknown>,
  endpoint: string
): {
  window_status: TopupBonusWindowStatus
  window_reason: TopupBonusWindowReason
} {
  return {
    window_status: oneOf(
      value.window_status,
      TOPUP_BONUS_WINDOW_STATUSES,
      endpoint
    ),
    window_reason: oneOf(
      value.window_reason,
      TOPUP_BONUS_WINDOW_REASONS,
      endpoint
    ),
  }
}

// The editor saves what it loaded, so a field it does not know would be lost
// on the next save. Config objects must carry exactly the known keys.
function exactRecord(
  value: unknown,
  keys: readonly string[],
  endpoint: string
): Record<string, unknown> {
  if (!isRecord(value)) invalidResponse(endpoint)
  const actual = Object.keys(value)
  if (
    actual.length !== keys.length ||
    actual.some((key) => !keys.includes(key))
  )
    invalidResponse(endpoint)
  return value
}

function parseTier(value: unknown, endpoint: string): TopupBonusTier {
  const tier = exactRecord(value, ['threshold_quota', 'rate'], endpoint)
  if (
    typeof tier.threshold_quota !== 'string' ||
    !THRESHOLD_PATTERN.test(tier.threshold_quota)
  )
    invalidResponse(endpoint)
  return {
    threshold_quota: tier.threshold_quota,
    rate: rate(tier.rate, endpoint),
  }
}

function parseTiers(value: unknown, endpoint: string): TopupBonusTier[] {
  if (!Array.isArray(value)) invalidResponse(endpoint)
  return value.map((tier) => parseTier(tier, endpoint))
}

function parseTable(value: unknown, endpoint: string): TopupBonusTable {
  const table = exactRecord(value, ['mode', 'tiers'], endpoint)
  return {
    mode: oneOf(table.mode, TOPUP_BONUS_MODES, endpoint),
    tiers: parseTiers(table.tiers, endpoint),
  }
}

function parseExcluded(value: unknown, endpoint: string): number[] {
  if (!Array.isArray(value)) invalidResponse(endpoint)
  return value.map((id) => {
    const parsed = requiredStrictInteger(id, endpoint)
    if (parsed <= 0) invalidResponse(endpoint)
    return parsed
  })
}

export function parseTopupBonusConfig(
  value: unknown,
  endpoint = CONFIG_ENDPOINT
): TopupBonusConfig {
  const config = exactRecord(
    value,
    [
      'schema_version',
      'timezone',
      'cap_rate',
      'fixed_rate',
      'amount',
      'site',
      'personal',
      'excluded_user_ids',
    ],
    endpoint
  )
  if (config.schema_version !== 1) invalidResponse(endpoint)
  const personal = exactRecord(config.personal, TOPUP_BONUS_WINDOWS, endpoint)
  return {
    schema_version: 1,
    timezone: requiredString(config.timezone, endpoint, false),
    cap_rate: rate(config.cap_rate, endpoint),
    fixed_rate: rate(config.fixed_rate, endpoint),
    amount: parseTable(config.amount, endpoint),
    site: parseTable(config.site, endpoint),
    personal: {
      day: parseTable(personal.day, endpoint),
      week: parseTable(personal.week, endpoint),
      month: parseTable(personal.month, endpoint),
    },
    excluded_user_ids: parseExcluded(config.excluded_user_ids, endpoint),
  }
}

export function parseTopupBonusSettings(
  value: unknown,
  endpoint = CONFIG_ENDPOINT
): TopupBonusSettings {
  if (!isRecord(value)) invalidResponse(endpoint)
  const version = requiredStrictInteger(value.version, endpoint)
  if (version < 0) invalidResponse(endpoint)
  return {
    version,
    created_at: requiredStrictInteger(value.created_at, endpoint),
    created_by: requiredStrictInteger(value.created_by, endpoint),
    config: parseTopupBonusConfig(value.config, endpoint),
  }
}

function parseFailure(value: unknown, endpoint: string): TopupBonusFailureStat {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    count: requiredStrictInteger(value.count, endpoint),
    last_at: requiredStrictInteger(value.last_at, endpoint),
  }
}

export function parseTopupBonusStatus(value: unknown): TopupBonusStatus {
  const endpoint = STATUS_ENDPOINT
  if (!isRecord(value) || !isRecord(value.health)) invalidResponse(endpoint)
  const health = value.health
  return {
    business_date: requiredString(value.business_date, endpoint, false),
    cutoff_utc: requiredStrictInteger(value.cutoff_utc, endpoint),
    timezone: requiredString(value.timezone, endpoint, false),
    config_version: requiredStrictInteger(value.config_version, endpoint),
    cached_users: requiredStrictInteger(value.cached_users, endpoint),
    site_month_quota: requiredQuota(value.site_month_quota, endpoint),
    site_tier_rate: rate(value.site_tier_rate, endpoint),
    earliest_hour_utc: nullableInteger(value.earliest_hour_utc, endpoint),
    health: Object.fromEntries(
      TOPUP_BONUS_HEALTH_KEYS.map((key) => [
        key,
        parseFailure(health[key], endpoint),
      ])
    ) as Record<TopupBonusHealthKey, TopupBonusFailureStat>,
    ...parseWindowState(value, endpoint),
    pending_events: requiredNonNegativeInteger(value.pending_events, endpoint),
    last_aggregated_at: requiredNonNegativeInteger(
      value.last_aggregated_at,
      endpoint
    ),
    last_failure_at: requiredNonNegativeInteger(
      value.last_failure_at,
      endpoint
    ),
    last_failure: requiredString(value.last_failure, endpoint),
    metrics_available: requiredBoolean(value.metrics_available, endpoint),
    last_metrics_at: requiredNonNegativeInteger(
      value.last_metrics_at,
      endpoint
    ),
    affected_events: requiredNonNegativeInteger(
      value.affected_events,
      endpoint
    ),
  }
}

export function parseTopupBonusReconciliationRow(
  value: unknown,
  endpoint: string
): TopupBonusReconciliationRow {
  if (!isRecord(value)) invalidResponse(endpoint)
  const row = {
    id: requiredString(value.id, endpoint, false),
    user_id: requiredNonNegativeInteger(value.user_id, endpoint),
    hour_utc: requiredNonNegativeInteger(value.hour_utc, endpoint),
    state: oneOf(value.state, TOPUP_BONUS_RECONCILIATION_STATES, endpoint),
    quota: requiredStrictInteger(value.quota, endpoint),
    version: requiredNonNegativeInteger(value.version, endpoint),
    resolved_by: requiredNonNegativeInteger(value.resolved_by, endpoint),
    resolved_at: requiredNonNegativeInteger(value.resolved_at, endpoint),
    evidence: requiredString(value.evidence, endpoint),
    original_quota: requiredStrictInteger(value.original_quota, endpoint),
  }
  if (row.state !== 'gap' && (!row.version || !row.user_id))
    invalidResponse(endpoint)
  if (
    row.state === 'resolved' &&
    (row.quota < 0 ||
      !row.evidence.trim() ||
      !row.resolved_by ||
      !row.resolved_at)
  )
    invalidResponse(endpoint)
  return row
}

export function parseTopupBonusReconciliation(
  value: unknown
): TopupBonusReconciliationResponse {
  const endpoint = RECONCILIATION_ENDPOINT
  if (
    !isRecord(value) ||
    !Array.isArray(value.items) ||
    !value.page ||
    !value.page_size
  )
    invalidResponse(endpoint)
  return {
    items: value.items.map((row) =>
      parseTopupBonusReconciliationRow(row, endpoint)
    ),
    total: requiredNonNegativeInteger(value.total, endpoint),
    page: requiredNonNegativeInteger(value.page, endpoint),
    page_size: requiredNonNegativeInteger(value.page_size, endpoint),
  }
}

function parseEstimateSource(
  value: unknown,
  source: TopupBonusEstimateSource['source'],
  endpoint: string
): TopupBonusEstimateSource {
  if (!isRecord(value) || value.source !== source) invalidResponse(endpoint)
  return {
    source,
    records: requiredStrictInteger(value.records, endpoint),
    principal_quota: requiredQuota(value.principal_quota, endpoint),
    bonus_quota: requiredQuota(value.bonus_quota, endpoint),
  }
}

export function parseTopupBonusEstimate(value: unknown): TopupBonusEstimate {
  const endpoint = ESTIMATE_ENDPOINT
  if (
    !isRecord(value) ||
    !Array.isArray(value.sources) ||
    value.sources.length !== TOPUP_BONUS_SOURCES.length
  )
    invalidResponse(endpoint)
  const sources = value.sources
  return {
    from_date: requiredString(value.from_date, endpoint, false),
    to_date: requiredString(value.to_date, endpoint, false),
    days: requiredStrictInteger(value.days, endpoint),
    records: requiredStrictInteger(value.records, endpoint),
    unrated_records: requiredStrictInteger(value.unrated_records, endpoint),
    principal_quota: requiredQuota(value.principal_quota, endpoint),
    bonus_quota: requiredQuota(value.bonus_quota, endpoint),
    bonus_share: rate(value.bonus_share, endpoint),
    capped_principal_share: rate(value.capped_principal_share, endpoint),
    // The server lists every source once, in this order.
    sources: TOPUP_BONUS_SOURCES.map((source, index) =>
      parseEstimateSource(sources[index], source, endpoint)
    ),
    earliest_hour_utc: nullableInteger(value.earliest_hour_utc, endpoint),
    history_covers_start: requiredBoolean(value.history_covers_start, endpoint),
    history_complete: requiredBoolean(value.history_complete, endpoint),
    history_reason: oneOf(
      value.history_reason,
      TOPUP_BONUS_WINDOW_REASONS,
      endpoint
    ),
    history_start_utc: requiredNonNegativeInteger(
      value.history_start_utc,
      endpoint
    ),
    history_end_utc: requiredNonNegativeInteger(
      value.history_end_utc,
      endpoint
    ),
  }
}

function parseSelfWindow(
  value: unknown,
  endpoint: string
): TopupBonusSelfWindow {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    window: oneOf(value.window, TOPUP_BONUS_WINDOWS, endpoint),
    quota: requiredQuota(value.quota, endpoint),
    rate: rate(value.rate, endpoint),
    tiers: parseTiers(value.tiers, endpoint),
  }
}

export function parseTopupBonusSelf(value: unknown): TopupBonusSelf {
  const endpoint = SELF_ENDPOINT
  if (!isRecord(value) || !Array.isArray(value.windows))
    invalidResponse(endpoint)
  const result: TopupBonusSelf = {
    status: oneOf(value.status, TOPUP_BONUS_SELF_STATUSES, endpoint),
    ...parseWindowState(value, endpoint),
    fixed_rate: rate(value.fixed_rate, endpoint),
    site_rate: rate(value.site_rate, endpoint),
    personal_rate: rate(value.personal_rate, endpoint),
    raw_rate: rate(value.raw_rate, endpoint),
    applied_rate: rate(value.applied_rate, endpoint),
    cap_rate: rate(value.cap_rate, endpoint),
    cap_applied: requiredBoolean(value.cap_applied, endpoint),
    amount_tiers: parseTiers(value.amount_tiers, endpoint),
    windows: value.windows.map((window) => parseSelfWindow(window, endpoint)),
  }
  // Both are omitted when empty.
  if (value.winner_window !== undefined)
    result.winner_window = oneOf<TopupBonusWindow>(
      value.winner_window,
      TOPUP_BONUS_WINDOWS,
      endpoint
    )
  if (value.business_date !== undefined)
    result.business_date = requiredString(value.business_date, endpoint, false)
  return result
}

/**
 * One bonus quote; principal and bonus are positive and non-negative whole
 * quota, and expected_quota is their sum.
 */
export function parseTopupBonusQuote(
  value: unknown,
  endpoint = PREVIEW_ENDPOINT
): TopupBonusQuote {
  if (!isRecord(value)) invalidResponse(endpoint)
  const principal = requiredQuota(value.principal_quota, endpoint)
  const bonus = requiredQuota(value.bonus_quota, endpoint)
  const expected = requiredQuota(value.expected_quota, endpoint)
  if (
    BigInt(principal) <= 0n ||
    BigInt(bonus) < 0n ||
    BigInt(expected) !== BigInt(principal) + BigInt(bonus)
  )
    invalidResponse(endpoint)
  const result: TopupBonusQuote = {
    principal_quota: principal,
    bonus_quota: bonus,
    expected_quota: expected,
    applied_rate: rate(value.applied_rate, endpoint),
    amount_rate: rate(value.amount_rate, endpoint),
    fixed_rate: rate(value.fixed_rate, endpoint),
    site_rate: rate(value.site_rate, endpoint),
    personal_rate: rate(value.personal_rate, endpoint),
    cap_applied: requiredBoolean(value.cap_applied, endpoint),
    ...parseWindowState(value, endpoint),
  }
  if (value.winner_window !== undefined)
    result.winner_window = oneOf<TopupBonusWindow>(
      value.winner_window,
      TOPUP_BONUS_WINDOWS,
      endpoint
    )
  return result
}

/** The save endpoint answers a stale expected_version with this 409. */
export function isTopupBonusConflict(cause: unknown): boolean {
  return (
    cause instanceof ApiError &&
    cause.status === 409 &&
    cause.code === TOPUP_BONUS_CONFLICT
  )
}

export const topupBonusApi = {
  async load(signal?: AbortSignal) {
    return parseTopupBonusSettings(
      await api.get(CONFIG_ENDPOINT, undefined, { signal })
    )
  },
  async save(expectedVersion: number, config: TopupBonusConfig, force = false) {
    const url = force ? `${CONFIG_ENDPOINT}?force=1` : CONFIG_ENDPOINT
    return parseTopupBonusSettings(
      await api.patch(url, {
        expected_version: expectedVersion,
        config,
      }),
      url
    )
  },
  async status(signal?: AbortSignal) {
    return parseTopupBonusStatus(
      await api.get(STATUS_ENDPOINT, undefined, { signal })
    )
  },
  async estimate(config: TopupBonusConfig, signal?: AbortSignal) {
    return parseTopupBonusEstimate(
      await api.post(ESTIMATE_ENDPOINT, { config }, { signal })
    )
  },
  async listReconciliation(
    params: {
      page?: number
      page_size?: number
      state?: TopupBonusReconciliationRow['state']
      start?: number
      end?: number
    },
    signal?: AbortSignal
  ) {
    const query = new URLSearchParams()
    if (params.page !== undefined) query.set('page', params.page.toString())
    if (params.page_size !== undefined)
      query.set('page_size', params.page_size.toString())
    if (params.state !== undefined) query.set('state', params.state)
    if (params.start !== undefined) query.set('start', params.start.toString())
    if (params.end !== undefined) query.set('end', params.end.toString())
    return parseTopupBonusReconciliation(
      await api.get(
        `${RECONCILIATION_ENDPOINT}?${query.toString()}`,
        undefined,
        {
          signal,
        }
      )
    )
  },
  async resolveReconciliation(
    id: string,
    data: { expected_version: number; quota: number; evidence: string },
    signal?: AbortSignal
  ) {
    const row = parseTopupBonusReconciliationRow(
      await api.post(
        `${RECONCILIATION_ENDPOINT}/${encodeURIComponent(id)}/resolve`,
        data,
        { signal }
      ),
      RECONCILIATION_ENDPOINT
    )
    if (row.id !== id || row.state !== 'resolved' || row.quota !== data.quota)
      invalidResponse(RECONCILIATION_ENDPOINT)
    return row
  },
  async self(signal?: AbortSignal) {
    return parseTopupBonusSelf(
      await api.get(SELF_ENDPOINT, undefined, { signal })
    )
  },
  /** The bonus of a provider-priced top-up (Stripe, Creem) of principal. */
  async preview(principalQuota: string, signal?: AbortSignal) {
    return parseTopupBonusQuote(
      await api.get(
        PREVIEW_ENDPOINT,
        { principal_quota: principalQuota },
        { signal }
      )
    )
  },
}
