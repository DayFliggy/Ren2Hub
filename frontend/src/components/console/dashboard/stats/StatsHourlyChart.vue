<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { useEChart } from '@/charts/useEChart'
import { lineMood, tooltipStyle } from '@/charts/themePreset'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import type { HourlyPoint, StatsMetric } from '@/composables/useDashboardStats'
import { computeCacheRate } from '@/utils/cacheRate'
import {
  formatCompact,
  formatMoney,
  formatNumber,
  formatTime,
} from '@/utils/format'
import { quotaForChart } from '@/utils/quota'

const props = defineProps<{
  hourly: HourlyPoint[]
  loading?: boolean
  error?: string | null
  activeMetric?: StatsMetric
}>()

const { t } = useI18n()
const el = ref<HTMLElement | null>(null)

// Placeholder axis for an empty response: today's 24 local hours at zero.
function defaultHourly(): HourlyPoint[] {
  const midnight = new Date()
  midnight.setHours(0, 0, 0, 0)
  const start = midnight.getTime() / 1000
  return Array.from({ length: 24 }, (_, i) => ({
    ts: start + i * 3600,
    requests: 0,
    tokens: 0,
    quota: '0',
    input_tokens: 0,
    cache_rate_read_tokens: 0,
  }))
}

const data = computed(() =>
  props.hourly.length > 0 ? props.hourly : defaultHourly()
)

const metric = computed<StatsMetric>(() => props.activeMetric ?? 'requests')

const cardTitle = computed(() => {
  if (metric.value === 'consume') return t('dashboard.stats.hourlySpend')
  if (metric.value === 'tokens') return t('dashboard.stats.hourlyTokens')
  if (metric.value === 'cacheRate') return t('dashboard.stats.hourlyCacheRate')
  return t('dashboard.stats.hourlyDist')
})

function hourMetricValue(h: HourlyPoint): number | null {
  if (metric.value === 'consume') return quotaForChart(h.quota)
  if (metric.value === 'tokens') return h.tokens
  if (metric.value === 'cacheRate') {
    const rate = computeCacheRate(h.cache_rate_read_tokens, h.input_tokens)
    return rate === null ? null : Number(rate.toFixed(1))
  }
  return h.requests
}

// The series is a real timeline over the whole range, so multi-day ranges
// keep the date in each label; formatTime renders "YYYY-MM-DD HH:mm".
const multiDay = computed(() => {
  const points = data.value
  return (
    formatTime(points[0]!.ts).slice(0, 10) !==
    formatTime(points.at(-1)!.ts).slice(0, 10)
  )
})
function hourLabel(ts: number): string {
  return formatTime(ts).slice(multiDay.value ? 5 : 11)
}

const peakHour = computed(() => {
  if (!props.hourly.length) return null
  let best: { ts: number; value: number } | null = null
  for (const h of props.hourly) {
    const val = hourMetricValue(h)
    if (val !== null && val > 0 && (!best || val > best.value)) {
      best = { ts: h.ts, value: val }
    }
  }
  return best
})

useEChart(
  el,
  (p, scale = 1) => {
    const mood = lineMood(p)
    const values = data.value.map((h) => hourMetricValue(h))
    const numeric = values.filter((v): v is number => v !== null)
    const maxVal = Math.max(...numeric, 1)
    const isCacheRate = metric.value === 'cacheRate'
    const barColor = isCacheRate ? p.support : p.accent
    return {
      grid: {
        left: 44 * scale,
        right: 12 * scale,
        top: 12 * scale,
        bottom: 28 * scale,
      },
      tooltip: {
        trigger: 'axis',
        ...tooltipStyle(p, scale),
        valueFormatter: (value: unknown) => {
          if (value === null || value === undefined || value === '-') return '—'
          const num = Number(value)
          if (metric.value === 'consume') return formatMoney(num)
          if (metric.value === 'tokens') return formatCompact(num)
          if (metric.value === 'cacheRate') return `${num.toFixed(1)}%`
          return formatNumber(num)
        },
        axisPointer: p.isDark
          ? { type: 'shadow' }
          : {
              type: 'line',
              lineStyle: {
                color: p.borderSubtle,
                type: [7, 3, 2, 5],
                width: 1 * scale,
              },
            },
      },
      xAxis: {
        type: 'category',
        data: data.value.map((h) => hourLabel(h.ts)),
        axisLine: { lineStyle: { color: p.borderSubtle } },
        axisTick: { show: false },
        axisLabel: {
          color: p.textTertiary,
          fontSize: 9 * scale,
          interval: Math.max(2, Math.floor(data.value.length / 8) - 1),
        },
      },
      yAxis: {
        type: 'value',
        min: isCacheRate ? 0 : undefined,
        max: isCacheRate ? 100 : undefined,
        minInterval: isCacheRate ? undefined : 1,
        splitLine: mood.splitLine,
        axisLabel: {
          color: p.textTertiary,
          fontSize: 10 * scale,
          formatter: (v: number) => {
            if (isCacheRate) return `${v}%`
            if (metric.value === 'tokens') return formatCompact(v)
            return String(v)
          },
        },
      },
      series: [
        {
          type: 'bar',
          data: values.map((v) => ({
            value: v,
            itemStyle: {
              color:
                v !== null && v > 0 && v === maxVal
                  ? barColor
                  : `${barColor}66`,
              borderRadius: mood.barRadius.map((radius) => radius * scale),
            },
          })),
          emphasis: {
            itemStyle: { color: barColor },
          },
        },
      ],
    }
  },
  [data, metric]
)
</script>

<template>
  <ConsoleCard :title="cardTitle" stretch data-stats-hourly-chart>
    <template #action>
      <span
        v-if="peakHour"
        class="rounded-lg bg-[var(--accent-soft)] px-2.5 py-1 text-xs text-[var(--accent-text)]"
      >
        {{ t('dashboard.stats.peakAt', { hour: formatTime(peakHour.ts) }) }}
      </span>
    </template>

    <!-- h-36 is the floor; `grow` fills the row set by the model table beside it -->
    <SkeletonBlock
      v-if="loading"
      rounded="xl"
      class="h-52 grow sm:h-44 xl:h-36"
    />
    <EmptyState
      v-else-if="error"
      class="grow"
      :title="t('dashboard.loadFailed')"
      :hint="error"
    />
    <div
      v-else
      ref="el"
      class="h-52 w-full grow sm:h-44 xl:h-36"
      role="img"
      :aria-label="cardTitle"
    />
  </ConsoleCard>
</template>
