<script setup lang="ts">
import { quotaForChart } from '@/utils/quota'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import MiniRing from '@/components/console/dashboard/MiniRing.vue'
import MiniSparkline from '@/components/console/dashboard/MiniSparkline.vue'
import { kpiDividerClasses } from '@/components/console/dashboard/kpiDividers'
import type { FlowPoint } from '@/composables/useDashboard'
import type {
  SitePerfSummary,
  StatsKpi,
  StatsMetric,
} from '@/composables/useDashboardStats'
import { computeCacheRate } from '@/utils/cacheRate'
import { formatQuota, formatNumber } from '@/utils/format'

const props = defineProps<{
  kpi: StatsKpi | null
  /** Daily flow of the selected window, feeding the spend/request sparklines. */
  flow?: FlowPoint[]
  loading?: boolean
  activeMetric?: StatsMetric
  perfSummary?: SitePerfSummary | null
}>()

const emit = defineEmits<{
  'update:metric': [metric: StatsMetric]
}>()

const { t } = useI18n()

const successColor = computed(() => {
  const rate = props.kpi?.successRate
  if (rate === undefined) return 'var(--text-tertiary)'
  if (rate === null) return 'var(--text-tertiary)'
  if (rate >= 99) return 'var(--status-success)'
  if (rate >= 95) return 'var(--status-warning)'
  return 'var(--status-danger)'
})

const totalCacheRate = computed(() =>
  computeCacheRate(props.kpi?.cache_rate_read_tokens, props.kpi?.input_tokens)
)

const ttftLabel = computed(() => {
  const ttft = props.perfSummary?.avg_ttft_ms
  if (ttft === undefined || ttft === null) return null
  return ttft >= 1000 ? `${(ttft / 1000).toFixed(2)}s` : `${ttft}ms`
})

interface Cell {
  key: string
  metric?: StatsMetric
  label: string
  /** lucide 24×24 path data */
  icon: string
  value: string
  /** small unit rendered after the figure */
  suffix?: string
  /** optional secondary fact (e.g., site-wide TTFT) */
  subtext?: string | null
  color: string
  /** widens the loading skeleton to roughly match the real value */
  skeleton: string
  /** window trend; the success cell uses a ring instead */
  series?: number[]
}

const cells = computed<Cell[]>(() => [
  {
    key: 'tokens',
    metric: 'tokens',
    label: t('dashboard.stats.totalTokens'),
    icon: 'M12 2 2 7l10 5 10-5-10-5ZM2 17l10 5 10-5M2 12l10 5 10-5',
    value: props.kpi ? formatNumber(props.kpi.totalTokens) : '—',
    color: 'var(--accent-text)',
    skeleton: 'w-28',
    series: (props.flow ?? [])
      .map((f) => f.tokens)
      .filter((v): v is number => typeof v === 'number'),
  },
  {
    key: 'spend',
    metric: 'consume',
    label: t('dashboard.stats.totalSpend'),
    icon: 'M12 2v20M17 5H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6',
    value: props.kpi ? formatQuota(props.kpi.totalQuota) : '—',
    color: 'var(--accent-text)',
    skeleton: 'w-24',
    series: (props.flow ?? []).map((f) => quotaForChart(f.consume)),
  },
  {
    key: 'requests',
    metric: 'requests',
    label: t('dashboard.stats.totalRequests'),
    icon: 'M4 17h4l3-9 3 14 3-11 2 6h3',
    value: props.kpi ? formatNumber(props.kpi.totalRequests) : '—',
    color: 'var(--signal)',
    skeleton: 'w-20',
    series: (props.flow ?? []).map((f) => f.requests),
  },
  {
    key: 'cacheRate',
    metric: 'cacheRate',
    label: t('dashboard.stats.cacheRate'),
    icon: 'M12 2v4m0 12v4M4.93 4.93l2.83 2.83m8.48 8.48 2.83 2.83M2 12h4m12 0h4M4.93 19.07l2.83-2.83m8.48-8.48 2.83-2.83',
    value:
      totalCacheRate.value === null ? '—' : totalCacheRate.value.toFixed(1),
    suffix: totalCacheRate.value === null ? undefined : '%',
    color: 'var(--support-text)',
    skeleton: 'w-16',
    series: (props.flow ?? [])
      .map((f) => computeCacheRate(f.cache_rate_read_tokens, f.input_tokens))
      .filter((v): v is number => v !== null),
  },
  {
    key: 'latency',
    label: t('dashboard.stats.avgLatency'),
    icon: 'M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20ZM12 6v6l4 2',
    value:
      props.kpi?.avgLatency == null
        ? '—'
        : (props.kpi.avgLatency / 1000).toFixed(2),
    suffix: props.kpi?.avgLatency == null ? undefined : 's',
    subtext: ttftLabel.value
      ? `${t('dashboard.stats.avgTtft')} ${ttftLabel.value}`
      : null,
    color: 'var(--support-text)',
    skeleton: 'w-20',
  },
  {
    key: 'success',
    label: t('dashboard.stats.successRate'),
    icon: 'M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1 1 0 0 1 1.52 0C14.5 3.8 17 5 19 5a1 1 0 0 1 1 1zM9 12l2 2 4-4',
    value:
      props.kpi?.successRate == null ? '—' : props.kpi.successRate.toFixed(1),
    suffix: props.kpi?.successRate == null ? undefined : '%',
    color: successColor.value,
    skeleton: 'w-16',
  },
])

function selectMetric(cell: Cell) {
  if (!cell.metric) return
  emit('update:metric', cell.metric)
}
</script>

<template>
  <!--
    Same divided strip as the Overview tab, so the two tabs read as one
    system: hairline separators rather than card gaps, every cell label /
    figure / mini visual. Usage cells link to the trend, ranking, and hourly
    breakdown when clicked.
  -->
  <section
    class="pencil-surface overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
    data-handdrawn="surface-clipped"
    data-stats-kpi
  >
    <div class="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-6">
      <component
        :is="cell.metric ? 'button' : 'div'"
        v-for="(cell, i) in cells"
        :key="cell.key"
        :type="cell.metric ? 'button' : undefined"
        :aria-pressed="
          cell.metric ? props.activeMetric === cell.metric : undefined
        "
        :data-stats-kpi-cell="cell.key"
        class="flex min-w-0 flex-col px-4 py-4 text-left transition-colors sm:px-5"
        :class="[
          ...kpiDividerClasses(i),
          cell.metric
            ? 'cursor-pointer hover:bg-[var(--surface-hover)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent)]'
            : '',
          cell.metric && props.activeMetric === cell.metric
            ? 'bg-[var(--accent-soft)]/50'
            : '',
        ]"
        @click="selectMetric(cell)"
      >
        <div class="min-w-0">
          <p
            class="flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]"
          >
            <svg
              width="13"
              height="13"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path :d="cell.icon" />
            </svg>
            <span class="truncate">{{ cell.label }}</span>
          </p>

          <SkeletonBlock
            v-if="loading"
            rounded="sm"
            class="mt-1.5 h-7"
            :class="cell.skeleton"
          />
          <p
            v-else
            class="display-number mt-1 truncate text-2xl leading-tight tabular-nums tracking-tight"
            :style="{ color: cell.color }"
          >
            {{ cell.value
            }}<span
              v-if="cell.suffix"
              class="text-xs font-normal text-[var(--text-tertiary)]"
            >
              {{ cell.suffix }}</span
            >
          </p>
          <p
            v-if="!loading && cell.subtext"
            class="mt-0.5 truncate text-[0.6875rem] text-[var(--text-tertiary)]"
            data-stats-ttft
          >
            {{ cell.subtext }}
          </p>
        </div>

        <div v-if="cell.key === 'success'" class="mt-2 flex items-center">
          <MiniRing
            :percent="kpi?.successRate ?? 0"
            :color="successColor"
            :size="30"
            :indeterminate="!kpi || kpi.successRate === null || loading"
          />
        </div>
        <div v-else class="mt-2">
          <MiniSparkline
            v-if="!loading && cell.series && cell.series.length > 1"
            :points="cell.series"
            :color="cell.color"
            :height="30"
          />
          <div v-else class="h-[1.875rem]" />
        </div>
      </component>
    </div>
  </section>
</template>
