<script setup lang="ts">
import {
  AlertTriangle,
  ChevronDown,
  ChevronUp,
  Info,
  RefreshCw,
  X,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBillingDay,
  type UpstreamBillingDetail,
  type UpstreamBillingOverview,
  type UpstreamBillingStatus,
} from '@/api/upstreams'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import IconButton from '@/components/common/IconButton.vue'
import SectionHeading from '@/components/common/SectionHeading.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { useAuthStore } from '@/stores/auth'
import { formatNumber, formatTime, relativeTime } from '@/utils/format'
import {
  addSignedDecimal,
  formatBillingAmount,
  rawBillingAmountTitle,
  signedDecimalSign,
} from '../lib/billingFormat'
import { upstreamErrorText, type Tone } from '../lib/upstreamText'

const props = defineProps<{
  account: UpstreamAccount
}>()

const { t, te, locale } = useI18n()
const auth = useAuthStore()
const toast = useToast()

const overviewRequest = useLatestRequest()
const detailRequest = useLatestRequest()

const DAY_COLUMNS =
  '@3xl:grid-cols-[minmax(6.75rem,1.2fr)_minmax(4.75rem,1fr)_minmax(4.75rem,1fr)_minmax(5.25rem,1fr)_4.5rem_5.25rem_5.75rem]'
const MODEL_COLUMNS =
  '@3xl:grid-cols-[minmax(6.5rem,1.1fr)_minmax(7rem,1.2fr)_6.5rem_minmax(4.75rem,0.85fr)_minmax(4.75rem,0.85fr)_minmax(5rem,0.9fr)_4.75rem]'

const canRead = computed(() => auth.hasPermission('upstream', 'read'))
const canWrite = computed(() => auth.hasPermission('upstream', 'write'))

const selectedDays = ref<'7' | '14' | '30'>('7')
const issuesOnly = ref(false)
const overview = ref<UpstreamBillingOverview | null>(null)
const overviewLoading = ref(false)
const overviewError = ref('')

const selectedDay = ref<string | null>(null)
const detail = ref<UpstreamBillingDetail | null>(null)
const detailLoading = ref(false)
const detailError = ref('')

const syncRequestSeq = ref(0)
const syncSubmittingFor = ref<number | null>(null)

const rangeOptions = computed(() => [
  { value: '7', label: t('upstreams.billing.range7d') },
  { value: '14', label: t('upstreams.billing.range14d') },
  { value: '30', label: t('upstreams.billing.range30d') },
])

const currency = computed(() => overview.value?.currency ?? '')
const days = computed(() => overview.value?.days ?? [])
const issueDays = computed(() =>
  days.value.filter(
    (row) => row.status === 'abnormal' || row.status === 'unknown'
  )
)
const visibleDays = computed(() =>
  issuesOnly.value ? issueDays.value : days.value
)
watch(visibleDays, (rows) => {
  if (selectedDay.value && !rows.some((row) => row.day === selectedDay.value)) {
    resetDetail()
  }
})
const isSyncing = computed(
  () =>
    syncSubmittingFor.value === props.account.id ||
    Boolean(overview.value?.syncing)
)

const hasPartialDays = computed(() => days.value.some((row) => row.partial))
const hasUnfinalizedDays = computed(() => days.value.some((row) => !row.final))

const summary = computed(() => {
  const rows = days.value
  if (!rows.length) {
    return {
      actualTotal: null as string | null,
      expectedTotal: null as string | null,
      differenceTotal: null as string | null,
      requestsTotal: 0,
      hasMissingEstimate: false,
    }
  }
  let actual = '0'
  let expected: string | null = null
  let difference: string | null = null
  let requests = 0
  let missingEstimate = false

  for (const row of rows) {
    actual = addSignedDecimal(actual, row.actual_cost)
    requests += row.requests
    if (row.expected_cost !== null) {
      expected =
        expected === null
          ? row.expected_cost
          : addSignedDecimal(expected, row.expected_cost)
    } else {
      missingEstimate = true
    }
    if (row.difference !== null) {
      difference =
        difference === null
          ? row.difference
          : addSignedDecimal(difference, row.difference)
    }
  }

  return {
    actualTotal: actual,
    expectedTotal: expected,
    differenceTotal: difference,
    requestsTotal: requests,
    hasMissingEstimate: missingEstimate,
  }
})

const balanceDisplay = computed(() => {
  if (!overview.value) return '—'
  return formatBillingAmount(overview.value.balance, currency.value)
})

const balanceTitle = computed(() => {
  if (!overview.value) return ''
  return rawBillingAmountTitle(overview.value.balance, currency.value)
})

const balanceHint = computed(() => {
  if (!overview.value) return ''
  if (overview.value.balance === null) {
    return t('upstreams.billing.balanceUnavailable')
  }
  if (overview.value.balance_at > 0) {
    return t('upstreams.billing.balanceUpdatedAt', {
      time: relativeTime(overview.value.balance_at, locale.value),
    })
  }
  return ''
})

const lastSyncLabel = computed(() => {
  const ts = overview.value?.last_sync_at ?? 0
  if (!ts) return t('upstreams.billing.neverSynced')
  return t('upstreams.billing.lastSyncAt', {
    time: relativeTime(ts, locale.value),
  })
})

const lastSyncTitle = computed(() => {
  const ts = overview.value?.last_sync_at ?? 0
  return ts ? formatTime(ts) : ''
})

const syncErrorText = computed(() => {
  const raw = overview.value?.sync_error?.trim() ?? ''
  if (!raw) return ''
  const key = `upstreams.errors.${raw}`
  return te(key) ? t(key) : raw
})

const STATUS_TONES: Record<UpstreamBillingStatus, Tone> = {
  ok: 'success',
  explained: 'info',
  abnormal: 'danger',
  unknown: 'warning',
  accepted: 'neutral',
}

function statusTone(status: UpstreamBillingStatus): Tone {
  return STATUS_TONES[status]
}

function statusText(status: UpstreamBillingStatus): string {
  return t(`upstreams.billing.statuses.${status}`)
}

function reasonText(code: string): string {
  const reasonKey = `upstreams.billing.reasonCodes.${code}`
  if (te(reasonKey)) return t(reasonKey)
  const errorKey = `upstreams.errors.${code}`
  if (te(errorKey)) return t(errorKey)
  return code
}

function differenceClass(value: string | null): string {
  const sign = signedDecimalSign(value)
  if (sign > 0) return 'text-[var(--status-danger-text)]'
  if (sign < 0) return 'text-[var(--status-info-text)]'
  return 'text-[var(--text-secondary)]'
}

function formatAmount(value: string | null, signed = false): string {
  return formatBillingAmount(value, currency.value, { signed })
}

function formatDetailAmount(value: string | null, signed = false): string {
  const code = detail.value?.currency ?? currency.value
  return formatBillingAmount(value, code, { signed })
}

function rawAmountTitle(value: string | null, detailScope = false): string {
  const code = detailScope
    ? (detail.value?.currency ?? currency.value)
    : currency.value
  return rawBillingAmountTitle(value, code)
}

function resetDetail() {
  detailRequest.cancel()
  selectedDay.value = null
  detail.value = null
  detailLoading.value = false
  detailError.value = ''
}

function resetAll() {
  overviewRequest.cancel()
  syncRequestSeq.value += 1
  syncSubmittingFor.value = null
  issuesOnly.value = false
  overview.value = null
  overviewLoading.value = false
  overviewError.value = ''
  resetDetail()
}

async function loadOverview() {
  if (!canRead.value) {
    resetAll()
    return
  }
  const accountId = props.account.id
  const windowDays = Number(selectedDays.value)
  overviewLoading.value = true
  overviewError.value = ''
  const result = await overviewRequest.run((signal) =>
    upstreamsApi.billing(accountId, windowDays, signal)
  )
  if (result.stale || !canRead.value || props.account.id !== accountId) return
  overviewLoading.value = false
  if (result.ok) {
    overview.value = result.value
    return
  }
  overviewError.value = upstreamErrorText(result.error, t, te)
}

async function loadDetail(day: string) {
  if (!canRead.value) {
    resetAll()
    return
  }
  const accountId = props.account.id
  selectedDay.value = day
  detailLoading.value = true
  detailError.value = ''
  detail.value = null
  const result = await detailRequest.run((signal) =>
    upstreamsApi.billingDetail(accountId, day, signal)
  )
  if (
    result.stale ||
    !canRead.value ||
    props.account.id !== accountId ||
    selectedDay.value !== day
  ) {
    return
  }
  detailLoading.value = false
  if (result.ok) {
    detail.value = result.value
    return
  }
  detailError.value = upstreamErrorText(result.error, t, te)
}

function toggleDay(row: UpstreamBillingDay) {
  if (selectedDay.value === row.day) {
    resetDetail()
    return
  }
  void loadDetail(row.day)
}

async function triggerSync() {
  if (!canWrite.value || !canRead.value || isSyncing.value) return
  const accountId = props.account.id
  const seq = ++syncRequestSeq.value
  syncSubmittingFor.value = accountId
  try {
    const result = await upstreamsApi.syncBilling(accountId)
    if (seq !== syncRequestSeq.value || props.account.id !== accountId) return
    if (!canWrite.value || !canRead.value) return
    toast.success(
      result.created
        ? t('upstreams.billing.syncStarted')
        : t('upstreams.billing.syncAlreadyRunning')
    )
    if (overview.value && overview.value.account_id === accountId) {
      overview.value = { ...overview.value, syncing: true }
    }
    void loadOverview()
  } catch (error) {
    if (seq !== syncRequestSeq.value || props.account.id !== accountId) return
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    if (seq === syncRequestSeq.value) {
      syncSubmittingFor.value = null
    }
  }
}

watch(
  () => props.account.id,
  () => {
    resetAll()
    if (canRead.value) void loadOverview()
  },
  { immediate: true }
)

watch(selectedDays, () => {
  issuesOnly.value = false
  resetDetail()
  if (canRead.value) void loadOverview()
})

watch(canRead, (allowed) => {
  if (!allowed) {
    resetAll()
    return
  }
  void loadOverview()
})

watch(canWrite, (allowed) => {
  if (!allowed) {
    syncRequestSeq.value += 1
    syncSubmittingFor.value = null
  }
})
</script>

<template>
  <section class="@container space-y-4" data-upstream-billing>
    <ConsoleCard v-if="!canRead" :padded="false">
      <EmptyState
        :title="t('upstreams.billing.noReadPermission')"
        data-upstream-billing-no-read
      />
    </ConsoleCard>

    <template v-else>
      <!-- Toolbar: window range + anomaly filter + refresh + manual sync -->
      <div
        class="flex flex-wrap items-center justify-between gap-2.5"
        data-upstream-billing-toolbar
      >
        <div class="flex flex-wrap items-center gap-2">
          <SegmentedToggle
            v-model="selectedDays"
            :options="rangeOptions"
            :label="t('upstreams.billing.rangeLabel')"
            size="sm"
          />
          <button
            v-if="issueDays.length > 0 || issuesOnly"
            type="button"
            :aria-pressed="issuesOnly"
            class="inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors focus-ring lg:min-h-8"
            :class="
              issuesOnly
                ? 'border-[var(--status-warning)] bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]'
                : 'border-[var(--border-subtle)] bg-[var(--surface-solid)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)]'
            "
            data-upstream-billing-issues-only
            @click="issuesOnly = !issuesOnly"
          >
            <span
              class="h-1.5 w-1.5 rounded-full bg-[var(--status-warning)]"
              aria-hidden="true"
            />
            {{ t('upstreams.billing.issuesOnly', { count: issueDays.length }) }}
          </button>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <IconButton
            :label="t('upstreams.billing.refresh')"
            :disabled="overviewLoading"
            data-upstream-billing-refresh
            @click="loadOverview"
          >
            <RefreshCw
              :size="15"
              :class="{ 'animate-spin': overviewLoading }"
              aria-hidden="true"
            />
          </IconButton>
          <ConsoleButton
            size="sm"
            variant="secondary"
            :loading="isSyncing"
            :disabled="!canWrite || isSyncing"
            :title="
              !canWrite ? t('upstreams.billing.syncPermissionHint') : undefined
            "
            data-upstream-billing-sync
            @click="triggerSync"
          >
            <RefreshCw v-if="!isSyncing" :size="14" aria-hidden="true" />
            {{
              isSyncing
                ? t('upstreams.billing.syncing')
                : t('upstreams.billing.sync')
            }}
          </ConsoleButton>
        </div>
      </div>

      <!-- Status banners -->
      <div
        v-if="overview?.syncing"
        role="status"
        class="flex items-center gap-2.5 rounded-xl border border-[var(--border-subtle)] border-l-[3px] border-l-[var(--status-info)] bg-[var(--status-info-soft)] px-3.5 py-2.5 text-xs text-[var(--status-info-text)]"
        data-upstream-billing-syncing
      >
        <RefreshCw
          :size="15"
          class="shrink-0 animate-spin"
          aria-hidden="true"
        />
        <span class="min-w-0 flex-1">{{
          t('upstreams.billing.syncingBanner')
        }}</span>
      </div>

      <div
        v-if="syncErrorText"
        role="alert"
        class="flex items-start gap-2.5 rounded-xl border border-[var(--border-subtle)] border-l-[3px] border-l-[var(--status-danger)] bg-[var(--status-danger-soft)] px-3.5 py-2.5 text-xs text-[var(--status-danger-text)]"
        data-upstream-billing-sync-error
      >
        <AlertTriangle :size="15" class="mt-0.5 shrink-0" aria-hidden="true" />
        <div class="min-w-0 flex-1">
          <p class="font-semibold">
            {{ t('upstreams.billing.syncErrorTitle') }}
          </p>
          <p class="mt-0.5 break-words opacity-90">{{ syncErrorText }}</p>
        </div>
      </div>

      <!-- Load error state -->
      <div
        v-if="overviewError"
        role="alert"
        class="flex flex-wrap items-start gap-3 rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 text-sm text-[var(--status-danger-text)]"
        data-upstream-billing-error
      >
        <div class="min-w-0 flex-1">
          <p class="font-semibold">{{ t('upstreams.billing.loadFailed') }}</p>
          <p class="break-words text-xs">{{ overviewError }}</p>
        </div>
        <ConsoleButton
          size="sm"
          variant="secondary"
          data-upstream-billing-retry
          @click="loadOverview"
        >
          {{ t('upstreams.retry') }}
        </ConsoleButton>
      </div>

      <!-- Loading skeleton -->
      <div
        v-else-if="overviewLoading && !overview"
        role="status"
        :aria-label="t('common.loading')"
        class="space-y-3"
        data-upstream-billing-loading
      >
        <div class="grid grid-cols-2 gap-3 @2xl:grid-cols-4">
          <SkeletonBlock
            v-for="idx in 4"
            :key="idx"
            rounded="xl"
            class="h-20"
          />
        </div>
        <SkeletonBlock v-for="idx in 4" :key="idx" rounded="xl" class="h-14" />
      </div>

      <template v-else-if="overview">
        <!-- Summary metric strip -->
        <dl
          class="grid grid-cols-2 overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] @2xl:grid-cols-4 @2xl:divide-x @2xl:divide-[var(--border-subtle)]"
          data-upstream-billing-summary
        >
          <div
            class="min-w-0 border-b border-r border-[var(--border-subtle)] px-4 py-3 @2xl:border-b-0 @2xl:border-r-0"
          >
            <dt
              class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]"
            >
              {{ t('upstreams.billing.balance') }}
            </dt>
            <dd
              class="display-number mt-1 truncate text-base font-semibold tabular-nums text-[var(--accent-text)]"
              :title="balanceTitle || undefined"
              data-upstream-billing-balance
            >
              {{ balanceDisplay }}
            </dd>
            <dd
              v-if="balanceHint"
              class="mt-0.5 truncate text-[0.6875rem] text-[var(--text-tertiary)]"
            >
              {{ balanceHint }}
            </dd>
          </div>

          <div
            class="min-w-0 border-b border-[var(--border-subtle)] px-4 py-3 @2xl:border-b-0"
          >
            <dt
              class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]"
            >
              {{ t('upstreams.billing.actualTotal') }}
            </dt>
            <dd
              class="mt-1 truncate font-mono text-base font-semibold tabular-nums text-[var(--text-primary)]"
              :title="rawAmountTitle(summary.actualTotal) || undefined"
              data-upstream-billing-actual-total
            >
              {{ formatAmount(summary.actualTotal) }}
            </dd>
            <dd
              class="mt-0.5 truncate text-[0.6875rem] tabular-nums text-[var(--text-tertiary)]"
            >
              {{
                t('upstreams.billing.requestsTotal', {
                  count: formatNumber(summary.requestsTotal),
                })
              }}
            </dd>
          </div>

          <div
            class="min-w-0 border-r border-[var(--border-subtle)] px-4 py-3 @2xl:border-r-0"
          >
            <dt
              class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]"
            >
              {{ t('upstreams.billing.expectedTotal') }}
            </dt>
            <dd
              class="mt-1 truncate font-mono text-base font-semibold tabular-nums text-[var(--text-primary)]"
              :title="rawAmountTitle(summary.expectedTotal) || undefined"
              data-upstream-billing-expected-total
            >
              {{ formatAmount(summary.expectedTotal) }}
            </dd>
            <dd
              v-if="summary.hasMissingEstimate"
              class="mt-0.5 text-[0.6875rem] leading-snug text-[var(--status-warning-text)]"
              data-upstream-billing-estimate-hint
            >
              {{ t('upstreams.billing.estimatedPartialHint') }}
            </dd>
          </div>

          <div class="min-w-0 px-4 py-3">
            <dt
              class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]"
            >
              {{ t('upstreams.billing.differenceTotal') }}
            </dt>
            <dd
              class="mt-1 truncate font-mono text-base font-semibold tabular-nums"
              :class="differenceClass(summary.differenceTotal)"
              :title="rawAmountTitle(summary.differenceTotal) || undefined"
              data-upstream-billing-diff-total
            >
              {{ formatAmount(summary.differenceTotal, true) }}
            </dd>
            <dd
              class="mt-0.5 truncate text-[0.6875rem] tabular-nums text-[var(--text-tertiary)]"
              :title="lastSyncTitle || undefined"
            >
              {{ lastSyncLabel }}
            </dd>
          </div>
        </dl>

        <!-- Provisional data notice -->
        <div
          v-if="hasPartialDays || hasUnfinalizedDays"
          role="status"
          class="flex flex-wrap items-center gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3.5 py-2 text-xs text-[var(--text-secondary)]"
          data-upstream-billing-provisional
        >
          <Info
            :size="14"
            class="shrink-0 text-[var(--text-tertiary)]"
            aria-hidden="true"
          />
          <span v-if="hasPartialDays">{{
            t('upstreams.billing.partialBanner')
          }}</span>
          <span v-if="hasUnfinalizedDays">{{
            t('upstreams.billing.unfinalizedBanner')
          }}</span>
        </div>

        <!-- Empty state -->
        <ConsoleCard v-if="!days.length" :padded="false">
          <EmptyState
            :title="t('upstreams.billing.empty')"
            :hint="
              canWrite
                ? t('upstreams.billing.emptyHint')
                : t('upstreams.billing.emptyHintReadOnly')
            "
            data-upstream-billing-empty
          >
            <ConsoleButton
              v-if="canWrite"
              class="mt-4"
              size="sm"
              variant="secondary"
              :loading="isSyncing"
              :disabled="isSyncing"
              @click="triggerSync"
            >
              <RefreshCw v-if="!isSyncing" :size="14" aria-hidden="true" />
              {{ t('upstreams.billing.sync') }}
            </ConsoleButton>
          </EmptyState>
        </ConsoleCard>

        <!-- Daily ledger -->
        <div v-else class="space-y-3">
          <SectionHeading tag="h3">
            {{ t('upstreams.billing.dailyTitle') }}
          </SectionHeading>

          <ConsoleCard v-if="!visibleDays.length" :padded="false">
            <EmptyState :title="t('upstreams.billing.noIssues')">
              <ConsoleButton
                class="mt-4"
                size="sm"
                variant="secondary"
                data-upstream-billing-clear-filter
                @click="issuesOnly = false"
              >
                {{ t('upstreams.clearFilters') }}
              </ConsoleButton>
            </EmptyState>
          </ConsoleCard>

          <div
            v-else
            class="overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] shadow-[var(--elevation-1)]"
          >
            <div
              aria-hidden="true"
              class="hidden items-center gap-x-3 border-b border-[var(--border-subtle)] bg-[var(--surface-table-header)] px-3.5 py-2.5 text-xs font-semibold text-[var(--text-tertiary)] @3xl:grid"
              :class="DAY_COLUMNS"
              data-upstream-billing-header
            >
              <span>{{ t('upstreams.billing.day') }}</span>
              <span class="text-right">{{
                t('upstreams.billing.actualCost')
              }}</span>
              <span class="text-right">{{
                t('upstreams.billing.expectedCost')
              }}</span>
              <span class="text-right">{{
                t('upstreams.billing.difference')
              }}</span>
              <span class="pr-2 text-right">{{
                t('upstreams.billing.requests')
              }}</span>
              <span>{{ t('upstreams.billing.status') }}</span>
              <span class="text-right" />
            </div>

            <ul class="upstream-billing-list" data-upstream-billing-days>
              <li
                v-for="row in visibleDays"
                :key="row.day"
                class="px-3.5 py-3 transition-colors hover:bg-[var(--state-hover-layer)]"
                :class="
                  selectedDay === row.day ? 'bg-[var(--accent-soft)]' : ''
                "
                :data-upstream-billing-day="row.day"
                :data-selected="selectedDay === row.day || undefined"
              >
                <div
                  class="space-y-2.5 @3xl:grid @3xl:items-center @3xl:gap-x-3 @3xl:space-y-0"
                  :class="DAY_COLUMNS"
                >
                  <!-- Date & flags -->
                  <div
                    class="flex flex-wrap items-center justify-between gap-2 @3xl:block"
                  >
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span
                        class="font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]"
                      >
                        {{ row.day }}
                      </span>
                      <StatusChip v-if="!row.final" tone="warning">
                        {{ t('upstreams.billing.flags.unfinalized') }}
                      </StatusChip>
                      <StatusChip v-if="row.partial" tone="info">
                        {{ t('upstreams.billing.flags.partial') }}
                      </StatusChip>
                      <StatusChip v-if="!row.billed" tone="neutral">
                        {{ t('upstreams.billing.flags.unbilled') }}
                      </StatusChip>
                    </div>
                    <StatusChip
                      :tone="statusTone(row.status)"
                      class="@3xl:hidden"
                    >
                      {{ statusText(row.status) }}
                    </StatusChip>
                  </div>

                  <!-- Mobile metric grid / Desktop aligned columns -->
                  <div
                    class="grid grid-cols-3 gap-2 rounded-xl bg-[var(--surface-container-low)] px-2.5 py-2 @3xl:contents @3xl:bg-transparent @3xl:p-0"
                  >
                    <div class="min-w-0 @3xl:text-right">
                      <span
                        class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                      >
                        {{ t('upstreams.billing.actualCost') }}
                      </span>
                      <span
                        class="block truncate font-mono text-xs font-medium tabular-nums text-[var(--text-primary)] @3xl:text-sm"
                        :title="rawAmountTitle(row.actual_cost) || undefined"
                        data-billing-actual
                      >
                        {{ formatAmount(row.actual_cost) }}
                      </span>
                    </div>

                    <div class="min-w-0 @3xl:text-right">
                      <span
                        class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                      >
                        {{ t('upstreams.billing.expectedCost') }}
                      </span>
                      <span
                        class="block truncate font-mono text-xs tabular-nums text-[var(--text-secondary)] @3xl:text-sm"
                        :title="
                          row.expected_cost === null
                            ? t('upstreams.billing.unknownEstimate')
                            : rawAmountTitle(row.expected_cost)
                        "
                        data-billing-expected
                      >
                        {{ formatAmount(row.expected_cost) }}
                      </span>
                    </div>

                    <div class="min-w-0 @3xl:text-right">
                      <span
                        class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                      >
                        {{ t('upstreams.billing.difference') }}
                      </span>
                      <span
                        class="block truncate font-mono text-xs font-semibold tabular-nums @3xl:text-sm"
                        :class="differenceClass(row.difference)"
                        :title="
                          row.difference === null
                            ? t('upstreams.billing.unknownEstimate')
                            : rawAmountTitle(row.difference)
                        "
                        data-billing-diff
                      >
                        {{ formatAmount(row.difference, true) }}
                      </span>
                    </div>
                  </div>

                  <!-- Requests + action -->
                  <div
                    class="flex items-center justify-between gap-2 @3xl:contents"
                  >
                    <span
                      class="font-mono text-xs tabular-nums text-[var(--text-secondary)] @3xl:pr-2 @3xl:text-right"
                    >
                      <span class="@3xl:hidden">
                        {{ t('upstreams.billing.requests') }}:
                      </span>
                      {{ formatNumber(row.requests) }}
                    </span>

                    <span class="hidden @3xl:inline-flex">
                      <StatusChip :tone="statusTone(row.status)">
                        {{ statusText(row.status) }}
                      </StatusChip>
                    </span>

                    <div class="flex justify-end">
                      <ConsoleButton
                        size="sm"
                        :variant="
                          selectedDay === row.day ? 'secondary' : 'ghost'
                        "
                        :aria-expanded="selectedDay === row.day"
                        :data-upstream-billing-inspect="row.day"
                        @click="toggleDay(row)"
                      >
                        {{
                          selectedDay === row.day
                            ? t('upstreams.billing.closeDetail')
                            : t('upstreams.billing.viewDetail')
                        }}
                        <ChevronUp
                          v-if="selectedDay === row.day"
                          :size="14"
                          aria-hidden="true"
                        />
                        <ChevronDown v-else :size="14" aria-hidden="true" />
                      </ConsoleButton>
                    </div>
                  </div>
                </div>

                <!-- Reasons summary on day row -->
                <div
                  v-if="row.reasons.length || row.status === 'unknown'"
                  class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-[var(--text-tertiary)]"
                  data-upstream-billing-day-reasons
                >
                  <span
                    v-for="reason in row.reasons"
                    :key="reason"
                    class="rounded-md bg-[var(--surface-container-low)] px-2 py-0.5 text-[0.6875rem] text-[var(--text-secondary)]"
                  >
                    {{ reasonText(reason) }}
                  </span>
                  <span
                    v-if="!row.reasons.length && row.status === 'unknown'"
                    class="text-[0.6875rem] text-[var(--status-warning-text)]"
                  >
                    {{ t('upstreams.billing.unknownEstimate') }}
                  </span>
                </div>
              </li>
            </ul>
          </div>
        </div>

        <!-- Selected day detail drawer/card -->
        <ConsoleCard
          v-if="selectedDay"
          :padded="false"
          data-upstream-billing-detail
        >
          <div
            class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--border-subtle)] px-4 py-3.5"
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <h4 class="text-sm font-semibold text-[var(--text-primary)]">
                  {{ t('upstreams.billing.detailTitle', { day: selectedDay }) }}
                </h4>
                <template v-if="detail">
                  <StatusChip :tone="detail.final ? 'success' : 'warning'">
                    {{
                      detail.final
                        ? t('upstreams.billing.flags.final')
                        : t('upstreams.billing.flags.unfinalized')
                    }}
                  </StatusChip>
                  <StatusChip v-if="detail.partial" tone="info">
                    {{ t('upstreams.billing.flags.partial') }}
                  </StatusChip>
                </template>
              </div>
              <p class="mt-1 text-xs text-[var(--text-tertiary)]">
                {{ t('upstreams.billing.detailSubtitle') }}
              </p>
            </div>
            <IconButton
              :label="t('upstreams.billing.closeDetail')"
              data-upstream-billing-detail-close
              @click="resetDetail"
            >
              <X :size="16" aria-hidden="true" />
            </IconButton>
          </div>

          <div
            v-if="detailLoading"
            role="status"
            :aria-label="t('upstreams.billing.detailLoading')"
            class="space-y-2.5 p-4"
            data-upstream-billing-detail-loading
          >
            <SkeletonBlock
              v-for="idx in 3"
              :key="idx"
              rounded="xl"
              class="h-12"
            />
          </div>

          <div
            v-else-if="detailError"
            role="alert"
            class="flex flex-wrap items-start gap-3 p-4 text-sm text-[var(--status-danger-text)]"
            data-upstream-billing-detail-error
          >
            <div class="min-w-0 flex-1">
              <p class="font-semibold">
                {{ t('upstreams.billing.detailLoadFailed') }}
              </p>
              <p class="break-words text-xs">{{ detailError }}</p>
            </div>
            <ConsoleButton
              size="sm"
              variant="secondary"
              data-upstream-billing-detail-retry
              @click="loadDetail(selectedDay)"
            >
              {{ t('upstreams.retry') }}
            </ConsoleButton>
          </div>

          <template v-else-if="detail">
            <div
              v-if="detail.partial || !detail.final"
              class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-4 py-2 text-xs text-[var(--text-secondary)]"
              data-upstream-billing-detail-hints
            >
              <span v-if="detail.partial">
                {{ t('upstreams.billing.detailPartialHint') }}
              </span>
              <span v-if="!detail.final">
                {{ t('upstreams.billing.detailUnfinalizedHint') }}
              </span>
            </div>

            <EmptyState
              v-if="!detail.models.length"
              :title="t('upstreams.billing.detailEmpty')"
              data-upstream-billing-detail-empty
            />

            <div v-else>
              <div
                aria-hidden="true"
                class="hidden items-center gap-x-3 border-b border-[var(--border-subtle)] bg-[var(--surface-table-header)] px-4 py-2 text-xs font-semibold text-[var(--text-tertiary)] @3xl:grid"
                :class="MODEL_COLUMNS"
              >
                <span>{{ t('upstreams.billing.channel') }}</span>
                <span>{{ t('upstreams.billing.model') }}</span>
                <span
                  class="text-right"
                  :title="t('upstreams.billing.requestsCompare')"
                >
                  {{ t('upstreams.billing.requestsCompareShort') }}
                </span>
                <span class="text-right">
                  {{ t('upstreams.billing.actualCost') }}
                </span>
                <span class="text-right">
                  {{ t('upstreams.billing.expectedCost') }}
                </span>
                <span class="text-right">
                  {{ t('upstreams.billing.difference') }}
                </span>
                <span>{{ t('upstreams.billing.status') }}</span>
              </div>

              <ul class="upstream-billing-list" data-upstream-billing-models>
                <li
                  v-for="(row, idx) in detail.models"
                  :key="`${row.channel_id}:${row.upstream_model}:${row.site_model}:${idx}`"
                  class="px-4 py-3"
                  data-upstream-billing-model-row
                >
                  <div
                    class="space-y-2 @3xl:grid @3xl:items-center @3xl:gap-x-3 @3xl:space-y-0"
                    :class="MODEL_COLUMNS"
                  >
                    <!-- Channel -->
                    <div
                      class="flex items-start justify-between gap-2 @3xl:block"
                    >
                      <div class="min-w-0">
                        <p
                          class="truncate text-sm font-medium text-[var(--text-primary)]"
                          :title="row.channel_name || undefined"
                        >
                          {{
                            row.channel_name ||
                            (row.channel_id > 0
                              ? t('upstreams.billing.channelId', {
                                  id: row.channel_id,
                                })
                              : t('upstreams.billing.channelUnmapped'))
                          }}
                        </p>
                        <p
                          v-if="row.channel_id > 0 && row.channel_name"
                          class="font-mono text-xs text-[var(--text-tertiary)]"
                        >
                          {{
                            t('upstreams.billing.channelId', {
                              id: row.channel_id,
                            })
                          }}
                        </p>
                      </div>
                      <StatusChip
                        :tone="statusTone(row.status)"
                        class="shrink-0 @3xl:hidden"
                      >
                        {{ statusText(row.status) }}
                      </StatusChip>
                    </div>

                    <!-- Models -->
                    <div class="min-w-0 space-y-0.5 text-xs">
                      <p
                        class="truncate font-mono text-[var(--text-primary)]"
                        :title="row.upstream_model || undefined"
                      >
                        {{
                          t('upstreams.billing.upstreamModel', {
                            name: row.upstream_model || '—',
                          })
                        }}
                      </p>
                      <p
                        v-if="
                          row.site_model &&
                          row.site_model !== row.upstream_model
                        "
                        class="truncate font-mono text-[var(--text-tertiary)]"
                        :title="row.site_model"
                      >
                        {{
                          t('upstreams.billing.siteModel', {
                            name: row.site_model,
                          })
                        }}
                      </p>
                    </div>

                    <!-- Requests comparison -->
                    <div
                      class="flex items-center gap-2 font-mono text-xs tabular-nums text-[var(--text-secondary)] @3xl:block @3xl:text-right"
                    >
                      <span class="@3xl:hidden">
                        {{
                          t('upstreams.billing.upstreamRequests', {
                            count: formatNumber(row.upstream_requests),
                          })
                        }}
                        /
                        {{
                          t('upstreams.billing.siteRequests', {
                            count: formatNumber(row.site_requests),
                          })
                        }}
                      </span>
                      <span class="hidden @3xl:inline">
                        {{ formatNumber(row.upstream_requests) }} /
                        {{ formatNumber(row.site_requests) }}
                      </span>
                    </div>

                    <!-- Amounts -->
                    <div
                      class="grid grid-cols-3 gap-2 rounded-xl bg-[var(--surface-container-low)] px-2.5 py-2 @3xl:contents @3xl:bg-transparent @3xl:p-0"
                    >
                      <div class="min-w-0 @3xl:text-right">
                        <span
                          class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                        >
                          {{ t('upstreams.billing.actualCost') }}
                        </span>
                        <span
                          class="block truncate font-mono text-xs font-medium tabular-nums text-[var(--text-primary)]"
                          :title="
                            rawAmountTitle(row.actual_cost, true) || undefined
                          "
                        >
                          {{ formatDetailAmount(row.actual_cost) }}
                        </span>
                      </div>

                      <div class="min-w-0 @3xl:text-right">
                        <span
                          class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                        >
                          {{ t('upstreams.billing.expectedCost') }}
                        </span>
                        <span
                          class="block truncate font-mono text-xs tabular-nums text-[var(--text-secondary)]"
                          :title="
                            row.expected_cost === null
                              ? t('upstreams.billing.unknownEstimate')
                              : rawAmountTitle(row.expected_cost, true)
                          "
                        >
                          {{ formatDetailAmount(row.expected_cost) }}
                        </span>
                      </div>

                      <div class="min-w-0 @3xl:text-right">
                        <span
                          class="block text-[0.6875rem] text-[var(--text-tertiary)] @3xl:hidden"
                        >
                          {{ t('upstreams.billing.difference') }}
                        </span>
                        <span
                          class="block truncate font-mono text-xs font-semibold tabular-nums"
                          :class="differenceClass(row.difference)"
                          :title="
                            row.difference === null
                              ? t('upstreams.billing.unknownEstimate')
                              : rawAmountTitle(row.difference, true)
                          "
                        >
                          {{ formatDetailAmount(row.difference, true) }}
                        </span>
                      </div>
                    </div>

                    <span class="hidden @3xl:inline-flex">
                      <StatusChip :tone="statusTone(row.status)">
                        {{ statusText(row.status) }}
                      </StatusChip>
                    </span>
                  </div>

                  <div
                    v-if="row.reasons.length"
                    class="mt-2 flex flex-wrap items-center gap-1.5 text-xs"
                    data-upstream-billing-model-reasons
                  >
                    <span
                      v-for="reason in row.reasons"
                      :key="reason"
                      class="rounded-md bg-[var(--surface-container-low)] px-2 py-0.5 text-[0.6875rem] text-[var(--text-secondary)]"
                    >
                      {{ reasonText(reason) }}
                    </span>
                  </div>
                </li>
              </ul>
            </div>
          </template>
        </ConsoleCard>
      </template>
    </template>
  </section>
</template>

<style scoped>
.upstream-billing-list > li + li {
  border-top: 1px var(--row-divider-style, solid)
    var(--row-divider-color, var(--border-subtle));
}
</style>
