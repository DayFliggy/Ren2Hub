import { ref, toValue, type MaybeRefOrGetter } from 'vue'
import { useI18n } from 'vue-i18n'

import {
  getUsageSummary,
  logRangeLimit,
  SUMMARY_MAX_DAYS,
  summaryFits,
  type SummaryRange,
  type DashboardScope,
} from '@/api/dashboard'
import { getPerformanceSummary } from '@/api/modelMarket'
import { ApiError } from '@/api/types'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import type { FlowPoint } from '@/composables/useDashboard'
import { useAppStore } from '@/stores/app'

export type StatsRange = 'today' | '7d' | '30d' | 'custom'
export type StatsMetric = 'consume' | 'requests' | 'tokens' | 'cacheRate'

export interface StatsKpi {
  totalTokens: number
  totalQuota: string
  totalRequests: number
  avgLatency: number | null
  successRate: number | null
  input_tokens?: number
  cache_rate_read_tokens?: number
}

export interface StatsModelRow {
  model: string
  tokens: number
  quota: string
  requests: number
  share: number
  avgLatency: number | null
  input_tokens?: number
  cache_rate_read_tokens?: number
}

/** One hour of the selected range; `ts` is the bucket start in Unix seconds. */
export interface HourlyPoint {
  ts: number
  requests: number
  tokens: number
  quota: string
  input_tokens?: number
  cache_rate_read_tokens?: number
}

export interface StatsComparison {
  quotaDelta: number | null
  requestsDelta: number | null
}

export interface StatsPeriod {
  kpi: StatsKpi
  comparison: StatsComparison | null
  models: StatsModelRow[]
  hourly: HourlyPoint[]
  flow: FlowPoint[]
}

export interface SitePerfSummary {
  avg_latency_ms: number
  avg_ttft_ms?: number
  success_rate?: number
  avg_tps?: number
}

export function useDashboardStats(
  scope: MaybeRefOrGetter<DashboardScope> = 'self'
) {
  const { t } = useI18n()
  const toast = useToast()
  const app = useAppStore()
  const loading = ref(false)
  const range = ref<StatsRange>('30d')
  const customStart = ref<string>('')
  const customEnd = ref<string>('')
  const data = ref<StatsPeriod | null>(null)
  const error = ref<string | null>(null)
  const perfSummary = ref<SitePerfSummary | null>(null)
  const perfLoading = ref(false)
  const perfError = ref<string | null>(null)
  const statsRequest = useLatestRequest()
  const perfRequest = useLatestRequest()

  function reset() {
    statsRequest.cancel()
    perfRequest.cancel()
    loading.value = false
    data.value = null
    error.value = null
    perfSummary.value = null
    perfLoading.value = false
    perfError.value = null
  }

  async function loadPerfSummary(selectedScope: DashboardScope) {
    if (selectedScope !== 'all') {
      perfRequest.cancel()
      perfSummary.value = null
      perfLoading.value = false
      perfError.value = null
      return
    }
    perfLoading.value = true
    perfError.value = null
    const result = await perfRequest.run((signal) =>
      getPerformanceSummary(true, signal)
    )
    if (result.stale) return
    perfLoading.value = false
    if (!result.ok) {
      // Retain the last successful performance snapshot on refresh failure.
      perfError.value =
        result.error instanceof Error
          ? result.error.message
          : t('common.failed')
      return
    }
    perfSummary.value = result.value.summary
  }

  function selectedRange(): SummaryRange {
    if (range.value !== 'custom') return { range: range.value }
    return { range: 'custom', start: customStart.value, end: customEnd.value }
  }

  async function load() {
    loading.value = true
    error.value = null
    data.value = null
    const request = selectedRange()
    const selectedScope = toValue(scope)
    void loadPerfSummary(selectedScope)
    // Serialized via useLatestRequest: rapid range switches abort the older
    // request, and a late response can never overwrite the newer period.
    const result = await statsRequest.run((signal) => {
      const limit = logRangeLimit(app.status)
      if (!summaryFits(request, limit, false)) {
        const days = Math.min(limit, SUMMARY_MAX_DAYS)
        throw new ApiError(t('dashboard.stats.outOfRange', { days }))
      }
      // The prior window shares the log limit; drop it rather than the period.
      const comparison = summaryFits(request, limit, true)
      return getUsageSummary(request, comparison, signal, selectedScope)
    })
    if (result.stale) return
    loading.value = false
    if (!result.ok) {
      const message =
        result.error instanceof ApiError
          ? result.error.message
          : t('common.failed')
      error.value = message
      toast.error(message)
      return
    }
    if (!result.value.meta.available) {
      error.value = t('dashboard.stats.unavailable')
      return
    }
    data.value = result.value
  }

  return {
    loading,
    range,
    customStart,
    customEnd,
    data,
    error,
    perfSummary,
    perfLoading,
    perfError,
    load,
    reset,
  }
}
