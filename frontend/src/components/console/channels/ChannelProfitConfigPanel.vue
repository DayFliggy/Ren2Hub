<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Trash2 } from 'lucide-vue-next'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  isProfitControlConflict,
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

const props = defineProps<{
  channelId: number
  canWrite: boolean
}>()

const emit = defineEmits<{
  saved: [verdict: ProfitChannelVerdict]
}>()

const { t } = useI18n({ useScope: 'local', messages: profitControlMessages })
const toast = useToast()
const request = useLatestRequest()

const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const hasConflict = ref(false)
const conflictVersion = ref<number | null>(null)
const detail = ref<ProfitChannelDetailView | null>(null)
const pendingMarginConfirm = ref<{
  warnings: ProfitMarginWarning[]
  input: ChannelProfitUpdateInput
} | null>(null)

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

function applyDetail(next: ProfitChannelDetailView) {
  detail.value = next
  hasConflict.value = false
  conflictVersion.value = null
  form.rechargePrice = next.config.recharge_price_cny
  form.fallbackRatio = next.config.fallback_upstream_ratio
  form.exempt = next.config.exempt
  form.targetMargin = next.config.target_margin_percent
  form.buffer = next.config.buffer_percent
  form.enforceMode = next.config.enforce_mode
  form.allFailPolicy = next.config.all_fail_policy
  form.modelRatios = parseModelRatioRows(next.config.model_price_ratios)
}

function parseModelRatioRows(raw: string): ModelRatioRow[] {
  if (!raw || raw.trim() === '' || raw.trim() === '{}') return []
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      return []
    return Object.entries(parsed as Record<string, unknown>)
      .map(([model, ratio]) => ({ model, ratio: String(ratio ?? '') }))
      .sort((a, b) => a.model.localeCompare(b.model))
  } catch {
    return []
  }
}

async function load() {
  if (!props.channelId) return
  loading.value = true
  loadError.value = ''
  saveError.value = ''
  const run = await request.run((signal) =>
    profitControlApi.getChannelDetail(props.channelId, signal)
  )
  if (run.stale) return
  loading.value = false
  if (run.ok) applyDetail(run.value)
  else
    loadError.value =
      run.error instanceof Error ? run.error.message : String(run.error)
}

watch(
  () => props.channelId,
  () => void load(),
  { immediate: true }
)

const validationError = computed(() => {
  const price = form.rechargePrice.trim()
  if (price !== '') {
    if (
      !PROFIT_PRICE_PATTERN.test(price) ||
      Number(price) <= 0 ||
      Number(price) > 1000
    )
      return t('validation.positivePrice')
  }
  const fb = form.fallbackRatio.trim()
  if (fb !== '' && !isValidChannelRatio(fb)) return t('validation.ratio')
  for (const pct of [form.targetMargin.trim(), form.buffer.trim()]) {
    if (
      pct !== '' &&
      (!PROFIT_PERCENT_PATTERN.test(pct) || Number(pct) > 100)
    ) {
      return t('validation.percent')
    }
  }
  const seen = new Set<string>()
  for (const row of form.modelRatios) {
    const m = row.model.trim()
    const r = row.ratio.trim()
    if (!m && !r) continue
    if (!m) return t('validation.emptyModel')
    if (seen.has(m)) return t('validation.duplicateModel', { model: m })
    seen.add(m)
    if (!isValidChannelRatio(r)) return t('validation.ratio')
  }
  return ''
})

function buildInput(): ChannelProfitUpdateInput {
  const ratios: Record<string, string> = {}
  for (const row of form.modelRatios) {
    const m = row.model.trim()
    const r = row.ratio.trim()
    if (m && r) ratios[m] = r
  }
  return {
    expected_version: detail.value?.config.version ?? 0,
    recharge_price_cny: form.rechargePrice.trim(),
    fallback_upstream_ratio: form.fallbackRatio.trim(),
    model_price_ratios: Object.keys(ratios).length
      ? JSON.stringify(ratios)
      : '{}',
    exempt: form.exempt,
    target_margin_percent: form.targetMargin.trim(),
    buffer_percent: form.buffer.trim(),
    enforce_mode: form.enforceMode,
    all_fail_policy: form.allFailPolicy,
  }
}

async function submit(force = false, preset?: ChannelProfitUpdateInput) {
  if (!props.canWrite || !detail.value || validationError.value) return
  const input = preset ?? buildInput()
  saving.value = true
  saveError.value = ''
  try {
    const saved = await profitControlApi.saveChannelConfig(
      props.channelId,
      input,
      force
    )
    applyDetail(saved)
    toast.success(t('channelCard.saved'))
    emit('saved', saved.verdict)
  } catch (cause) {
    const warnings = extractMarginFloorWarnings(cause)
    if (warnings) {
      pendingMarginConfirm.value = { warnings, input }
      return
    }
    if (isProfitControlConflict(cause)) {
      hasConflict.value = true
      conflictVersion.value = null
      const channelId = props.channelId
      void profitControlApi
        .getChannelDetail(channelId)
        .then((latest) => {
          if (props.channelId === channelId && hasConflict.value) {
            conflictVersion.value = latest.config.version
          }
        })
        .catch(() => {
          /* conflict banner falls back to conflictUnknown */
        })
      return
    }
    saveError.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    saving.value = false
  }
}

function confirmForceSave() {
  const pending = pendingMarginConfirm.value
  pendingMarginConfirm.value = null
  if (pending) void submit(true, pending.input)
}

function addModelRow() {
  form.modelRatios.push({ model: '', ratio: '' })
}

function removeModelRow(index: number) {
  form.modelRatios.splice(index, 1)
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
  return t('channelCard.rechargeInheritGlobal', {
    price: detail.value.global_default_recharge_price_cny || '0',
  })
})

defineExpose({ reload: load })
</script>

<template>
  <section
    data-channel-profit-card
    class="space-y-3 rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-3.5 text-sm"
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
      <SkeletonBlock rounded="md" class="h-9" />
      <SkeletonBlock rounded="md" class="h-9" />
    </div>

    <div
      v-else-if="loadError"
      role="alert"
      class="flex items-center justify-between gap-2 rounded-lg bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
    >
      <span>{{ loadError }}</span>
      <ConsoleButton size="sm" variant="secondary" @click="load">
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
          <p v-else-if="detail.verdict.basis.unknown_reason">
            {{
              t(
                `matrix.unknownReasons.${detail.verdict.basis.unknown_reason}`,
                detail.verdict.basis.unknown_reason
              )
            }}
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

      <!-- Editable fields -->
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block">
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

        <label class="block">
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

        <label class="block">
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

        <label class="block">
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

        <label class="block">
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

        <label class="block">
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

      <!-- Per-model price ratios -->
      <div class="space-y-2">
        <div class="flex items-center justify-between gap-2">
          <div>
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
            @click="addModelRow"
          >
            <Plus :size="14" aria-hidden="true" />
            {{ t('channelCard.addModel') }}
          </ConsoleButton>
        </div>

        <div
          v-for="(row, index) in form.modelRatios"
          :key="index"
          class="flex items-center gap-2"
        >
          <TextInput
            v-model="row.model"
            class="min-w-0 flex-1"
            :placeholder="t('channelCard.modelPlaceholder')"
            :readonly="!canWrite || saving"
          />
          <TextInput
            v-model="row.ratio"
            class="w-28"
            inputmode="decimal"
            :placeholder="t('channelCard.ratioPlaceholder')"
            :readonly="!canWrite || saving"
          />
          <ConsoleButton
            v-if="canWrite"
            size="sm"
            variant="ghost"
            :aria-label="t('channelCard.removeModel')"
            :disabled="saving"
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
        <div>
          <p class="font-semibold">{{ t('conflictTitle') }}</p>
          <p class="mt-0.5">
            {{
              conflictVersion !== null
                ? t('conflictBody', { version: conflictVersion })
                : t('conflictUnknown')
            }}
          </p>
        </div>
        <ConsoleButton size="sm" variant="secondary" @click="load">
          {{ t('reload') }}
        </ConsoleButton>
      </div>
      <p
        v-if="validationError"
        role="alert"
        class="text-xs text-[var(--status-danger-text)]"
      >
        {{ validationError }}
      </p>
      <p
        v-if="saveError"
        role="alert"
        class="text-xs text-[var(--status-danger-text)]"
      >
        {{ saveError }}
      </p>

      <div v-if="canWrite" class="flex justify-end">
        <ConsoleButton
          size="sm"
          variant="primary"
          :loading="saving"
          :disabled="Boolean(validationError) || hasConflict || loading"
          data-channel-profit-save
          @click="submit(false)"
        >
          {{ t('channelCard.saveCost') }}
        </ConsoleButton>
      </div>
    </template>

    <ConfirmDialog
      :open="pendingMarginConfirm !== null"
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
      @confirm="confirmForceSave"
      @cancel="pendingMarginConfirm = null"
    />
  </section>
</template>
