import { api } from '@/api/client'
import { ApiError } from '@/api/types'
import {
  invalidResponse,
  isRecord,
  requiredStrictInteger,
  requiredString,
} from '@/api/contracts'

export type ChannelPriorityPosition = 'before' | 'after' | 'same'

export interface ChannelPriorityItem {
  id: number
  priority: number | null
}

export interface ChannelPriorityChange {
  id: number
  previous: number | null
  priority: number | null
}

export interface ChannelPriorityOrderSnapshot {
  revision: string
  items: ChannelPriorityItem[]
  changes: ChannelPriorityChange[]
}

export interface ChannelPriorityMoveInput {
  revision: string
  id: number
  target_id: number
  position: ChannelPriorityPosition
  preview: boolean
}

function parsePriorityValue(value: unknown, endpoint: string): number | null {
  if (value === null || value === undefined) return null
  return requiredStrictInteger(value, endpoint)
}

function parseOrderSnapshot(
  raw: unknown,
  endpoint: string
): ChannelPriorityOrderSnapshot {
  if (!isRecord(raw) || !Array.isArray(raw.items)) invalidResponse(endpoint)
  const revision = requiredString(raw.revision, endpoint, false)
  const items: ChannelPriorityItem[] = raw.items.map((item) => {
    if (!isRecord(item)) invalidResponse(endpoint)
    return {
      id: requiredStrictInteger(item.id, endpoint),
      priority: parsePriorityValue(item.priority, endpoint),
    }
  })
  const rawChanges = Array.isArray(raw.changes) ? raw.changes : []
  const changes: ChannelPriorityChange[] = rawChanges.map((change) => {
    if (!isRecord(change)) invalidResponse(endpoint)
    return {
      id: requiredStrictInteger(change.id, endpoint),
      previous: parsePriorityValue(change.previous, endpoint),
      priority: parsePriorityValue(change.priority, endpoint),
    }
  })
  return { revision, items, changes }
}

export async function fetchChannelPriorityOrder(
  signal?: AbortSignal
): Promise<ChannelPriorityOrderSnapshot> {
  const endpoint = '/api/channel/priority/order'
  const raw = await api.get<unknown>(endpoint, undefined, { signal })
  return parseOrderSnapshot(raw, endpoint)
}

export async function reorderChannelPriority(
  input: ChannelPriorityMoveInput,
  signal?: AbortSignal
): Promise<ChannelPriorityOrderSnapshot> {
  const endpoint = '/api/channel/priority/reorder'
  const raw = await api.post<unknown>(endpoint, input, { signal })
  return parseOrderSnapshot(raw, endpoint)
}

export function sortChannelPriorityItems(
  items: readonly ChannelPriorityItem[]
): ChannelPriorityItem[] {
  return [...items].sort((left, right) => {
    const leftPriority = left.priority ?? 0
    const rightPriority = right.priority ?? 0
    if (leftPriority !== rightPriority) return rightPriority - leftPriority
    return left.id - right.id
  })
}

export function isChannelPriorityConflictError(error: unknown): boolean {
  if (error instanceof ApiError) {
    if (error.status === 409) return true
    if (error.code === 'CHANNEL_PRIORITY_CONFLICT') return true
    if (/priorit.*changed|conflict/i.test(error.message)) return true
  }
  if (
    error instanceof Error &&
    /priorit.*changed|conflict/i.test(error.message)
  ) {
    return true
  }
  return false
}
