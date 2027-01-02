import { api } from './client'
import { parseModelEndpoints } from '@/utils/modelEndpoints'
import {
  invalidResponse,
  isRecord,
  parsePage,
  parseStringArray,
  requiredStrictInteger,
  requiredString,
} from './contracts'

export interface ModelMetadata {
  id: number
  model_name: string
  description: string
  icon: string
  tags: string
  vendor_id: number
  endpoints: string
  status: number
  sync_official: number
  name_rule: number
  bound_channels: { name: string; type: number }[]
  matched_models: string[]
  matched_count: number
  quota_types: number[]
  created_time: number | null
  updated_time: number | null
}
export interface ModelVendor {
  id: number
  name: string
  description: string
  icon: string
  status: number
  created_time: number | null
  updated_time: number | null
}
interface PrefillBase {
  id: number
  name: string
  description: string
}
export type PrefillGroup = PrefillBase &
  (
    | { type: 'model' | 'tag'; items: string[] }
    | { type: 'endpoint'; items: string }
  )
export type ModelInput = Omit<
  ModelMetadata,
  | 'id'
  | 'bound_channels'
  | 'matched_models'
  | 'matched_count'
  | 'quota_types'
  | 'created_time'
  | 'updated_time'
> & { id?: number }
export type VendorInput = Omit<
  ModelVendor,
  'id' | 'created_time' | 'updated_time'
> & { id?: number }
export type PrefillInput = Omit<PrefillBase, 'id'> & { id?: number } & (
    | { type: 'model' | 'tag'; items: string[] }
    | { type: 'endpoint'; items: string }
  )

function record(value: unknown, endpoint: string): Record<string, unknown> {
  if (!isRecord(value)) invalidResponse(endpoint)
  return value
}
function array<T>(
  value: unknown,
  endpoint: string,
  parse: (item: unknown, endpoint: string) => T
): T[] {
  if (!Array.isArray(value)) invalidResponse(endpoint)
  return value.map((item) => parse(item, endpoint))
}
function optionalText(value: unknown, endpoint: string): string {
  return value === undefined || value === null
    ? ''
    : requiredString(value, endpoint)
}
function optionalTime(value: unknown, endpoint: string): number | null {
  return value == null ? null : requiredStrictInteger(value, endpoint)
}
function flag(value: unknown, endpoint: string): number {
  const result = requiredStrictInteger(value, endpoint)
  if (result !== 0 && result !== 1) invalidResponse(endpoint)
  return result
}

export function parseModelMetadata(
  value: unknown,
  endpoint = '/api/models/'
): ModelMetadata {
  const row = record(value, endpoint)
  const nameRule = requiredStrictInteger(row.name_rule, endpoint)
  if (nameRule < 0 || nameRule > 3) invalidResponse(endpoint)
  return {
    id: requiredStrictInteger(row.id, endpoint),
    model_name: requiredString(row.model_name, endpoint, false),
    description: optionalText(row.description, endpoint),
    icon: optionalText(row.icon, endpoint),
    tags: optionalText(row.tags, endpoint),
    vendor_id:
      row.vendor_id == null
        ? 0
        : requiredStrictInteger(row.vendor_id, endpoint),
    endpoints: optionalText(row.endpoints, endpoint),
    status: flag(row.status, endpoint),
    sync_official: flag(row.sync_official, endpoint),
    name_rule: nameRule,
    bound_channels: array(row.bound_channels ?? [], endpoint, (item) => {
      const channel = record(item, endpoint)
      return {
        name: requiredString(channel.name, endpoint),
        type: requiredStrictInteger(channel.type, endpoint),
      }
    }),
    matched_models: parseStringArray(row.matched_models ?? [], endpoint),
    matched_count:
      row.matched_count == null
        ? 0
        : requiredStrictInteger(row.matched_count, endpoint),
    quota_types: array(row.quota_types ?? [], endpoint, (item) => {
      const quota = requiredStrictInteger(item, endpoint)
      if (quota !== 0 && quota !== 1) invalidResponse(endpoint)
      return quota
    }),
    created_time: optionalTime(row.created_time, endpoint),
    updated_time: optionalTime(row.updated_time, endpoint),
  }
}
export function parseModelVendor(
  value: unknown,
  endpoint = '/api/vendors/'
): ModelVendor {
  const row = record(value, endpoint)
  return {
    id: requiredStrictInteger(row.id, endpoint),
    name: requiredString(row.name, endpoint, false),
    description: optionalText(row.description, endpoint),
    icon: optionalText(row.icon, endpoint),
    status: flag(row.status, endpoint),
    created_time: optionalTime(row.created_time, endpoint),
    updated_time: optionalTime(row.updated_time, endpoint),
  }
}
export function parsePrefillGroup(
  value: unknown,
  endpoint = '/api/prefill_group/'
): PrefillGroup {
  const row = record(value, endpoint)
  if (row.type !== 'model' && row.type !== 'tag' && row.type !== 'endpoint')
    invalidResponse(endpoint)
  let items = row.items
  if (typeof items === 'string') {
    try {
      items = JSON.parse(items)
    } catch {
      invalidResponse(endpoint)
    }
  }
  const base = {
    id: requiredStrictInteger(row.id, endpoint),
    name: requiredString(row.name, endpoint, false),
    description: optionalText(row.description, endpoint),
  }
  if (row.type === 'endpoint') {
    try {
      return {
        ...base,
        type: 'endpoint',
        items: JSON.stringify(parseModelEndpoints(items), null, 2),
      }
    } catch {
      invalidResponse(endpoint)
    }
  }
  return { ...base, type: row.type, items: parseStringArray(items, endpoint) }
}

export interface SyncField {
  field: string
  local: string | number | null
  upstream: string | number
}
export interface SyncCandidate {
  model_name: string
  kind:
    | 'create'
    | 'update'
    | 'unchanged'
    | 'blocked'
    | 'missing_upstream'
    | 'missing_vendor'
  scope: 'site' | 'catalog'
  record_version: string
  fields: SyncField[]
  vendor_to_create: string
}
export interface SyncPreview {
  version: string
  locale: string
  candidates: SyncCandidate[]
}
export function parseSyncPreview(
  value: unknown,
  endpoint = '/api/models/sync_upstream/preview'
): SyncPreview {
  const data = record(value, endpoint)
  const source = record(data.source, endpoint)
  return {
    version: requiredString(source.version, endpoint, false),
    locale: requiredString(source.locale, endpoint, false),
    candidates: array(data.candidates, endpoint, (item) => {
      const candidate = record(item, endpoint)
      if (
        ![
          'create',
          'update',
          'unchanged',
          'blocked',
          'missing_upstream',
          'missing_vendor',
        ].includes(String(candidate.kind)) ||
        !['site', 'catalog'].includes(String(candidate.scope))
      )
        invalidResponse(endpoint)
      const actionable =
        candidate.kind === 'create' || candidate.kind === 'update'
      return {
        model_name: requiredString(candidate.model_name, endpoint, false),
        kind: candidate.kind as SyncCandidate['kind'],
        scope: candidate.scope as SyncCandidate['scope'],
        record_version: requiredString(
          candidate.record_version,
          endpoint,
          !actionable
        ),
        vendor_to_create: optionalText(candidate.vendor_to_create, endpoint),
        fields: array(candidate.fields, endpoint, (item) => {
          const field = record(item, endpoint)
          if (
            (field.local !== null &&
              typeof field.local !== 'string' &&
              typeof field.local !== 'number') ||
            (typeof field.upstream !== 'string' &&
              typeof field.upstream !== 'number')
          )
            invalidResponse(endpoint)
          return {
            field: requiredString(field.field, endpoint, false),
            local: field.local as string | number | null,
            upstream: field.upstream as string | number,
          }
        }),
      }
    }),
  }
}
export interface SyncSelection {
  model_name: string
  record_version: string
  create: boolean
  fields: string[]
}
export interface SyncRequest {
  source_version: string
  selections: SyncSelection[]
}
export interface SyncResult {
  created_models: string[]
  updated_models: { model_name: string; fields: string[] }[]
  created_vendors: string[]
}

export type ModelSquareSortMode = 'manual' | 'usage' | 'mixed'
export type ModelSquareSortMetric = 'requests' | 'tokens'
export type ModelSquareSortDays = 1 | 7 | 30

export interface ModelSquareOrderConfig {
  sort_mode: ModelSquareSortMode
  sort_metric: ModelSquareSortMetric
  sort_days: ModelSquareSortDays
  sort_models: string[]
}

export interface ModelSquareUsage {
  model_name: string
  icon?: string
  vendor_name?: string
  vendor_icon?: string
  requests: number
  tokens: number
}

export const DEFAULT_MODEL_SQUARE_ORDER: ModelSquareOrderConfig = {
  sort_mode: 'manual',
  sort_metric: 'tokens',
  sort_days: 7,
  sort_models: [],
}

const MODEL_SQUARE_OPTION_KEYS = {
  mode: 'model_square_setting.sort_mode',
  metric: 'model_square_setting.sort_metric',
  days: 'model_square_setting.sort_days',
  models: 'model_square_setting.sort_models',
} as const

function parseModelSquareUsageRow(
  value: unknown,
  endpoint: string
): ModelSquareUsage {
  const row = record(value, endpoint)
  const requests = requiredStrictInteger(row.requests ?? 0, endpoint)
  const tokens = requiredStrictInteger(row.tokens ?? 0, endpoint)
  if (requests < 0 || tokens < 0) invalidResponse(endpoint)
  return {
    model_name: requiredString(row.model_name, endpoint, false),
    ...(row.icon == null ? {} : { icon: requiredString(row.icon, endpoint) }),
    ...(row.vendor_name == null
      ? {}
      : { vendor_name: requiredString(row.vendor_name, endpoint) }),
    ...(row.vendor_icon == null
      ? {}
      : { vendor_icon: requiredString(row.vendor_icon, endpoint) }),
    requests,
    tokens,
  }
}

export function parseModelSquareOrderOptions(
  rows: Array<{ key: string; value: string }>
): ModelSquareOrderConfig {
  const map = new Map(rows.map((item) => [item.key, item.value]))
  const rawMode = map.get(MODEL_SQUARE_OPTION_KEYS.mode)
  const sort_mode: ModelSquareSortMode =
    rawMode === 'manual' || rawMode === 'usage' || rawMode === 'mixed'
      ? rawMode
      : DEFAULT_MODEL_SQUARE_ORDER.sort_mode
  const rawMetric = map.get(MODEL_SQUARE_OPTION_KEYS.metric)
  const sort_metric: ModelSquareSortMetric =
    rawMetric === 'requests' || rawMetric === 'tokens'
      ? rawMetric
      : DEFAULT_MODEL_SQUARE_ORDER.sort_metric
  const parsedDays = Number(map.get(MODEL_SQUARE_OPTION_KEYS.days))
  const sort_days: ModelSquareSortDays =
    parsedDays === 1 || parsedDays === 7 || parsedDays === 30
      ? parsedDays
      : DEFAULT_MODEL_SQUARE_ORDER.sort_days
  let sort_models: string[] = []
  const rawModels = map.get(MODEL_SQUARE_OPTION_KEYS.models)
  if (rawModels) {
    try {
      const parsed: unknown = JSON.parse(rawModels)
      if (Array.isArray(parsed)) {
        sort_models = [
          ...new Set(
            parsed.filter(
              (item): item is string => typeof item === 'string' && item !== ''
            )
          ),
        ]
      }
    } catch {
      sort_models = []
    }
  }
  return { sort_mode, sort_metric, sort_days, sort_models }
}

export const metadataApi = {
  async models(params: Record<string, unknown>, signal?: AbortSignal) {
    const endpoint = '/api/models/search'
    const data = record(await api.get(endpoint, params, { signal }), endpoint)
    const vendor_counts: Record<string, number> = {}
    for (const [id, count] of Object.entries(
      record(data.vendor_counts ?? {}, endpoint)
    ))
      vendor_counts[id] = requiredStrictInteger(count, endpoint)
    return { ...parsePage(data, endpoint, parseModelMetadata), vendor_counts }
  },
  /** Linked-model count per vendor id; the search response always carries
      the unfiltered counts, so one row is enough. */
  async vendorCounts(signal?: AbortSignal) {
    return (await metadataApi.models({ p: 1, page_size: 1 }, signal))
      .vendor_counts
  },
  async model(id: number, signal?: AbortSignal) {
    const endpoint = `/api/models/${id}`
    return parseModelMetadata(
      await api.get(endpoint, undefined, { signal }),
      endpoint
    )
  },
  async vendors(params: Record<string, unknown> = {}, signal?: AbortSignal) {
    const endpoint = '/api/vendors/search'
    return parsePage(
      await api.get(endpoint, params, { signal }),
      endpoint,
      parseModelVendor
    )
  },
  async allVendors(signal?: AbortSignal) {
    const result: ModelVendor[] = []
    for (let p = 1; ; p++) {
      const page = await metadataApi.vendors({ p, page_size: 100 }, signal)
      result.push(...page.items)
      if (result.length >= page.total) return result
      if (!page.items.length) invalidResponse('/api/vendors/search')
    }
  },
  async groups(signal?: AbortSignal, type?: PrefillGroup['type']) {
    const endpoint = '/api/prefill_group/'
    return array(
      (await api.get(endpoint, type ? { type } : undefined, { signal })) ?? [],
      endpoint,
      parsePrefillGroup
    )
  },
  async missing(signal?: AbortSignal) {
    return parseStringArray(
      (await api.get('/api/models/missing', undefined, { signal })) ?? [],
      '/api/models/missing'
    )
  },
  async saveModel(input: ModelInput): Promise<ModelMetadata> {
    return parseModelMetadata(
      input.id
        ? await api.put('/api/models/', input)
        : await api.post('/api/models/', input)
    )
  },
  saveVendor: (input: VendorInput) =>
    input.id
      ? api.put('/api/vendors/', input)
      : api.post('/api/vendors/', input),
  saveGroup: (input: PrefillInput) =>
    input.id
      ? api.put('/api/prefill_group/', input)
      : api.post('/api/prefill_group/', input),
  deleteModel: (id: number) => api.post(`/api/models/${id}/delete`),
  deleteVendor: (id: number) => api.post(`/api/vendors/${id}/delete`),
  deleteGroup: (id: number) => api.post(`/api/prefill_group/${id}/delete`),
  setModelStatus: (id: number, status: number) =>
    api.put('/api/models/?status_only=true', { id, status }),
  async preview(locale: string, signal?: AbortSignal) {
    return parseSyncPreview(
      await api.get('/api/models/sync_upstream/preview', { locale }, { signal })
    )
  },
  async sync(locale: string, request: SyncRequest): Promise<SyncResult> {
    const endpoint = '/api/models/sync_upstream'
    const data = record(
      await api.post(endpoint, { locale, ...request }),
      endpoint
    )
    return {
      created_models: parseStringArray(
        data.created_models === null ? [] : data.created_models,
        endpoint
      ),
      updated_models: array(
        data.updated_models === null ? [] : data.updated_models,
        endpoint,
        (item) => {
          const row = record(item, endpoint)
          return {
            model_name: requiredString(row.model_name, endpoint, false),
            fields: parseStringArray(row.fields, endpoint),
          }
        }
      ),
      created_vendors: parseStringArray(
        data.created_vendors === null ? [] : data.created_vendors,
        endpoint
      ),
    }
  },
  async squareUsage(
    days: ModelSquareSortDays = 7,
    signal?: AbortSignal
  ): Promise<ModelSquareUsage[]> {
    const endpoint = '/api/models/square_usage'
    const data = await api.get(endpoint, { days }, { signal })
    return array(data ?? [], endpoint, parseModelSquareUsageRow)
  },
  async getModelSquareOrder(
    signal?: AbortSignal
  ): Promise<ModelSquareOrderConfig> {
    const endpoint = '/api/option/'
    const rows = await api.get<Array<{ key: string; value: string }>>(
      endpoint,
      undefined,
      { signal }
    )
    if (!Array.isArray(rows)) invalidResponse(endpoint)
    return parseModelSquareOrderOptions(rows)
  },
  async saveModelSquareOrder(
    next: ModelSquareOrderConfig,
    previous?: ModelSquareOrderConfig
  ): Promise<void> {
    const updates: Array<{ key: string; value: string }> = []
    // Persist list and usage parameters before switching sort_mode so an
    // interrupted write does not activate a new mode with stale operands.
    const nextModelsJson = JSON.stringify(next.sort_models)
    const prevModelsJson = previous ? JSON.stringify(previous.sort_models) : ''
    if (!previous || nextModelsJson !== prevModelsJson) {
      updates.push({
        key: MODEL_SQUARE_OPTION_KEYS.models,
        value: nextModelsJson,
      })
    }
    if (!previous || next.sort_metric !== previous.sort_metric) {
      updates.push({
        key: MODEL_SQUARE_OPTION_KEYS.metric,
        value: next.sort_metric,
      })
    }
    if (!previous || next.sort_days !== previous.sort_days) {
      updates.push({
        key: MODEL_SQUARE_OPTION_KEYS.days,
        value: String(next.sort_days),
      })
    }
    if (!previous || next.sort_mode !== previous.sort_mode) {
      updates.push({
        key: MODEL_SQUARE_OPTION_KEYS.mode,
        value: next.sort_mode,
      })
    }
    for (const item of updates) {
      await api.put('/api/option/', item)
    }
  },
}
