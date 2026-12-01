<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, Plus, RefreshCw, Trash2, X } from 'lucide-vue-next'

import {
  metadataApi,
  type ModelSquareOrderConfig,
  type ModelSquareSortDays,
  type ModelSquareSortMetric,
  type ModelSquareSortMode,
  type ModelSquareUsage,
} from '@/api/adminManagement'
import { ApiError } from '@/api/types'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import ErrorBanner from '@/components/common/ErrorBanner.vue'
import IconButton from '@/components/common/IconButton.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import { useToast } from '@/composables/useToast'
import { modelSquareOrderMessages } from '@/i18n/modelSquareOrder'
import { compareModelUsage } from '@/utils/modelSquareOrder'

const PREVIEW_LIMIT = 10

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [] }>()

const { t, locale } = useI18n({
  useScope: 'local',
  messages: modelSquareOrderMessages,
})
const toast = useToast()

const optionsLoading = ref(false)
const optionsLoaded = ref(false)
const optionsError = ref('')
const savedConfig = ref<ModelSquareOrderConfig | undefined>(undefined)

const draft = ref<ModelSquareOrderConfig>({
  sort_mode: 'manual',
  sort_metric: 'tokens',
  sort_days: 7,
  sort_models: [],
})

const usageLoading = ref(false)
const usageError = ref('')
const usageRows = ref<ModelSquareUsage[]>([])
const searchQuery = ref('')
const saving = ref(false)
const saveError = ref('')

let optionsController: AbortController | undefined
let usageController: AbortController | undefined

const modes: readonly ModelSquareSortMode[] = ['manual', 'usage', 'mixed']
const metrics: readonly ModelSquareSortMetric[] = ['requests', 'tokens']
const dayChoices: readonly ModelSquareSortDays[] = [1, 7, 30]

const usesManualList = computed(
  () => draft.value.sort_mode === 'manual' || draft.value.sort_mode === 'mixed'
)
const usesUsage = computed(() => draft.value.sort_mode !== 'manual')

const usageByName = computed(
  () => new Map(usageRows.value.map((row) => [row.model_name, row]))
)

const availableToAdd = computed(() => {
  const selected = new Set(draft.value.sort_models)
  const query = searchQuery.value.trim().toLowerCase()
  return usageRows.value
    .filter((row) => !selected.has(row.model_name))
    .filter(
      (row) =>
        !query ||
        `${row.model_name} ${row.vendor_name ?? ''}`
          .toLowerCase()
          .includes(query)
    )
    .slice(0, 20)
})

const previewRows = computed(() => {
  const metric = draft.value.sort_metric
  const usageValue = (row: ModelSquareUsage) =>
    metric === 'requests' ? row.requests : row.tokens
  const sortedUsage = [...usageRows.value].sort((a, b) =>
    compareModelUsage(
      { name: a.model_name, usage: usageValue(a) },
      { name: b.model_name, usage: usageValue(b) }
    )
  )

  if (draft.value.sort_mode === 'usage') {
    return sortedUsage.slice(0, PREVIEW_LIMIT).map((row) => ({
      name: row.model_name,
      pinned: false,
      usage: usageValue(row),
    }))
  }

  const listedNames = new Set(usageRows.value.map((row) => row.model_name))
  const pinnedNames = draft.value.sort_models.filter(
    (name) => listedNames.size === 0 || listedNames.has(name)
  )
  const pinnedSet = new Set(pinnedNames)
  const pinnedItems = pinnedNames.map((name) => {
    const row = usageByName.value.get(name)
    return {
      name,
      pinned: true,
      usage: row ? usageValue(row) : 0,
    }
  })

  const remaining = sortedUsage
    .filter((row) => !pinnedSet.has(row.model_name))
    .map((row) => ({
      name: row.model_name,
      pinned: false,
      usage: usageValue(row),
    }))

  return [...pinnedItems, ...remaining].slice(0, PREVIEW_LIMIT)
})

function formatUsageCount(value: number): string {
  if (value <= 0) return t('noUsage')
  const formatted = new Intl.NumberFormat(locale.value, {
    notation: 'compact',
    maximumFractionDigits: 1,
  }).format(value)
  return draft.value.sort_metric === 'requests'
    ? t('usageRequests', { count: formatted })
    : t('usageTokens', { count: formatted })
}

function errorMessage(cause: unknown, fallback: string): string {
  if (cause instanceof ApiError && cause.message) return cause.message
  if (cause instanceof Error && cause.message) return cause.message
  return fallback
}

async function loadUsage(days: ModelSquareSortDays) {
  usageController?.abort()
  const controller = new AbortController()
  usageController = controller
  usageLoading.value = true
  usageError.value = ''
  try {
    const rows = await metadataApi.squareUsage(days, controller.signal)
    if (!controller.signal.aborted) {
      usageRows.value = rows
    }
  } catch (cause) {
    if (!controller.signal.aborted) {
      usageError.value = errorMessage(cause, t('loadUsageFailed'))
    }
  } finally {
    if (!controller.signal.aborted) {
      usageLoading.value = false
    }
  }
}

async function loadOptions() {
  optionsController?.abort()
  const controller = new AbortController()
  optionsController = controller
  optionsLoading.value = true
  optionsLoaded.value = false
  optionsError.value = ''
  saveError.value = ''
  try {
    const loaded = await metadataApi.getModelSquareOrder(controller.signal)
    if (controller.signal.aborted) return
    savedConfig.value = {
      ...loaded,
      sort_models: [...loaded.sort_models],
    }
    draft.value = {
      ...loaded,
      sort_models: [...loaded.sort_models],
    }
    optionsLoaded.value = true
    void loadUsage(loaded.sort_days)
  } catch (cause) {
    if (!controller.signal.aborted) {
      optionsError.value = errorMessage(cause, t('loadOptionsFailed'))
    }
  } finally {
    if (!controller.signal.aborted) {
      optionsLoading.value = false
    }
  }
}

function abortAll() {
  optionsController?.abort()
  usageController?.abort()
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      searchQuery.value = ''
      saveError.value = ''
      void loadOptions()
    } else {
      abortAll()
      optionsLoaded.value = false
      optionsLoading.value = false
      usageLoading.value = false
    }
  },
  { immediate: true }
)

watch(
  () => draft.value.sort_days,
  (days, prev) => {
    if (props.open && optionsLoaded.value && days !== prev) {
      void loadUsage(days)
    }
  }
)

onBeforeUnmount(abortAll)

function addModel(name: string) {
  const trimmed = name.trim()
  if (!trimmed || draft.value.sort_models.includes(trimmed)) return
  draft.value.sort_models = [...draft.value.sort_models, trimmed]
  searchQuery.value = ''
}

function addFromSearch() {
  const query = searchQuery.value.trim()
  if (!query) return
  const exact = availableToAdd.value.find((row) => row.model_name === query)
  addModel(exact ? exact.model_name : query)
}

function moveModel(index: number, delta: -1 | 1) {
  const target = index + delta
  if (target < 0 || target >= draft.value.sort_models.length) return
  const next = [...draft.value.sort_models]
  const [moved] = next.splice(index, 1)
  if (moved !== undefined) {
    next.splice(target, 0, moved)
    draft.value.sort_models = next
  }
}

function removeModel(name: string) {
  draft.value.sort_models = draft.value.sort_models.filter(
    (item) => item !== name
  )
}

function clearModels() {
  draft.value.sort_models = []
}

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (!optionsLoaded.value || saving.value) return
  saving.value = true
  saveError.value = ''
  try {
    await metadataApi.saveModelSquareOrder(draft.value, savedConfig.value)
    savedConfig.value = {
      ...draft.value,
      sort_models: [...draft.value.sort_models],
    }
    toast.success(t('saved'))
    emit('close')
  } catch (cause) {
    // A multi-key write may have partially succeeded; clear the diff baseline
    // so a retry writes all four keys consistently.
    savedConfig.value = undefined
    saveError.value = errorMessage(cause, t('saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <ConsoleModal :open="open" :title="t('title')" size="lg" @close="close">
    <div class="order-dialog" data-model-square-order-dialog>
      <p class="order-dialog-desc">{{ t('description') }}</p>

      <ErrorBanner v-if="optionsError" :message="optionsError">
        <template #action>
          <ConsoleButton
            variant="ghost"
            size="sm"
            :loading="optionsLoading"
            @click="loadOptions"
          >
            <RefreshCw :size="13" aria-hidden="true" />
            {{ t('retry') }}
          </ConsoleButton>
        </template>
      </ErrorBanner>

      <ErrorBanner v-if="saveError" :message="saveError" />

      <p v-if="optionsLoading" class="order-loading-hint">
        {{ t('loadingOptions') }}
      </p>

      <fieldset
        :disabled="!optionsLoaded || saving"
        class="order-fieldset"
        data-order-fieldset
      >
        <!-- Sort mode -->
        <div class="order-block">
          <div class="order-label">{{ t('sortMethod') }}</div>
          <div
            class="order-segment"
            role="radiogroup"
            :aria-label="t('sortMethod')"
          >
            <button
              v-for="mode in modes"
              :key="mode"
              type="button"
              role="radio"
              :aria-checked="draft.sort_mode === mode"
              class="order-segment-btn"
              :class="{ 'is-active': draft.sort_mode === mode }"
              @click="draft.sort_mode = mode"
            >
              {{ t(`modes.${mode}`) }}
            </button>
          </div>
        </div>

        <!-- Usage metric & period -->
        <div v-if="usesUsage" class="order-grid">
          <div class="order-block">
            <div class="order-label">{{ t('usageMetric') }}</div>
            <div
              class="order-segment"
              role="radiogroup"
              :aria-label="t('usageMetric')"
            >
              <button
                v-for="metric in metrics"
                :key="metric"
                type="button"
                role="radio"
                :aria-checked="draft.sort_metric === metric"
                class="order-segment-btn"
                :class="{ 'is-active': draft.sort_metric === metric }"
                @click="draft.sort_metric = metric"
              >
                {{ t(`metrics.${metric}`) }}
              </button>
            </div>
          </div>

          <div class="order-block">
            <div class="order-label">{{ t('usagePeriod') }}</div>
            <div
              class="order-segment"
              role="radiogroup"
              :aria-label="t('usagePeriod')"
            >
              <button
                v-for="days in dayChoices"
                :key="days"
                type="button"
                role="radio"
                :aria-checked="draft.sort_days === days"
                class="order-segment-btn"
                :class="{ 'is-active': draft.sort_days === days }"
                @click="draft.sort_days = days"
              >
                {{ t(`days.${days}`) }}
              </button>
            </div>
          </div>
        </div>

        <!-- Manual or pinned model list -->
        <div v-if="usesManualList" class="order-block">
          <div class="order-head">
            <div class="order-label">
              {{
                draft.sort_mode === 'mixed'
                  ? t('pinnedModels')
                  : t('manualModels')
              }}
            </div>
            <button
              v-if="draft.sort_models.length > 0"
              type="button"
              class="order-clear-btn"
              @click="clearModels"
            >
              <Trash2 :size="12" aria-hidden="true" />
              {{ t('clearAll') }}
            </button>
          </div>

          <div class="order-add-row">
            <SearchInput
              v-model="searchQuery"
              :placeholder="t('addModelPlaceholder')"
              class="flex-1"
              @keydown.enter.prevent="addFromSearch"
            />
            <ConsoleButton
              variant="secondary"
              size="sm"
              :disabled="!searchQuery.trim()"
              @click="addFromSearch"
            >
              <Plus :size="14" aria-hidden="true" />
              {{ t('add') }}
            </ConsoleButton>
          </div>

          <div
            v-if="availableToAdd.length > 0"
            class="order-suggestions"
            role="listbox"
          >
            <button
              v-for="row in availableToAdd"
              :key="row.model_name"
              type="button"
              role="option"
              class="order-suggestion-chip"
              @click="addModel(row.model_name)"
            >
              <Plus :size="11" aria-hidden="true" />
              <span>{{ row.model_name }}</span>
            </button>
          </div>

          <p v-if="draft.sort_models.length === 0" class="order-empty-hint">
            {{
              draft.sort_mode === 'mixed' ? t('emptyPinned') : t('emptyManual')
            }}
          </p>

          <ol v-else class="order-list" data-order-selected-list>
            <li
              v-for="(name, index) in draft.sort_models"
              :key="name"
              class="order-list-row"
            >
              <span class="order-rank">{{ index + 1 }}</span>
              <span class="order-name">{{ name }}</span>
              <div class="order-row-actions">
                <IconButton
                  :label="t('moveUp', { name })"
                  :disabled="index === 0"
                  @click="moveModel(index, -1)"
                >
                  <ArrowUp :size="13" aria-hidden="true" />
                </IconButton>
                <IconButton
                  :label="t('moveDown', { name })"
                  :disabled="index === draft.sort_models.length - 1"
                  @click="moveModel(index, 1)"
                >
                  <ArrowDown :size="13" aria-hidden="true" />
                </IconButton>
                <IconButton
                  :label="t('remove', { name })"
                  @click="removeModel(name)"
                >
                  <X :size="13" aria-hidden="true" />
                </IconButton>
              </div>
            </li>
          </ol>
        </div>

        <!-- Usage preview -->
        <div v-if="usesUsage" class="order-block">
          <div class="order-head">
            <div class="order-label">
              {{ t('previewTitle', { count: PREVIEW_LIMIT }) }}
            </div>
            <span v-if="usageLoading" class="order-loading-inline">
              {{ t('loadingUsage') }}
            </span>
          </div>

          <ErrorBanner v-if="usageError" :message="usageError">
            <template #action>
              <ConsoleButton
                variant="ghost"
                size="sm"
                :loading="usageLoading"
                @click="loadUsage(draft.sort_days)"
              >
                <RefreshCw :size="13" aria-hidden="true" />
                {{ t('retry') }}
              </ConsoleButton>
            </template>
          </ErrorBanner>

          <p
            v-else-if="!usageLoading && previewRows.length === 0"
            class="order-empty-hint"
          >
            {{ t('previewEmpty') }}
          </p>

          <ol v-else class="order-preview-list" data-order-preview-list>
            <li
              v-for="(item, index) in previewRows"
              :key="item.name"
              class="order-preview-row"
            >
              <span class="order-rank">{{ index + 1 }}</span>
              <span class="order-name">{{ item.name }}</span>
              <span v-if="item.pinned" class="order-pinned-badge">
                {{ t('pinnedBadge') }}
              </span>
              <span class="order-usage-text">
                {{ formatUsageCount(item.usage) }}
              </span>
            </li>
          </ol>
        </div>
      </fieldset>
    </div>

    <template #footer>
      <div class="order-footer">
        <ConsoleButton variant="secondary" :disabled="saving" @click="close">
          {{ t('cancel') }}
        </ConsoleButton>
        <ConsoleButton
          :loading="saving"
          :disabled="!optionsLoaded"
          @click="save"
        >
          {{ t('save') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>

<style scoped>
.order-dialog {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.order-dialog-desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.order-loading-hint,
.order-loading-inline {
  margin: 0;
  font-size: 12px;
  color: var(--text-tertiary);
}

.order-fieldset {
  margin: 0;
  padding: 0;
  border: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.order-fieldset:disabled {
  opacity: 0.6;
}

.order-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

@media (max-width: 640px) {
  .order-grid {
    grid-template-columns: 1fr;
  }
}

.order-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.order-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.order-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.order-segment {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 4px;
  padding: 3px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-muted);
}

.order-segment-btn {
  flex: 1 1 auto;
  padding: 6px 10px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition:
    background-color 0.15s ease,
    color 0.15s ease;
}

.order-segment-btn.is-active {
  background: var(--surface-solid);
  color: var(--text-primary);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.08);
}

.order-add-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.order-clear-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 12px;
  cursor: pointer;
}

.order-clear-btn:hover {
  color: var(--text-primary);
  background: var(--surface-hover);
}

.order-suggestions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  max-height: 92px;
  overflow-y: auto;
  padding: 2px 0;
}

.order-suggestion-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-solid);
  color: var(--text-secondary);
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 11px;
  cursor: pointer;
}

.order-suggestion-chip:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
  background: var(--surface-hover);
}

.order-empty-hint {
  margin: 0;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px dashed var(--border-subtle);
  font-size: 12px;
  color: var(--text-tertiary);
  text-align: center;
}

.order-list,
.order-preview-list {
  margin: 0;
  padding: 0;
  list-style: none;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--surface-solid);
  overflow: hidden;
}

.order-list-row,
.order-preview-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
}

.order-list-row + .order-list-row,
.order-preview-row + .order-preview-row {
  border-top: 1px solid var(--border-subtle);
}

.order-rank {
  width: 22px;
  height: 22px;
  border-radius: 6px;
  background: var(--surface-muted);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.order-name {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 12px;
  color: var(--text-primary);
}

.order-row-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.order-pinned-badge {
  padding: 1px 6px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-muted);
  font-size: 11px;
  color: var(--text-secondary);
  flex-shrink: 0;
}

.order-usage-text {
  font-size: 12px;
  color: var(--text-tertiary);
  flex-shrink: 0;
}

.order-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
