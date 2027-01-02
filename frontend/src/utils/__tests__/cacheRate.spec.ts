import { describe, expect, it } from 'vitest'
import {
  aggregateCacheRate,
  computeCacheRate,
  formatCacheRate,
} from '@/utils/cacheRate'

describe('cacheRate utilities', () => {
  it('returns null when denominator or numerator is missing, zero, or out of range', () => {
    expect(computeCacheRate(100, 0)).toBeNull()
    expect(computeCacheRate(100, undefined)).toBeNull()
    expect(computeCacheRate(undefined, 100)).toBeNull()
    expect(computeCacheRate(-1, 100)).toBeNull()
    expect(computeCacheRate(1200, 1000)).toBeNull()
    expect(formatCacheRate(null)).toBe('—')
  })

  it('computes percentage when 0 <= read <= input', () => {
    expect(computeCacheRate(250, 1000)).toBe(25)
    expect(formatCacheRate(25)).toBe('25.0%')
    expect(computeCacheRate(0, 1000)).toBe(0)
    expect(formatCacheRate(0)).toBe('0.0%')
    expect(computeCacheRate(1000, 1000)).toBe(100)
    expect(formatCacheRate(100)).toBe('100.0%')
  })

  it('aggregates by total matched pairs and skips unpaired or overflowing rows', () => {
    // Row 1: 10/10, Row 2: 0/90 -> valid total 10/100 = 10%
    // Row 3: missing numerator -> skipped
    // Row 4: numerator > denominator -> skipped
    // Row 5: denominator 0 -> skipped
    const agg = aggregateCacheRate([
      { input_tokens: 10, cache_rate_read_tokens: 10 },
      { input_tokens: 90, cache_rate_read_tokens: 0 },
      { input_tokens: 500 },
      { input_tokens: 100, cache_rate_read_tokens: 120 },
      { input_tokens: 0, cache_rate_read_tokens: 0 },
    ])
    expect(agg.input_tokens).toBe(100)
    expect(agg.cache_rate_read_tokens).toBe(10)
    expect(agg.rate).toBe(10)
  })
})
