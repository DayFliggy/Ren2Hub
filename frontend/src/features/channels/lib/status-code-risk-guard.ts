const NON_REDIRECTABLE_STATUS_CODES = new Set([504, 524])

function parseStatusCodeKey(rawKey: string): number | null {
  const normalized = rawKey.trim()
  if (!/^[1-5]\d{2}$/.test(normalized)) return null
  return Number.parseInt(normalized, 10)
}

function parseStatusCodeTarget(rawValue: unknown): number | null {
  if (typeof rawValue === 'number' && Number.isInteger(rawValue)) {
    return rawValue >= 100 && rawValue <= 599 ? rawValue : null
  }
  if (typeof rawValue === 'string') {
    const normalized = rawValue.trim()
    if (!/^[1-5]\d{2}$/.test(normalized)) return null
    const code = Number.parseInt(normalized, 10)
    return code >= 100 && code <= 599 ? code : null
  }
  return null
}

/**
 * Returns sorted `504 -> X` / `524 -> X` redirect rules found in a status code
 * mapping JSON string. Self-mappings (e.g. `504 -> 504`) are excluded.
 */
export function collectDisallowedStatusCodeRedirects(
  statusCodeMappingStr: string
): string[] {
  if (!statusCodeMappingStr?.trim()) return []

  let parsed: unknown
  try {
    parsed = JSON.parse(statusCodeMappingStr)
  } catch {
    return []
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return []

  const risky: string[] = []
  for (const [rawFrom, rawTo] of Object.entries(
    parsed as Record<string, unknown>
  )) {
    const fromCode = parseStatusCodeKey(rawFrom)
    const toCode = parseStatusCodeTarget(rawTo)
    if (fromCode === null || toCode === null) continue
    if (!NON_REDIRECTABLE_STATUS_CODES.has(fromCode)) continue
    if (fromCode === toCode) continue
    risky.push(`${fromCode} -> ${toCode}`)
  }

  return [...new Set(risky)].sort()
}

/**
 * Returns only the newly introduced 504/524 redirect rules compared against
 * the previously saved mapping, so unrelated edits on a channel that already
 * acknowledged a rule do not re-prompt.
 */
export function collectNewDisallowedStatusCodeRedirects(
  originalStr: string,
  currentStr: string
): string[] {
  const currentRisky = collectDisallowedStatusCodeRedirects(currentStr)
  if (currentRisky.length === 0) return []

  const originalSet = new Set(collectDisallowedStatusCodeRedirects(originalStr))
  return currentRisky.filter((rule) => !originalSet.has(rule))
}
