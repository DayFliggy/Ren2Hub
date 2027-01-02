import type { TaskPluginOption } from '@/features/task-plugins/types'
import { parseModelMapping } from './modelMapping'

export function splitModelCsv(csv: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of csv.split(',')) {
    const item = raw.trim()
    if (!item || seen.has(item)) continue
    seen.add(item)
    out.push(item)
  }
  return out
}

export interface ReconcilePluginModelsResult {
  models: string
  /** Models that were automatically added by plugin binding (not pre-existing manual entries). */
  autoAdded: string[]
}

/**
 * Keeps a New API (type 60) channel's model list in sync when task extend
 * plugins are bound or unbound: newly bound plugins add their declared models
 * and track only newly inserted entries in `autoAdded`; unbinding a plugin
 * removes only entries tracked in `autoAdded` that are no longer declared by
 * any remaining bound plugin. Hand-entered models stay intact even if they share
 * a name with a plugin's declared models.
 */
export function reconcileBoundPluginModels(
  currentModelsCsv: string,
  prevPluginKeys: readonly string[],
  nextPluginKeys: readonly string[],
  pluginOptions: readonly Pick<TaskPluginOption, 'key' | 'models'>[],
  prevAutoAdded: readonly string[] = []
): ReconcilePluginModelsResult {
  const byKey = new Map<string, readonly string[]>()
  for (const item of pluginOptions) {
    if (Array.isArray(item.models)) {
      byKey.set(item.key, item.models)
    }
  }
  const prevDeclared = new Set<string>()
  for (const key of prevPluginKeys) {
    for (const model of byKey.get(key) ?? []) {
      const trimmed = model.trim()
      if (trimmed) prevDeclared.add(trimmed)
    }
  }
  const nextDeclared = new Set<string>()
  const nextOrdered: string[] = []
  for (const key of nextPluginKeys) {
    for (const model of byKey.get(key) ?? []) {
      const trimmed = model.trim()
      if (!trimmed || nextDeclared.has(trimmed)) continue
      nextDeclared.add(trimmed)
      nextOrdered.push(trimmed)
    }
  }

  const current = splitModelCsv(currentModelsCsv)
  const autoAddedSet = new Set(prevAutoAdded)
  const kept = current.filter(
    (model) =>
      !(autoAddedSet.has(model) && prevDeclared.has(model)) ||
      nextDeclared.has(model)
  )
  const keptSet = new Set(kept)
  for (const model of [...autoAddedSet]) {
    if (!keptSet.has(model) || !nextDeclared.has(model)) {
      autoAddedSet.delete(model)
    }
  }
  for (const model of nextOrdered) {
    if (!keptSet.has(model)) {
      keptSet.add(model)
      kept.push(model)
      autoAddedSet.add(model)
    }
  }
  return {
    models: kept.join(','),
    autoAdded: [...autoAddedSet],
  }
}

/**
 * Returns mapping source aliases (keys in model_mapping) that are missing from
 * the channel's `models` list. The backend builds channel abilities strictly
 * from `models`, so missing aliases cannot be routed until added.
 */
export function findMissingMappingModels(
  modelsCsv: string,
  mappingText: string
): string[] {
  const parsed = parseModelMapping(mappingText)
  if (!parsed.ok || parsed.rows.length === 0) return []
  const existing = new Set(splitModelCsv(modelsCsv))
  const missing: string[] = []
  const seen = new Set<string>()
  for (const row of parsed.rows) {
    const alias = row.from.trim()
    if (!alias || existing.has(alias) || seen.has(alias)) continue
    seen.add(alias)
    missing.push(alias)
  }
  return missing
}

/**
 * Resolves the effective model names served by a channel: every directly
 * exposed model in `modelsCsv` plus the final target reached by following
 * `model_mapping` from each exposed model (matching backend
 * `followChannelModelMapping`: self-mappings stop at the current hop,
 * multi-hop intermediates are not emitted, and non-self cycles are ignored).
 * Stale mappings whose source alias is not in `modelsCsv` are ignored.
 */
export function resolveExposedModelTargets(
  modelsCsv: string,
  modelMapping = ''
): string[] {
  const exposed = splitModelCsv(modelsCsv)
  if (exposed.length === 0) return []

  const parsed = parseModelMapping(modelMapping)
  const modelMap = new Map<string, string>()
  if (parsed.ok) {
    for (const row of parsed.rows) {
      const key = row.from.trim()
      const target = row.to.trim()
      if (key && target) modelMap.set(key, target)
    }
  }

  const seen = new Set<string>()
  const targets: string[] = []
  const add = (name: string) => {
    if (!name || seen.has(name)) return
    seen.add(name)
    targets.push(name)
  }

  for (const model of exposed) {
    add(model)
    if (!modelMap.has(model)) continue
    let current = model
    const visited = new Set<string>([current])
    while (true) {
      const next = modelMap.get(current)
      if (!next) {
        add(current)
        break
      }
      if (visited.has(next)) {
        if (next === current) add(current)
        break
      }
      visited.add(next)
      current = next
    }
  }
  return targets
}

/**
 * Detects multi-hop cycles (length >= 2) in a model mapping graph.
 * Direct self-mapping (`a -> a`) is permitted by backend relay resolution,
 * whereas `a -> b -> a` triggers `model_mapping_contains_cycle`.
 */
export function detectModelMappingCycle(
  mapping: Readonly<Record<string, string>>
): string[] | null {
  const state = new Map<string, 1 | 2>() // 1 = visiting, 2 = done
  for (const start of Object.keys(mapping)) {
    if (state.get(start) === 2) continue
    const trail: string[] = []
    const pos = new Map<string, number>()
    let cur: string | undefined = start
    while (cur !== undefined && Object.hasOwn(mapping, cur)) {
      const next: string | undefined = mapping[cur]
      if (next === cur) {
        state.set(cur, 2)
        break
      }
      if (pos.has(cur)) {
        return trail.slice(pos.get(cur)!)
      }
      if (state.get(cur) === 2) break
      pos.set(cur, trail.length)
      trail.push(cur)
      state.set(cur, 1)
      cur = next
    }
    for (const node of trail) {
      state.set(node, 2)
    }
  }
  return null
}

export type BatchRedirectMode = 'add_prefix' | 'strip_prefix'

export interface BatchRedirectResult {
  models: string
  modelMapping: string
  addedCount: number
  conflictCount: number
  cycleCount: number
}

/**
 * Generates model_mapping aliases for the channel's current models and appends
 * the new aliases to `models` so they are immediately routable. Existing
 * conflicting aliases and candidate entries that would form a mapping cycle are
 * skipped rather than silently overwriting or breaking routing.
 */
export function applyBatchModelRedirect(
  modelsCsv: string,
  mappingText: string,
  mode: BatchRedirectMode,
  rawPrefix: string
): BatchRedirectResult {
  const prefix = rawPrefix.trim()
  if (!prefix) {
    return {
      models: modelsCsv,
      modelMapping: mappingText,
      addedCount: 0,
      conflictCount: 0,
      cycleCount: 0,
    }
  }
  const parsed = parseModelMapping(mappingText)
  if (!parsed.ok) {
    return {
      models: modelsCsv,
      modelMapping: mappingText,
      addedCount: 0,
      conflictCount: 0,
      cycleCount: 0,
    }
  }
  const mapObj: Record<string, string> = {}
  for (const row of parsed.rows) {
    if (row.from.trim()) mapObj[row.from.trim()] = row.to.trim()
  }
  const models = splitModelCsv(modelsCsv)
  const modelSet = new Set(models)
  let addedCount = 0
  let conflictCount = 0
  let cycleCount = 0

  for (const model of [...models]) {
    const alias =
      mode === 'add_prefix'
        ? model.startsWith(prefix)
          ? ''
          : `${prefix}${model}`
        : model.startsWith(prefix) && model.length > prefix.length
          ? model.slice(prefix.length)
          : ''
    if (!alias || alias === model) continue
    if (Object.hasOwn(mapObj, alias)) {
      if (mapObj[alias] !== model) {
        conflictCount++
      }
      continue
    }
    const candidate = { ...mapObj, [alias]: model }
    if (detectModelMappingCycle(candidate) !== null) {
      cycleCount++
      continue
    }
    mapObj[alias] = model
    addedCount++
    if (!modelSet.has(alias)) {
      modelSet.add(alias)
      models.push(alias)
    }
  }

  return {
    models: models.join(','),
    modelMapping:
      Object.keys(mapObj).length > 0 ? JSON.stringify(mapObj, null, 2) : '',
    addedCount,
    conflictCount,
    cycleCount,
  }
}

export interface DedupeBatchKeysResult {
  value: string
  removedCount: number
  totalCount: number
}

function canonicalizeJsonValue(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map((item) => canonicalizeJsonValue(item)).join(',')}]`
  }
  if (value && typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>).sort(
      ([a], [b]) => a.localeCompare(b)
    )
    return `{${entries.map(([k, v]) => `${JSON.stringify(k)}:${canonicalizeJsonValue(v)}`).join(',')}}`
  }
  return JSON.stringify(value)
}

/**
 * Removes blank lines and duplicate keys from multi-key batch input while
 * keeping single-key-per-channel order. For Vertex JSON service-account arrays,
 * deduplicates parsed elements by canonical key-sorted JSON serialization.
 */
export function dedupeBatchKeys(
  rawKeys: string,
  isVertexJsonArray = false
): DedupeBatchKeysResult {
  const trimmed = rawKeys.trim()
  if (!trimmed) return { value: '', removedCount: 0, totalCount: 0 }
  if (isVertexJsonArray) {
    try {
      const parsed: unknown = JSON.parse(trimmed)
      if (!Array.isArray(parsed)) {
        return { value: rawKeys, removedCount: 0, totalCount: 1 }
      }
      const seen = new Set<string>()
      const kept: unknown[] = []
      let removedCount = 0
      for (const item of parsed) {
        const key =
          typeof item === 'string' ? item.trim() : canonicalizeJsonValue(item)
        if (!key) {
          removedCount++
          continue
        }
        if (seen.has(key)) {
          removedCount++
          continue
        }
        seen.add(key)
        kept.push(typeof item === 'string' ? key : item)
      }
      return {
        value: kept.length > 0 ? JSON.stringify(kept, null, 2) : '',
        removedCount,
        totalCount: kept.length,
      }
    } catch {
      return { value: rawKeys, removedCount: 0, totalCount: 0 }
    }
  }
  const seen = new Set<string>()
  const kept: string[] = []
  let removedCount = 0
  for (const line of rawKeys.split(/\r?\n/)) {
    const key = line.trim()
    if (!key) continue
    if (seen.has(key)) {
      removedCount++
      continue
    }
    seen.add(key)
    kept.push(key)
  }
  return {
    value: kept.join('\n'),
    removedCount,
    totalCount: kept.length,
  }
}

export function isVertexRegionValidJsonWithDefault(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  try {
    const parsed: unknown = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return false
    }
    const defaultVal = (parsed as Record<string, unknown>).default
    return typeof defaultVal === 'string' && defaultVal.trim().length > 0
  } catch {
    return false
  }
}

export function isValidStatusCodeMapping(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return true
  if (new TextEncoder().encode(trimmed).length > 1024) return false
  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return false
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return false
  }
  const validCode = (v: unknown): boolean => {
    if (typeof v === 'number') {
      return Number.isInteger(v) && v >= 100 && v <= 599
    }
    if (typeof v === 'string') {
      return /^[1-5]\d{2}$/.test(v.trim())
    }
    return false
  }
  for (const [k, v] of Object.entries(parsed)) {
    if (!/^[1-5]\d{2}$/.test(k.trim()) || !validCode(v)) {
      return false
    }
  }
  return true
}

export function parseVertexJsonFiles(
  contents: readonly string[]
):
  | { ok: true; json: string; count: number }
  | { ok: false; errorIndex: number } {
  const items: unknown[] = []
  for (let i = 0; i < contents.length; i++) {
    const text = (contents[i] ?? '').trim()
    if (!text) continue
    try {
      const parsed: unknown = JSON.parse(text)
      if (Array.isArray(parsed)) {
        for (const entry of parsed) {
          if (entry && typeof entry === 'object' && !Array.isArray(entry)) {
            items.push(entry)
          } else {
            return { ok: false, errorIndex: i }
          }
        }
      } else if (parsed && typeof parsed === 'object') {
        items.push(parsed)
      } else {
        return { ok: false, errorIndex: i }
      }
    } catch {
      return { ok: false, errorIndex: i }
    }
  }
  return {
    ok: true,
    json: items.length > 0 ? JSON.stringify(items, null, 2) : '',
    count: items.length,
  }
}
