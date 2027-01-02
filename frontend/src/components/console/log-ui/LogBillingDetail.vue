<script setup lang="ts">
import { isRecord } from '@/api/contracts'
import { publicCatalogApi, type CatalogModel } from '@/api/publicCatalog'
import { modelPricingMessages } from '@/i18n/modelPricing'
import { computed, inject, shallowRef, watch } from 'vue'
import { AlertTriangle, ChevronRight, Copy, Globe } from 'lucide-vue-next'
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
import {
  getLogAnomalies,
  getLogBillingSummary,
  getLogParamOverrides,
  getLogProtocolInfo,
  getLogRetryChain,
  getLogStreamErrors,
  parseRequestPluginItems,
} from './logDetails'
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
const { t: priceText } = useI18n({
  useScope: 'local',
  messages: modelPricingMessages,
})
const admin = computed(() =>
  isRecord(details.value.admin_info) ? details.value.admin_info : {}
)
const priceSource = computed(() => {
  const { task_price_source: source, task_price_model: model } = admin.value
  if (
    typeof source !== 'string' ||
    !['model', 'plugin', 'per_call', 'ratio'].includes(source) ||
    typeof model !== 'string'
  )
    return ''
  return priceText('priceOrigin', {
    source: priceText('source_' + source),
    model,
  })
})
const facts = computed(() =>
  isRecord(details.value.usage_facts)
    ? Object.entries(details.value.usage_facts).filter(([, value]) =>
        ['number', 'boolean', 'string'].includes(typeof value)
      )
    : []
)
const taskPluginKey = computed(() => {
  const plugin = admin.value.task_plugin
  return isRecord(plugin) && typeof plugin.key === 'string'
    ? plugin.key.trim()
    : ''
})
const taskPricing = shallowRef<CatalogModel>()
const unitsError = shallowRef('')
watch(
  () =>
    [
      props.log.model,
      facts.value.length > 0,
      taskPluginKey.value.length > 0,
    ] as const,
  async ([model, hasFacts, hasPluginKey], _, cleanup) => {
    taskPricing.value = undefined
    unitsError.value = ''
    if (!hasFacts || !model || !hasPluginKey) return
    const controller = new AbortController()
    cleanup(() => controller.abort())
    try {
      const pricing = await publicCatalogApi.pricing(controller.signal)
      if (!controller.signal.aborted)
        taskPricing.value = pricing.models.find(
          (item) => item.model_name === model
        )
    } catch (error) {
      if (!controller.signal.aborted)
        unitsError.value =
          error instanceof Error ? error.message : String(error)
    }
  },
  { immediate: true }
)
const usageSchema = computed(() => {
  const item = taskPricing.value
  const pluginKey = taskPluginKey.value
  if (!item || !pluginKey) return undefined
  const variantSchema = item.billing_plugin_variants?.find(
    (variant) => variant.plugin_key === pluginKey
  )?.billing_usage_schema
  if (variantSchema) return variantSchema
  const archived = item.billing_plugin_usage_schemas
  if (archived && Object.hasOwn(archived, pluginKey)) {
    return archived[pluginKey]
  }
  return undefined
})
function usageUnit(field: string): string {
  const schema = usageSchema.value
  if (!schema || !Object.hasOwn(schema, field)) return ''
  const unit = schema[field]?.unit
  return typeof unit === 'string' ? unit : ''
}
const observation = computed(() => logModelObservation(props.log))
const metadata = computed(() => getLogMetadata(props.log))
const usage = computed(() => getLogUsageSummary(props.log))
const billing = computed(() => getLogBillingSummary(props.log))
const anomalies = computed(() => getLogAnomalies(props.log))
const protocol = computed(() => getLogProtocolInfo(props.log))
const retryChain = computed(() => getLogRetryChain(props.log))
const streamErrors = computed(() => getLogStreamErrors(props.log))
const paramOverrides = computed(() => getLogParamOverrides(props.log))
const pluginCards = computed(() => parseRequestPluginItems(props.log))

const hasAnomalyAlert = computed(() =>
  Boolean(
    anomalies.value.quotaSaturation ||
    anomalies.value.rejectReason ||
    anomalies.value.violationFee
  )
)

const hasBillingCard = computed(() => {
  if (props.mode !== 'call') return false
  const b = billing.value
  return Boolean(
    facts.value.length ||
    priceSource.value ||
    b.mode ||
    b.modelPrice !== null ||
    b.modelRatio !== null ||
    b.completionRatio !== null ||
    b.cacheRatio !== null ||
    b.cacheCreationRatio !== null ||
    b.hasAnySurcharge
  )
})

const pricingModeLabel = computed(() => {
  if (billing.value.mode === 'tiered') return t('logs.pricingTiered')
  if (billing.value.mode === 'per-call') return t('logs.pricingPerCall')
  if (billing.value.mode === 'per-token') return t('logs.pricingPerToken')
  return null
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
    <!-- Upstream-aligned danger anomaly section (quota clamp / reject / violation fee) -->
    <section
      v-if="hasAnomalyAlert"
      data-log-anomalies
      class="rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] p-3.5 text-xs"
    >
      <div class="sibling-space-y-2">
        <div v-if="anomalies.quotaSaturation" class="flex items-start gap-2">
          <AlertTriangle
            :size="14"
            class="mt-0.5 shrink-0 text-[var(--status-danger-text)]"
            aria-hidden="true"
          />
          <div class="min-w-0">
            <p class="font-semibold text-[var(--status-danger-text)]">
              {{ t('logs.quotaClamped') }}
            </p>
            <p class="mt-0.5 break-words font-mono text-[var(--text-primary)]">
              {{ anomalies.quotaSaturation }}
            </p>
          </div>
        </div>
        <div v-if="anomalies.rejectReason" class="flex items-start gap-2">
          <AlertTriangle
            :size="14"
            class="mt-0.5 shrink-0 text-[var(--status-danger-text)]"
            aria-hidden="true"
          />
          <div class="min-w-0">
            <p class="font-semibold text-[var(--status-danger-text)]">
              {{ t('logs.rejectReason') }}
            </p>
            <p class="mt-0.5 break-words text-[var(--text-primary)]">
              {{ anomalies.rejectReason }}
            </p>
          </div>
        </div>
        <div v-if="anomalies.violationFee" class="flex items-start gap-2">
          <AlertTriangle
            :size="14"
            class="mt-0.5 shrink-0 text-[var(--status-danger-text)]"
            aria-hidden="true"
          />
          <div class="min-w-0">
            <p class="font-semibold text-[var(--status-danger-text)]">
              {{ t('logs.violationFee') }}
            </p>
            <p class="mt-0.5 break-words font-mono text-[var(--text-primary)]">
              <span v-if="anomalies.violationFee.code">{{
                anomalies.violationFee.code
              }}</span>
              <span v-if="anomalies.violationFee.marker">
                · {{ anomalies.violationFee.marker }}</span
              >
              <span v-if="anomalies.violationFee.fee">
                · {{ formatQuota(anomalies.violationFee.fee) }}</span
              >
            </p>
          </div>
        </div>
      </div>
    </section>

    <!-- Primary overview section -->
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
            (mode === 'call' &&
              (log.channel_id || billing.channelRatio !== null))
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
              v-if="mode === 'call' && billing.channelRatio !== null"
              class="font-mono text-xs text-[var(--text-secondary)]"
              :title="t('channels.channelRatio')"
            >
              <span v-if="log.channel || log.channel_id" aria-hidden="true"
                >· </span
              >{{ billing.channelRatio }}×
            </span>
          </dd>
        </div>
        <div v-if="retryChain.length > 1" class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.retryChain') }}
          </dt>
          <dd class="mt-1 font-mono text-xs text-[var(--status-warning-text)]">
            {{ retryChain.map((id) => `#${id}`).join(' → ') }}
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
        <div v-if="log.ip" class="min-w-0">
          <dt class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.ipAddress') }}
          </dt>
          <dd
            class="mt-1 inline-flex items-center gap-1.5 font-mono text-xs text-[var(--text-primary)]"
          >
            <Globe
              :size="12"
              class="shrink-0 text-[var(--status-warning-text)]"
              aria-hidden="true"
            />
            <span>{{ log.ip }}</span>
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
          <div v-if="protocol.systemPromptOverwritten">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.colStatus') }}
            </dt>
            <dd class="mt-1">
              <StatusChip tone="warning">{{
                t('logs.systemPromptOverwritten')
              }}</StatusChip>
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
          <div v-if="protocol.requestPath" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.requestPath') }}
            </dt>
            <dd class="mt-1 break-all font-mono text-xs">
              {{ protocol.requestPath }}
            </dd>
          </div>
          <div v-if="protocol.conversion" class="min-w-0">
            <dt class="text-xs text-[var(--text-tertiary)]">
              {{ t('logs.requestConversion') }}
            </dt>
            <dd class="mt-1 break-all font-mono text-xs">
              {{ protocol.conversion }}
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

      <div
        v-if="descriptionText"
        class="mt-3.5 border-t border-[var(--border-subtle)] pt-3.5"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs text-[var(--text-tertiary)]">
            {{ t('logs.summaryLabel') }}
          </span>
          <button
            type="button"
            class="focus-ring inline-flex min-h-9 items-center gap-1 rounded-md px-2 py-1 text-xs text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] lg:min-h-6"
            @click="copyText(descriptionText)"
          >
            <Copy :size="12" aria-hidden="true" />
            {{ t('common.copy') }}
          </button>
        </div>
        <p
          class="mt-1 whitespace-pre-wrap break-words text-sm leading-5 text-[var(--text-primary)]"
        >
          {{ descriptionText }}
        </p>
      </div>
    </div>

    <!-- Performance & Token breakdown -->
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
      <div v-if="usage.cacheWrite12hTokens && usage.cacheWrite12hTokens > 0">
        <dt class="text-[var(--text-tertiary)]">
          {{ t('logs.cacheCreation12h') }}
        </dt>
        <dd class="mt-1 font-mono">
          {{ formatNumber(usage.cacheWrite12hTokens) }}
        </dd>
      </div>
      <div v-if="usage.cacheWrite30mTokens && usage.cacheWrite30mTokens > 0">
        <dt class="text-[var(--text-tertiary)]">
          {{ t('logs.cacheCreation30m') }}
        </dt>
        <dd class="mt-1 font-mono">
          {{ formatNumber(usage.cacheWrite30mTokens) }}
        </dd>
      </div>
    </dl>

    <!-- Billing formula breakdown (only rendered when native pricing fields exist) -->
    <section
      v-if="hasBillingCard"
      data-log-billing-breakdown
      class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4 text-xs"
    >
      <div class="mb-3 flex items-center justify-between gap-2">
        <h3 class="font-semibold text-[var(--text-secondary)]">
          {{ t('logs.billingBreakdown') }}
        </h3>
        <StatusChip v-if="pricingModeLabel" tone="neutral">
          {{ pricingModeLabel }}
        </StatusChip>
      </div>
      <dl class="grid grid-cols-2 gap-x-5 gap-y-2.5 sm:grid-cols-3">
        <div v-if="priceSource" class="col-span-full break-words">
          <dd>{{ priceSource }}</dd>
        </div>
        <div v-for="[field, value] in facts" :key="field" class="break-words">
          <dt>{{ field }}</dt>
          <dd>
            {{ usageUnit(field) ? `${value} ${usageUnit(field)}` : value }}
          </dd>
        </div>
        <div v-if="unitsError" class="col-span-full break-words">
          <dd>{{ unitsError }}</dd>
        </div>
        <div v-if="billing.modelPrice !== null">
          <dt class="text-[var(--text-tertiary)]">{{ t('logs.basePrice') }}</dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            ${{ billing.modelPrice }}
          </dd>
        </div>
        <div v-if="billing.modelRatio !== null">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.modelRatio') }}
          </dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            {{ billing.modelRatio }}×
          </dd>
        </div>
        <div v-if="billing.completionRatio !== null">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.completionRatio') }}
          </dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            {{ billing.completionRatio }}×
          </dd>
        </div>
        <div v-if="billing.channelRatio !== null">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('channels.channelRatio') }}
          </dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            {{ billing.channelRatio }}×
          </dd>
        </div>
        <div v-if="billing.cacheRatio !== null">
          <dt class="text-[var(--text-tertiary)]">{{ t('logs.cacheRead') }}</dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            {{ billing.cacheRatio }}×
          </dd>
        </div>
        <div v-if="billing.cacheCreationRatio !== null">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.cacheWrite') }}
          </dt>
          <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
            {{ billing.cacheCreationRatio }}×
          </dd>
        </div>
      </dl>
      <div
        v-if="billing.hasAnySurcharge"
        class="mt-3 border-t border-[var(--border-subtle)] pt-2.5"
      >
        <p class="mb-1.5 font-medium text-[var(--text-secondary)]">
          {{ t('logs.toolSurcharges') }}
        </p>
        <div class="flex flex-wrap gap-2">
          <StatusChip
            v-if="
              billing.surcharges.webSearchCount ||
              billing.surcharges.webSearchQuota
            "
            tone="warning"
          >
            {{ t('logs.webSearch') }}
            <template v-if="billing.surcharges.webSearchCount">
              × {{ billing.surcharges.webSearchCount }}</template
            >
            <template v-if="billing.surcharges.webSearchQuota">
              · {{ formatQuota(billing.surcharges.webSearchQuota) }}</template
            >
          </StatusChip>
          <StatusChip
            v-if="
              billing.surcharges.fileSearchCount ||
              billing.surcharges.fileSearchQuota
            "
            tone="warning"
          >
            {{ t('logs.fileSearch') }}
            <template v-if="billing.surcharges.fileSearchCount">
              × {{ billing.surcharges.fileSearchCount }}</template
            >
            <template v-if="billing.surcharges.fileSearchQuota">
              · {{ formatQuota(billing.surcharges.fileSearchQuota) }}</template
            >
          </StatusChip>
          <StatusChip
            v-if="
              billing.surcharges.imageGenerationCount ||
              billing.surcharges.imageGenerationQuota
            "
            tone="warning"
          >
            {{ t('logs.imageGeneration') }}
            <template v-if="billing.surcharges.imageGenerationCount">
              × {{ billing.surcharges.imageGenerationCount }}</template
            >
            <template v-if="billing.surcharges.imageGenerationQuota">
              ·
              {{
                formatQuota(billing.surcharges.imageGenerationQuota)
              }}</template
            >
          </StatusChip>
          <StatusChip v-if="billing.surcharges.audioInputQuota" tone="warning">
            {{ t('logs.audioInput') }} ·
            {{ formatQuota(billing.surcharges.audioInputQuota) }}
          </StatusChip>
        </div>
      </div>
    </section>

    <!-- Stream status errors -->
    <section
      v-if="streamErrors"
      data-log-stream-errors
      class="rounded-xl border border-[var(--status-warning)]/35 bg-[var(--status-warning-soft)] p-3.5 text-xs"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="font-semibold text-[var(--status-warning-text)]">
          {{ t('logs.streamErrors') }}
        </h3>
        <StatusChip v-if="streamErrors.status" tone="warning">
          {{ streamErrors.status }}
        </StatusChip>
      </div>
      <dl class="mt-2 grid grid-cols-2 gap-x-4 gap-y-1.5">
        <div v-if="streamErrors.endReason">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.streamEndReason') }}
          </dt>
          <dd class="font-mono text-[var(--text-primary)]">
            {{ streamErrors.endReason }}
          </dd>
        </div>
        <div v-if="streamErrors.errorCount > 0">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.streamSoftErrors') }}
          </dt>
          <dd class="font-mono text-[var(--text-primary)]">
            {{ streamErrors.errorCount }}
          </dd>
        </div>
      </dl>
      <p
        v-if="streamErrors.endError"
        class="mt-2 break-words font-mono text-[var(--status-danger-text)]"
      >
        {{ streamErrors.endError }}
      </p>
      <ul
        v-if="streamErrors.errors.length"
        class="mt-2 max-h-36 space-y-1 overflow-y-auto rounded-lg border border-[var(--outline-variant)] bg-[var(--surface-solid)] p-2 font-mono text-[0.75rem]"
      >
        <li
          v-for="(err, idx) in streamErrors.errors"
          :key="idx"
          class="break-all"
        >
          {{ err }}
        </li>
      </ul>
    </section>

    <!-- Structured request-processing plugin cards + raw JSON record -->
    <section v-if="record.length" class="sibling-space-y-2.5">
      <h3 class="text-xs font-semibold text-[var(--text-secondary)]">
        {{ t('pluginExtensions.record') }}
      </h3>
      <div
        v-if="pluginCards.length"
        data-log-plugin-cards
        class="sibling-space-y-2"
      >
        <article
          v-for="(plugin, index) in pluginCards"
          :key="`${plugin.key}-${index}`"
          class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-3 text-xs"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-[var(--text-primary)]">{{
              plugin.name
            }}</span>
            <div class="flex flex-wrap items-center gap-1.5">
              <StatusChip v-if="plugin.stage" tone="neutral">
                {{ plugin.stage }}
              </StatusChip>
              <StatusChip v-if="plugin.blocked" tone="danger">
                {{ t('logs.pluginBlocked') }}
              </StatusChip>
              <StatusChip v-if="plugin.stopped" tone="warning">
                {{ t('logs.pluginStopped') }}
              </StatusChip>
              <StatusChip v-if="plugin.notChecked" tone="neutral">
                {{ t('logs.pluginNotChecked') }}
              </StatusChip>
            </div>
          </div>
          <ul
            v-if="plugin.summary.length"
            class="mt-2 flex flex-wrap gap-1.5 font-mono text-[0.6875rem] text-[var(--text-secondary)]"
          >
            <li
              v-for="(item, idx) in plugin.summary"
              :key="idx"
              class="rounded border border-[var(--outline-variant)] bg-[var(--surface-solid)] px-2 py-0.5"
            >
              {{ item }}
            </li>
          </ul>
        </article>
      </div>
      <details
        class="group rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)]"
      >
        <summary
          class="flex min-h-10 cursor-pointer list-none items-center gap-2 rounded-xl px-3 py-1.5 text-xs font-medium text-[var(--text-tertiary)] transition-colors hover:text-[var(--text-primary)] [&::-webkit-details-marker]:hidden lg:min-h-8"
        >
          <ChevronRight
            :size="13"
            aria-hidden="true"
            class="shrink-0 transition-transform group-open:rotate-90"
          />
          {{ t('logs.pluginRawRecord') }}
        </summary>
        <div class="border-t border-[var(--border-subtle)] p-3">
          <pre
            data-log-request-plugins
            class="max-h-64 overflow-auto whitespace-pre-wrap break-all font-mono text-xs text-[var(--text-primary)]"
            >{{ JSON.stringify(record, null, 2) }}</pre>
        </div>
      </details>
    </section>

    <!-- Param overrides -->
    <section
      v-if="paramOverrides.length"
      data-log-param-overrides
      class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-3.5 text-xs"
    >
      <h3 class="mb-2 font-semibold text-[var(--text-secondary)]">
        {{ t('logs.paramOverrides') }}
      </h3>
      <ul class="sibling-space-y-1.5">
        <li
          v-for="(ov, idx) in paramOverrides"
          :key="idx"
          class="flex flex-wrap items-center gap-2 font-mono"
        >
          <StatusChip tone="info">{{ ov.action }}</StatusChip>
          <span v-if="ov.path" class="text-[var(--text-primary)]">{{
            ov.path
          }}</span>
          <span
            v-if="ov.detail"
            class="truncate text-[var(--text-tertiary)]"
            :title="ov.detail"
            >{{ ov.detail }}</span
          >
        </li>
      </ul>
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
