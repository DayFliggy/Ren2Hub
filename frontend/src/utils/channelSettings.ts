export interface AdvancedChannelRoute extends Record<string, unknown> {
  incoming_path: string
  upstream_path: string
  converter: string
  models?: string[]
  pass_through_body_enabled?: boolean
  auth?: { type: string; name?: string; value?: string }
}

export interface AdvancedChannelConfig extends Record<string, unknown> {
  advanced_routes: AdvancedChannelRoute[]
}

const openAIFieldTypes = [1, 58, 59, 60, 62, 63]
const claudeFieldTypes = [14, 58, 59, 60, 62, 63]
const sharedFieldTypes = [1, 14, 58, 59, 60, 62, 63]

export const CHANNEL_SETTING_FIELDS = [
  { key: 'allow_service_tier', types: sharedFieldTypes },
  { key: 'disable_store', types: openAIFieldTypes },
  { key: 'allow_safety_identifier', types: openAIFieldTypes },
  { key: 'allow_include_obfuscation', types: openAIFieldTypes },
  { key: 'allow_inference_geo', types: sharedFieldTypes },
  { key: 'allow_speed', types: claudeFieldTypes },
  { key: 'claude_beta_query', types: [14] },
  { key: 'ollama_openai_chat', types: [4] },
] as const

export type ChannelSettingField = (typeof CHANNEL_SETTING_FIELDS)[number]['key']

export function parseChannelObject(value: unknown): Record<string, unknown> {
  if (value === '' || value === undefined || value === null) return {}
  const parsed: unknown = typeof value === 'string' ? JSON.parse(value) : value
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
    throw new Error('Expected a JSON object')
  return structuredClone(parsed as Record<string, unknown>)
}

function storedPluginKeys(setting: Record<string, unknown>) {
  const single =
    typeof setting.task_plugin_key === 'string' ? setting.task_plugin_key : ''
  const list = Array.isArray(setting.task_extend_plugin_keys)
    ? setting.task_extend_plugin_keys.filter(
        (key): key is string => typeof key === 'string'
      )
    : []
  return { single, list }
}

/**
 * Mirrors ChannelSettings.TaskPluginBindings in relaykit/dto/channel_settings.go:
 * the sorted, de-duplicated set bound through either field. UpdateChannel
 * compares this set to decide whether a save rebinds plugins.
 */
function taskPluginBindings(setting: Record<string, unknown>): string[] {
  const { single, list } = storedPluginKeys(setting)
  return [...new Set([single, ...list].filter(Boolean))].sort()
}

/**
 * Plugin keys the channel form edits, read as upstream readTaskExtendPluginKeys
 * does: type 61 binds task_plugin_key alone, type 60 binds the union of both
 * fields, other types bind nothing.
 */
export function formTaskPluginKeys(
  type: number,
  setting: Record<string, unknown>
): string[] {
  const { single, list } = storedPluginKeys(setting)
  const keys = [single, ...(type === 60 ? list : [])]
    .map((key) => key.trim())
    .filter(Boolean)
  if (type === 61) return keys.slice(0, 1)
  return type === 60 ? [...new Set(keys)] : []
}

/**
 * Writes the form's plugin selection the way upstream buildSettingJSON does:
 * type 61 keeps task_plugin_key only, type 60 keeps task_extend_plugin_keys
 * only, other types keep neither. An unchanged type and binding set keep the
 * original fields; changing type converts them to the destination's schema.
 */
export function withTaskPluginKeys(
  setting: Record<string, unknown>,
  type: number,
  keys: string[],
  originalType?: number
): Record<string, unknown> {
  const next = type === 61 ? keys.slice(0, 1) : type === 60 ? keys : []
  const nextBindings = taskPluginBindings({ task_extend_plugin_keys: next })
  if (
    type === originalType &&
    JSON.stringify(nextBindings) === JSON.stringify(taskPluginBindings(setting))
  )
    return setting
  const result = { ...setting }
  delete result.task_plugin_key
  delete result.task_extend_plugin_keys
  if (type === 61 && next[0]) result.task_plugin_key = next[0]
  if (type === 60 && next.length) result.task_extend_plugin_keys = next
  return result
}

export function advancedChannelPreset(type: number): AdvancedChannelConfig {
  const paths = [
    '/v1/chat/completions',
    '/v1/completions',
    '/v1/responses',
    '/v1/embeddings',
    '/v1/messages',
    '/v1/models',
  ]
  const advanced_routes: AdvancedChannelRoute[] = paths.map((path) => ({
    incoming_path: path,
    upstream_path: path,
    converter: 'none',
    auth: { type: 'header', name: 'Authorization', value: 'Bearer {api_key}' },
  }))
  if (type === 63)
    advanced_routes.push(
      ...['/v1/rerank', '/rerank'].map((path) => ({
        incoming_path: path,
        upstream_path: '/v1/rerank',
        converter: 'jina_rerank_to_sglang',
      }))
    )
  return { advanced_routes }
}

export const ADVANCED_CUSTOM_CONVERTERS = [
  'none',
  'anthropic_messages_to_openai_chat_completions',
  'openai_chat_completions_to_anthropic_messages',
  'openai_chat_completions_to_openai_responses',
  'openai_responses_to_openai_chat_completions',
  'openai_responses_to_gemini_generate_content',
  'openai_responses_to_claude_messages',
  'gemini_generate_content_to_openai_chat_completions',
  'openai_chat_completions_to_gemini_generate_content',
  'jina_rerank_to_sglang',
  'claude_messages_to_openai_responses',
  'gemini_generate_content_to_openai_responses',
] as const

export function advancedCustomConverterDefaults(
  converter: string
): Pick<AdvancedChannelRoute, 'upstream_path' | 'auth'> | null {
  switch (converter) {
    case 'openai_chat_completions_to_anthropic_messages':
    case 'openai_responses_to_claude_messages':
      return {
        upstream_path: '/v1/messages',
        auth: { type: 'header', name: 'x-api-key', value: '{api_key}' },
      }
    case 'anthropic_messages_to_openai_chat_completions':
    case 'openai_responses_to_openai_chat_completions':
    case 'gemini_generate_content_to_openai_chat_completions':
      return {
        upstream_path: '/v1/chat/completions',
        auth: {
          type: 'header',
          name: 'Authorization',
          value: 'Bearer {api_key}',
        },
      }
    case 'openai_chat_completions_to_openai_responses':
    case 'claude_messages_to_openai_responses':
    case 'gemini_generate_content_to_openai_responses':
      return {
        upstream_path: '/v1/responses',
        auth: {
          type: 'header',
          name: 'Authorization',
          value: 'Bearer {api_key}',
        },
      }
    case 'openai_chat_completions_to_gemini_generate_content':
    case 'openai_responses_to_gemini_generate_content':
      return {
        upstream_path: '/v1beta/models/{model}:generateContent',
        auth: { type: 'header', name: 'x-goog-api-key', value: '{api_key}' },
      }
    case 'jina_rerank_to_sglang':
      return {
        upstream_path: '/v1/rerank',
        auth: {
          type: 'header',
          name: 'Authorization',
          value: 'Bearer {api_key}',
        },
      }
    default:
      return null
  }
}

export function isAdvancedCustomConverterPathAllowed(
  incomingPath: string,
  converter: string
): boolean {
  const path = incomingPath.trim()
  switch (converter.trim()) {
    case '':
    case 'none':
      return true
    case 'openai_chat_completions_to_anthropic_messages':
    case 'openai_chat_completions_to_openai_responses':
    case 'openai_chat_completions_to_gemini_generate_content':
      return path === '/v1/chat/completions'
    case 'openai_responses_to_openai_chat_completions':
    case 'openai_responses_to_gemini_generate_content':
    case 'openai_responses_to_claude_messages':
      return path === '/v1/responses'
    case 'anthropic_messages_to_openai_chat_completions':
    case 'claude_messages_to_openai_responses':
      return path === '/v1/messages'
    case 'gemini_generate_content_to_openai_chat_completions':
    case 'gemini_generate_content_to_openai_responses':
      return (
        path.includes(':generateContent') ||
        path.includes(':streamGenerateContent')
      )
    case 'jina_rerank_to_sglang':
      return path === '/v1/rerank' || path === '/rerank'
    default:
      return false
  }
}

export function parseAdvancedChannelConfig(raw: string): AdvancedChannelConfig {
  const parsed = parseChannelObject(raw)
  if (!Array.isArray(parsed.advanced_routes) || !parsed.advanced_routes.length)
    throw new Error('advanced_routes must be a non-empty array')
  for (const item of parsed.advanced_routes) {
    const row = parseChannelObject(item)
    if (
      typeof row.incoming_path !== 'string' ||
      !row.incoming_path.startsWith('/') ||
      typeof row.upstream_path !== 'string' ||
      !row.upstream_path.trim() ||
      (row.converter !== undefined && typeof row.converter !== 'string') ||
      (row.models !== undefined &&
        (!Array.isArray(row.models) ||
          row.models.some((x: unknown) => typeof x !== 'string')))
    )
      throw new Error('Invalid advanced route')
    const converter = String(row.converter ?? '').trim()
    if (!isAdvancedCustomConverterPathAllowed(row.incoming_path, converter))
      throw new Error('Converter does not support this incoming path')
    if (
      row.pass_through_body_enabled &&
      !['', 'none', 'jina_rerank_to_sglang'].includes(converter)
    )
      throw new Error('Pass-through requires a native route')
  }
  return parsed as AdvancedChannelConfig
}
