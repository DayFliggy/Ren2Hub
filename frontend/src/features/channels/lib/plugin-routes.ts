import type {
  PluginRelayRoute,
  TaskPluginOption,
} from '@/features/task-plugins/types'

const CONVERTER_LABELS: Record<string, string> = {
  anthropic_messages_to_openai_chat_completions:
    'Anthropic Messages -> OpenAI Chat',
  openai_chat_completions_to_anthropic_messages:
    'OpenAI Chat -> Anthropic Messages',
  openai_chat_completions_to_openai_responses: 'OpenAI Chat -> Responses',
  openai_responses_to_openai_chat_completions: 'OpenAI Responses -> Chat',
  openai_responses_to_gemini_generate_content: 'OpenAI Responses -> Gemini',
  openai_responses_to_claude_messages: 'OpenAI Responses -> Anthropic Messages',
  gemini_generate_content_to_openai_chat_completions: 'Gemini -> OpenAI Chat',
  openai_chat_completions_to_gemini_generate_content: 'OpenAI Chat -> Gemini',
  jina_rerank_to_sglang: 'Jina Rerank -> SGLang',
  claude_messages_to_openai_responses: 'Anthropic Messages -> OpenAI Responses',
  gemini_generate_content_to_openai_responses: 'Gemini -> OpenAI Responses',
}

export type PluginRouteConverterKind =
  { kind: 'native' } | { kind: 'plugin' } | { kind: 'named'; label: string }

/** Classifies a plugin relay route converter for badge display. */
export function describePluginRouteConverter(
  converter?: string
): PluginRouteConverterKind {
  const value = converter?.trim() ?? ''
  if (value === '' || value === 'none') return { kind: 'native' }
  if (value === 'plugin') return { kind: 'plugin' }
  const base = value.endsWith('+plugin')
    ? value.slice(0, -'+plugin'.length)
    : value
  return { kind: 'named', label: CONVERTER_LABELS[base] ?? base }
}

/** Extracts stored per-channel route switches from channel other_settings. */
export function parsePluginRoutes(raw: unknown): Record<string, boolean> {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const parsed: Record<string, boolean> = {}
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof value === 'boolean') parsed[key] = value
  }
  return parsed
}

/**
 * Computes the switches a channel keeps for its plugin's routes after one
 * changes: only switches differing from the route's default_enabled are kept.
 */
export function nextPluginRouteToggles(
  routes: PluginRelayRoute[],
  toggles: Record<string, boolean>,
  key: string,
  on: boolean
): Record<string, boolean> {
  const next: Record<string, boolean> = {}
  for (const route of routes) {
    const value = route.key === key ? on : toggles[route.key]
    if (value !== undefined && value !== route.default_enabled) {
      next[route.key] = value
    }
  }
  return next
}

/**
 * Returns the unique incoming_paths enabled on a provider channel after
 * applying channel-level plugin_routes switches, or null when unrestricted.
 * When toggles is null (e.g. settings are redacted for a non-root admin),
 * falls back to all declared relayPaths instead of assuming default switches.
 */
export function enabledPluginRelayPaths(
  option: TaskPluginOption | undefined,
  toggles: Record<string, boolean> | null
): string[] | null {
  if (!option) return null
  if (toggles === null) return option.relayPaths ?? null
  if (Array.isArray(option.relayRoutes)) {
    const seen = new Set<string>()
    const paths: string[] = []
    for (const route of option.relayRoutes) {
      const enabled = toggles[route.key] ?? route.default_enabled
      if (!enabled || seen.has(route.incoming_path)) continue
      seen.add(route.incoming_path)
      paths.push(route.incoming_path)
    }
    return paths
  }
  return option.relayPaths ?? null
}
