import { describe, expect, it } from 'vitest'

import {
  compareModelUsage,
  isModelSquareOrderSort,
  parseModelSquareOrder,
  sortByModelSquareOrder,
} from '@/utils/modelSquareOrder'
import type { ModelSquareOrder } from '@/types/pricingReference'

describe('modelSquareOrder utilities', () => {
  it('recognizes model square order sort keys', () => {
    expect(isModelSquareOrderSort('recommended')).toBe(true)
    expect(isModelSquareOrderSort('requests')).toBe(true)
    expect(isModelSquareOrderSort('tokens')).toBe(true)
    expect(isModelSquareOrderSort('name')).toBe(false)
    expect(isModelSquareOrderSort('input-asc')).toBe(false)
  })

  it('parses optional server model_order payloads strictly', () => {
    expect(parseModelSquareOrder(undefined, '/api/pricing')).toBeUndefined()
    expect(
      parseModelSquareOrder(
        {
          recommended: ['gamma', 'alpha'],
          requests: ['beta'],
          tokens: ['gamma'],
        },
        '/api/pricing'
      )
    ).toEqual({
      recommended: ['gamma', 'alpha'],
      requests: ['beta'],
      tokens: ['gamma'],
    })
    expect(() =>
      parseModelSquareOrder({ recommended: [123] }, '/api/pricing')
    ).toThrow(/Invalid API response/)
  })

  it('orders listed models first and falls back to name order for the rest', () => {
    const models = ['zeta', 'alpha', 'gamma', 'beta']
    const order: ModelSquareOrder = {
      recommended: ['gamma', 'zeta'],
      requests: ['beta', 'gamma'],
      tokens: ['alpha'],
    }
    expect(
      sortByModelSquareOrder(models, (m) => m, 'recommended', order)
    ).toEqual(['gamma', 'zeta', 'alpha', 'beta'])
    expect(sortByModelSquareOrder(models, (m) => m, 'requests', order)).toEqual(
      ['beta', 'gamma', 'alpha', 'zeta']
    )
    expect(sortByModelSquareOrder(models, (m) => m, 'tokens', order)).toEqual([
      'alpha',
      'beta',
      'gamma',
      'zeta',
    ])
    expect(
      sortByModelSquareOrder(models, (m) => m, 'recommended', undefined)
    ).toEqual(['alpha', 'beta', 'gamma', 'zeta'])
  })

  it('compares usage descending, byte-order on positive ties, locale on zero', () => {
    const rows = [
      { name: 'gamma', usage: 10 },
      { name: 'Kappa', usage: 10 },
      { name: 'beta', usage: 25 },
      { name: 'delta', usage: 0 },
      { name: 'alpha', usage: 0 },
    ]
    rows.sort(compareModelUsage)
    expect(rows.map((item) => item.name)).toEqual([
      'beta',
      'Kappa',
      'gamma',
      'alpha',
      'delta',
    ])
  })
})
