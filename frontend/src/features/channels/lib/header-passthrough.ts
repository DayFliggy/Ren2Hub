/**
 * Wildcard header key that instructs the relay (relay/channel/api_request.go)
 * to forward all non-restricted client request headers upstream.
 */
export const HEADER_PASSTHROUGH_ALL_KEY = '*'

export type HeaderPassthroughState = 'enabled' | 'disabled' | 'invalid'

function parseHeaderOverrideObject(
  headerOverride: string | undefined
): Record<string, unknown> | null {
  const trimmed = headerOverride?.trim()
  if (!trimmed) return {}
  try {
    const parsed: unknown = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>
    }
  } catch {
    // Invalid JSON cannot be structurally toggled.
  }
  return null
}

function isPassthroughAllKey(key: string): boolean {
  return key.trim() === HEADER_PASSTHROUGH_ALL_KEY
}

export function getHeaderPassthroughState(
  headerOverride: string | undefined
): HeaderPassthroughState {
  const parsed = parseHeaderOverrideObject(headerOverride)
  if (parsed === null) return 'invalid'
  return Object.keys(parsed).some(isPassthroughAllKey) ? 'enabled' : 'disabled'
}

export function setHeaderPassthrough(
  headerOverride: string | undefined,
  enabled: boolean
): string {
  const parsed = parseHeaderOverrideObject(headerOverride)
  if (parsed === null) return headerOverride ?? ''
  const rest = Object.fromEntries(
    Object.entries(parsed).filter(([key]) => !isPassthroughAllKey(key))
  )
  if (!enabled) {
    return Object.keys(rest).length === 0 ? '' : JSON.stringify(rest, null, 2)
  }
  return JSON.stringify(
    { [HEADER_PASSTHROUGH_ALL_KEY]: true, ...rest },
    null,
    2
  )
}
