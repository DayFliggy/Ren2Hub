import { api } from './client'
import {
  invalidResponse,
  isRecord,
  requiredBoolean,
  requiredStrictInteger,
  requiredString,
} from './contracts'
import { ApiError } from './types'
import type { TopupBonusConfig } from '@/types/topupBonus'

export type ProfitBonusMode = 'auto_cap' | 'manual'
export type ProfitMarginCompose = 'additive' | 'multiplicative'
export type ProfitEnforceMode = 'display' | 'warn' | 'exclude'
export type ProfitAllFailPolicy = 'allow_cheapest' | 'block'
export type ProfitUnknownCostPolicy = 'pass_warn' | 'treat_as_fail'
export type ProfitSub2APIPeakPolicy = 'effective' | 'resolved'
export type ProfitStatus = 'ok' | 'fail' | 'unknown'

export const PROFIT_BONUS_MODES: readonly ProfitBonusMode[] = [
  'auto_cap',
  'manual',
]
export const PROFIT_MARGIN_COMPOSES: readonly ProfitMarginCompose[] = [
  'additive',
  'multiplicative',
]
export const PROFIT_ENFORCE_MODES: readonly ProfitEnforceMode[] = [
  'display',
  'warn',
  'exclude',
]
export const PROFIT_ALL_FAIL_POLICIES: readonly ProfitAllFailPolicy[] = [
  'allow_cheapest',
  'block',
]
export const PROFIT_UNKNOWN_COST_POLICIES: readonly ProfitUnknownCostPolicy[] =
  ['pass_warn', 'treat_as_fail']
export const PROFIT_SUB2API_PEAK_POLICIES: readonly ProfitSub2APIPeakPolicy[] =
  ['effective', 'resolved']
export const PROFIT_STATUSES: readonly ProfitStatus[] = [
  'ok',
  'fail',
  'unknown',
]

export const PROFIT_PERCENT_PATTERN = /^(0|[1-9][0-9]*)(\.[0-9]{1,4})?$/
export const PROFIT_PRICE_PATTERN = /^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$/
export const PROFIT_CONTROL_CONFLICT = 'profit_control_version_conflict'
export const CHANNEL_PROFIT_CONFLICT = 'channel_profit_conflict'
export const CHANNEL_PROFIT_INVALID = 'channel_profit_invalid'
export const MARGIN_BELOW_FLOOR_CODE = 'MARGIN_BELOW_FLOOR'
export const MAX_CHANNEL_PROFIT_MODEL_RATIOS = 256
export const MAX_CHANNEL_PROFIT_MODEL_LEN = 255

export interface ProfitControlConfig {
  schema_version: number
  enabled: boolean
  payment_fee_percent: string
  bonus_mode: ProfitBonusMode
  manual_bonus_percent: string
  affiliate_cost_percent: string
  default_recharge_price_cny: string
  target_margin_percent: string
  buffer_percent: string
  margin_compose: ProfitMarginCompose
  enforce_mode: ProfitEnforceMode
  all_fail_policy: ProfitAllFailPolicy
  unknown_cost_policy: ProfitUnknownCostPolicy
  sub2api_peak_policy: ProfitSub2APIPeakPolicy
}

export interface ProfitControlSettings {
  version: number
  created_at: number
  created_by: number
  config: ProfitControlConfig
  site_charge_price_cny: string
  site_charge_price_source: string
  exchange_rate_valid: boolean
  effective_bonus_percent: string
  bonus_source: string
  net_revenue_factor: string
}

export interface ProfitCostBasis {
  known: boolean
  upstream_ratio: string
  upstream_ratio_source: string
  upstream_ratio_stale: boolean
  peak_applied: boolean
  recharge_price_cny: string
  recharge_price_source: string
  base_cost_cny: string
  unknown_reason?: string
}

export interface ProfitModelVerdict {
  model: string
  price_ratio: string
  cost_cny: string
  margin_percent: string
  status: ProfitStatus
}

export interface ProfitChannelVerdict {
  channel_id: number
  channel_name: string
  channel_status: number
  channel_type: number
  channel_ratio: string
  bound_account_id?: number
  bound_account_name?: string
  ratio_sync_enabled: boolean
  ratio_sync_factor?: string
  exempt: boolean
  target_margin_percent: string
  buffer_percent: string
  enforce_mode: ProfitEnforceMode
  all_fail_policy: ProfitAllFailPolicy
  cost_share: string
  net_revenue_cny: string
  cost_cap_cny: string
  worst_cost_cny: string
  worst_margin_percent: string
  min_safe_factor?: string
  status: ProfitStatus
  basis: ProfitCostBasis
  failing_models: string[]
  model_verdicts: ProfitModelVerdict[]
}

export interface ProfitMatrixSummary {
  total: number
  ok: number
  fail: number
  unknown: number
  exempt: number
}

export interface ProfitMatrixView {
  enabled: boolean
  config_version: number
  generated_at: number
  site_charge_price_cny: string
  site_charge_price_source: string
  exchange_rate_valid: boolean
  payment_fee_percent: string
  effective_bonus_percent: string
  bonus_source: string
  affiliate_cost_percent: string
  net_revenue_factor: string
  margin_compose: ProfitMarginCompose
  default_enforce_mode: ProfitEnforceMode
  default_all_fail_policy: ProfitAllFailPolicy
  unknown_cost_policy: ProfitUnknownCostPolicy
  sub2api_peak_policy: ProfitSub2APIPeakPolicy
  channels: ProfitChannelVerdict[]
  summary: ProfitMatrixSummary
}

export interface ChannelProfitConfig {
  channel_id: number
  version: number
  recharge_price_cny: string
  fallback_upstream_ratio: string
  model_price_ratios: string
  exempt: boolean
  target_margin_percent: string
  buffer_percent: string
  enforce_mode: '' | ProfitEnforceMode
  all_fail_policy: '' | ProfitAllFailPolicy
  updated_at: number
  updated_by: number
}

export interface ProfitChannelDetailView {
  model_price_ratios_valid: boolean
  config: ChannelProfitConfig
  configured: boolean
  account_default_recharge_price_cny: string
  global_default_recharge_price_cny: string
  site_charge_price_cny: string
  site_charge_price_source: string
  effective_bonus_percent: string
  net_revenue_factor: string
  verdict: ProfitChannelVerdict
}

export interface ChannelProfitUpdateInput {
  expected_version: number
  recharge_price_cny: string
  fallback_upstream_ratio: string
  model_price_ratios: string
  exempt: boolean
  target_margin_percent: string
  buffer_percent: string
  enforce_mode: '' | ProfitEnforceMode
  all_fail_policy: '' | ProfitAllFailPolicy
  repair_model_price_ratios?: boolean
}

export interface ProfitMarginWarning {
  channel_id: number
  channel_name: string
  channel_ratio: string
  cost_cap_cny: string
  worst_cost_cny: string
  worst_margin_percent: string
  min_safe_factor?: string
  enforce_mode: ProfitEnforceMode
  failing_models: string[]
}

export interface ProfitEvaluateRequest {
  channel_ratio_override?: {
    channel_id: number
    channel_ratio: string
  }
  binding_override?: {
    channel_id: number
    ratio_sync_enabled?: boolean
    ratio_sync_factor?: string
  }
  channel_profit_override?: {
    channel_id: number
    config: Partial<ChannelProfitConfig>
  }
  account_price_override?: {
    account_id: number
    default_recharge_price_cny: string
  }
  topup_bonus_override?: TopupBonusConfig
  profit_config_override?: ProfitControlConfig
}

export interface ProfitEvaluateResult {
  enabled: boolean
  blocked: boolean
  warnings: ProfitMarginWarning[]
  verdict?: ProfitChannelVerdict
}

const OPTION_ENDPOINT = '/api/option/profit-control'
const MATRIX_ENDPOINT = '/api/admin/profit/matrix'
const EVALUATE_ENDPOINT = '/api/admin/profit/evaluate'
const CHANNELS_ENDPOINT = '/api/admin/profit/channels'

function oneOf<T extends string>(
  value: unknown,
  allowed: readonly T[],
  endpoint: string
): T {
  if (!(allowed as readonly unknown[]).includes(value))
    invalidResponse(endpoint)
  return value as T
}

function optionalString(value: unknown, endpoint: string): string {
  return value === undefined ? '' : requiredString(value, endpoint)
}

function stringList(value: unknown, endpoint: string): string[] {
  if (value === undefined || value === null) return []
  if (!Array.isArray(value)) invalidResponse(endpoint)
  return value.map((item) => requiredString(item, endpoint))
}

export function parseProfitControlConfig(
  value: unknown,
  endpoint = OPTION_ENDPOINT
): ProfitControlConfig {
  if (!isRecord(value)) invalidResponse(endpoint)
  const schemaVersion = requiredStrictInteger(value.schema_version, endpoint)
  if (schemaVersion !== 1) invalidResponse(endpoint)
  return {
    schema_version: 1,
    enabled: requiredBoolean(value.enabled, endpoint),
    payment_fee_percent: requiredString(value.payment_fee_percent, endpoint),
    bonus_mode: oneOf(value.bonus_mode, PROFIT_BONUS_MODES, endpoint),
    manual_bonus_percent: requiredString(value.manual_bonus_percent, endpoint),
    affiliate_cost_percent: requiredString(
      value.affiliate_cost_percent,
      endpoint
    ),
    default_recharge_price_cny: requiredString(
      value.default_recharge_price_cny,
      endpoint
    ),
    target_margin_percent: requiredString(
      value.target_margin_percent,
      endpoint
    ),
    buffer_percent: requiredString(value.buffer_percent, endpoint),
    margin_compose: oneOf(
      value.margin_compose,
      PROFIT_MARGIN_COMPOSES,
      endpoint
    ),
    enforce_mode: oneOf(value.enforce_mode, PROFIT_ENFORCE_MODES, endpoint),
    all_fail_policy: oneOf(
      value.all_fail_policy,
      PROFIT_ALL_FAIL_POLICIES,
      endpoint
    ),
    unknown_cost_policy: oneOf(
      value.unknown_cost_policy,
      PROFIT_UNKNOWN_COST_POLICIES,
      endpoint
    ),
    sub2api_peak_policy: oneOf(
      value.sub2api_peak_policy,
      PROFIT_SUB2API_PEAK_POLICIES,
      endpoint
    ),
  }
}

export function parseProfitControlSettings(
  value: unknown,
  endpoint = OPTION_ENDPOINT
): ProfitControlSettings {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    version: requiredStrictInteger(value.version, endpoint),
    created_at: requiredStrictInteger(value.created_at, endpoint),
    created_by: requiredStrictInteger(value.created_by, endpoint),
    config: parseProfitControlConfig(value.config, endpoint),
    site_charge_price_cny: optionalString(
      value.site_charge_price_cny,
      endpoint
    ),
    site_charge_price_source: optionalString(
      value.site_charge_price_source,
      endpoint
    ),
    exchange_rate_valid: requiredBoolean(value.exchange_rate_valid, endpoint),
    effective_bonus_percent: requiredString(
      value.effective_bonus_percent,
      endpoint
    ),
    bonus_source: requiredString(value.bonus_source, endpoint),
    net_revenue_factor: requiredString(value.net_revenue_factor, endpoint),
  }
}

function parseCostBasis(value: unknown, endpoint: string): ProfitCostBasis {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    known: requiredBoolean(value.known, endpoint),
    upstream_ratio: optionalString(value.upstream_ratio, endpoint),
    upstream_ratio_source: optionalString(
      value.upstream_ratio_source,
      endpoint
    ),
    upstream_ratio_stale: requiredBoolean(value.upstream_ratio_stale, endpoint),
    peak_applied: requiredBoolean(value.peak_applied, endpoint),
    recharge_price_cny: optionalString(value.recharge_price_cny, endpoint),
    recharge_price_source: optionalString(
      value.recharge_price_source,
      endpoint
    ),
    base_cost_cny: optionalString(value.base_cost_cny, endpoint),
    unknown_reason:
      value.unknown_reason === undefined
        ? undefined
        : requiredString(value.unknown_reason, endpoint),
  }
}

function parseModelVerdict(
  value: unknown,
  endpoint: string
): ProfitModelVerdict {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    model: requiredString(value.model, endpoint),
    price_ratio: requiredString(value.price_ratio, endpoint),
    cost_cny: optionalString(value.cost_cny, endpoint),
    margin_percent: optionalString(value.margin_percent, endpoint),
    status: oneOf(value.status, PROFIT_STATUSES, endpoint),
  }
}

export function parseProfitChannelVerdict(
  value: unknown,
  endpoint = MATRIX_ENDPOINT
): ProfitChannelVerdict {
  if (!isRecord(value)) invalidResponse(endpoint)
  const rawModels = value.model_verdicts
  const modelVerdicts =
    rawModels === undefined || rawModels === null
      ? []
      : Array.isArray(rawModels)
        ? rawModels.map((item) => parseModelVerdict(item, endpoint))
        : invalidResponse(endpoint)
  return {
    channel_id: requiredStrictInteger(value.channel_id, endpoint),
    channel_name: requiredString(value.channel_name, endpoint),
    channel_status: requiredStrictInteger(value.channel_status, endpoint),
    channel_type: requiredStrictInteger(value.channel_type, endpoint),
    channel_ratio: requiredString(value.channel_ratio, endpoint),
    bound_account_id:
      value.bound_account_id === undefined
        ? undefined
        : requiredStrictInteger(value.bound_account_id, endpoint),
    bound_account_name:
      value.bound_account_name === undefined
        ? undefined
        : requiredString(value.bound_account_name, endpoint),
    ratio_sync_enabled: requiredBoolean(value.ratio_sync_enabled, endpoint),
    ratio_sync_factor:
      value.ratio_sync_factor === undefined
        ? undefined
        : requiredString(value.ratio_sync_factor, endpoint),
    exempt: requiredBoolean(value.exempt, endpoint),
    target_margin_percent: requiredString(
      value.target_margin_percent,
      endpoint
    ),
    buffer_percent: requiredString(value.buffer_percent, endpoint),
    enforce_mode: oneOf(value.enforce_mode, PROFIT_ENFORCE_MODES, endpoint),
    all_fail_policy: oneOf(
      value.all_fail_policy,
      PROFIT_ALL_FAIL_POLICIES,
      endpoint
    ),
    cost_share: requiredString(value.cost_share, endpoint),
    net_revenue_cny: optionalString(value.net_revenue_cny, endpoint),
    cost_cap_cny: optionalString(value.cost_cap_cny, endpoint),
    worst_cost_cny: optionalString(value.worst_cost_cny, endpoint),
    worst_margin_percent: optionalString(value.worst_margin_percent, endpoint),
    min_safe_factor:
      value.min_safe_factor === undefined
        ? undefined
        : requiredString(value.min_safe_factor, endpoint),
    status: oneOf(value.status, PROFIT_STATUSES, endpoint),
    basis: parseCostBasis(value.basis, endpoint),
    failing_models: stringList(value.failing_models, endpoint),
    model_verdicts: modelVerdicts,
  }
}

export function parseProfitMatrix(
  value: unknown,
  endpoint = MATRIX_ENDPOINT
): ProfitMatrixView {
  if (
    !isRecord(value) ||
    !Array.isArray(value.channels) ||
    !isRecord(value.summary)
  )
    invalidResponse(endpoint)
  return {
    enabled: requiredBoolean(value.enabled, endpoint),
    config_version: requiredStrictInteger(value.config_version, endpoint),
    generated_at: requiredStrictInteger(value.generated_at, endpoint),
    site_charge_price_cny: optionalString(
      value.site_charge_price_cny,
      endpoint
    ),
    site_charge_price_source: optionalString(
      value.site_charge_price_source,
      endpoint
    ),
    exchange_rate_valid: requiredBoolean(value.exchange_rate_valid, endpoint),
    payment_fee_percent: requiredString(value.payment_fee_percent, endpoint),
    effective_bonus_percent: requiredString(
      value.effective_bonus_percent,
      endpoint
    ),
    bonus_source: requiredString(value.bonus_source, endpoint),
    affiliate_cost_percent: requiredString(
      value.affiliate_cost_percent,
      endpoint
    ),
    net_revenue_factor: requiredString(value.net_revenue_factor, endpoint),
    margin_compose: oneOf(
      value.margin_compose,
      PROFIT_MARGIN_COMPOSES,
      endpoint
    ),
    default_enforce_mode: oneOf(
      value.default_enforce_mode,
      PROFIT_ENFORCE_MODES,
      endpoint
    ),
    default_all_fail_policy: oneOf(
      value.default_all_fail_policy,
      PROFIT_ALL_FAIL_POLICIES,
      endpoint
    ),
    unknown_cost_policy: oneOf(
      value.unknown_cost_policy,
      PROFIT_UNKNOWN_COST_POLICIES,
      endpoint
    ),
    sub2api_peak_policy: oneOf(
      value.sub2api_peak_policy,
      PROFIT_SUB2API_PEAK_POLICIES,
      endpoint
    ),
    channels: value.channels.map((ch) =>
      parseProfitChannelVerdict(ch, endpoint)
    ),
    summary: {
      total: requiredStrictInteger(value.summary.total, endpoint),
      ok: requiredStrictInteger(value.summary.ok, endpoint),
      fail: requiredStrictInteger(value.summary.fail, endpoint),
      unknown: requiredStrictInteger(value.summary.unknown, endpoint),
      exempt: requiredStrictInteger(value.summary.exempt, endpoint),
    },
  }
}

export function parseChannelProfitDetail(
  value: unknown,
  endpoint: string
): ProfitChannelDetailView {
  if (!isRecord(value) || !isRecord(value.config)) invalidResponse(endpoint)
  const cfg = value.config
  const enforceMode = requiredString(cfg.enforce_mode, endpoint)
  if (
    enforceMode !== '' &&
    !(PROFIT_ENFORCE_MODES as readonly string[]).includes(enforceMode)
  ) {
    invalidResponse(endpoint)
  }
  const allFailPolicy = requiredString(cfg.all_fail_policy, endpoint)
  if (
    allFailPolicy !== '' &&
    !(PROFIT_ALL_FAIL_POLICIES as readonly string[]).includes(allFailPolicy)
  ) {
    invalidResponse(endpoint)
  }
  return {
    model_price_ratios_valid: requiredBoolean(
      value.model_price_ratios_valid,
      endpoint
    ),
    config: {
      channel_id: requiredStrictInteger(cfg.channel_id, endpoint),
      version: requiredStrictInteger(cfg.version, endpoint),
      recharge_price_cny: requiredString(cfg.recharge_price_cny, endpoint),
      fallback_upstream_ratio: requiredString(
        cfg.fallback_upstream_ratio,
        endpoint
      ),
      model_price_ratios: requiredString(cfg.model_price_ratios, endpoint),
      exempt: requiredBoolean(cfg.exempt, endpoint),
      target_margin_percent: requiredString(
        cfg.target_margin_percent,
        endpoint
      ),
      buffer_percent: requiredString(cfg.buffer_percent, endpoint),
      enforce_mode: enforceMode as '' | ProfitEnforceMode,
      all_fail_policy: allFailPolicy as '' | ProfitAllFailPolicy,
      updated_at: requiredStrictInteger(cfg.updated_at, endpoint),
      updated_by: requiredStrictInteger(cfg.updated_by, endpoint),
    },
    configured: requiredBoolean(value.configured, endpoint),
    account_default_recharge_price_cny: optionalString(
      value.account_default_recharge_price_cny,
      endpoint
    ),
    global_default_recharge_price_cny: optionalString(
      value.global_default_recharge_price_cny,
      endpoint
    ),
    site_charge_price_cny: optionalString(
      value.site_charge_price_cny,
      endpoint
    ),
    site_charge_price_source: optionalString(
      value.site_charge_price_source,
      endpoint
    ),
    effective_bonus_percent: requiredString(
      value.effective_bonus_percent,
      endpoint
    ),
    net_revenue_factor: requiredString(value.net_revenue_factor, endpoint),
    verdict: parseProfitChannelVerdict(value.verdict, endpoint),
  }
}

export function parseMarginWarning(
  value: unknown,
  endpoint = EVALUATE_ENDPOINT
): ProfitMarginWarning {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    channel_id: requiredStrictInteger(value.channel_id, endpoint),
    channel_name: requiredString(value.channel_name, endpoint),
    channel_ratio: requiredString(value.channel_ratio, endpoint),
    cost_cap_cny: optionalString(value.cost_cap_cny, endpoint),
    worst_cost_cny: optionalString(value.worst_cost_cny, endpoint),
    worst_margin_percent: optionalString(value.worst_margin_percent, endpoint),
    min_safe_factor:
      value.min_safe_factor === undefined
        ? undefined
        : requiredString(value.min_safe_factor, endpoint),
    enforce_mode: oneOf(value.enforce_mode, PROFIT_ENFORCE_MODES, endpoint),
    failing_models: stringList(value.failing_models, endpoint),
  }
}

export function parseProfitEvaluateResult(
  value: unknown,
  endpoint = EVALUATE_ENDPOINT
): ProfitEvaluateResult {
  if (!isRecord(value) || !Array.isArray(value.warnings))
    invalidResponse(endpoint)
  return {
    enabled: requiredBoolean(value.enabled, endpoint),
    blocked: requiredBoolean(value.blocked, endpoint),
    warnings: value.warnings.map((w) => parseMarginWarning(w, endpoint)),
    verdict:
      value.verdict === undefined
        ? undefined
        : parseProfitChannelVerdict(value.verdict, endpoint),
  }
}

/** Extracts structured warnings when the server rejects a save with 409 MARGIN_BELOW_FLOOR. */
export function extractMarginFloorWarnings(
  cause: unknown
): ProfitMarginWarning[] | null {
  if (
    !(cause instanceof ApiError) ||
    cause.code !== MARGIN_BELOW_FLOOR_CODE ||
    !Array.isArray(cause.data)
  ) {
    return null
  }
  try {
    return cause.data.map((item) =>
      parseMarginWarning(item, MARGIN_BELOW_FLOOR_CODE)
    )
  } catch {
    return null
  }
}

export function isProfitControlConflict(cause: unknown): boolean {
  return (
    cause instanceof ApiError &&
    cause.status === 409 &&
    (cause.code === PROFIT_CONTROL_CONFLICT ||
      cause.code === CHANNEL_PROFIT_CONFLICT)
  )
}

export function formatMarginWarningSummary(
  warnings: ProfitMarginWarning[]
): string {
  return warnings
    .map((w) => {
      const models = w.failing_models.length
        ? ` [${w.failing_models.slice(0, 3).join(', ')}${w.failing_models.length > 3 ? '…' : ''}]`
        : ''
      return `${w.channel_name}${models} (${w.worst_cost_cny || '-'} / ${w.cost_cap_cny || '-'})`
    })
    .join('; ')
}

export const profitControlApi = {
  async loadConfig(signal?: AbortSignal): Promise<ProfitControlSettings> {
    return parseProfitControlSettings(
      await api.get(OPTION_ENDPOINT, undefined, { signal })
    )
  },
  async saveConfig(
    expectedVersion: number,
    config: ProfitControlConfig,
    force = false
  ): Promise<ProfitControlSettings> {
    const url = force ? `${OPTION_ENDPOINT}?force=1` : OPTION_ENDPOINT
    return parseProfitControlSettings(
      await api.patch(url, { expected_version: expectedVersion, config }),
      url
    )
  },
  async getMatrix(
    includeDisabled = false,
    signal?: AbortSignal
  ): Promise<ProfitMatrixView> {
    return parseProfitMatrix(
      await api.get(
        MATRIX_ENDPOINT,
        includeDisabled ? { include_disabled: 'true' } : undefined,
        { signal }
      )
    )
  },
  async evaluate(
    req: ProfitEvaluateRequest,
    signal?: AbortSignal
  ): Promise<ProfitEvaluateResult> {
    return parseProfitEvaluateResult(
      await api.post(EVALUATE_ENDPOINT, req, { signal })
    )
  },
  async listChannelSummaries(
    ids: number[],
    signal?: AbortSignal
  ): Promise<ProfitChannelVerdict[]> {
    const params = ids.length ? { ids: ids.join(',') } : undefined
    const raw = await api.get<unknown>(CHANNELS_ENDPOINT, params, { signal })
    if (!Array.isArray(raw)) invalidResponse(CHANNELS_ENDPOINT)
    return raw.map((item) => parseProfitChannelVerdict(item, CHANNELS_ENDPOINT))
  },
  async getChannelDetail(
    channelId: number,
    signal?: AbortSignal
  ): Promise<ProfitChannelDetailView> {
    const url = `/api/admin/channels/${channelId}/profit`
    return parseChannelProfitDetail(
      await api.get(url, undefined, { signal }),
      url
    )
  },
  async saveChannelConfig(
    channelId: number,
    input: ChannelProfitUpdateInput,
    force = false
  ): Promise<ProfitChannelDetailView> {
    const url = `/api/admin/channels/${channelId}/profit${force ? '?force=1' : ''}`
    return parseChannelProfitDetail(await api.put(url, input), url)
  },
}
