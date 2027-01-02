<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { useEChart } from '@/charts/useEChart'
import { areaGradient, lineMood, tooltipStyle } from '@/charts/themePreset'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import type { TokenTrendPoint } from '@/composables/useDashboard'
import {
  aggregateCacheRate,
  computeCacheRate,
  formatCacheRate,
} from '@/utils/cacheRate'
import { formatCompact } from '@/utils/format'
import { escapeHtml } from '@/utils/html'

const props = defineProps<{
  points: TokenTrendPoint[]
  loading?: boolean
  /** Why the trend window was not queried; replaces the chart when set. */
  unavailableReason?: string | null
}>()

const { t } = useI18n()
const el = ref<HTMLElement | null>(null)

function defaultPoints(days = 30): TokenTrendPoint[] {
  const now = new Date()
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  return Array.from({ length: days }, (_, index) => {
    const date = new Date(start)
    date.setDate(start.getDate() - (days - index - 1))
    const year = date.getFullYear()
    const month = String(date.getMonth() + 1).padStart(2, '0')
    const day = String(date.getDate()).padStart(2, '0')
    return {
      date: `${year}-${month}-${day}`,
      total: 0,
      cache_create: 0,
      cache_read: 0,
    }
  })
}

const displayPoints = computed(() =>
  props.points.length > 0 ? props.points : defaultPoints(30)
)

const avgCacheRate = computed(() => aggregateCacheRate(props.points).rate)
const avgCacheRateLabel = computed(() => formatCacheRate(avgCacheRate.value))

interface TooltipParam {
  dataIndex: number
  seriesName: string
  value: number | null
  color: string
}

useEChart(
  el,
  (p, scale = 1) => {
    const mood = lineMood(p)
    const dates = displayPoints.value.map((d) => d.date)
    const labels = {
      input: t('dashboard.tokenTrend.input'),
      output: t('dashboard.tokenTrend.output'),
      cacheCreate: t('dashboard.tokenTrend.cacheCreate'),
      cacheRead: t('dashboard.tokenTrend.cacheRead'),
      hitRate: t('dashboard.tokenTrend.hitRate'),
    }

    // Token series share the left axis; the hit-rate percentage gets its own.
    // input_tokens and cache_rate_read_tokens come from quota_data when measured.
    const tokenSeries = [
      { name: labels.input, key: 'input_tokens' as const, color: p.signal },
      { name: labels.output, key: null, color: p.success },
      {
        name: labels.cacheCreate,
        key: 'cache_create' as const,
        color: p.warning,
      },
      { name: labels.cacheRead, key: 'cache_read' as const, color: p.accent },
    ].map((s) => ({
      name: s.name,
      type: 'line' as const,
      smooth: mood.line.smooth,
      showSymbol: !p.isDark,
      symbol: mood.line.symbol,
      symbolSize: mood.line.symbolSize * scale,
      yAxisIndex: 0,
      data: displayPoints.value.map((d) => {
        if (!s.key) return null
        if (s.key === 'input_tokens') {
          return typeof d.input_tokens === 'number' && d.input_tokens > 0
            ? d.input_tokens
            : null
        }
        return d[s.key]
      }),
      lineStyle: {
        color: s.color,
        ...mood.line.lineStyle,
        width: mood.line.lineStyle.width * scale,
      },
      itemStyle: {
        color: s.color,
        borderColor: p.surfaceSolid,
        borderWidth: 2 * scale,
      },
      areaStyle: {
        color: {
          type: 'linear' as const,
          x: 0,
          y: 0,
          x2: 0,
          y2: 1,
          colorStops: areaGradient(p, s.color),
        },
      },
    }))

    return {
      grid: {
        left: 52 * scale,
        right: 42 * scale,
        top: 36 * scale,
        bottom: 20 * scale,
      },
      legend: {
        type: 'scroll',
        top: 0,
        left: 'center',
        itemWidth: 10 * scale,
        itemHeight: 10 * scale,
        itemGap: 12 * scale,
        pageIconSize: 10 * scale,
        pageIconColor: p.textSecondary,
        pageIconInactiveColor: p.borderSubtle,
        pageTextStyle: { color: p.textTertiary, fontSize: 9 * scale },
        icon: 'circle',
        textStyle: { color: p.textTertiary, fontSize: 10 * scale },
        inactiveColor: p.borderSubtle,
      },
      tooltip: {
        trigger: 'axis',
        ...tooltipStyle(p, scale),
        formatter: (params: TooltipParam[]) => {
          if (!params.length) return ''
          const rows = params
            .map((s) => {
              const value =
                s.value === null
                  ? '—'
                  : s.seriesName === labels.hitRate
                    ? `${s.value.toFixed(1)}%`
                    : formatCompact(s.value)
              return `<div style="display:flex;align-items:center;gap:0.375rem;margin-top:0.1875rem">
                <span style="width:0.5rem;height:0.5rem;border-radius:0.125rem;background:${s.color}"></span>
                <span style="color:${p.textSecondary}">${escapeHtml(s.seriesName)}:</span>
                <span style="margin-left:auto;font-weight:600">${escapeHtml(value)}</span>
              </div>`
            })
            .join('')
          return `<div style="min-width:11.625rem">
            <div style="font-weight:700;margin-bottom:0.125rem">${escapeHtml(dates[params[0]!.dataIndex] ?? '')}</div>
            ${rows}
          </div>`
        },
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: dates,
        axisLine: { lineStyle: { color: p.borderSubtle } },
        axisTick: { show: false },
        axisLabel: {
          color: p.textTertiary,
          fontSize: 9 * scale,
          hideOverlap: true,
          // YYYY-MM-DD labels collide on phones; the tooltip keeps the full date.
          formatter: (date: string) => date.slice(5),
        },
      },
      yAxis: [
        {
          type: 'value',
          minInterval: 1,
          splitLine: mood.splitLine,
          axisLabel: {
            color: p.textTertiary,
            fontSize: 9 * scale,
            formatter: (v: number) => formatCompact(v),
          },
        },
        {
          type: 'value',
          min: 0,
          max: 100,
          splitLine: { show: false },
          axisLabel: {
            color: p.support,
            fontSize: 9 * scale,
            formatter: (v: number) => `${v}%`,
          },
        },
      ],
      series: [
        ...tokenSeries,
        {
          name: labels.hitRate,
          type: 'line',
          smooth: mood.line.smooth,
          yAxisIndex: 1,
          showSymbol: !p.isDark,
          symbol: mood.line.symbol,
          symbolSize: mood.line.symbolSize * scale,
          data: displayPoints.value.map((d) => {
            const rate = computeCacheRate(
              d.cache_rate_read_tokens,
              d.input_tokens
            )
            return rate === null ? null : Number(rate.toFixed(1))
          }),
          lineStyle: {
            color: p.support,
            ...mood.line.lineStyle,
            width: mood.line.lineStyle.width * scale,
            type: p.isDark ? 'solid' : 'dashed',
          },
          itemStyle: {
            color: p.surfaceSolid,
            borderColor: p.support,
            borderWidth: 2 * scale,
          },
        },
      ],
    }
  },
  () => displayPoints.value
)
</script>

<template>
  <ConsoleCard
    :title="t('dashboard.tokenTrend.title')"
    stretch
    data-token-trend-card
  >
    <template #action>
      <div class="flex items-center gap-3 text-xs">
        <span class="text-[var(--text-tertiary)]">
          {{ t('dashboard.tokenTrend.avgHitRate') }}
          <span
            class="font-semibold text-[var(--support-text)]"
            data-avg-hit-rate
            >{{ avgCacheRateLabel }}</span
          >
        </span>
      </div>
    </template>

    <SkeletonBlock
      v-if="loading"
      rounded="xl"
      class="h-[11.875rem] grow sm:h-[12.25rem]"
    />
    <EmptyState
      v-else-if="unavailableReason"
      :title="unavailableReason"
      data-token-trend-unavailable
    />
    <div
      v-else
      ref="el"
      class="h-[11.875rem] w-full grow sm:h-[12.25rem]"
      role="img"
      :aria-label="t('dashboard.tokenTrend.title')"
    />
  </ConsoleCard>
</template>
