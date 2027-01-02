export interface CacheRateFields {
  input_tokens?: number
  cache_rate_read_tokens?: number
}

/**
 * Computes the input token cache hit rate as a percentage [0, 100].
 * Returns null when the denominator (input_tokens) is missing or zero,
 * when the numerator is missing or negative, or when numerator > denominator,
 * so callers render '—' instead of fabricating 0% or 100%.
 */
export function computeCacheRate(
  cacheReadTokens: number | undefined,
  inputTokens: number | undefined
): number | null {
  if (
    typeof inputTokens !== 'number' ||
    !Number.isFinite(inputTokens) ||
    inputTokens <= 0
  ) {
    return null
  }
  if (
    typeof cacheReadTokens !== 'number' ||
    !Number.isFinite(cacheReadTokens) ||
    cacheReadTokens < 0 ||
    cacheReadTokens > inputTokens
  ) {
    return null
  }
  return (cacheReadTokens / inputTokens) * 100
}

/**
 * Aggregates cache rate across rows by summing matched numerators and
 * denominators first (never averaging per-row percentages). Rows with missing
 * pairs or cache_rate_read_tokens > input_tokens are excluded, matching
 * backend model/usedata.go pairing.
 */
export function aggregateCacheRate(rows: readonly CacheRateFields[]): {
  input_tokens: number
  cache_rate_read_tokens: number
  rate: number | null
} {
  let inputTokens = 0
  let cacheReadTokens = 0
  for (const row of rows) {
    const input = row.input_tokens
    const read = row.cache_rate_read_tokens
    if (
      typeof input === 'number' &&
      typeof read === 'number' &&
      Number.isFinite(input) &&
      Number.isFinite(read) &&
      input > 0 &&
      read >= 0 &&
      read <= input
    ) {
      inputTokens += input
      cacheReadTokens += read
    }
  }
  return {
    input_tokens: inputTokens,
    cache_rate_read_tokens: cacheReadTokens,
    rate: computeCacheRate(cacheReadTokens, inputTokens),
  }
}

export function formatCacheRate(rate: number | null): string {
  if (rate === null) return '—'
  return `${rate.toFixed(1)}%`
}
