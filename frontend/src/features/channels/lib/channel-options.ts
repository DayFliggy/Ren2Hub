export type ChannelHttpProtocol = 'auto' | 'http1'
export type ChannelToolLossPolicy = '' | 'safe' | 'strict'

export const MAX_HTTP2_CONNECTION_SHARDS = 8

export function normalizeHttpProtocol(value: unknown): ChannelHttpProtocol {
  return typeof value === 'string' && value.trim().toLowerCase() === 'http1'
    ? 'http1'
    : 'auto'
}

export function normalizeHttp2ConnectionShards(value: unknown): number {
  const parsed =
    typeof value === 'number'
      ? value
      : typeof value === 'string'
        ? Number.parseInt(value.trim(), 10)
        : Number.NaN
  if (!Number.isInteger(parsed) || parsed <= 1) return 1
  if (parsed > MAX_HTTP2_CONNECTION_SHARDS) return MAX_HTTP2_CONNECTION_SHARDS
  return parsed
}

export function normalizeToolLossPolicy(value: unknown): ChannelToolLossPolicy {
  if (typeof value !== 'string') return ''
  const trimmed = value.trim().toLowerCase()
  if (trimmed === 'safe' || trimmed === 'strict') return trimmed
  return ''
}

export function parseIgnoredModelsCsv(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(',')) {
    const trimmed = part.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

export function formatIgnoredModelsCsv(value: unknown): string {
  if (!Array.isArray(value)) return ''
  return parseIgnoredModelsCsv(
    value.filter((item): item is string => typeof item === 'string').join(',')
  ).join(', ')
}
