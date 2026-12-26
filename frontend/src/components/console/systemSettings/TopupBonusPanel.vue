<script setup lang="ts">
import { useAuthStore } from '@/stores/auth'
import TopupBonusReconciliationPanel from './TopupBonusReconciliationPanel.vue'
import { computed, nextTick, watch, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { Calculator, ChevronDown, RefreshCw, Users } from 'lucide-vue-next'
import { isTopupBonusConflict, topupBonusApi } from '@/api/topupBonus'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  type ProfitMarginWarning,
} from '@/api/profitControl'
import { ApiError } from '@/api/types'
import { profitControlText } from '@/i18n/profitControl'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ErrorBanner from '@/components/common/ErrorBanner.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TopupBonusTierTable from '@/components/admin/TopupBonusTierTable.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { registerSettingsDraft } from './settingsDraftGuard'
import { rateToPercent } from '@/features/topup-bonus/amount'
import {
  buildConfig,
  draftFromConfig,
  draftKey,
  type DraftErrors,
  type TopupBonusDraft,
} from '@/features/topup-bonus/draft'
import { topupBonusMessages } from '@/i18n/topupBonus'
import {
  TOPUP_BONUS_HEALTH_KEYS,
  TOPUP_BONUS_WINDOWS,
  type TopupBonusConfig,
  type TopupBonusEstimate,
  type TopupBonusSettings,
  type TopupBonusStatus,
  type TopupBonusWindow,
} from '@/types/topupBonus'
import { formatQuota } from '@/utils/format'
import '@/components/admin/admin.css'

const { t, locale } = useI18n({
  useScope: 'local',
  messages: topupBonusMessages,
})
const tp = (key: string, params?: Record<string, string | number>) =>
  profitControlText(locale.value, key, params)
const auth = useAuthStore()
const id = useId()
const RATE_FIELDS = ['fixed', 'cap'] as const
const selectedWindow = ref<TopupBonusWindow>('day')

// The saved version this draft edits; the draft is the page's only editable
// copy and survives every failed save.
const baseline = ref<TopupBonusSettings | null>(null)
const draft = ref<TopupBonusDraft | null>(null)
const savedKey = ref('')
const loading = ref(false),
  saving = ref(false),
  reloadOpen = ref(false)
const loadError = ref(''),
  saveError = ref(''),
  message = ref('')
// Set by a 409. version is the server's current version once it is read.
const conflict = ref<{ version: number | null; error: string } | null>(null)
const marginConfirm = ref<{
  warnings: ProfitMarginWarning[]
  version: number
  config: TopupBonusConfig
} | null>(null)
const configRequest = useLatestRequest()

const result = computed(() => (draft.value ? buildConfig(draft.value) : null))
const errors = computed<DraftErrors>(() =>
  result.value && !result.value.ok ? result.value.errors : {}
)
const dirty = computed(
  () => draft.value !== null && draftKey(draft.value) !== savedKey.value
)
const invalid = computed(() => result.value?.ok === false)
const canSave = computed(
  () =>
    baseline.value !== null &&
    !loading.value &&
    !saving.value &&
    !conflict.value &&
    dirty.value &&
    result.value?.ok === true
)

// Server errors carry English text; known codes get a translated reason.
function failure(cause: unknown) {
  const reasons: Record<string, string> = {
    topup_bonus_invalid_config: 'invalidConfig',
    topup_bonus_schema_unsupported: 'schemaUnsupported',
    topup_bonus_unavailable: 'unavailable',
  }
  const detail = cause instanceof Error ? cause.message : String(cause)
  const key = cause instanceof ApiError && cause.code && reasons[cause.code]
  return key ? `${t(key)} ${detail}` : detail
}
function issue(path: string) {
  const found = errors.value[path]
  return found ? t(found.key, found.params ?? {}) : ''
}

function apply(settings: TopupBonusSettings) {
  baseline.value = settings
  draft.value = draftFromConfig(settings.config)
  savedKey.value = draftKey(draft.value)
  conflict.value = null
}

const status = ref<TopupBonusStatus | null>(null)
const statusLoading = ref(false)
const statusError = ref('')
const statusRequest = useLatestRequest()
const statusWindowIncomplete = computed(
  () => status.value?.window_status === 'incomplete'
)
const lastFailure = computed(() => {
  const code = status.value?.last_failure
  if (code === 'aggregation_error') return t('status.aggregationFailure')
  if (code === 'storage_error') return t('status.storageFailure')
  return code || t('status.noFailure')
})
const statusHealthFailures = computed(() => {
  const current = status.value
  if (!current) return []
  return TOPUP_BONUS_HEALTH_KEYS.map((key) => ({
    key,
    stat: current.health[key],
  })).filter((entry) => entry.stat.count > 0)
})

async function loadStatus() {
  statusLoading.value = true
  statusError.value = ''
  const run = await statusRequest.run((signal) => topupBonusApi.status(signal))
  if (run.stale) return
  statusLoading.value = false
  status.value = run.ok ? run.value : null
  if (!run.ok)
    statusError.value = `${t('status.loadFailed')} ${failure(run.error)}`
}

async function load() {
  loading.value = true
  loadError.value = ''
  const run = await configRequest.run((signal) => topupBonusApi.load(signal))
  if (run.stale) return
  loading.value = false
  if (run.ok) apply(run.value)
  else loadError.value = failure(run.error)
}
// A 409 keeps the draft and reads the server version, which only a reload
// may adopt.
async function recordConflict() {
  conflict.value = { version: null, error: '' }
  const run = await configRequest.run((signal) => topupBonusApi.load(signal))
  if (run.stale || !conflict.value) return
  conflict.value = run.ok
    ? { version: run.value.version, error: '' }
    : { version: null, error: failure(run.error) }
}
let accessVersion = 0
async function save(
  force = false,
  presetVersion?: number,
  presetConfig?: TopupBonusConfig
) {
  if (!baseline.value || !auth.isRoot || saving.value) return
  const currentAccess = accessVersion
  if (!force && (!canSave.value || !result.value?.ok)) return
  const targetVersion = presetVersion ?? baseline.value.version
  const targetConfig =
    presetConfig ?? (result.value?.ok ? result.value.config : null)
  if (!targetConfig) return
  saving.value = true
  saveError.value = ''
  message.value = ''
  try {
    const saved = force
      ? await topupBonusApi.save(targetVersion, targetConfig, true)
      : await topupBonusApi.save(targetVersion, targetConfig)
    if (currentAccess !== accessVersion) return
    apply(saved)
    message.value = t('saved', { version: saved.version })
    void loadStatus()
  } catch (cause) {
    if (currentAccess !== accessVersion) return
    const warnings = extractMarginFloorWarnings(cause)
    if (warnings) {
      marginConfirm.value = {
        warnings,
        version: targetVersion,
        config: targetConfig,
      }
      return
    }
    if (isTopupBonusConflict(cause)) void recordConflict()
    else saveError.value = `${t('saveFailed')} ${failure(cause)}`
  } finally {
    if (currentAccess === accessVersion) saving.value = false
  }
}
function confirmMarginForceSave() {
  const pending = marginConfirm.value
  marginConfirm.value = null
  if (pending) void save(true, pending.version, pending.config)
}
function reload() {
  if (saving.value) return
  if (dirty.value) reloadOpen.value = true
  else refresh()
}
function confirmReload() {
  reloadOpen.value = false
  refresh()
}
function refresh() {
  message.value = ''
  saveError.value = ''
  void load()
  void loadStatus()
}

// An estimate belongs to the draft text it ran on; any edit makes it stale.
const estimate = ref<TopupBonusEstimate | null>(null)
const estimateKey = ref('')
const estimating = ref(false),
  estimateError = ref('')
const estimateRequest = useLatestRequest()
const estimateStale = computed(
  () =>
    estimate.value !== null &&
    draft.value !== null &&
    draftKey(draft.value) !== estimateKey.value
)
async function runEstimate() {
  if (!draft.value || !result.value?.ok) return
  const key = draftKey(draft.value)
  const config = result.value.config
  estimating.value = true
  estimateError.value = ''
  const run = await estimateRequest.run((signal) =>
    topupBonusApi.estimate(config, signal)
  )
  if (run.stale) return
  estimating.value = false
  if (run.ok) {
    estimate.value = run.value
    estimateKey.value = key
  } else {
    estimateError.value = `${t('estimate.failed')} ${failure(run.error)}`
    estimate.value = null
  }
}

// Times are shown in the business time zone, which defines the cutoff.
function zonedTime(epoch: number, timeZone: string) {
  const text = new Intl.DateTimeFormat('sv-SE', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).format(new Date(epoch * 1000))
  return `${text} (${timeZone})`
}
function percent(rate: string) {
  return `${rateToPercent(rate)}%`
}
const versionText = computed(() => {
  const settings = baseline.value
  if (!settings) return ''
  if (!settings.created_at) return t('editor.builtIn')
  return `${t('editor.version', { version: settings.version })} · ${t(
    'editor.savedAt',
    { time: zonedTime(settings.created_at, settings.config.timezone) }
  )}`
})

function windowErrors(window: TopupBonusWindow) {
  return Object.keys(errors.value).filter(
    (key) => key === window || key.startsWith(`${window}.`)
  ).length
}
async function onWindowKeydown(event: KeyboardEvent, index: number) {
  const count = TOPUP_BONUS_WINDOWS.length
  let next: number
  if (event.key === 'ArrowRight') next = (index + 1) % count
  else if (event.key === 'ArrowLeft') next = (index + count - 1) % count
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = count - 1
  else return
  event.preventDefault()
  selectedWindow.value = TOPUP_BONUS_WINDOWS[next]!
  await nextTick()
  document.getElementById(`${id}-tab-${selectedWindow.value}`)?.focus()
}

registerSettingsDraft({
  dirty: () => dirty.value,
  busy: () => saving.value,
})
watch(
  () => auth.isRoot,
  (allowed) => {
    if (allowed) {
      void load()
      void loadStatus()
      return
    }
    configRequest.cancel()
    statusRequest.cancel()
    estimateRequest.cancel()
    accessVersion++
    marginConfirm.value = null
    reloadOpen.value = false
    conflict.value = null
    estimating.value = false
    status.value = null
    estimate.value = null
    draft.value = null
    baseline.value = null
    saving.value = false
  },
  { immediate: true, flush: 'sync' }
)
</script>
<template>
  <section
    v-if="auth.isRoot"
    class="bonus-settings"
    :aria-label="t('title')"
    data-bonus-editor
  >
    <header class="bonus-heading">
      <div>
        <h2 class="display-title">{{ t('title') }}</h2>
        <p>{{ t('description') }}</p>
      </div>
      <span class="bonus-scope">{{ t('editor.usagePricing') }}</span>
    </header>

    <ErrorBanner v-if="loadError" :message="loadError" @retry="refresh" />
    <div
      v-if="conflict"
      role="alert"
      class="bonus-alert is-warning"
      data-bonus-conflict
    >
      <p>
        {{
          conflict.version !== null
            ? t('conflict', { version: conflict.version })
            : conflict.error
              ? t('conflictReadFailed', { reason: conflict.error })
              : t('conflictPending')
        }}
      </p>
      <ConsoleButton
        variant="secondary"
        size="sm"
        :disabled="loading || saving"
        @click="reload"
        >{{ t('reloadServer') }}</ConsoleButton
      >
    </div>
    <p v-if="saveError" role="alert" class="bonus-alert is-danger">
      {{ saveError }}
    </p>
    <p v-if="message && !dirty" role="status" class="bonus-alert is-success">
      {{ message }}
    </p>
    <section
      class="bonus-status bonus-block"
      data-bonus-status
      aria-live="polite"
    >
      <div class="bonus-status-title-row">
        <div>
          <h3>{{ t('status.title') }}</h3>
          <p v-if="status" class="admin-muted">
            {{
              t('status.subtitle', {
                date: status.business_date,
                cutoff: zonedTime(status.cutoff_utc, status.timezone),
              })
            }}
          </p>
        </div>
        <StatusChip
          v-if="status"
          :tone="statusWindowIncomplete ? 'warning' : 'success'"
          data-bonus-window-status
        >
          {{
            t(
              statusWindowIncomplete
                ? 'status.windowIncomplete'
                : 'status.windowOk'
            )
          }}
        </StatusChip>
        <ConsoleButton
          variant="secondary"
          size="sm"
          :disabled="statusLoading"
          @click="loadStatus"
        >
          {{ t('status.refresh') }}
        </ConsoleButton>
      </div>
      <SkeletonBlock
        v-if="statusLoading && !status"
        rounded="lg"
        class="h-16"
        :aria-label="t('status.loading')"
      />
      <p
        v-else-if="statusError"
        role="alert"
        class="bonus-alert is-danger"
        data-bonus-status-error
      >
        {{ statusError }}
      </p>
      <template v-else-if="status">
        <p
          v-if="statusWindowIncomplete"
          class="bonus-alert is-warning"
          data-bonus-status-incomplete
        >
          {{ t('status.incompleteNotice') }}
          <span
            v-if="status.window_reason"
            class="block"
            data-bonus-status-reason
            >{{
              t('status.reasonLabel', {
                reason: t(`status.reasons.${status.window_reason}`),
              })
            }}</span
          >
        </p>
        <p
          v-if="!status.metrics_available"
          data-metrics-unavailable
          class="bonus-alert is-warning"
        >
          {{ t('status.metricsUnavailable') }}
        </p>
        <dl class="bonus-facts bonus-status-facts">
          <div>
            <dt>{{ t('status.pending') }}</dt>
            <dd data-bonus-status-pending>
              {{
                status.metrics_available
                  ? status.pending_events
                    ? t('status.pendingCount', { count: status.pending_events })
                    : t('status.noPending')
                  : '—'
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('status.affected') }}</dt>
            <dd data-bonus-affected>
              {{ status.metrics_available ? status.affected_events : '—' }}
            </dd>
          </div>
          <div>
            <dt>{{ t('status.metricsAt') }}</dt>
            <dd>
              {{
                status.last_metrics_at
                  ? zonedTime(status.last_metrics_at, status.timezone)
                  : '—'
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('status.lastAggregated') }}</dt>
            <dd data-bonus-status-aggregated>
              {{
                status.metrics_available
                  ? status.last_aggregated_at
                    ? zonedTime(status.last_aggregated_at, status.timezone)
                    : t('status.neverAggregated')
                  : '—'
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('status.siteMonth') }}</dt>
            <dd data-bonus-status-site>
              {{
                !status.metrics_available
                  ? '—'
                  : statusWindowIncomplete
                    ? t('status.sitePaused')
                    : t('status.siteMonthValue', {
                        quota: formatQuota(status.site_month_quota),
                        rate: rateToPercent(status.site_tier_rate),
                      })
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('status.lastFailure') }}</dt>
            <dd class="bonus-status-failure-detail" data-bonus-status-failure>
              <span>{{ lastFailure }}</span>
              <span v-if="status.last_failure_at" class="admin-muted">{{
                t('status.failureAt', {
                  time: zonedTime(status.last_failure_at, status.timezone),
                })
              }}</span>
            </dd>
          </div>
          <div
            v-if="statusHealthFailures.length"
            class="is-wide"
            data-bonus-status-health
          >
            <dt>{{ t('status.healthCounters') }}</dt>
            <dd>
              <span v-for="entry in statusHealthFailures" :key="entry.key">
                {{
                  t('status.healthItem', {
                    name: t('status.healthNames.' + entry.key),
                    count: entry.stat.count,
                  })
                }}
              </span>
            </dd>
          </div>
        </dl>
      </template>
    </section>

    <TopupBonusReconciliationPanel @resolved="loadStatus" />
    <div
      v-if="!draft && loading"
      class="bonus-loading"
      :aria-label="t('loading')"
      role="status"
    >
      <SkeletonBlock v-for="i in 4" :key="i" rounded="lg" class="h-20" />
    </div>
    <fieldset v-if="draft" class="bonus-form" :disabled="loading || saving">
      <section
        class="bonus-block bonus-basics"
        :aria-labelledby="`${id}-composition`"
      >
        <div class="bonus-block-heading">
          <div>
            <h3 :id="`${id}-composition`">{{ t('editor.composition') }}</h3>
            <p class="admin-muted">{{ t('editor.formula') }}</p>
          </div>
        </div>
        <div class="bonus-rate-fields">
          <div
            v-for="key in RATE_FIELDS"
            :key="key"
            class="admin-field bonus-rate-field"
          >
            <label :for="`${id}-${key}`">{{ t(`editor.${key}`) }}</label>
            <span class="admin-affix">
              <input
                :id="`${id}-${key}`"
                v-model="draft[key]"
                class="has-end"
                inputmode="decimal"
                :aria-invalid="Boolean(issue(key))"
                :aria-describedby="`${id}-${key}-hint`"
              />
              <span class="admin-affix-mark is-end" aria-hidden="true">%</span>
            </span>
            <span :id="`${id}-${key}-hint`" class="grid gap-1">
              <span v-if="issue(key)" class="admin-error">{{
                issue(key)
              }}</span>
              <span class="admin-muted">{{ t(`editor.${key}Hint`) }}</span>
            </span>
          </div>
        </div>
      </section>

      <section class="bonus-block">
        <TopupBonusTierTable
          table-key="amount"
          :table="draft.tables.amount"
          :errors="errors"
          @change="draft.tables.amount = $event"
        />
      </section>

      <section class="bonus-block">
        <TopupBonusTierTable
          table-key="site"
          :table="draft.tables.site"
          :errors="errors"
          @change="draft.tables.site = $event"
        />
      </section>

      <section
        class="bonus-block bonus-personal"
        :aria-labelledby="`${id}-personal`"
      >
        <div class="bonus-block-heading">
          <div>
            <h3 :id="`${id}-personal`">{{ t('editor.personal') }}</h3>
            <p class="admin-muted">{{ t('editor.personalHint') }}</p>
          </div>
          <span class="bonus-scope">{{ t('editor.highestOnly') }}</span>
        </div>
        <div
          class="bonus-window-tabs"
          role="tablist"
          :aria-label="t('editor.personal')"
        >
          <button
            v-for="(window, index) in TOPUP_BONUS_WINDOWS"
            :id="`${id}-tab-${window}`"
            :key="window"
            type="button"
            role="tab"
            class="bonus-window-tab focus-ring"
            :aria-selected="selectedWindow === window"
            :aria-controls="`${id}-window-${window}`"
            :tabindex="selectedWindow === window ? 0 : -1"
            :data-invalid="windowErrors(window) > 0 || undefined"
            @click="selectedWindow = window"
            @keydown="onWindowKeydown($event, index)"
          >
            <span>{{ t(`editor.windows.${window}`) }}</span>
            <span class="bonus-window-state">{{
              windowErrors(window)
                ? t('editor.errorCount', { count: windowErrors(window) })
                : t(`table.modes.${draft.tables[window].mode}`)
            }}</span>
          </button>
        </div>
        <div
          v-for="window in TOPUP_BONUS_WINDOWS"
          v-show="selectedWindow === window"
          :id="`${id}-window-${window}`"
          :key="window"
          role="tabpanel"
          :aria-labelledby="`${id}-tab-${window}`"
        >
          <TopupBonusTierTable
            :table-key="window"
            :table="draft.tables[window]"
            :errors="errors"
            @change="draft.tables[window] = $event"
          />
        </div>
      </section>

      <details class="bonus-block bonus-disclosure" data-bonus-exclusions>
        <summary class="focus-ring">
          <Users :size="17" aria-hidden="true" />
          <span class="bonus-disclosure-label"
            ><span>{{ t('editor.excluded') }}</span
            ><small>{{ t('editor.excludedSummary') }}</small></span
          >
          <StatusChip v-if="issue('excluded')" tone="warning">{{
            t('editor.needsReview')
          }}</StatusChip>
          <ChevronDown class="bonus-chevron" :size="16" aria-hidden="true" />
        </summary>
        <div class="admin-field bonus-disclosure-content">
          <label :for="`${id}-excluded`">{{ t('editor.userIds') }}</label>
          <textarea
            :id="`${id}-excluded`"
            v-model="draft.excluded"
            rows="2"
            :aria-invalid="Boolean(issue('excluded'))"
            :aria-describedby="`${id}-excluded-hint`"
          />
          <span :id="`${id}-excluded-hint`" class="grid gap-1">
            <span v-if="issue('excluded')" class="admin-error">{{
              issue('excluded')
            }}</span>
            <span class="admin-muted">{{ t('editor.excludedHint') }}</span>
          </span>
        </div>
      </details>
    </fieldset>

    <details class="bonus-block bonus-disclosure" data-bonus-estimate>
      <summary class="focus-ring">
        <Calculator :size="17" aria-hidden="true" />
        <span class="bonus-disclosure-label"
          ><span>{{ t('estimate.title') }}</span
          ><small>{{ t('estimate.summary') }}</small></span
        >
        <ChevronDown class="bonus-chevron" :size="16" aria-hidden="true" />
      </summary>
      <div class="bonus-disclosure-content">
        <p class="admin-muted">{{ t('estimate.note') }}</p>
        <div class="bonus-estimate-actions">
          <ConsoleButton
            variant="secondary"
            size="sm"
            :loading="estimating"
            :disabled="!draft || invalid || loading || saving"
            @click="runEstimate"
            >{{ t('estimate.run') }}</ConsoleButton
          >
          <StatusChip v-if="estimateStale" tone="warning" data-estimate-stale>{{
            t('estimate.stale')
          }}</StatusChip>
        </div>
        <p v-if="estimateError" class="admin-error" role="alert">
          {{ estimateError }}
        </p>
        <p v-if="!estimate" class="admin-muted">{{ t('estimate.empty') }}</p>
        <div
          v-else-if="draft && !estimate.history_complete"
          data-bonus-history-unavailable
          class="bonus-alert is-warning"
        >
          <p>
            {{
              t('estimate.historyReason', {
                reason: estimate.history_reason
                  ? t(`status.reasons.${estimate.history_reason}`)
                  : t('status.metricsUnavailable'),
              })
            }}
          </p>
          <p>
            {{
              t('estimate.range', {
                from: zonedTime(estimate.history_start_utc, draft.timezone),
                to: zonedTime(estimate.history_end_utc, draft.timezone),
              })
            }}
          </p>
        </div>
        <dl
          v-else-if="draft"
          class="bonus-facts"
          :class="{ 'is-stale': estimateStale }"
          data-estimate-result
        >
          <div class="is-wide">
            <dt>{{ t('estimate.period') }}</dt>
            <dd>
              {{
                t('estimate.periodValue', {
                  from: estimate.from_date,
                  to: estimate.to_date,
                  days: estimate.days,
                })
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('estimate.records') }}</dt>
            <dd>
              {{
                t('estimate.recordsValue', {
                  records: estimate.records,
                  unrated: estimate.unrated_records,
                })
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('estimate.principal') }}</dt>
            <dd>{{ formatQuota(estimate.principal_quota) }}</dd>
          </div>
          <div>
            <dt>{{ t('estimate.bonus') }}</dt>
            <dd>{{ formatQuota(estimate.bonus_quota) }}</dd>
          </div>
          <div>
            <dt>{{ t('estimate.bonusShare') }}</dt>
            <dd>{{ percent(estimate.bonus_share) }}</dd>
          </div>
          <div>
            <dt>{{ t('estimate.cappedShare') }}</dt>
            <dd>{{ percent(estimate.capped_principal_share) }}</dd>
          </div>
          <div class="is-wide">
            <dt>{{ t('estimate.sources') }}</dt>
            <dd>
              <ul class="bonus-sources" data-estimate-sources>
                <li
                  v-for="source in estimate.sources"
                  :key="source.source"
                  :data-estimate-source="source.source"
                >
                  {{
                    t('estimate.sourceValue', {
                      source: t(`estimate.sourceNames.${source.source}`),
                      records: source.records,
                      principal: formatQuota(source.principal_quota),
                      bonus: formatQuota(source.bonus_quota),
                    })
                  }}
                </li>
              </ul>
            </dd>
          </div>
          <div class="is-wide">
            <dt>{{ t('estimate.history') }}</dt>
            <dd>
              <StatusChip
                :tone="estimate.history_covers_start ? 'success' : 'warning'"
                >{{
                  t(
                    estimate.history_covers_start
                      ? 'estimate.historyComplete'
                      : 'estimate.historyIncomplete'
                  )
                }}</StatusChip
              >
              <span
                v-if="estimate.earliest_hour_utc !== null"
                class="admin-muted"
                >{{
                  t('estimate.earliest', {
                    time: zonedTime(estimate.earliest_hour_utc, draft.timezone),
                  })
                }}</span
              >
            </dd>
          </div>
        </dl>
      </div>
    </details>

    <footer class="bonus-save-bar">
      <div class="bonus-save-state" aria-live="polite">
        <span v-if="dirty" class="bonus-dirty">{{ t('dirty') }}</span>
        <span v-else class="admin-muted">{{ versionText }}</span>
        <span v-if="invalid" class="admin-error" role="alert">{{
          t('invalidDraft')
        }}</span>
        <span v-else-if="dirty" class="admin-muted">{{ t('saveHint') }}</span>
      </div>
      <div class="bonus-save-actions">
        <ConsoleButton
          variant="secondary"
          size="sm"
          :disabled="saving || loading"
          @click="reload"
        >
          <RefreshCw :size="14" aria-hidden="true" />{{ t('reload') }}
        </ConsoleButton>
        <ConsoleButton
          size="sm"
          :loading="saving"
          :disabled="!canSave"
          @click="save(false)"
          >{{ t('save') }}</ConsoleButton
        >
      </div>
    </footer>

    <ConfirmDialog
      :open="reloadOpen"
      :title="t('reload')"
      :message="t('reloadConfirm')"
      :confirm-text="t('reload')"
      @confirm="confirmReload"
      @cancel="reloadOpen = false"
    />
    <ConfirmDialog
      :open="marginConfirm !== null"
      :title="tp('marginConfirm.title')"
      :message="
        tp('marginConfirm.body', {
          summary: formatMarginWarningSummary(marginConfirm?.warnings ?? []),
        })
      "
      :confirm-text="tp('marginConfirm.confirm')"
      :cancel-text="tp('marginConfirm.cancel')"
      @confirm="confirmMarginForceSave"
      @cancel="marginConfirm = null"
    />
  </section>
</template>

<style scoped>
.bonus-settings {
  min-width: 0;
  display: grid;
  gap: 1rem;
  container-type: inline-size;
  color: var(--text-primary);
}
.bonus-heading,
.bonus-block-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
}
.bonus-heading {
  padding: 0.25rem 0;
}
.bonus-heading h2 {
  font-size: 1.25rem;
  font-weight: 700;
}
.bonus-heading p {
  margin-top: 0.375rem;
  color: var(--text-secondary);
  font-size: 0.8125rem;
  line-height: 1.6;
}
.bonus-block-heading h3 {
  margin-bottom: 0.25rem;
  font-size: 0.9375rem;
  font-weight: 650;
}
.bonus-scope {
  flex-shrink: 0;
  border: 1px solid var(--border-subtle);
  border-radius: 999px;
  padding: 0.25rem 0.625rem;
  color: var(--text-secondary);
  font-size: 0.6875rem;
  line-height: 1.5;
}
.bonus-form {
  display: grid;
  gap: 1rem;
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.bonus-block {
  min-width: 0;
  padding: 1.25rem;
  border: 1px solid var(--border-subtle);
  border-radius: 1rem;
  background: var(--surface-solid);
  box-shadow: var(--elevation-1);
}
.bonus-basics {
  background:
    linear-gradient(125deg, var(--accent-soft), transparent 70%),
    var(--surface-solid);
}
.bonus-rate-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1.5rem;
  margin-top: 1rem;
}
.bonus-rate-field.admin-field input {
  --input-font-size: 1.25rem;
  min-height: 3rem;
  font-size: var(--input-font-size);
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}
.bonus-rate-field label {
  color: var(--text-primary);
}
.bonus-personal {
  display: grid;
  gap: 1rem;
}
.bonus-window-tabs {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.375rem;
  border-radius: 0.875rem;
  padding: 0.375rem;
  background: var(--surface-muted);
}
.bonus-window-tab {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 0.25rem 0.625rem;
  min-width: 0;
  min-height: 3rem;
  padding: 0.5rem;
  border: 1px solid transparent;
  border-radius: 0.625rem;
  color: var(--text-secondary);
  font-size: 0.8125rem;
  font-weight: 650;
}
.bonus-window-tab[aria-selected='true'] {
  background: var(--surface-solid);
  border-color: var(--border-default);
  color: var(--accent-text);
  box-shadow: var(--elevation-1);
}
.bonus-window-state {
  font-size: 0.6875rem;
  font-weight: 400;
}
.bonus-window-tab[data-invalid] .bonus-window-state {
  color: var(--status-danger-text);
  font-weight: 650;
}
.bonus-disclosure {
  padding: 0;
}
.bonus-disclosure summary {
  min-height: 4rem;
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 1rem 1.25rem;
  border-radius: 1rem;
  cursor: pointer;
  list-style: none;
}
.bonus-disclosure summary::-webkit-details-marker {
  display: none;
}
.bonus-disclosure summary > svg {
  flex-shrink: 0;
  color: var(--text-secondary);
}
.bonus-disclosure-label {
  display: grid;
  gap: 0.25rem;
  min-width: 0;
  font-size: 0.875rem;
  font-weight: 600;
}
.bonus-disclosure-label small {
  color: var(--text-secondary);
  font-size: 0.75rem;
  font-weight: 400;
}
.bonus-chevron {
  margin-left: auto;
  transition: transform 0.15s;
}
.bonus-disclosure[open] .bonus-chevron {
  transform: rotate(180deg);
}
.bonus-disclosure-content {
  padding: 0 1.25rem 1.25rem;
}
.bonus-estimate-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
  margin: 1rem 0;
}
.bonus-alert {
  padding: 0.875rem 1rem;
  border: 1px solid currentColor;
  border-radius: 0.75rem;
  font-size: 0.8125rem;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.bonus-alert button {
  margin-top: 0.75rem;
}
.is-warning {
  background: var(--status-warning-soft);
  color: var(--status-warning-text);
}
.is-danger {
  background: var(--status-danger-soft);
  color: var(--status-danger-text);
}
.is-success {
  background: var(--status-success-soft);
  color: var(--status-success-text);
}
.bonus-loading {
  display: grid;
  gap: 1rem;
}
.bonus-save-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.875rem 1rem;
  border: 1px solid var(--border-default);
  border-radius: 1rem;
  background: var(--surface-solid);
  box-shadow: var(--card-shadow);
}
.bonus-save-state {
  display: grid;
  gap: 0.25rem;
  min-width: 0;
  font-size: 0.8125rem;
  overflow-wrap: anywhere;
}
.bonus-dirty {
  color: var(--status-warning-text);
  font-weight: 600;
}
.bonus-save-actions {
  display: flex;
  flex-shrink: 0;
  gap: 0.625rem;
}
.bonus-status {
  display: grid;
  gap: 0.75rem;
}
.bonus-status-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}
.bonus-status-title-row h3 {
  margin-bottom: 0;
}
.bonus-status-title-row > div {
  flex: 1 1 16rem;
  overflow-wrap: anywhere;
}
.bonus-facts.bonus-status-facts {
  margin-top: 0;
}
.bonus-facts .bonus-status-failure-detail {
  flex-direction: column;
  gap: 0.25rem;
}
.bonus-facts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1rem;
  margin-top: 1rem;
  font-size: 0.8125rem;
}
.bonus-facts > .is-wide {
  grid-column: 1 / -1;
}
.bonus-facts dt {
  color: var(--text-secondary);
}
.bonus-facts dd {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  margin-top: 0.25rem;
  overflow-wrap: anywhere;
  font-variant-numeric: tabular-nums;
  color: var(--text-primary);
}
.bonus-facts.is-stale {
  opacity: 0.65;
}
.bonus-sources {
  display: grid;
  gap: 0.25rem;
  margin: 0;
  padding: 0;
  list-style: none;
}
@container (max-width: 30rem) {
  .bonus-heading {
    flex-wrap: wrap;
  }
  .bonus-block {
    padding: 1rem;
  }
  .bonus-rate-fields {
    gap: 0.875rem;
  }
  .bonus-block-heading {
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .bonus-window-tab {
    flex-direction: column;
  }
  .bonus-disclosure {
    padding: 0;
  }
  .bonus-disclosure summary {
    padding: 1rem;
  }
  .bonus-disclosure-content {
    padding: 0 1rem 1rem;
  }
  .bonus-save-bar {
    flex-wrap: wrap;
    gap: 0.75rem;
  }
  .bonus-save-actions {
    width: 100%;
  }
  .bonus-save-actions > button {
    flex: 1;
  }
  .bonus-save-state:empty {
    display: none;
  }
  .bonus-facts.bonus-status-facts {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (prefers-reduced-motion: reduce) {
  .bonus-chevron {
    transition: none;
  }
}
</style>
