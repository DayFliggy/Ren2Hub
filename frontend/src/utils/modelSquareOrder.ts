import { invalidResponse, isRecord, parseStringArray } from '@/api/contracts'
import {
  MODEL_SQUARE_ORDER_SORTS,
  type ModelSquareOrder,
  type ModelSquareOrderSort,
} from '@/types/pricingReference'

export function isModelSquareOrderSort(
  value: string
): value is ModelSquareOrderSort {
  return (MODEL_SQUARE_ORDER_SORTS as readonly string[]).includes(value)
}

export function parseModelSquareOrder(
  value: unknown,
  endpoint: string
): ModelSquareOrder | undefined {
  if (value === undefined || value === null) return undefined
  if (!isRecord(value)) invalidResponse(endpoint)
  return {
    recommended: parseStringArray(value.recommended ?? [], endpoint),
    requests: parseStringArray(value.requests ?? [], endpoint),
    tokens: parseStringArray(value.tokens ?? [], endpoint),
  }
}

/**
 * Orders model usage rows for preview: highest usage first, equal positive
 * usage in plain byte order like the backend, and zero-usage models by locale
 * name order like the rest of the model square.
 */
export function compareModelUsage(
  a: { name: string; usage: number },
  b: { name: string; usage: number }
): number {
  if (a.usage !== b.usage) return b.usage - a.usage
  if (a.usage === 0) return a.name.localeCompare(b.name)
  if (a.name === b.name) return 0
  return a.name < b.name ? -1 : 1
}

/**
 * Sorts items according to a server-provided model square order list.
 * Items absent from the list follow it in locale name order.
 */
export function sortByModelSquareOrder<T>(
  items: readonly T[],
  getName: (item: T) => string,
  sort: ModelSquareOrderSort,
  modelOrder?: ModelSquareOrder
): T[] {
  const order = modelOrder?.[sort] ?? []
  const rank = new Map(order.map((name, index) => [name, index]))
  return [...items].sort((a, b) => {
    const nameA = getName(a)
    const nameB = getName(b)
    return (
      (rank.get(nameA) ?? order.length) - (rank.get(nameB) ?? order.length) ||
      nameA.localeCompare(nameB)
    )
  })
}
