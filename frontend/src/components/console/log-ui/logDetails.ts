import type { LogItem } from '@/types/console'
import { logEvidence } from '@/utils/logModel'

export interface LogToolSurcharges {
  webSearchCount: number | null
  webSearchQuota: string | null
  fileSearchCount: number | null
  fileSearchQuota: string | null
  imageGenerationCount: number | null
  imageGenerationQuota: string | null
  audioInputQuota: string | null
}

export interface LogBillingSummary {
  mode: 'tiered' | 'per-call' | 'per-token' | null
  modelPrice: number | null
  modelRatio: number | null
  completionRatio: number | null
  channelRatio: string | null
  cacheRatio: number | null
  cacheCreationRatio: number | null
  surcharges: LogToolSurcharges
  hasAnySurcharge: boolean
}

export interface LogStreamStatusSummary {
  status: string
  endReason: string
  errorCount: number
  endError: string
  errors: string[]
}

export interface LogParamOverrideItem {
  action: string
  path: string
  detail: string
}

export interface LogRequestPluginItem {
  key: string
  name: string
  stage: string
  blocked: boolean
  stopped: boolean
  notChecked: boolean
  summary: string[]
  raw: Record<string, unknown>
}

export interface LogAnomalySummary {
  quotaSaturation: string | null
  rejectReason: string | null
  violationFee: { code: string; marker: string; fee: string | null } | null
  emptyFailure: boolean
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null
}

function asFiniteNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

function asNonEmptyString(value: unknown): string | null {
  return typeof value === 'string' && value.trim() ? value.trim() : null
}

function asPositiveQuotaString(value: unknown): string | null {
  if (typeof value === 'number' && Number.isFinite(value) && value > 0) {
    return String(Math.trunc(value))
  }
  if (typeof value === 'string' && /^\d+$/.test(value.trim())) {
    const trimmed = value.trim()
    return trimmed !== '0' ? trimmed : null
  }
  return null
}

/** Extracts upstream retry channel chain (`other.admin_info.use_channel`) when retries happened. */
export function getLogRetryChain(log: LogItem): number[] {
  const details = logEvidence(log)
  const adminInfo = asRecord(details.admin_info)
  const raw = adminInfo?.use_channel
  if (!Array.isArray(raw)) return []
  const ids = raw
    .map((item) => asFiniteNumber(item))
    .filter((id): id is number => id !== null && Number.isInteger(id) && id > 0)
  return ids.length > 1 ? ids : []
}

export function hasLogQuotaSaturation(log: LogItem): boolean {
  const details = logEvidence(log)
  const adminInfo = asRecord(details.admin_info)
  return Boolean(adminInfo?.quota_saturation)
}

export function getLogRequestPluginsCount(log: LogItem): number {
  const details = logEvidence(log)
  return Array.isArray(details.request_plugins)
    ? details.request_plugins.length
    : 0
}

export function getLogProtocolInfo(log: LogItem): {
  requestPath: string | null
  conversion: string | null
  systemPromptOverwritten: boolean
} {
  const details = logEvidence(log)
  const adminInfo = asRecord(details.admin_info)
  const requestPath =
    asNonEmptyString(details.request_path) ??
    asNonEmptyString(adminInfo?.request_path)
  const rawConversion = details.request_conversion
  let conversion: string | null = null
  if (Array.isArray(rawConversion)) {
    const steps = rawConversion
      .map((item) => asNonEmptyString(item))
      .filter((item): item is string => Boolean(item))
    if (steps.length) conversion = steps.join(' → ')
  } else {
    conversion = asNonEmptyString(rawConversion)
  }
  return {
    requestPath,
    conversion,
    systemPromptOverwritten: details.system_prompt_overwritten === true,
  }
}

export function getLogBillingSummary(log: LogItem): LogBillingSummary {
  const details = logEvidence(log)
  const toolUsage = asRecord(details.tool_usage)
  const webSearchObj = asRecord(toolUsage?.web_search)
  const fileSearchObj = asRecord(toolUsage?.file_search)
  const imageGenObj = asRecord(toolUsage?.image_generation)

  const modelPrice = asFiniteNumber(details.model_price)
  const modelRatio = asFiniteNumber(details.model_ratio)
  const completionRatio = asFiniteNumber(details.completion_ratio)
  const cacheRatio = asFiniteNumber(details.cache_ratio)
  const cacheCreationRatio = asFiniteNumber(details.cache_creation_ratio)
  const rawChannelRatio = details.channel_ratio
  const channelRatio =
    (typeof rawChannelRatio === 'number' ||
      typeof rawChannelRatio === 'string') &&
    /^\d+(?:\.\d+)?$/.test(String(rawChannelRatio))
      ? String(rawChannelRatio)
      : null

  const webSearchCount =
    asFiniteNumber(webSearchObj?.num_requests) ??
    asFiniteNumber(details.web_search_count) ??
    asFiniteNumber(details.web_search_call_count)
  const webSearchQuota =
    asPositiveQuotaString(details.web_search_quota) ??
    asPositiveQuotaString(webSearchObj?.quota)

  const fileSearchCount =
    asFiniteNumber(fileSearchObj?.num_requests) ??
    asFiniteNumber(details.file_search_call_count)
  const fileSearchQuota =
    asPositiveQuotaString(details.file_search_quota) ??
    asPositiveQuotaString(fileSearchObj?.quota)

  const imageGenerationCount =
    asFiniteNumber(imageGenObj?.num_requests) ??
    asFiniteNumber(details.image_generation_call_count)
  const imageGenerationQuota =
    asPositiveQuotaString(details.image_generation_quota) ??
    asPositiveQuotaString(imageGenObj?.quota)

  const audioInputQuota = asPositiveQuotaString(details.audio_input_quota)

  const surcharges: LogToolSurcharges = {
    webSearchCount:
      webSearchCount !== null && webSearchCount > 0 ? webSearchCount : null,
    webSearchQuota,
    fileSearchCount:
      fileSearchCount !== null && fileSearchCount > 0 ? fileSearchCount : null,
    fileSearchQuota,
    imageGenerationCount:
      imageGenerationCount !== null && imageGenerationCount > 0
        ? imageGenerationCount
        : null,
    imageGenerationQuota,
    audioInputQuota,
  }

  const hasAnySurcharge = Boolean(
    surcharges.webSearchCount ||
    surcharges.webSearchQuota ||
    surcharges.fileSearchCount ||
    surcharges.fileSearchQuota ||
    surcharges.imageGenerationCount ||
    surcharges.imageGenerationQuota ||
    surcharges.audioInputQuota
  )

  let mode: LogBillingSummary['mode'] = null
  if (details.tiered_expr || details.expr_b64 || details.matched_tier) {
    mode = 'tiered'
  } else if (modelPrice !== null && modelPrice > 0) {
    mode = 'per-call'
  } else if (modelRatio !== null && modelRatio > 0) {
    mode = 'per-token'
  }

  return {
    mode,
    modelPrice: modelPrice !== null && modelPrice > 0 ? modelPrice : null,
    modelRatio: modelRatio !== null && modelRatio > 0 ? modelRatio : null,
    completionRatio:
      completionRatio !== null && completionRatio > 0 ? completionRatio : null,
    channelRatio,
    cacheRatio: cacheRatio !== null && cacheRatio > 0 ? cacheRatio : null,
    cacheCreationRatio:
      cacheCreationRatio !== null && cacheCreationRatio > 0
        ? cacheCreationRatio
        : null,
    surcharges,
    hasAnySurcharge,
  }
}

export function hasLogToolSurcharge(log: LogItem): boolean {
  return getLogBillingSummary(log).hasAnySurcharge
}

export function getLogAnomalies(log: LogItem): LogAnomalySummary {
  const details = logEvidence(log)
  const adminInfo = asRecord(details.admin_info)
  const saturation = adminInfo?.quota_saturation
  let quotaSaturation: string | null = null
  if (saturation) {
    const satRec = asRecord(saturation)
    if (satRec) {
      const parts = [
        asNonEmptyString(satRec.kind),
        satRec.original !== undefined ? `${satRec.original}` : null,
        satRec.clamped !== undefined ? `→ ${satRec.clamped}` : null,
      ].filter(Boolean)
      quotaSaturation = parts.length ? parts.join(' ') : JSON.stringify(satRec)
    } else {
      quotaSaturation = String(saturation)
    }
  }

  const rejectReason =
    asNonEmptyString(adminInfo?.reject_reason) ??
    asNonEmptyString(details.reject_reason)

  const rawViolation = asRecord(details.violation_fee)
  const violationFee = rawViolation
    ? {
        code: asNonEmptyString(rawViolation.code) ?? '',
        marker: asNonEmptyString(rawViolation.marker) ?? '',
        fee: asPositiveQuotaString(
          rawViolation.fee ?? rawViolation.quota ?? rawViolation.amount
        ),
      }
    : null

  return {
    quotaSaturation,
    rejectReason,
    violationFee,
    emptyFailure: details.empty_failure === true,
  }
}

export function getLogStreamErrors(
  log: LogItem
): LogStreamStatusSummary | null {
  const details = logEvidence(log)
  const stream = asRecord(details.stream_status)
  if (!stream) return null
  const status = asNonEmptyString(stream.status) ?? ''
  const endReason = asNonEmptyString(stream.end_reason) ?? ''
  const endError = asNonEmptyString(stream.end_error) ?? ''
  const errorCount = asFiniteNumber(stream.error_count) ?? 0
  const errors = Array.isArray(stream.errors)
    ? stream.errors
        .map((item) => (typeof item === 'string' ? item : JSON.stringify(item)))
        .filter(Boolean)
    : []
  if (status === 'ok' && !endError && errorCount === 0 && errors.length === 0) {
    return null
  }
  return { status, endReason, errorCount, endError, errors }
}

export function getLogParamOverrides(log: LogItem): LogParamOverrideItem[] {
  const details = logEvidence(log)
  const po = details.po
  if (!Array.isArray(po)) return []
  return po
    .map((entry): LogParamOverrideItem | null => {
      if (typeof entry === 'string' && entry.trim()) {
        return { action: 'override', path: entry.trim(), detail: '' }
      }
      const rec = asRecord(entry)
      if (!rec) return null
      const action =
        asNonEmptyString(rec.action) ??
        asNonEmptyString(rec.op) ??
        asNonEmptyString(rec.type) ??
        'set'
      const path =
        asNonEmptyString(rec.path) ??
        asNonEmptyString(rec.key) ??
        asNonEmptyString(rec.header) ??
        ''
      const detail =
        rec.value !== undefined
          ? typeof rec.value === 'string'
            ? rec.value
            : JSON.stringify(rec.value)
          : ''
      return path || detail ? { action, path, detail } : null
    })
    .filter((item): item is LogParamOverrideItem => item !== null)
}

export function parseRequestPluginItems(log: LogItem): LogRequestPluginItem[] {
  const details = logEvidence(log)
  const rawList = details.request_plugins
  if (!Array.isArray(rawList)) return []
  return rawList
    .map((entry, idx): LogRequestPluginItem | null => {
      const rec = asRecord(entry)
      if (!rec) return null
      const key =
        asNonEmptyString(rec.plugin_key) ??
        asNonEmptyString(rec.key) ??
        asNonEmptyString(rec.id) ??
        `plugin-${idx + 1}`
      const name =
        asNonEmptyString(rec.name) ?? asNonEmptyString(rec.plugin_name) ?? key
      const stage = asNonEmptyString(rec.stage) ?? ''
      const blocked = rec.blocked === true || rec.action === 'block'
      const stopped = rec.stopped === true
      const notChecked = rec.not_checked === true || rec.checked === false

      const summary: string[] = []
      if (Array.isArray(rec.changes) && rec.changes.length) {
        for (const ch of rec.changes.slice(0, 6)) {
          const chRec = asRecord(ch)
          if (chRec) {
            const op = asNonEmptyString(chRec.op) ?? 'change'
            const path = asNonEmptyString(chRec.path) ?? ''
            summary.push(path ? `${op} ${path}` : op)
          } else if (typeof ch === 'string') {
            summary.push(ch)
          }
        }
      }
      const masked = asFiniteNumber(rec.masked_count)
      if (masked !== null && masked > 0) {
        summary.push(`masked × ${masked}`)
      }
      if (Array.isArray(rec.findings) && rec.findings.length) {
        for (const f of rec.findings.slice(0, 4)) {
          const fRec = asRecord(f)
          if (fRec) {
            const label =
              asNonEmptyString(fRec.label) ??
              asNonEmptyString(fRec.type) ??
              asNonEmptyString(fRec.rule)
            const count = asFiniteNumber(fRec.count)
            if (label) {
              summary.push(count && count > 1 ? `${label} × ${count}` : label)
            }
          }
        }
      }
      const reason = asNonEmptyString(rec.reason) ?? asNonEmptyString(rec.error)
      if (reason) summary.push(reason)

      return {
        key,
        name,
        stage,
        blocked,
        stopped,
        notChecked,
        summary,
        raw: rec,
      }
    })
    .filter((item): item is LogRequestPluginItem => item !== null)
}
