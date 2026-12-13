<script setup lang="ts">
import { computed, inject } from 'vue'
import { ChevronRight, Copy } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterLink, routerKey } from 'vue-router'

import StatusChip from '@/components/common/StatusChip.vue'
import { useToast } from '@/composables/useToast'
import { getLocale } from '@/i18n'
import type { LogItem } from '@/types/console'
import { formatNumber, formatQuota, formatTime } from '@/utils/format'
import { logEvidence, logModelObservation } from '@/utils/logModel'

import {
  classifyQuotaLog,
  logLinkedTask,
  quotaLogDescription,
  type QuotaEntrySummary,
} from './logClassification'
import { logContentText, logTokenName } from './logContent'
import LogCallStatus from './LogCallStatus.vue'
import LogTimestamp from './LogTimestamp.vue'
import LogReasoningEffort from './LogReasoningEffort.vue'
import { getLogMetadata } from './logMetadata'
import { formatLogDuration, formatLogTps } from './logPerformance'
import { getLogUsageSummary, formatLogCacheHitRate } from './logUsage'

const props = withDefaults(
  defineProps<{
    log: LogItem
    mode?: 'call' | 'quota'
    showAccount?: boolean
  }>(),
  { mode: 'call' }
)
const { t } = useI18n()
const toast = useToast()
const hasRouter = Boolean(inject(routerKey, null))

const details = computed(() => logEvidence(props.log))
const observation = computed(() => logModelObservation(props.log))
const metadata = computed(() => getLogMetadata(props.log))
const usage = computed(() => getLogUsageSummary(props.log))
const channelRatio = computed(() => {
  const ratio = details.value.channel_ratio
  if (typeof ratio !== 'number' && typeof ratio !== 'string') return null
  return /^\d+(?:\.\d+)?$/.test(String(ratio)) ? ratio : null
})
const identifiers = computed(() =>
  [
    { label: t('logs.requestIdLabel'), value: props.log.request_id },
    {
      label: t('logs.upstreamRequestIdLabel'),
      value: props.log.upstream_request_id,
    },
  ].filter((item): item is { label: string; value: string } =>
    Boolean(item.value)
  )
)
const record = computed(() => {
  const data = details.value.request_plugins
  return Array.isArray(data) ? data : []
})
const rawDetails = computed(() => {
  if (!record.value.length) return details.value
  const rest = { ...details.value }
  delete rest.request_plugins
  return rest
})
const linkedTask = computed(() => logLinkedTask(props.log))
const quotaSummary = computed(() =>
  props.mode === 'quota' ? classifyQuotaLog(props.log) : null
)
const descriptionText = computed(() => {
  if (props.mode === 'quota') {
    return quotaLogDescription(props.log, getLocale(), t)
  }
  return logContentText(props.log, getLocale())
})

const amountToneClass: Record<QuotaEntrySummary['amountTone'], string> = {
  success: 'text-[var(--status-success-text)]',
  danger: 'text-[var(--status-danger-text)]',
  warning: 'text-[var(--status-warning-text)]',
  neutral: 'text-[var(--text-secondary)]',
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(t('common.copied'))
  } catch {
    toast.error(t('common.copyFailed'))
  }
}
</script>

<template>
  <div class="sibling-space-y-4 text-left">
    <!-- One tonal surface in reading order: what was charged, then who and
         where, then the identifiers. No per-field tiles, so the eye can scan
         a column of labels without crossing borders. -->
    <div
      class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4"
    >
      <dl class="grid gap-x-6 gap-y-3.5 sm:grid-cols-2">
        <div v-if="quotaSummary" class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('quotaLogs.colKind') }}
          </dt>
          <dd class="mt-1">
            <StatusChip :tone="quotaSummary.tone">
              {{ t(quotaSummary.kindLabelKey) }}
            </StatusChip>
          </dd>
        </div>
        <div v-if="quotaSummary" data-quota-detail-amount class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('quotaLogs.colAmount') }}
          </dt>
          <dd
            class="mt-1 font-mono text-sm font-semibold tabular-nums"
            :class="amountToneClass[quotaSummary.amountTone]"
          >
            {{ quotaSummary.amountText ?? '—' }}
          </dd>
        </div>

        <template v-else>
          <div v-if="log.model" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('billing.clientModel') }}
            </dt>
            <dd
              class="mt-1 break-words font-mono text-sm text-[var(--text-primary)] [overflow-wrap:anywhere]"
            >
              {{ log.model }}
            </dd>
          </div>
          <div class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('billing.finalCharge') }}
            </dt>
            <dd
              class="mt-1 font-mono text-sm font-semibold tabular-nums text-[var(--accent-text)]"
            >
              {{ formatQuota(log.quota) }}
            </dd>
          </div>
          <div v-if="log.type" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.colStatus') }}
            </dt>
            <dd class="mt-1"><LogCallStatus :log="log" /></dd>
          </div>
        </template>

        <div v-if="log.created" class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.colTime') }}
          </dt>
          <dd
            class="mt-1 font-mono text-xs tabular-nums text-[var(--text-primary)]"
          >
            <LogTimestamp v-if="mode === 'call'" :created="log.created" />
            <template v-else>{{ formatTime(log.created) }}</template>
          </dd>
        </div>
        <div
          v-if="log.username && (mode === 'quota' || showAccount)"
          class="min-w-0"
        >
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.colAccount') }}
          </dt>
          <dd class="mt-1 break-words text-sm text-[var(--text-primary)]">
            {{ log.username }}
          </dd>
        </div>
        <div
          v-if="
            log.channel ||
            (mode === 'call' && (log.channel_id || channelRatio !== null))
          "
          class="min-w-0"
        >
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.colChannel') }}
          </dt>
          <dd
            class="mt-1 flex flex-wrap items-baseline gap-x-1.5 text-sm text-[var(--text-primary)]"
          >
            <span v-if="log.channel" class="min-w-0 break-words">{{
              log.channel
            }}</span>
            <span
              v-if="mode === 'call' && log.channel_id"
              class="font-mono text-xs"
              >#{{ log.channel_id }}</span
            >
            <span
              v-if="mode === 'call' && channelRatio !== null"
              class="font-mono text-xs text-[var(--text-secondary)]"
              :title="t('channels.channelRatio')"
            >
              <span v-if="log.channel || log.channel_id" aria-hidden="true"
                >· </span
              >{{ channelRatio }}×
            </span>
          </dd>
        </div>
        <div v-if="log.token_name" class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.colToken') }}
          </dt>
          <dd
            class="mt-1 break-words font-mono text-xs text-[var(--text-primary)] [overflow-wrap:anywhere]"
          >
            {{ logTokenName(log, getLocale()) }}
          </dd>
        </div>
        <template v-if="mode === 'call'">
          <div v-if="metadata.reasoningEffort">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.colReasoning') }}
            </dt>
            <dd class="mt-1">
              <LogReasoningEffort :log="log" />
            </dd>
          </div>
          <div v-if="metadata.fastMode">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.fastMode') }}
            </dt>
            <dd class="mt-1">
              <StatusChip tone="accent">{{ t('logs.fastEnabled') }}</StatusChip>
            </dd>
          </div>
          <div v-if="observation.upstream" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('billing.upstreamModel') }}
            </dt>
            <dd class="mt-1 break-all font-mono text-xs">
              {{ observation.upstream }}
            </dd>
          </div>
          <div v-if="observation.response" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('billing.responseModel') }}
            </dt>
            <dd
              class="mt-1 break-all font-mono text-xs"
              :class="{
                'text-[var(--status-warning-text)]': observation.mismatch,
              }"
            >
              {{ observation.response }}
            </dd>
          </div>
        </template>
        <div
          v-for="item in identifiers"
          :key="item.label"
          class="min-w-0 sm:col-span-2"
        >
          <dt class="text-xs text-[var(--text-tertiary)]">{{ item.label }}</dt>
          <dd
            class="mt-1 flex items-center gap-2 break-all font-mono text-xs text-[var(--text-primary)]"
          >
            <span>{{ item.value }}</span>
            <button
              type="button"
              class="focus-ring inline-flex size-11 shrink-0 items-center justify-center rounded-md text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)] lg:size-7"
              :aria-label="`${t('common.copy')} ${item.label}`"
              :title="t('common.copy')"
              @click="copyText(item.value)"
            >
              <Copy :size="14" aria-hidden="true" />
            </button>
          </dd>
        </div>
        <div v-if="linkedTask" class="min-w-0 sm:col-span-2">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('relayLogs.colTask') }}
          </dt>
          <dd class="mt-1 flex flex-wrap items-center gap-2">
            <span
              class="break-all font-mono text-xs text-[var(--text-primary)]"
              >{{ linkedTask.taskId }}</span
            >
            <RouterLink
              v-if="hasRouter"
              :to="{ name: linkedTask.routeName, query: linkedTask.query }"
              class="text-xs font-medium text-[var(--accent-text)] underline-offset-2 hover:underline"
            >
              {{ t('logs.openLinkedTask') }}
            </RouterLink>
          </dd>
        </div>
      </dl>

      <dl
        v-if="descriptionText"
        class="mt-3.5 border-t border-[var(--border-subtle)] pt-3.5"
      >
        <dt class="text-xs text-[var(--text-tertiary)]">
          {{ t('logs.summaryLabel') }}
        </dt>
        <dd
          class="mt-1 whitespace-pre-wrap break-words text-sm leading-5 text-[var(--text-primary)]"
        >
          {{ descriptionText }}
        </dd>
      </dl>
    </div>

    <dl
      v-if="mode === 'call' && log.request_mode"
      class="grid grid-cols-2 gap-x-5 gap-y-3 rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4 text-xs"
    >
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('logs.colPerformance') }}
        </dt>
        <dd class="mt-1">
          {{
            log.request_mode === 'stream' ? t('logs.stream') : t('logs.sync')
          }}
          · <span class="font-mono">{{ formatLogTps(log.tps) }}</span>
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">
          <template v-if="log.request_mode === 'stream'"
            >{{ t('logs.firstToken') }} / </template
          >{{ t('logs.totalDuration') }}
        </dt>
        <dd class="mt-1 font-mono">
          <template v-if="log.request_mode === 'stream'"
            >{{ formatLogDuration(log.first_token_latency) }} / </template
          >{{ formatLogDuration(log.latency) }}
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">{{ t('logs.colTokens') }}</dt>
        <dd class="mt-1 font-mono">
          {{ formatNumber(usage.promptTokens) }} /
          {{ formatNumber(usage.completionTokens) }}
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('logs.cacheRead') }} / {{ t('logs.cacheWrite') }}
        </dt>
        <dd class="mt-1 font-mono">
          {{
            usage.cacheReadTokens === null
              ? '—'
              : formatNumber(usage.cacheReadTokens)
          }}
          /
          {{
            usage.cacheWriteTokens === null
              ? '—'
              : formatNumber(usage.cacheWriteTokens)
          }}
          <span
            v-if="usage.cacheHitRate !== null"
            class="text-[var(--accent-text)]"
            :title="t('logs.cacheHitRate')"
            >({{ formatLogCacheHitRate(usage.cacheHitRate) }})</span
          >
        </dd>
      </div>
    </dl>

    <section v-if="record.length" class="sibling-space-y-2">
      <h3 class="text-xs font-semibold text-[var(--text-secondary)]">
        {{ t('pluginExtensions.record') }}
      </h3>
      <pre
        data-log-request-plugins
        class="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-3 font-mono text-xs text-[var(--text-primary)]"
        >{{ JSON.stringify(record, null, 2) }}</pre>
    </section>

    <!-- Raw evidence stays available but collapsed, so the readable fields above
         are the default reading path. -->
    <details
      class="group rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)]"
    >
      <summary
        class="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-xl px-3.5 py-2 text-xs font-semibold text-[var(--text-secondary)] transition-colors hover:text-[var(--text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--focus-ring)] [&::-webkit-details-marker]:hidden lg:min-h-9"
      >
        <ChevronRight
          :size="14"
          aria-hidden="true"
          class="shrink-0 transition-transform group-open:rotate-90"
        />
        {{ t('logs.rawEvidence') }}
      </summary>
      <div class="border-t border-[var(--border-subtle)] p-3.5">
        <div class="mb-2 flex justify-end">
          <button
            type="button"
            class="inline-flex min-h-11 items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring lg:min-h-7 lg:px-2"
            @click="copyText(JSON.stringify(details, null, 2))"
          >
            <Copy :size="13" aria-hidden="true" />
            {{ t('logs.copyJson') }}
          </button>
        </div>
        <pre
          data-log-raw-evidence
          class="max-h-[45vh] overflow-auto font-mono text-xs text-[var(--text-primary)]"
          >{{ JSON.stringify(rawDetails, null, 2) }}</pre>
      </div>
    </details>
  </div>
</template>
