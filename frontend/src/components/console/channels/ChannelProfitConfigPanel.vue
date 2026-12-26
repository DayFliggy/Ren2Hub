<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Trash2 } from 'lucide-vue-next'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  isProfitControlConflict,
  MAX_CHANNEL_PROFIT_MODEL_LEN,
  MAX_CHANNEL_PROFIT_MODEL_RATIOS,
  PROFIT_ALL_FAIL_POLICIES,
  PROFIT_ENFORCE_MODES,
  PROFIT_PERCENT_PATTERN,
  PROFIT_PRICE_PATTERN,
  profitControlApi,
  type ChannelProfitUpdateInput,
  type ProfitAllFailPolicy,
  type ProfitChannelDetailView,
  type ProfitChannelVerdict,
  type ProfitEnforceMode,
  type ProfitMarginWarning,
} from '@/api/profitControl'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TextInput from '@/components/common/TextInput.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { profitControlMessages } from '@/i18n/profitControl'
import { isValidChannelRatio } from '@/utils/channelRatio'
import { compareDecimal } from '@/utils/decimal'

const props = defineProps<{
  channelId: number
  canWrite: boolean
}>()

const emit = defineEmits<{
  saved: [verdict: ProfitChannelVerdict]
}>()

const { t, te } = useI18n({
  useScope: 'local',
  messages: profitControlMessages,
})
const toast = useToast()
const request = useLatestRequest()
const conflictRequest = useLatestRequest()

type SaveAction = 'normal' | 'repair' | 'reset'

const loading = ref(false)
const saving = ref(false)
const savingAction = ref<SaveAction | null>(null)
const loadError = ref('')
const saveError = ref('')
const hasConflict = ref(false)
const conflictVersion = ref<number | null>(null)
const detail = ref<ProfitChannelDetailView | null>(null)
const repairJsonText = ref('')
const resetConfirmOpen = ref(false)
const pendingMarginConfirm = ref<{
  warnings: ProfitMarginWarning[]
  input: ChannelProfitUpdateInput
  action: SaveAction
  epoch: number
  channelId: number
} | null>(null)

let mutationEpoch = 0
let disposed = false

interface ModelRatioRow {
  model: string
  ratio: string
}

const form = reactive({
  rechargePrice: '',
  fallbackRatio: '',
  exempt: false,
  targetMargin: '',
  buffer: '',
  enforceMode: '' as '' | ProfitEnforceMode,
  allFailPolicy: '' as '' | ProfitAllFailPolicy,
  modelRatios: [] as ModelRatioRow[],
})

const isCorrupted = computed(
  () => detail.value !== null && !detail.value.model_price_ratios_valid
)

function utf8ByteLength(value: string): number {
  return new TextEncoder().encode(value).length
}

function applyDetail(next: ProfitChannelDetailView) {
  const rows = next.model_price_ratios_valid
    ? parseModelRatioRows(next.config.model_price_ratios)
    : null
  detail.value =
    rows === null ? { ...next, model_price_ratios_valid: false } : next
  hasConflict.value = false
  conflictVersion.value = null
  saveError.value = ''
  resetConfirmOpen.value = false
  pendingMarginConfirm.value = null
  form.rechargePrice = next.config.recharge_price_cny
  form.fallbackRatio = next.config.fallback_upstream_ratio
  form.exempt = next.config.exempt
  form.targetMargin = next.config.target_margin_percent
  form.buffer = next.config.buffer_percent
  form.enforceMode = next.config.enforce_mode
  form.allFailPolicy = next.config.all_fail_policy
  if (rows !== null) {
    form.modelRatios = rows
    repairJsonText.value = ''
  } else {
    form.modelRatios = []
    repairJsonText.value = next.config.model_price_ratios
  }
}

function parseModelRatioRows(raw: string): ModelRatioRow[] | null {
  if (!raw || raw.trim() === '' || raw.trim() === '{}') return []
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      return null
    const rows: ModelRatioRow[] = []
    for (const [model, ratio] of Object.entries(parsed)) {
      if (typeof ratio !== 'string' || !isValidChannelRatio(ratio.trim()))
        return null
      rows.push({ model, ratio })
    }
    // JSON.parse collapses repeated names. Count separators outside quoted
    // strings in this flat object before allowing a regular save.
    if (
      (raw.replace(/"(?:[^"\\]|\\.)*"/g, '').match(/:/g)?.length ?? 0) !==
      rows.length
    )
      return null
    return rows.sort((a, b) => a.model.localeCompare(b.model))
  } catch {
    return null
  }
}

function cancelMutations() {
  mutationEpoch++
  conflictRequest.cancel()
  saving.value = false
  savingAction.value = null
  pendingMarginConfirm.value = null
  resetConfirmOpen.value = false
}

async function load() {
  cancelMutations()
  hasConflict.value = false
  conflictVersion.value = null
  if (!props.channelId) {
    request.cancel()
    detail.value = null
    loading.value = false
    return
  }
  loading.value = true
  loadError.value = ''
  saveError.value = ''
  const targetChannelId = props.channelId
  const run = await request.run((signal) =>
    profitControlApi.getChannelDetail(targetChannelId, signal)
  )
  if (disposed || run.stale || props.channelId !== targetChannelId) return
  loading.value = false
  if (run.ok) applyDetail(run.value)
  else
    loadError.value =
      run.error instanceof Error ? run.error.message : String(run.error)
}

watch(
  () => props.channelId,
  () => {
    detail.value = null
    void load()
  },
  { immediate: true }
)

watch(
  () => props.canWrite,
  (writable) => {
    if (!writable) {
      cancelMutations()
    }
  }
)

onBeforeUnmount(() => {
  disposed = true
  cancelMutations()
  request.cancel()
})

const baseValidationError = computed(() => {
  const price = form.rechargePrice.trim()
  if (price !== '') {
    if (
      !PROFIT_PRICE_PATTERN.test(price) ||
      compareDecimal(price, '0') <= 0 ||
      compareDecimal(price, '1000') > 0
    )
      return t('validation.positivePrice')
  }
  const fb = form.fallbackRatio.trim()
  if (fb !== '' && !isValidChannelRatio(fb)) return t('validation.ratio')
  for (const pct of [form.targetMargin.trim(), form.buffer.trim()]) {
    if (
      pct !== '' &&
      (!PROFIT_PERCENT_PATTERN.test(pct) || compareDecimal(pct, '100') > 0)
    ) {
      return t('validation.percent')
    }
  }
  return ''
})

const modelRowStatus = computed(() => {
  const counts = new Map<string, number>()
  for (const row of form.modelRatios) {
    const m = row.model.trim()
    if (m) counts.set(m, (counts.get(m) ?? 0) + 1)
  }
  return form.modelRatios.map((row) => {
    const m = row.model.trim()
    const r = row.ratio.trim()
    if (!m && !r) return { modelInvalid: false, ratioInvalid: false }
    const modelInvalid =
      !m ||
      utf8ByteLength(m) > MAX_CHANNEL_PROFIT_MODEL_LEN ||
      (counts.get(m) ?? 0) > 1
    const ratioInvalid = !isValidChannelRatio(r)
    return { modelInvalid, ratioInvalid }
  })
})

const modelRatiosValidationError = computed(() => {
  const seen = new Set<string>()
  for (const row of form.modelRatios) {
    const m = row.model.trim()
    const r = row.ratio.trim()
    if (!m && !r) continue
    if (!m) return t('validation.emptyModel')
    if (utf8ByteLength(m) > MAX_CHANNEL_PROFIT_MODEL_LEN)
      return t('validation.modelNameTooLong', {
        max: MAX_CHANNEL_PROFIT_MODEL_LEN,
      })
    if (seen.has(m)) return t('validation.duplicateModel', { model: m })
    seen.add(m)
    if (seen.size > MAX_CHANNEL_PROFIT_MODEL_RATIOS)
      return t('validation.tooManyModels', {
        max: MAX_CHANNEL_PROFIT_MODEL_RATIOS,
      })
    if (!isValidChannelRatio(r)) return t('validation.ratio')
  }
  return ''
})

const validationError = computed(
  () =>
    baseValidationError.value ||
    (isCorrupted.value ? '' : modelRatiosValidationError.value)
)

function buildBaseFields() {
  return {
    expected_version: detail.value?.config.version ?? 0,
    recharge_price_cny: form.rechargePrice.trim(),
    fallback_upstream_ratio: form.fallbackRatio.trim(),
    exempt: form.exempt,
    target_margin_percent: form.targetMargin.trim(),
    buffer_percent: form.buffer.trim(),
    enforce_mode: form.enforceMode,
    all_fail_policy: form.allFailPolicy,
  }
}

function buildNormalInput(): ChannelProfitUpdateInput {
  const ratios: Record<string, string> = Object.create(null)
  for (const row of form.modelRatios) {
    const m = row.model.trim()
    const r = row.ratio.trim()
    if (m && r) ratios[m] = r
  }
  return {
    ...buildBaseFields(),
    model_price_ratios: Object.keys(ratios).length
      ? JSON.stringify(ratios)
      : '{}',
  }
}

function buildRepairInput(
  rawModelPriceRatios: string
): ChannelProfitUpdateInput {
  // Send raw text verbatim without JSON.parse/stringify so duplicate keys and
  // syntax errors are strictly validated by the server.
  return {
    ...buildBaseFields(),
    model_price_ratios: rawModelPriceRatios,
    repair_model_price_ratios: true,
  }
}

async function submit(
  input: ChannelProfitUpdateInput,
  action: SaveAction,
  force = false,
  presetEpoch?: number
) {
  if (!props.canWrite || !detail.value || hasConflict.value) return
  if (action === 'normal' && (isCorrupted.value || validationError.value))
    return
  if (action !== 'normal' && baseValidationError.value) return
  if (presetEpoch !== undefined && presetEpoch !== mutationEpoch) return

  const epoch = presetEpoch ?? ++mutationEpoch
  const targetChannelId = props.channelId
  saving.value = true
  savingAction.value = action
  saveError.value = ''
  try {
    const saved = await profitControlApi.saveChannelConfig(
      targetChannelId,
      input,
      force
    )
    if (
      disposed ||
      epoch !== mutationEpoch ||
      props.channelId !== targetChannelId ||
      !props.canWrite
    )
      return
    applyDetail(saved)
    toast.success(
      action === 'repair'
        ? t('channelCard.corrupted.repaired')
        : action === 'reset'
          ? t('channelCard.corrupted.resetDone')
          : t('channelCard.saved')
    )
    emit('saved', saved.verdict)
  } catch (cause) {
    if (
      disposed ||
      epoch !== mutationEpoch ||
      props.channelId !== targetChannelId ||
      !props.canWrite
    )
      return
    const warnings = extractMarginFloorWarnings(cause)
    if (warnings) {
      pendingMarginConfirm.value = {
        warnings,
        input,
        action,
        epoch,
        channelId: targetChannelId,
      }
      return
    }
    if (isProfitControlConflict(cause)) {
      hasConflict.value = true
      conflictVersion.value = null
      void conflictRequest
        .run((signal) =>
          profitControlApi.getChannelDetail(targetChannelId, signal)
        )
        .then((latest) => {
          if (
            disposed ||
            latest.stale ||
            !latest.ok ||
            epoch !== mutationEpoch ||
            props.channelId !== targetChannelId ||
            !hasConflict.value
          )
            return
          conflictVersion.value = latest.value.config.version
        })
      return
    }
    saveError.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (!disposed && epoch === mutationEpoch) {
      saving.value = false
      savingAction.value = null
    }
  }
}

function submitNormal() {
  if (isCorrupted.value || validationError.value || saving.value) return
  void submit(buildNormalInput(), 'normal', false)
}

function submitRepair() {
  if (
    !isCorrupted.value ||
    baseValidationError.value ||
    repairJsonText.value.trim() === '' ||
    saving.value
  )
    return
  if (/^\{\s*\}$/.test(repairJsonText.value.trim())) {
    resetConfirmOpen.value = true
    return
  }
  void submit(buildRepairInput(repairJsonText.value), 'repair', false)
}

function confirmReset() {
  resetConfirmOpen.value = false
  if (!isCorrupted.value || baseValidationError.value || saving.value) return
  void submit(buildRepairInput('{}'), 'reset', false)
}

function confirmForceSave() {
  const pending = pendingMarginConfirm.value
  pendingMarginConfirm.value = null
  if (
    pending &&
    pending.epoch === mutationEpoch &&
    pending.channelId === props.channelId &&
    props.canWrite
  ) {
    void submit(pending.input, pending.action, true, pending.epoch)
  }
}

function addModelRow() {
  if (!props.canWrite || isCorrupted.value) return
  form.modelRatios.push({ model: '', ratio: '' })
}

function removeModelRow(index: number) {
  if (!props.canWrite || isCorrupted.value) return
  form.modelRatios.splice(index, 1)
}

function unknownReasonText(reason?: string) {
  if (!reason) return ''
  const key = `matrix.unknownReasons.${reason}`
  return te(key) ? t(key) : reason
}

const verdictTone = computed(() => {
  const v = detail.value?.verdict
  if (!v) return 'neutral' as const
  if (v.exempt) return 'neutral' as const
  if (v.status === 'ok') return 'success' as const
  if (v.status === 'fail') return 'danger' as const
  return 'warning' as const
})

const verdictStatusText = computed(() => {
  const v = detail.value?.verdict
  if (!v) return ''
  if (v.exempt) return t('matrix.statusExempt')
  if (v.status === 'ok') return t('matrix.statusOk')
  if (v.status === 'fail') return t('matrix.statusFail')
  return t('matrix.statusUnknown')
})

const inheritHint = computed(() => {
  if (!detail.value) return ''
  if (detail.value.account_default_recharge_price_cny) {
    return t('channelCard.rechargeInheritAccount', {
      price: detail.value.account_default_recharge_price_cny,
    })
  }
  if (detail.value.global_default_recharge_price_cny) {
    return t('channelCard.rechargeInheritGlobal', {
      price: detail.value.global_default_recharge_price_cny,
    })
  }
  return t('channelCard.rechargeInheritDefault')
})

defineExpose({ reload: load })
</script>

<template>
  <section
    data-channel-profit-card
    class="min-w-0 space-y-3 rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-3.5 text-sm"
  >
    <div>
      <h4 class="font-semibold text-[var(--text-primary)]">
        {{ t('channelCard.title') }}
      </h4>
      <p class="mt-0.5 text-xs text-[var(--text-secondary)]">
        {{ t('channelCard.hint') }}
      </p>
    </div>

    <div v-if="loading && !detail" class="space-y-2">
      <SkeletonBlock class="h-9" rounded="md" />
      <SkeletonBlock class="h-9" rounded="md" />
    </div>

    <div
      v-else-if="loadError"
      role="alert"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
    >
      <span class="min-w-0 break-words">{{ loadError }}</span>
      <ConsoleButton variant="secondary" size="sm" @click="load">
        {{ t('retry') }}
      </ConsoleButton>
    </div>

    <template v-else-if="detail">
      <!-- Live verdict summary -->
      <div
        class="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-3 text-xs"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-[var(--text-primary)]">
            {{ t('channelCard.verdictSummary') }}
          </span>
          <div class="flex flex-wrap items-center gap-1.5">
            <StatusChip :tone="verdictTone">{{ verdictStatusText }}</StatusChip>
            <StatusChip
              v-if="detail.verdict.basis.peak_applied"
              tone="warning"
              >{{ t('matrix.peakBadge') }}</StatusChip
            >
            <StatusChip
              v-if="detail.verdict.basis.upstream_ratio_stale"
              tone="warning"
              >{{ t('matrix.staleBadge') }}</StatusChip
            >
            <StatusChip
              v-if="detail.verdict.basis.upstream_ratio_source === 'fallback'"
              tone="info"
              >{{ t('matrix.fallbackBadge') }}</StatusChip
            >
          </div>
        </div>
        <div class="mt-1.5 space-y-1 text-[var(--text-secondary)] tabular-nums">
          <p v-if="detail.verdict.net_revenue_cny">
            {{
              t('channelCard.verdictNetRev', {
                rev: detail.verdict.net_revenue_cny,
                cap: detail.verdict.cost_cap_cny,
              })
            }}
          </p>
          <p v-if="detail.verdict.basis.known">
            {{
              t('channelCard.verdictCost', {
                cost: detail.verdict.worst_cost_cny,
                margin: detail.verdict.worst_margin_percent,
              })
            }}
          </p>
          <p
            v-else-if="detail.verdict.basis.unknown_reason"
            data-channel-profit-unknown-reason
            class="text-[var(--status-warning-text)]"
          >
            {{ unknownReasonText(detail.verdict.basis.unknown_reason) }}
          </p>
          <p
            v-if="detail.verdict.min_safe_factor"
            class="font-mono text-[var(--accent-text)]"
          >
            {{
              t('channelCard.verdictSafeFactor', {
                factor: detail.verdict.min_safe_factor,
              })
            }}
          </p>
          <p
            v-if="detail.verdict.failing_models.length"
            class="text-[var(--status-danger-text)]"
          >
            {{
              t('channelCard.verdictFailingModels', {
                models: detail.verdict.failing_models.join(', '),
              })
            }}
          </p>
        </div>
      </div>

      <!-- Corrupted model_price_ratios recovery banner -->
      <div
        v-if="isCorrupted"
        role="alert"
        data-channel-profit-corrupted
        class="space-y-3 rounded-xl border border-[var(--status-danger-text)]/35 bg-[var(--status-danger-soft)] p-3.5 text-xs text-[var(--status-danger-text)]"
      >
        <div>
          <p class="font-semibold">
            {{ t('channelCard.corrupted.title') }}
          </p>
          <p class="mt-1 leading-relaxed">
            {{
              canWrite
                ? t('channelCard.corrupted.body')
                : t('channelCard.corrupted.readOnlyBody')
            }}
          </p>
        </div>

        <div>
          <p class="mb-1 font-medium text-[var(--text-primary)]">
            {{ t('channelCard.corrupted.rawLabel') }}
          </p>
          <pre
            data-channel-profit-raw-ratios
            class="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-2.5 font-mono text-xs text-[var(--text-primary)]"
            >{{ detail.config.model_price_ratios }}</pre>
        </div>

        <div v-if="canWrite" class="space-y-2">
          <label class="block">
            <span class="mb-1 block font-medium text-[var(--text-primary)]">
              {{ t('channelCard.corrupted.repairLabel') }}
            </span>
            <textarea
              v-model="repairJsonText"
              name="channel-profit-repair-json"
              rows="4"
              spellcheck="false"
              :disabled="saving || loading"
              data-channel-profit-repair-input
              class="w-full rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-2.5 font-mono text-xs text-[var(--text-primary)] focus-ring disabled:cursor-not-allowed disabled:opacity-60"
            />
            <span class="mt-1 block text-[11px] text-[var(--text-secondary)]">
              {{ t('channelCard.corrupted.repairHint') }}
            </span>
          </label>
          <div class="flex flex-wrap items-center gap-2">
            <ConsoleButton
              size="sm"
              variant="primary"
              :loading="saving && savingAction === 'repair'"
              :disabled="
                saving ||
                loading ||
                hasConflict ||
                Boolean(baseValidationError) ||
                repairJsonText.trim() === ''
              "
              data-channel-profit-repair
              @click="submitRepair"
            >
              {{ t('channelCard.corrupted.repairAction') }}
            </ConsoleButton>
            <ConsoleButton
              size="sm"
              variant="danger"
              :loading="saving && savingAction === 'reset'"
              :disabled="
                saving || loading || hasConflict || Boolean(baseValidationError)
              "
              data-channel-profit-reset
              @click="resetConfirmOpen = true"
            >
              {{ t('channelCard.corrupted.resetAction') }}
            </ConsoleButton>
          </div>
        </div>
      </div>

      <!-- Editable fields -->
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.rechargePrice') }}
          </span>
          <TextInput
            v-model="form.rechargePrice"
            name="channel-profit-recharge-price"
            inputmode="decimal"
            :readonly="!canWrite || saving"
          />
          <span class="mt-0.5 block text-[11px] text-[var(--text-tertiary)]">
            {{ inheritHint }}
          </span>
        </label>

        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.fallbackRatio') }}
          </span>
          <TextInput
            v-model="form.fallbackRatio"
            name="channel-profit-fallback-ratio"
            inputmode="decimal"
            :readonly="!canWrite || saving"
          />
          <span class="mt-0.5 block text-[11px] text-[var(--text-tertiary)]">
            {{ t('channelCard.fallbackHint') }}
          </span>
        </label>

        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.targetMargin') }}
          </span>
          <TextInput
            v-model="form.targetMargin"
            name="channel-profit-target-margin"
            inputmode="decimal"
            :placeholder="t('channelCard.inheritGlobal')"
            :readonly="!canWrite || saving"
          />
        </label>

        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.buffer') }}
          </span>
          <TextInput
            v-model="form.buffer"
            name="channel-profit-buffer"
            inputmode="decimal"
            :placeholder="t('channelCard.inheritGlobal')"
            :readonly="!canWrite || saving"
          />
        </label>

        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.enforceMode') }}
          </span>
          <select
            v-model="form.enforceMode"
            :disabled="!canWrite || saving"
            class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
          >
            <option value="">{{ t('channelCard.inheritGlobal') }}</option>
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

        <label class="block min-w-0">
          <span class="mb-1 block text-xs text-[var(--text-secondary)]">
            {{ t('channelCard.allFailPolicy') }}
          </span>
          <select
            v-model="form.allFailPolicy"
            :disabled="!canWrite || saving"
            class="h-10 w-full truncate rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] pl-3 pr-8 text-sm text-[var(--text-primary)]"
          >
            <option value="">{{ t('channelCard.inheritGlobal') }}</option>
            <option v-for="p in PROFIT_ALL_FAIL_POLICIES" :key="p" :value="p">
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
      </div>

      <div>
        <ConsoleToggle
          v-model="form.exempt"
          :label="t('channelCard.exempt')"
          name="channel-profit-exempt"
          :disabled="!canWrite || saving"
        />
        <p class="mt-0.5 text-[11px] text-[var(--text-tertiary)]">
          {{ t('channelCard.exemptHint') }}
        </p>
      </div>

      <!-- Per-model price ratios (healthy mode only) -->
      <div
        v-if="!isCorrupted"
        data-channel-profit-model-ratios
        class="space-y-2"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="min-w-0">
            <p class="text-xs font-medium text-[var(--text-primary)]">
              {{ t('channelCard.modelRatiosTitle') }}
            </p>
            <p class="text-[11px] text-[var(--text-tertiary)]">
              {{ t('channelCard.modelRatiosHint') }}
            </p>
          </div>
          <ConsoleButton
            v-if="canWrite"
            size="sm"
            variant="secondary"
            :disabled="saving"
            data-channel-profit-add-model
            @click="addModelRow"
          >
            <Plus :size="14" aria-hidden="true" />
            {{ t('channelCard.addModel') }}
          </ConsoleButton>
        </div>

        <div
          v-for="(row, index) in form.modelRatios"
          :key="index"
          data-channel-profit-model-row
          class="flex items-center gap-2"
        >
          <TextInput
            v-model="row.model"
            class="min-w-0 flex-1"
            :placeholder="t('channelCard.modelPlaceholder')"
            :readonly="!canWrite || saving"
            :aria-invalid="
              modelRowStatus[index]?.modelInvalid ? 'true' : undefined
            "
            data-model-ratio-model
          />
          <TextInput
            v-model="row.ratio"
            class="w-24 sm:w-28"
            inputmode="decimal"
            :placeholder="t('channelCard.ratioPlaceholder')"
            :readonly="!canWrite || saving"
            :aria-invalid="
              modelRowStatus[index]?.ratioInvalid ? 'true' : undefined
            "
            data-model-ratio-value
          />
          <ConsoleButton
            v-if="canWrite"
            size="sm"
            variant="ghost"
            :aria-label="t('channelCard.removeModel')"
            :disabled="saving"
            data-model-ratio-remove
            @click="removeModelRow(index)"
          >
            <Trash2 :size="14" aria-hidden="true" />
          </ConsoleButton>
        </div>
      </div>

      <div
        v-if="hasConflict"
        role="alert"
        data-channel-profit-conflict
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
      >
        <div class="min-w-0">
          <p class="font-semibold">{{ t('conflictTitle') }}</p>
          <p class="mt-0.5">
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
          data-channel-profit-conflict-reload
          @click="load"
        >
          {{ t('reload') }}
        </ConsoleButton>
      </div>
      <p
        v-if="validationError"
        role="alert"
        data-channel-profit-validation-error
        class="text-xs text-[var(--status-danger-text)]"
      >
        {{ validationError }}
      </p>
      <p
        v-if="saveError"
        role="alert"
        data-channel-profit-save-error
        class="break-words text-xs text-[var(--status-danger-text)]"
      >
        {{ saveError }}
      </p>

      <div
        v-if="canWrite"
        class="flex flex-wrap items-center justify-end gap-2"
      >
        <p
          v-if="isCorrupted"
          data-channel-profit-normal-save-disabled
          class="mr-auto text-xs text-[var(--text-secondary)]"
        >
          {{ t('channelCard.corrupted.normalSaveDisabledHint') }}
        </p>
        <ConsoleButton
          size="sm"
          variant="primary"
          :loading="saving && savingAction === 'normal'"
          :disabled="
            isCorrupted ||
            Boolean(validationError) ||
            hasConflict ||
            loading ||
            saving
          "
          data-channel-profit-save
          @click="submitNormal"
        >
          {{ t('channelCard.saveCost') }}
        </ConsoleButton>
      </div>
    </template>

    <ConfirmDialog
      :open="resetConfirmOpen && canWrite && isCorrupted && !hasConflict"
      :title="t('channelCard.corrupted.resetConfirmTitle')"
      :message="t('channelCard.corrupted.resetConfirmBody')"
      :confirm-text="t('channelCard.corrupted.resetConfirmButton')"
      :cancel-text="t('marginConfirm.cancel')"
      destructive
      :loading="saving && savingAction === 'reset'"
      @confirm="confirmReset"
      @cancel="resetConfirmOpen = false"
    />

    <ConfirmDialog
      :open="pendingMarginConfirm !== null && canWrite && !hasConflict"
      :title="t('marginConfirm.title')"
      :message="
        t('marginConfirm.body', {
          summary: formatMarginWarningSummary(
            pendingMarginConfirm?.warnings ?? []
          ),
        })
      "
      :confirm-text="t('marginConfirm.confirm')"
      :cancel-text="t('marginConfirm.cancel')"
      :loading="saving"
      @confirm="confirmForceSave"
      @cancel="pendingMarginConfirm = null"
    />
  </section>
</template>
