<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import type { LogItem } from '@/types/console'

import {
  formatLogDuration,
  formatLogTps,
  getDurationTone,
  getFirstTokenTone,
  type PerformanceTone,
} from './logPerformance'

type PerformanceMetric = 'duration' | 'first-token'

interface TooltipState {
  metric: PerformanceMetric
  x: number
  y: number
}

const props = withDefaults(
  defineProps<{
    log: LogItem
    interactive?: boolean
  }>(),
  { interactive: true }
)

const { t } = useI18n()

const showDetails = ref(false)
const tooltip = ref<TooltipState | null>(null)
const tooltipId = `log-performance-tooltip-${useId()}`
const available = computed(
  () => props.log.request_mode !== null && props.log.latency > 0
)
const stream = computed(() => props.log.request_mode === 'stream')
const metrics = computed<PerformanceMetric[]>(() =>
  stream.value ? ['first-token', 'duration'] : ['duration']
)
const firstTokenLabel = computed(() =>
  formatLogDuration(props.log.first_token_latency)
)
const durationLabel = computed(() => formatLogDuration(props.log.latency))
const tpsLabel = computed(() => formatLogTps(props.log.tps))
const firstTokenTone = computed(() =>
  getFirstTokenTone(props.log.first_token_latency)
)
const durationTone = computed(() =>
  getDurationTone(props.log.latency, props.log.completion_tokens, props.log.tps)
)

const barToneClass: Record<PerformanceTone, string> = {
  success: 'bg-[var(--status-success)]',
  warning: 'bg-[var(--status-warning)]',
  danger: 'bg-[var(--status-danger)]',
  neutral: 'bg-[var(--border-default)]',
}

const toneTextClass: Record<PerformanceTone, string> = {
  success: 'text-[var(--status-success-text)]',
  warning: 'text-[var(--status-warning-text)]',
  danger: 'text-[var(--status-danger-text)]',
  neutral: 'text-[var(--text-tertiary)]',
}

const tonePillClass: Record<PerformanceTone, string> = {
  success:
    'border-[var(--status-success)] bg-[var(--status-success-soft)] text-[var(--status-success-text)]',
  warning:
    'border-[var(--status-warning)] bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]',
  danger:
    'border-[var(--status-danger)] bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]',
  neutral:
    'border-[var(--border-default)] bg-[var(--surface-muted)] text-[var(--text-tertiary)]',
}

function metricLabel(metric: PerformanceMetric): string {
  return metric === 'duration' ? t('logs.totalDuration') : t('logs.firstToken')
}

function metricValue(metric: PerformanceMetric): string {
  return metric === 'duration' ? durationLabel.value : firstTokenLabel.value
}

function metricTone(metric: PerformanceMetric): PerformanceTone {
  return metric === 'duration' ? durationTone.value : firstTokenTone.value
}

const tooltipLabel = computed(() =>
  tooltip.value ? metricLabel(tooltip.value.metric) : ''
)
const tooltipValue = computed(() =>
  tooltip.value ? metricValue(tooltip.value.metric) : ''
)
const tooltipTone = computed<PerformanceTone>(() =>
  tooltip.value ? metricTone(tooltip.value.metric) : 'neutral'
)
const tooltipStyle = computed(() =>
  tooltip.value
    ? {
        left: `${tooltip.value.x}px`,
        top: `${tooltip.value.y}px`,
      }
    : undefined
)

function hideTooltip(): void {
  tooltip.value = null
}

function showTooltip(metric: PerformanceMetric, event: Event): void {
  if (!props.interactive) return

  const target = event.currentTarget
  if (!(target instanceof HTMLElement)) return

  const rect = target.getBoundingClientRect()
  const horizontalInset = 112
  tooltip.value = {
    metric,
    x: Math.min(
      Math.max(rect.left + rect.width / 2, horizontalInset),
      window.innerWidth - horizontalInset
    ),
    y: Math.max(8, rect.top - 8),
  }
}

function toggleDetails(): void {
  hideTooltip()
  showDetails.value = !showDetails.value
}

onMounted(() => {
  window.addEventListener('scroll', hideTooltip, true)
  window.addEventListener('resize', hideTooltip, { passive: true })
})

onBeforeUnmount(() => {
  window.removeEventListener('scroll', hideTooltip, true)
  window.removeEventListener('resize', hideTooltip)
})
</script>

<template>
  <div
    v-if="available"
    data-log-performance
    :data-log-performance-mode="log.request_mode"
    class="flex min-w-0 items-stretch gap-1.5 text-xs"
  >
    <span
      data-log-performance-indicator
      :data-mode="log.request_mode"
      class="flex w-[3px] shrink-0 flex-col overflow-hidden rounded-full"
      aria-hidden="true"
    >
      <span
        v-for="metric in metrics"
        :key="metric"
        class="flex-1"
        :class="barToneClass[metricTone(metric)]"
      />
    </span>

    <button
      v-if="showDetails && interactive"
      type="button"
      data-log-performance-details
      :aria-label="t('logs.hideTimingDetails')"
      :aria-expanded="true"
      class="focus-ring flex min-w-0 flex-col items-start gap-1 text-left"
      @click="toggleDetails"
    >
      <span
        v-for="metric in metrics"
        :key="metric"
        data-log-performance-detail-metric
        :data-metric="metric"
        :data-tone="metricTone(metric)"
        class="inline-flex max-w-full flex-wrap items-center gap-x-1.5 rounded-md border px-1.5 py-1"
        :class="tonePillClass[metricTone(metric)]"
      >
        <span class="opacity-80">{{ metricLabel(metric) }}</span>
        <strong class="font-mono font-semibold tabular-nums">{{
          metricValue(metric)
        }}</strong>
      </span>
      <span class="text-[0.6875rem] text-[var(--text-tertiary)]">
        {{ stream ? t('logs.stream') : t('logs.sync') }} · {{ tpsLabel }}
      </span>
    </button>
    <div
      v-else
      :data-log-performance-summary="interactive ? '' : undefined"
      :data-log-performance-details="!interactive ? '' : undefined"
      class="flex min-w-0 flex-col justify-center gap-1 leading-4"
    >
      <div
        v-for="metric in metrics"
        :key="metric"
        class="flex min-w-0 items-baseline gap-1"
      >
        <span class="shrink-0 text-[0.6875rem] text-[var(--text-tertiary)]">
          {{
            metric === 'duration' ? t('logs.duration') : t('logs.firstToken')
          }}
        </span>
        <button
          v-if="interactive"
          type="button"
          data-log-performance-trigger
          :data-metric="metric"
          :data-tone="metricTone(metric)"
          :aria-describedby="tooltip?.metric === metric ? tooltipId : undefined"
          :aria-label="`${metricLabel(metric)}: ${metricValue(metric)}. ${t('logs.showTimingDetails')}`"
          class="focus-ring -mx-0.5 shrink-0 rounded-sm px-0.5 font-mono font-medium tabular-nums transition-colors hover:bg-[var(--state-hover-layer)]"
          :class="toneTextClass[metricTone(metric)]"
          @pointerenter="showTooltip(metric, $event)"
          @pointerleave="hideTooltip"
          @focus="showTooltip(metric, $event)"
          @blur="hideTooltip"
          @click="toggleDetails"
        >
          {{ metricValue(metric) }}
        </button>
        <strong
          v-else
          :data-metric="metric"
          :data-tone="metricTone(metric)"
          class="font-mono font-medium tabular-nums"
          :class="toneTextClass[metricTone(metric)]"
        >
          {{ metricValue(metric) }}
        </strong>
        <span v-if="metric === 'first-token'" class="sr-only">{{
          t('logs.stream')
        }}</span>
        <span
          v-else-if="stream"
          :title="tpsLabel"
          class="truncate font-mono text-[0.6875rem] tabular-nums text-[var(--text-tertiary)]"
          >· {{ tpsLabel }}</span
        >
      </div>
      <span v-if="!stream" class="text-[0.6875rem] text-[var(--text-tertiary)]">
        {{ t('logs.sync')
        }}<span v-if="log.tps > 0" class="font-mono tabular-nums">
          · {{ tpsLabel }}</span
        >
      </span>
    </div>
  </div>

  <span
    v-else
    data-log-performance-empty
    class="text-xs text-[var(--text-tertiary)]"
  >
    &mdash;
  </span>

  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-100 ease-out"
      enter-from-class="translate-y-1 scale-95 opacity-0"
      leave-active-class="transition duration-75 ease-in"
      leave-to-class="translate-y-1 scale-95 opacity-0"
    >
      <div
        v-if="tooltip"
        :id="tooltipId"
        data-log-performance-tooltip
        :data-metric="tooltip.metric"
        :data-tone="tooltipTone"
        role="tooltip"
        data-handdrawn="toast"
        class="pointer-events-none fixed z-[var(--z-tooltip)] flex -translate-x-1/2 -translate-y-full items-center gap-2 rounded-md border border-[var(--overlay-border)] bg-[var(--surface-overlay)] px-2.5 py-1.5 text-xs shadow-[var(--overlay-shadow)]"
        :style="tooltipStyle"
      >
        <span
          aria-hidden="true"
          class="h-1.5 w-1.5 rounded-full"
          :class="barToneClass[tooltipTone]"
        />
        <span class="text-[var(--text-tertiary-overlay)]">{{
          tooltipLabel
        }}</span>
        <strong
          class="font-semibold tabular-nums"
          :class="toneTextClass[tooltipTone]"
        >
          {{ tooltipValue }}
        </strong>
      </div>
    </Transition>
  </Teleport>
</template>
