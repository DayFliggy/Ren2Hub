import { api } from './client'
import {
  invalidResponse,
  isRecord,
  requiredBoolean,
  requiredStrictInteger,
  requiredString,
} from './contracts'

export interface ChannelIdentitySpecies {
  key: string
  name_zh: string
  name_en: string
  category?: string
  national_zh?: string
  national_en?: string
  tone: string
}

export type ChannelIdentitySource = 'upstream' | 'channel' | 'default'

export interface AnimalIdentityFields {
  animal_key: string
  display_name: string
  display_name_en: string
  custom_display_name: string
  custom_display_name_en: string
  customized: boolean
  updated_at: number
}

export interface ChannelIdentityItem extends AnimalIdentityFields {
  channel_id: number
  channel_name: string
  channel_type: number
  channel_status: number
  upstream_account_id: number
  source: ChannelIdentitySource
}

export interface ChannelIdentityList {
  species: ChannelIdentitySpecies[]
  items: ChannelIdentityItem[]
}

export interface ResolvedChannelIdentity extends AnimalIdentityFields {
  channel_id: number
  source: ChannelIdentitySource
}

export interface ChannelIdentityUpdate {
  animal_key: string
  display_name: string
  display_name_en: string
}

const root = '/api/admin/channel-identities'

function positiveId(value: number, endpoint: string): number {
  if (!Number.isSafeInteger(value) || value <= 0)
    throw new RangeError(`Invalid id for ${endpoint}`)
  return value
}

function parseSpecies(
  value: unknown,
  endpoint: string
): ChannelIdentitySpecies {
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    key: requiredString(value.key, endpoint, false),
    name_zh: requiredString(value.name_zh, endpoint, false),
    name_en: requiredString(value.name_en, endpoint, false),
    ...(value.category == null
      ? {}
      : { category: requiredString(value.category, endpoint) }),
    ...(value.national_zh == null
      ? {}
      : { national_zh: requiredString(value.national_zh, endpoint) }),
    ...(value.national_en == null
      ? {}
      : { national_en: requiredString(value.national_en, endpoint) }),
    tone: requiredString(value.tone, endpoint, false),
  }
}

function parseSource(value: unknown, endpoint: string): ChannelIdentitySource {
  if (value !== 'upstream' && value !== 'channel' && value !== 'default') {
    invalidResponse(endpoint)
  }
  return value
}

export function parseAnimalIdentityFields(
  value: Record<string, unknown>,
  endpoint: string
): AnimalIdentityFields {
  const updatedAt = requiredStrictInteger(value.updated_at, endpoint)
  if (updatedAt < 0) invalidResponse(endpoint)
  return {
    animal_key: requiredString(value.animal_key, endpoint, false),
    display_name: requiredString(value.display_name, endpoint, false),
    display_name_en: requiredString(value.display_name_en, endpoint, false),
    custom_display_name: requiredString(value.custom_display_name, endpoint),
    custom_display_name_en: requiredString(
      value.custom_display_name_en,
      endpoint
    ),
    customized: requiredBoolean(value.customized, endpoint),
    updated_at: updatedAt,
  }
}

export function parseChannelIdentityItem(
  value: unknown,
  endpoint = root
): ChannelIdentityItem {
  if (!isRecord(value)) invalidResponse(endpoint)
  const channelId = requiredStrictInteger(value.channel_id, endpoint)
  if (channelId <= 0) invalidResponse(endpoint)
  const accountId = requiredStrictInteger(value.upstream_account_id, endpoint)
  const source = parseSource(value.source, endpoint)
  if (accountId < 0 || accountId > 0 !== (source === 'upstream'))
    invalidResponse(endpoint)
  return {
    channel_id: channelId,
    channel_name: requiredString(value.channel_name, endpoint),
    channel_type: requiredStrictInteger(value.channel_type, endpoint),
    channel_status: requiredStrictInteger(value.channel_status, endpoint),
    upstream_account_id: accountId,
    source,
    ...parseAnimalIdentityFields(value, endpoint),
  }
}

export function parseResolvedChannelIdentity(
  value: unknown,
  endpoint = root
): ResolvedChannelIdentity {
  if (!isRecord(value)) invalidResponse(endpoint)
  const channelId = requiredStrictInteger(value.channel_id, endpoint)
  if (channelId <= 0) invalidResponse(endpoint)
  return {
    channel_id: channelId,
    source: parseSource(value.source, endpoint),
    ...parseAnimalIdentityFields(value, endpoint),
  }
}

export function parseChannelIdentityList(
  value: unknown,
  endpoint = root
): ChannelIdentityList {
  if (
    !isRecord(value) ||
    !Array.isArray(value.species) ||
    !Array.isArray(value.items)
  ) {
    invalidResponse(endpoint)
  }
  return {
    species: value.species.map((item) => parseSpecies(item, endpoint)),
    items: value.items.map((item) => parseChannelIdentityItem(item, endpoint)),
  }
}

export const channelIdentitiesApi = {
  async list(
    channelIds?: number[],
    signal?: AbortSignal
  ): Promise<ChannelIdentityList> {
    const params: Record<string, string> = {}
    if (channelIds && channelIds.length > 0) {
      const unique = [...new Set(channelIds)].map((id) => positiveId(id, root))
      params.channel_ids = unique.join(',')
    }
    const raw = await api.get<unknown>(
      root,
      Object.keys(params).length ? params : undefined,
      { signal }
    )
    return parseChannelIdentityList(raw, root)
  },

  async update(
    channelId: number,
    input: ChannelIdentityUpdate,
    signal?: AbortSignal
  ): Promise<ResolvedChannelIdentity> {
    const url = `${root}/${positiveId(channelId, root)}`
    const raw = await api.put<unknown>(url, input, { signal })
    return parseResolvedChannelIdentity(raw, url)
  },

  async reset(
    channelId: number,
    signal?: AbortSignal
  ): Promise<ResolvedChannelIdentity> {
    const url = `${root}/${positiveId(channelId, root)}`
    const raw = await api.delete<unknown>(url, undefined, { signal })
    return parseResolvedChannelIdentity(raw, url)
  },
}
