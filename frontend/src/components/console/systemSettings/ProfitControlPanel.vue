<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { getActivePinia } from 'pinia'
import { useI18n } from 'vue-i18n'
import {
  ChevronDown,
  ChevronRight,
  RefreshCw,
  SlidersHorizontal,
} from 'lucide-vue-next'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  isProfitControlConflict,
  PROFIT_ALL_FAIL_POLICIES,
  PROFIT_BONUS_MODES,
  PROFIT_ENFORCE_MODES,
  PROFIT_MARGIN_COMPOSES,
  PROFIT_PERCENT_PATTERN,
  PROFIT_PRICE_PATTERN,
  PROFIT_SUB2API_PEAK_POLICIES,
  PROFIT_UNKNOWN_COST_POLICIES,
  profitControlApi,
  type ProfitChannelVerdict,
  type ProfitControlConfig,
  type ProfitControlSettings,
  type ProfitMarginWarning,
  type ProfitMatrixView,
} from '@/api/profitControl'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import ErrorBanner from '@/components/common/ErrorBanner.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TextInput from '@/components/common/TextInput.vue'
import ChannelProfitConfigPanel from '@/components/console/channels/ChannelProfitConfigPanel.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { profitControlMessages } from '@/i18n/profitControl'
import { useAuthStore } from '@/stores/auth'
import { addDecimal, compareDecimal } from '@/utils/decimal'
import { registerSettingsDraft } from './settingsDraftGuard'
import '@/components/admin/admin.css'

const { t, te } = useI18n({
  useScope: 'local',
  messages: profitControlMessages,
})

const auth = getActivePinia() ? useAuthStore() : null
const authActivated = ref(false)
if (auth) {
  watch(
    () => [auth.checked, auth.user !== null] as const,
    ([checked, hasUser]) => {
      if (checked || hasUser) authActivated.value = true
    },
    { immediate: true }
  )
}
const canAccess = computed(() => !auth || !authActivated.value || auth.isRoot)

const configRequest = useLatestRequest()
const matrixRequest = useLatestRequest()
const conflictRequest = useLatestRequest()
let saveEpoch = 0
let disposed = false

const baseline = ref<ProfitControlSettings | null>(null)
const draft = reactive<ProfitControlConfig>({
  schema_version: 1,
  enabled: false,
  payment_fee_percent: '0',
  bonus_mode: 'auto_cap',
  manual_bonus_percent: '0',
  affiliate_cost_percent: '0',
  default_recharge_price_cny: '1',
  target_margin_percent: '30',
  buffer_percent: '5',
  margin_compose: 'additive',
  enforce_mode: 'display',
  all_fail_policy: 'allow_cheapest',
  unknown_cost_policy: 'pass_warn',
  sub2api_peak_policy: 'effective',
})
const savedJson = ref('')

const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const savedMessage = ref('')
const conflictVersion = ref<number | null>(null)
const hasConflict = ref(false)
const reloadConfirmOpen = ref(false)
const marginConfirm = ref<{
  warnings: ProfitMarginWarning[]
  config: ProfitControlConfig
  epoch: number
} | null>(null)

const matrix = ref<ProfitMatrixView | null>(null)
const matrixLoading = ref(false)
const matrixError = ref('')
const includeDisabled = ref(false)
const matrixSearch = ref('')
const matrixFilter = ref<'all' | 'fail' | 'unknown' | 'exempt'>('all')
const expandedIds = ref<Set<number>>(new Set())
const editingChannel = ref<ProfitChannelVerdict | null>(null)

function snapshotDraft(cfg: ProfitControlConfig): string {
  return JSON.stringify({
    schema_version: 1,
    enabled: cfg.enabled,
    payment_fee_percent: cfg.payment_fee_percent.trim(),
    bonus_mode: cfg.bonus_mode,
    manual_bonus_percent: cfg.manual_bonus_percent.trim(),
    affiliate_cost_percent: cfg.affiliate_cost_percent.trim(),
    default_recharge_price_cny: cfg.default_recharge_price_cny.trim(),
    target_margin_percent: cfg.target_margin_percent.trim(),
    buffer_percent: cfg.buffer_percent.trim(),
    margin_compose: cfg.margin_compose,
    enforce_mode: cfg.enforce_mode,
    all_fail_policy: cfg.all_fail_policy,
    unknown_cost_policy: cfg.unknown_cost_policy,
    sub2api_peak_policy: cfg.sub2api_peak_policy,
  })
}

function applyConfig(settings: ProfitControlSettings) {
  baseline.value = settings
  Object.assign(draft, settings.config)
  savedJson.value = snapshotDraft(draft)
  hasConflict.value = false
  conflictVersion.value = null
}

const dirty = computed(
  () => baseline.value !== null && snapshotDraft(draft) !== savedJson.value
)
registerSettingsDraft({ dirty: () => dirty.value, busy: () => saving.value })

const fieldErrors = computed(() => {
  const errs: Record<string, string> = {}
  const checkPct = (key: string, val: string) => {
    const trimmed = val.trim()
    if (
      !PROFIT_PERCENT_PATTERN.test(trimmed) ||
      compareDecimal(trimmed, '100') > 0
    ) {
      errs[key] = t('validation.percent')
    }
  }
  checkPct('payment_fee_percent', draft.payment_fee_percent)
  checkPct('manual_bonus_percent', draft.manual_bonus_percent)
  checkPct('affiliate_cost_percent', draft.affiliate_cost_percent)
  checkPct('target_margin_percent', draft.target_margin_percent)
  checkPct('buffer_percent', draft.buffer_percent)
  const price = draft.default_recharge_price_cny.trim()
  if (!PROFIT_PRICE_PATTERN.test(price) || compareDecimal(price, '1000') > 0) {
    errs.default_recharge_price_cny = t('validation.price')
  }
  return errs
})

const marginOverflow = computed(
  () =>
    draft.margin_compose === 'additive' &&
    !fieldErrors.value.target_margin_percent &&
    !fieldErrors.value.buffer_percent &&
    compareDecimal(
      addDecimal(
        draft.target_margin_percent.trim(),
        draft.buffer_percent.trim()
      ),
      '100'
    ) >= 0
)

const canSave = computed(
  () =>
    canAccess.value &&
    baseline.value !== null &&
    !loading.value &&
    !saving.value &&
    !hasConflict.value &&
    dirty.value &&
    Object.keys(fieldErrors.value).length === 0
)

async function loadConfig() {
  if (!canAccess.value) return
  conflictRequest.cancel()
  loading.value = true
  loadError.value = ''
  const run = await configRequest.run((signal) =>
    profitControlApi.loadConfig(signal)
  )
  if (disposed || run.stale || !canAccess.value) return
  loading.value = false
  if (run.ok) applyConfig(run.value)
  else
    loadError.value =
      run.error instanceof Error ? run.error.message : String(run.error)
}

async function loadMatrix() {
  if (!canAccess.value) return
  matrixLoading.value = true
  matrixError.value = ''
  const run = await matrixRequest.run((signal) =>
    profitControlApi.getMatrix(includeDisabled.value, signal)
  )
  if (disposed || run.stale || !canAccess.value) return
  matrixLoading.value = false
  if (run.ok) matrix.value = run.value
  else
    matrixError.value =
      run.error instanceof Error ? run.error.message : String(run.error)
}

async function save(
  force = false,
  preset?: ProfitControlConfig,
  presetEpoch?: number
) {
  if (!canAccess.value || !baseline.value) return
  if (!force && !canSave.value) return
  if (presetEpoch !== undefined && presetEpoch !== saveEpoch) return
  const epoch = presetEpoch ?? ++saveEpoch
  const payload: ProfitControlConfig = preset ?? {
    ...draft,
    payment_fee_percent: draft.payment_fee_percent.trim(),
    manual_bonus_percent: draft.manual_bonus_percent.trim(),
    affiliate_cost_percent: draft.affiliate_cost_percent.trim(),
    default_recharge_price_cny: draft.default_recharge_price_cny.trim(),
    target_margin_percent: draft.target_margin_percent.trim(),
    buffer_percent: draft.buffer_percent.trim(),
  }
  saving.value = true
  saveError.value = ''
  savedMessage.value = ''
  try {
    const saved = await profitControlApi.saveConfig(
      baseline.value.version,
      payload,
      force
    )
    if (disposed || epoch !== saveEpoch || !canAccess.value) return
    applyConfig(saved)
    savedMessage.value = t('saved', { version: saved.version })
    void loadMatrix()
  } catch (cause) {
    if (disposed || epoch !== saveEpoch || !canAccess.value) return
    const warnings = extractMarginFloorWarnings(cause)
    if (warnings) {
      marginConfirm.value = { warnings, config: payload, epoch }
      return
    }
    if (isProfitControlConflict(cause)) {
      hasConflict.value = true
      conflictVersion.value = null
      void conflictRequest
        .run((signal) => profitControlApi.loadConfig(signal))
        .then((latest) => {
          if (
            disposed ||
            latest.stale ||
            !latest.ok ||
            epoch !== saveEpoch ||
            !canAccess.value ||
            !hasConflict.value
          )
            return
          conflictVersion.value = latest.value.version
        })
      return
    }
    saveError.value = `${t('saveFailed')}${cause instanceof Error ? cause.message : String(cause)}`
  } finally {
    if (!disposed && epoch === saveEpoch) saving.value = false
  }
}

function confirmForceSave() {
  const pending = marginConfirm.value
  marginConfirm.value = null
  if (pending && pending.epoch === saveEpoch && canAccess.value)
    void save(true, pending.config, pending.epoch)
}

function requestReload() {
  if (dirty.value) reloadConfirmOpen.value = true
  else void reloadAll()
}

async function reloadAll() {
  saveEpoch++
  conflictRequest.cancel()
  saving.value = false
  marginConfirm.value = null
  reloadConfirmOpen.value = false
  savedMessage.value = ''
  saveError.value = ''
  await Promise.all([loadConfig(), loadMatrix()])
}

function toggleExpand(channelId: number) {
  const next = new Set(expandedIds.value)
  if (next.has(channelId)) next.delete(channelId)
  else next.add(channelId)
  expandedIds.value = next
}

const filteredChannels = computed(() => {
  const rows = matrix.value?.channels ?? []
  const q = matrixSearch.value.trim().toLowerCase()
  return rows.filter((row) => {
    if (matrixFilter.value === 'fail' && (row.exempt || row.status !== 'fail'))
      return false
    if (
      matrixFilter.value === 'unknown' &&
      (row.exempt || row.status !== 'unknown')
    )
      return false
    if (matrixFilter.value === 'exempt' && !row.exempt) return false
    if (!q) return true
    if (row.channel_name.toLowerCase().includes(q)) return true
    if (String(row.channel_id).includes(q)) return true
    if (row.failing_models.some((m) => m.toLowerCase().includes(q))) return true
    return row.model_verdicts.some((m) => m.model.toLowerCase().includes(q))
  })
})

const runtimeStatus = computed(() => {
  if (!baseline.value) return null
  if (!baseline.value.exchange_rate_valid) {
    return baseline.value.config.enabled
      ? {
          tone: 'danger' as const,
          label: t('runtimeStatus.rateInvalidEnabled'),
        }
      : {
          tone: 'warning' as const,
          label: t('runtimeStatus.rateInvalidDisabled'),
        }
  }
  if (!baseline.value.config.enabled) {
    return {
      tone: 'neutral' as const,
      label: t('runtimeStatus.disabled'),
    }
  }
  return {
    tone: 'success' as const,
    label: t('runtimeStatus.active'),
  }
})

function statusLabel(row: ProfitChannelVerdict) {
  if (row.exempt) return t('matrix.statusExempt')
  if (row.status === 'ok') return t('matrix.statusOk')
  if (row.status === 'fail') return t('matrix.statusFail')
  return t('matrix.statusUnknown')
}

function statusTone(row: ProfitChannelVerdict) {
  if (row.exempt) return 'neutral' as const
  if (row.status === 'ok') return 'success' as const
  if (row.status === 'fail') return 'danger' as const
  return 'warning' as const
}

function statusSubtext(row: ProfitChannelVerdict) {
  if (row.exempt) {
    return row.status === 'fail'
      ? t('matrix.statusExemptBelowFloorHint')
      : t('matrix.statusExemptHint')
  }
  if (matrix.value && !matrix.value.exchange_rate_valid) {
    return t('matrix.statusBypassedRateInvalid')
  }
  if (matrix.value && !matrix.value.enabled) {
    return t('matrix.statusDisabledPreview')
  }
  if (matrix.value) {
    if (row.status === 'ok') return t('matrix.verdictStatus.activePass')
    if (row.status === 'fail') {
      if (row.enforce_mode === 'exclude')
        return t('matrix.verdictStatus.activeExclude')
      if (row.enforce_mode === 'warn')
        return t('matrix.verdictStatus.activeWarn')
      return t('matrix.verdictStatus.activeDisplay')
    }
    if (matrix.value.unknown_cost_policy === 'treat_as_fail') {
      if (row.enforce_mode === 'exclude')
        return t('matrix.verdictStatus.unknownTreatExclude')
      if (row.enforce_mode === 'warn')
        return t('matrix.verdictStatus.unknownTreatWarn')
      return t('matrix.verdictStatus.unknownTreatDisplay')
    }
    return t('matrix.verdictStatus.unknownPassWarn')
  }
  return ''
}

function statusSubtextClass(row: ProfitChannelVerdict) {
  if (row.exempt) return 'text-[var(--text-tertiary)]'
  if (matrix.value && !matrix.value.exchange_rate_valid)
    return 'text-[var(--status-danger-text)]'
  if (!matrix.value || !matrix.value.enabled)
    return 'text-[var(--text-tertiary)]'
  if (row.status === 'fail' && row.enforce_mode === 'exclude')
    return 'text-[var(--status-danger-text)]'
  if (
    row.status === 'unknown' &&
    matrix.value.unknown_cost_policy === 'treat_as_fail' &&
    row.enforce_mode === 'exclude'
  )
    return 'text-[var(--status-danger-text)]'
  if (row.status === 'fail' || row.status === 'unknown')
    return 'text-[var(--status-warning-text)]'
  return 'text-[var(--text-tertiary)]'
}

function marginToneClass(row: ProfitChannelVerdict) {
  if (row.exempt) return 'text-[var(--text-secondary)]'
  if (row.status === 'fail') return 'text-[var(--status-danger-text)]'
  if (row.status === 'unknown') return 'text-[var(--status-warning-text)]'
  return 'text-[var(--status-success-text)]'
}

function unknownReasonText(reason?: string) {
  if (!reason) return '-'
  const key = `matrix.unknownReasons.${reason}`
  return te(key) ? t(key) : reason
}

function upstreamSourceText(src: string) {
  if (src === 'auto') return t('matrix.sourceAuto')
  if (src === 'manual') return t('matrix.sourceManual')
  if (src === 'fallback') return t('matrix.sourceFallback')
  return ''
}

function rechargeSourceText(src: string) {
  if (src === 'channel') return t('matrix.rechargeChannel')
  if (src === 'account') return t('matrix.rechargeAccount')
  if (src === 'global') return t('matrix.rechargeGlobal')
  return ''
}

function onChannelSaved() {
  void loadMatrix()
}

watch(canAccess, (allowed) => {
  if (!allowed) {
    saveEpoch++
    configRequest.cancel()
    matrixRequest.cancel()
    conflictRequest.cancel()
    loading.value = false
    saving.value = false
    matrixLoading.value = false
    editingChannel.value = null
    marginConfirm.value = null
    reloadConfirmOpen.value = false
    baseline.value = null
    matrix.value = null
  } else {
    void loadConfig()
    void loadMatrix()
  }
})

onMounted(() => {
  if (canAccess.value) {
    void loadConfig()
    void loadMatrix()
  }
})

onBeforeUnmount(() => {
  disposed = true
  saveEpoch++
  configRequest.cancel()
  matrixRequest.cancel()
  conflictRequest.cancel()
})
</script>

<template>
  <div v-if="canAccess" data-profit-control-panel class="space-y-6">
    <!-- Global config card -->
    <section
      class="rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-5 shadow-xs"
    >
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-base font-semibold text-[var(--text-primary)]">
              {{ t('title') }}
            </h2>
            <StatusChip v-if="baseline" tone="neutral">{{
              t('versionLabel', { version: baseline.version })
            }}</StatusChip>
            <StatusChip
              v-if="runtimeStatus"
              data-profit-runtime-status
              :tone="runtimeStatus.tone"
            >
              {{ runtimeStatus.label }}
            </StatusChip>
          </div>
          <p class="mt-1 text-sm text-[var(--text-secondary)]">
            {{ t('description') }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <ConsoleButton
            size="sm"
            variant="secondary"
            :disabled="loading || saving || !canAccess"
            @click="requestReload"
          >
            <RefreshCw :size="14" aria-hidden="true" />
            {{ t('reload') }}
          </ConsoleButton>
          <ConsoleButton
            size="sm"
            variant="primary"
            :loading="saving"
            :disabled="!canSave"
            data-profit-control-save
            @click="save(false)"
          >
            {{ t('save') }}
          </ConsoleButton>
        </div>
      </div>

      <div v-if="loading && !baseline" class="mt-4 space-y-3">
        <SkeletonBlock v-for="i in 3" :key="i" rounded="lg" class="h-12" />
      </div>

      <ErrorBanner
        v-else-if="loadError"
        class="mt-4"
        :message="loadError"
        @retry="loadConfig"
      />

      <template v-else-if="baseline">
        <div
          v-if="!baseline.exchange_rate_valid"
          data-profit-exchange-rate-alert
          role="alert"
          class="mt-4 rounded-xl border border-[var(--status-danger-text)]/35 bg-[var(--status-danger-soft)] px-4 py-3.5 text-sm text-[var(--status-danger-text)]"
        >
          <p class="font-semibold">
            {{
              baseline.config.enabled
                ? t('rateInvalidBanner.titleEnabled')
                : t('rateInvalidBanner.titleDisabled')
            }}
          </p>
          <p class="mt-1 text-xs leading-relaxed">
            {{
              baseline.config.enabled
                ? t('rateInvalidBanner.bodyEnabled')
                : t('rateInvalidBanner.bodyDisabled')
            }}
          </p>
        </div>

        <!-- Automatic native exchange rate & bonus summary -->
        <div
          data-profit-native-basis
          class="mt-4 rounded-xl border bg-[var(--wallet-tile-surface)] p-4"
          :class="
            baseline.exchange_rate_valid
              ? 'border-[var(--outline-variant)]'
              : 'border-[var(--status-danger-text)]/35'
          "
        >
          <p
            class="text-xs font-semibold uppercase tracking-wide text-[var(--text-tertiary)]"
          >
            {{ t('nativeRateCard.title') }}
          </p>
          <div class="mt-2.5 grid gap-3 sm:grid-cols-3">
            <div>
              <p class="text-xs text-[var(--text-secondary)]">
                {{ t('nativeRateCard.exchangeRate') }}
              </p>
              <p
                v-if="baseline.exchange_rate_valid"
                class="mt-0.5 font-mono text-base font-semibold tabular-nums text-[var(--text-primary)]"
              >
                ¥{{ baseline.site_charge_price_cny }} / $1
              </p>
              <p
                v-else
                class="mt-0.5 text-sm font-semibold text-[var(--status-danger-text)]"
              >
                {{ t('nativeRateCard.rateInvalid') }}
              </p>
              <p class="mt-0.5 text-[11px] text-[var(--text-tertiary)]">
                {{
                  !baseline.exchange_rate_valid
                    ? t('nativeRateCard.rateInvalidHint')
                    : baseline.site_charge_price_source === 'epay_price'
                      ? t('nativeRateCard.sourceEpay')
                      : baseline.site_charge_price_source ===
                          'usd_exchange_rate'
                        ? t('nativeRateCard.sourceUsd')
                        : t('nativeRateCard.sourceUnknown')
                }}
              </p>
            </div>
            <div>
              <p class="text-xs text-[var(--text-secondary)]">
                {{ t('nativeRateCard.effectiveBonus') }}
              </p>
              <p
                class="mt-0.5 font-mono text-base font-semibold tabular-nums text-[var(--text-primary)]"
              >
                {{ baseline.effective_bonus_percent }}%
              </p>
              <p class="mt-0.5 text-[11px] text-[var(--text-tertiary)]">
                {{
                  baseline.bonus_source === 'manual'
                    ? t('nativeRateCard.bonusManual')
                    : t('nativeRateCard.bonusAutoCap')
                }}
              </p>
            </div>
            <div>
              <p class="text-xs text-[var(--text-secondary)]">
                {{ t('nativeRateCard.netRevenueFactor') }}
              </p>
              <p
                v-if="baseline.exchange_rate_valid"
                class="mt-0.5 font-mono text-base font-semibold tabular-nums text-[var(--accent-text)]"
              >
                ¥{{ baseline.net_revenue_factor }}
              </p>
              <p
                v-else
                class="mt-0.5 font-mono text-base font-semibold tabular-nums text-[var(--status-danger-text)]"
              >
                -
              </p>
              <p class="mt-0.5 text-[11px] text-[var(--text-tertiary)]">
                {{
                  baseline.exchange_rate_valid
                    ? t('nativeRateCard.formulaHint')
                    : t('nativeRateCard.netRevenueUnavailable')
                }}
              </p>
            </div>
          </div>
        </div>

        <div
          v-if="hasConflict"
          role="alert"
          data-profit-control-conflict
          class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[var(--status-warning-soft)] px-4 py-3 text-sm text-[var(--status-warning-text)]"
        >
          <div class="min-w-0">
            <p class="font-semibold">{{ t('conflictTitle') }}</p>
            <p class="mt-0.5 text-xs">
              {{
                conflictVersion !== null
                  ? t('conflictBody', { version: conflictVersion })
                  : t('conflictUnknown')
              }}
            </p>
          </div>
          <ConsoleButton
            size="sm"
            variant="secondary"
            data-profit-control-conflict-reload
            @click="reloadAll"
          >
            {{ t('reload') }}
          </ConsoleButton>
        </div>

        <div
          v-if="marginOverflow"
          role="alert"
          class="mt-4 rounded-xl bg-[var(--status-danger-soft)] px-4 py-2.5 text-xs text-[var(--status-danger-text)]"
        >
          {{ t('validation.marginOverflow') }}
        </div>

        <div
          v-if="saveError"
          role="alert"
          class="mt-4 rounded-xl bg-[var(--status-danger-soft)] px-4 py-2.5 text-xs text-[var(--status-danger-text)]"
        >
          {{ saveError }}
        </div>

        <p
          v-if="savedMessage"
          role="status"
          class="mt-4 rounded-xl bg-[var(--status-success-soft)] px-4 py-2.5 text-xs text-[var(--status-success-text)]"
        >
          {{ savedMessage }}
        </p>

        <!-- Form fields -->
        <fieldset
          :disabled="loading || saving"
          class="mt-5 min-w-0 space-y-5 border-0 p-0"
        >
          <div>
            <ConsoleToggle
              v-model="draft.enabled"
              :label="t('fields.enabled')"
              name="profit-control-enabled"
              :disabled="loading || saving"
            />
            <p class="mt-1 text-xs text-[var(--text-tertiary)]">
              {{ t('fields.enabledHint') }}
            </p>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <label class="block min-w-0">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.paymentFee') }}
              </span>
              <TextInput
                v-model="draft.payment_fee_percent"
                name="profit-payment-fee"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.payment_fee_percent"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.payment_fee_percent }}
              </span>
              <span
                v-else
                class="mt-0.5 block text-[11px] text-[var(--text-tertiary)]"
              >
                {{ t('fields.paymentFeeHint') }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.affiliateCost') }}
              </span>
              <TextInput
                v-model="draft.affiliate_cost_percent"
                name="profit-affiliate-cost"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.affiliate_cost_percent"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.affiliate_cost_percent }}
              </span>
              <span
                v-else
                class="mt-0.5 block text-[11px] text-[var(--text-tertiary)]"
              >
                {{ t('fields.affiliateCostHint') }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.defaultRechargePrice') }}
              </span>
              <TextInput
                v-model="draft.default_recharge_price_cny"
                name="profit-default-recharge-price"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.default_recharge_price_cny"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.default_recharge_price_cny }}
              </span>
              <span
                v-else
                class="mt-0.5 block text-[11px] text-[var(--text-tertiary)]"
              >
                {{ t('fields.defaultRechargePriceHint') }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.bonusMode') }}
              </span>
              <select
                v-model="draft.bonus_mode"
                :disabled="saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option v-for="m in PROFIT_BONUS_MODES" :key="m" :value="m">
                  {{
                    t(
                      m === 'auto_cap'
                        ? 'fields.bonusModeAuto'
                        : 'fields.bonusModeManual'
                    )
                  }}
                </option>
              </select>
            </label>

            <label v-if="draft.bonus_mode === 'manual'" class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.manualBonus') }}
              </span>
              <TextInput
                v-model="draft.manual_bonus_percent"
                name="profit-manual-bonus"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.manual_bonus_percent"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.manual_bonus_percent }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.targetMargin') }}
              </span>
              <TextInput
                v-model="draft.target_margin_percent"
                name="profit-target-margin"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.target_margin_percent"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.target_margin_percent }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.buffer') }}
              </span>
              <TextInput
                v-model="draft.buffer_percent"
                name="profit-buffer"
                inputmode="decimal"
                :readonly="saving"
              />
              <span
                v-if="fieldErrors.buffer_percent"
                class="mt-0.5 block text-xs text-[var(--status-danger-text)]"
              >
                {{ fieldErrors.buffer_percent }}
              </span>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.marginCompose') }}
              </span>
              <select
                v-model="draft.margin_compose"
                :disabled="saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option v-for="c in PROFIT_MARGIN_COMPOSES" :key="c" :value="c">
                  {{
                    t(
                      c === 'additive'
                        ? 'fields.composeAdditive'
                        : 'fields.composeMultiplicative'
                    )
                  }}
                </option>
              </select>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.enforceMode') }}
              </span>
              <select
                v-model="draft.enforce_mode"
                :disabled="saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option v-for="m in PROFIT_ENFORCE_MODES" :key="m" :value="m">
                  {{
                    t(
                      m === 'display'
                        ? 'fields.modeDisplay'
                        : m === 'warn'
                          ? 'fields.modeWarn'
                          : 'fields.modeExclude'
                    )
                  }}
                </option>
              </select>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.allFailPolicy') }}
              </span>
              <select
                v-model="draft.all_fail_policy"
                :disabled="saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option
                  v-for="p in PROFIT_ALL_FAIL_POLICIES"
                  :key="p"
                  :value="p"
                >
                  {{
                    t(
                      p === 'allow_cheapest'
                        ? 'fields.allFailCheapest'
                        : 'fields.allFailBlock'
                    )
                  }}
                </option>
              </select>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.unknownCostPolicy') }}
              </span>
              <select
                v-model="draft.unknown_cost_policy"
                :disabled="saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option
                  v-for="u in PROFIT_UNKNOWN_COST_POLICIES"
                  :key="u"
                  :value="u"
                >
                  {{
                    t(
                      u === 'pass_warn'
                        ? 'fields.unknownPass'
                        : 'fields.unknownFail'
                    )
                  }}
                </option>
              </select>
            </label>

            <label class="block">
              <span
                class="mb-1 block text-xs font-medium text-[var(--text-secondary)]"
              >
                {{ t('fields.sub2apiPeakPolicy') }}
              </span>
              <select
                v-model="draft.sub2api_peak_policy"
                :disabled="loading || saving"
                class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
              >
                <option
                  v-for="p in PROFIT_SUB2API_PEAK_POLICIES"
                  :key="p"
                  :value="p"
                >
                  {{
                    t(
                      p === 'effective'
                        ? 'fields.peakEffective'
                        : 'fields.peakResolved'
                    )
                  }}
                </option>
              </select>
            </label>
          </div>
        </fieldset>
      </template>
    </section>

    <!-- Channel profit matrix -->
    <section
      data-profit-matrix-card
      class="rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-5 shadow-xs"
    >
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h3 class="text-base font-semibold text-[var(--text-primary)]">
          {{ t('matrix.title') }}
        </h3>
        <div class="flex flex-wrap items-center gap-3">
          <ConsoleToggle
            v-model="includeDisabled"
            :label="t('matrix.includeDisabled')"
            name="profit-matrix-include-disabled"
            @update:model-value="loadMatrix"
          />
          <ConsoleButton
            size="sm"
            variant="secondary"
            :loading="matrixLoading"
            @click="loadMatrix"
          >
            <RefreshCw :size="14" aria-hidden="true" />
            {{ t('matrix.refresh') }}
          </ConsoleButton>
        </div>
      </div>

      <div
        v-if="matrix && !matrix.exchange_rate_valid"
        data-profit-matrix-rate-alert
        role="alert"
        class="mt-3 rounded-xl border border-[var(--status-danger-text)]/35 bg-[var(--status-danger-soft)] px-4 py-3 text-xs font-medium leading-relaxed text-[var(--status-danger-text)]"
      >
        {{
          matrix.enabled
            ? t('matrix.rateInvalidEnabledNotice')
            : t('matrix.rateInvalidDisabledNotice')
        }}
      </div>
      <p
        v-else-if="matrix && !matrix.enabled"
        data-profit-matrix-disabled-notice
        role="note"
        class="mt-3 rounded-lg bg-[var(--surface-muted)] px-3 py-2 text-xs text-[var(--text-secondary)]"
      >
        {{ t('matrix.disabledNotice') }}
      </p>

      <div class="mt-4 flex flex-wrap items-center justify-between gap-3">
        <SearchInput
          v-model="matrixSearch"
          class="w-full sm:w-64"
          :placeholder="t('matrix.searchPlaceholder')"
        />
        <div
          v-if="matrix"
          class="flex flex-wrap items-center gap-1.5"
          role="group"
        >
          <ConsoleButton
            size="sm"
            :variant="matrixFilter === 'all' ? 'primary' : 'secondary'"
            @click="matrixFilter = 'all'"
          >
            {{ t('matrix.filterAll', { count: matrix.summary.total }) }}
          </ConsoleButton>
          <ConsoleButton
            size="sm"
            :variant="matrixFilter === 'fail' ? 'primary' : 'secondary'"
            @click="matrixFilter = 'fail'"
          >
            {{ t('matrix.filterFail', { count: matrix.summary.fail }) }}
          </ConsoleButton>
          <ConsoleButton
            size="sm"
            :variant="matrixFilter === 'unknown' ? 'primary' : 'secondary'"
            @click="matrixFilter = 'unknown'"
          >
            {{ t('matrix.filterUnknown', { count: matrix.summary.unknown }) }}
          </ConsoleButton>
          <ConsoleButton
            size="sm"
            :variant="matrixFilter === 'exempt' ? 'primary' : 'secondary'"
            @click="matrixFilter = 'exempt'"
          >
            {{ t('matrix.filterExempt', { count: matrix.summary.exempt }) }}
          </ConsoleButton>
        </div>
      </div>

      <div v-if="matrixLoading && !matrix" class="mt-4 space-y-2">
        <SkeletonBlock v-for="i in 3" :key="i" rounded="lg" class="h-12" />
      </div>

      <ErrorBanner
        v-else-if="matrixError"
        class="mt-4"
        :message="matrixError"
        @retry="loadMatrix"
      />

      <p
        v-else-if="filteredChannels.length === 0"
        class="py-8 text-center text-sm text-[var(--text-tertiary)]"
      >
        {{ t('matrix.empty') }}
      </p>

      <div v-else class="mt-4 overflow-x-auto">
        <table class="w-full min-w-[760px] border-collapse text-left text-xs">
          <thead>
            <tr
              class="border-b border-[var(--border-subtle)] text-[var(--text-tertiary)]"
            >
              <th class="py-2.5 pr-3 font-medium">
                {{ t('matrix.colChannel') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colSellingRatio') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colUpstreamCost') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colRevenueCap') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colWorstCost') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colSafeFactor') }}
              </th>
              <th class="px-3 py-2.5 font-medium">
                {{ t('matrix.colStatus') }}
              </th>
              <th class="py-2.5 pl-3 text-right font-medium">
                {{ t('matrix.colActions') }}
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-[var(--border-subtle)]">
            <template v-for="row in filteredChannels" :key="row.channel_id">
              <tr class="hover:bg-[var(--state-hover-layer)]">
                <td class="py-3 pr-3 align-top">
                  <div class="flex items-start gap-1.5">
                    <button
                      v-if="row.model_verdicts.length > 0"
                      type="button"
                      class="mt-0.5 rounded p-0.5 text-[var(--text-secondary)] hover:bg-[var(--surface-hover)]"
                      :aria-label="
                        expandedIds.has(row.channel_id)
                          ? t('matrix.collapseModels')
                          : t('matrix.expandModels')
                      "
                      @click="toggleExpand(row.channel_id)"
                    >
                      <ChevronDown
                        v-if="expandedIds.has(row.channel_id)"
                        :size="14"
                      />
                      <ChevronRight v-else :size="14" />
                    </button>
                    <div class="min-w-0">
                      <p class="font-semibold text-[var(--text-primary)]">
                        #{{ row.channel_id }} {{ row.channel_name }}
                      </p>
                      <div class="mt-1 flex flex-wrap items-center gap-1">
                        <StatusChip
                          v-if="row.ratio_sync_enabled && row.ratio_sync_factor"
                          tone="info"
                          >{{
                            t('matrix.syncBadge', {
                              factor: row.ratio_sync_factor,
                            })
                          }}</StatusChip
                        >
                        <StatusChip
                          v-if="row.basis.peak_applied"
                          tone="warning"
                          >{{ t('matrix.peakBadge') }}</StatusChip
                        >
                        <StatusChip
                          v-if="row.basis.upstream_ratio_stale"
                          tone="warning"
                          >{{ t('matrix.staleBadge') }}</StatusChip
                        >
                      </div>
                    </div>
                  </div>
                </td>
                <td
                  class="px-3 py-3 align-top font-mono tabular-nums text-[var(--text-primary)]"
                >
                  ×{{ row.channel_ratio }}
                </td>
                <td class="px-3 py-3 align-top font-mono tabular-nums">
                  <div class="text-[var(--text-primary)]">
                    {{
                      row.basis.upstream_ratio
                        ? `×${row.basis.upstream_ratio}`
                        : '-'
                    }}
                    <span
                      v-if="row.basis.upstream_ratio_source"
                      class="font-sans text-[11px] text-[var(--text-tertiary)]"
                    >
                      ({{
                        upstreamSourceText(row.basis.upstream_ratio_source)
                      }})
                    </span>
                  </div>
                  <div class="mt-0.5 text-[var(--text-secondary)]">
                    {{
                      row.basis.recharge_price_cny
                        ? `¥${row.basis.recharge_price_cny}`
                        : '-'
                    }}
                    <span
                      v-if="row.basis.recharge_price_source"
                      class="font-sans text-[11px] text-[var(--text-tertiary)]"
                    >
                      ({{
                        rechargeSourceText(row.basis.recharge_price_source)
                      }})
                    </span>
                  </div>
                </td>
                <td class="px-3 py-3 align-top font-mono tabular-nums">
                  <div class="text-[var(--text-primary)]">
                    {{ row.net_revenue_cny ? `¥${row.net_revenue_cny}` : '-' }}
                  </div>
                  <div class="mt-0.5 text-[var(--text-secondary)]">
                    {{ row.cost_cap_cny ? `≤ ¥${row.cost_cap_cny}` : '-' }}
                  </div>
                </td>
                <td class="px-3 py-3 align-top font-mono tabular-nums">
                  <template v-if="row.basis.known && !row.basis.unknown_reason">
                    <div class="text-[var(--text-primary)]">
                      {{ row.worst_cost_cny ? `¥${row.worst_cost_cny}` : '-' }}
                    </div>
                    <div
                      v-if="row.worst_margin_percent"
                      class="mt-0.5"
                      :class="marginToneClass(row)"
                    >
                      {{ row.worst_margin_percent }}%
                    </div>
                  </template>
                  <span v-else class="font-sans text-[var(--text-tertiary)]">
                    {{ unknownReasonText(row.basis.unknown_reason) }}
                  </span>
                </td>
                <td
                  class="px-3 py-3 align-top font-mono tabular-nums text-[var(--accent-text)]"
                >
                  {{ row.min_safe_factor ? `×${row.min_safe_factor}` : '-' }}
                </td>
                <td class="px-3 py-3 align-top">
                  <StatusChip :tone="statusTone(row)">{{
                    statusLabel(row)
                  }}</StatusChip>
                  <p
                    v-if="statusSubtext(row)"
                    class="mt-1 text-[11px] leading-snug"
                    :class="statusSubtextClass(row)"
                  >
                    {{ statusSubtext(row) }}
                  </p>
                </td>
                <td class="py-3 pl-3 text-right align-top">
                  <ConsoleButton
                    size="sm"
                    variant="secondary"
                    @click="editingChannel = row"
                  >
                    <SlidersHorizontal :size="13" aria-hidden="true" />
                    {{ t('matrix.configure') }}
                  </ConsoleButton>
                </td>
              </tr>
              <tr
                v-if="
                  expandedIds.has(row.channel_id) &&
                  row.model_verdicts.length > 0
                "
                class="bg-[var(--surface-muted)]"
              >
                <td colspan="8" class="px-4 py-2.5">
                  <p
                    class="mb-1.5 text-[11px] font-medium text-[var(--text-secondary)]"
                  >
                    {{ t('matrix.modelDetailTitle') }}
                  </p>
                  <div class="flex flex-wrap gap-2">
                    <span
                      v-for="mv in row.model_verdicts"
                      :key="mv.model"
                      class="inline-flex items-center gap-1.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 font-mono text-[11px] tabular-nums"
                    >
                      <span class="font-semibold text-[var(--text-primary)]">
                        {{ mv.model }}
                      </span>
                      <span class="text-[var(--text-tertiary)]">
                        ×{{ mv.price_ratio }}
                      </span>
                      <span
                        :class="
                          mv.status === 'fail'
                            ? 'text-[var(--status-danger-text)]'
                            : mv.status === 'unknown'
                              ? 'text-[var(--status-warning-text)]'
                              : 'text-[var(--status-success-text)]'
                        "
                      >
                        {{ mv.cost_cny ? `¥${mv.cost_cny}` : '-' }}
                        {{ mv.margin_percent ? `(${mv.margin_percent}%)` : '' }}
                      </span>
                    </span>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </section>

    <ConsoleModal
      :open="editingChannel !== null && canAccess"
      :title="
        editingChannel
          ? `#${editingChannel.channel_id} ${editingChannel.channel_name}`
          : ''
      "
      size="lg"
      @close="editingChannel = null"
    >
      <ChannelProfitConfigPanel
        v-if="editingChannel"
        :channel-id="editingChannel.channel_id"
        :can-write="canAccess"
        @saved="onChannelSaved"
      />
    </ConsoleModal>

    <ConfirmDialog
      :open="reloadConfirmOpen"
      :title="t('reloadConfirmTitle')"
      :message="t('reloadConfirmBody')"
      :confirm-text="t('reload')"
      @confirm="reloadAll"
      @cancel="reloadConfirmOpen = false"
    />

    <ConfirmDialog
      :open="marginConfirm !== null && canAccess"
      :title="t('marginConfirm.title')"
      :message="
        t('marginConfirm.body', {
          summary: formatMarginWarningSummary(marginConfirm?.warnings ?? []),
        })
      "
      :confirm-text="t('marginConfirm.confirm')"
      :cancel-text="t('marginConfirm.cancel')"
      @confirm="confirmForceSave"
      @cancel="marginConfirm = null"
    />
  </div>
</template>
