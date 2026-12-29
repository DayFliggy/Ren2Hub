<script setup lang="ts">
import { ArrowRight, Plus, Wand2, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import ConsoleButton from '@/components/common/ConsoleButton.vue'
import { useToast } from '@/composables/useToast'
import {
  applyBatchModelRedirect,
  detectModelMappingCycle,
  findMissingMappingModels,
  splitModelCsv,
  type BatchRedirectMode,
} from '@/utils/channelModelMapping'
import { parseModelMapping, type ModelMappingRow } from '@/utils/modelMapping'

const props = withDefaults(
  defineProps<{
    disabled?: boolean
    inputName?: string
  }>(),
  {
    disabled: false,
    inputName: 'admin-channel-model-mapping',
  }
)

const models = defineModel<string>('models', { required: true })
const mapping = defineModel<string>('mapping', { required: true })

const { t } = useI18n()
const toast = useToast()

const mappingRows = ref<ModelMappingRow[]>([])
const tab = ref<'visual' | 'json'>('visual')
const batchOpen = ref(false)
const batchMode = ref<BatchRedirectMode>('add_prefix')
const batchPrefix = ref('')

// Track the exact JSON text this editor last emitted so our own writes never
// trigger an external reset that destroys in-progress visual draft rows.
let lastEmittedMapping: string | null = null

const visualDraftError = computed(() => {
  if (tab.value !== 'visual') return ''
  const seen = new Set<string>()
  const mapObj: Record<string, string> = {}
  for (const row of mappingRows.value) {
    const from = row.from.trim()
    const to = row.to.trim()
    if (!from && !to) continue
    if (!from) return t('channels.modelMappingEmptySource')
    if (!to) return t('channels.modelMappingEmptyTarget', { key: from })
    if (seen.has(from))
      return t('channels.modelMappingDuplicateKey', { key: from })
    seen.add(from)
    mapObj[from] = to
  }
  const cycle = detectModelMappingCycle(mapObj)
  if (cycle) {
    return t('channels.modelMappingCycleError', { cycle: cycle.join(' → ') })
  }
  return ''
})

const jsonError = computed(() => {
  if (tab.value !== 'json') return ''
  const parsed = parseModelMapping(mapping.value)
  if (!parsed.ok) {
    return t(parsed.error.key, parsed.error.params ?? {})
  }
  const mapObj: Record<string, string> = {}
  for (const row of parsed.rows) {
    if (row.from.trim()) mapObj[row.from.trim()] = row.to.trim()
  }
  const cycle = detectModelMappingCycle(mapObj)
  if (cycle) {
    return t('channels.modelMappingCycleError', { cycle: cycle.join(' → ') })
  }
  return ''
})

const mappingError = computed(() =>
  tab.value === 'visual' ? visualDraftError.value : jsonError.value
)

function serializeVisualRows(): string {
  const obj: Record<string, string> = {}
  for (const row of mappingRows.value) {
    const from = row.from.trim()
    if (from) obj[from] = row.to.trim()
  }
  return Object.keys(obj).length ? JSON.stringify(obj, null, 2) : ''
}

const effectiveMappingText = computed(() => {
  if (tab.value === 'json') return mapping.value
  if (visualDraftError.value) return ''
  return serializeVisualRows()
})

const missingModels = computed(() =>
  findMissingMappingModels(models.value, effectiveMappingText.value)
)

function syncFromExternal(text: string) {
  const parsed = parseModelMapping(text)
  if (parsed.ok) {
    mappingRows.value = parsed.rows.map((row) => ({ ...row }))
    if (!text.trim() && tab.value === 'json') return
  } else {
    mappingRows.value = []
    tab.value = 'json'
  }
}

watch(
  () => mapping.value,
  (next) => {
    if (next === lastEmittedMapping) return
    lastEmittedMapping = next
    syncFromExternal(next)
  },
  { immediate: true }
)

function commitVisualRows(): boolean {
  if (visualDraftError.value) return false
  const next = serializeVisualRows()
  lastEmittedMapping = next
  mapping.value = next
  return true
}

function syncRowsFromJson(): boolean {
  const parsed = parseModelMapping(mapping.value)
  if (!parsed.ok) return false
  mappingRows.value = parsed.rows.map((row) => ({ ...row }))
  return true
}

function addMappingRow() {
  if (props.disabled) return
  mappingRows.value.push({ from: '', to: '' })
  if (tab.value !== 'visual') tab.value = 'visual'
}

function removeMappingRow(index: number) {
  if (props.disabled) return
  mappingRows.value.splice(index, 1)
  if (!visualDraftError.value) {
    commitVisualRows()
  }
}

function onSwitchToVisual() {
  if (syncRowsFromJson()) tab.value = 'visual'
}

function onSwitchToJson() {
  if (tab.value === 'visual') {
    if (visualDraftError.value) return
    commitVisualRows()
  }
  tab.value = 'json'
}

function appendMissingModels() {
  if (props.disabled || missingModels.value.length === 0) return
  const current = splitModelCsv(models.value)
  const merged = [...new Set([...current, ...missingModels.value])]
  models.value = merged.join(',')
}

function runBatchRedirect() {
  if (props.disabled) return
  if (tab.value === 'visual') {
    if (!commitVisualRows()) return
  }
  const result = applyBatchModelRedirect(
    models.value,
    mapping.value,
    batchMode.value,
    batchPrefix.value
  )
  if (result.addedCount === 0) {
    if (result.cycleCount > 0 || result.conflictCount > 0) {
      toast.warning(
        t('channels.batchRedirectSkippedOnly', {
          conflicts: result.conflictCount,
          cycles: result.cycleCount,
        })
      )
    } else {
      toast.info(t('channels.batchRedirectNoMatch'))
    }
    return
  }
  models.value = result.models
  lastEmittedMapping = result.modelMapping
  mapping.value = result.modelMapping
  syncFromExternal(result.modelMapping)
  if (result.conflictCount > 0 || result.cycleCount > 0) {
    toast.warning(
      t('channels.batchRedirectPartial', {
        count: result.addedCount,
        conflicts: result.conflictCount,
        cycles: result.cycleCount,
      })
    )
  } else {
    toast.success(
      t('channels.batchRedirectApplied', { count: result.addedCount })
    )
  }
}

function resetTabForValue(text: string) {
  lastEmittedMapping = text
  const parsed = parseModelMapping(text)
  mappingRows.value = parsed.ok ? parsed.rows.map((row) => ({ ...row })) : []
  tab.value = parsed.ok ? 'visual' : 'json'
  batchOpen.value = false
  batchPrefix.value = ''
}

defineExpose({
  syncJsonFromRows: () => {
    if (tab.value === 'visual') return commitVisualRows()
    return !jsonError.value
  },
  resetTabForValue,
  appendMissingModels,
  hasError: computed(() => Boolean(mappingError.value)),
  missingModels,
})
</script>

<template>
  <div>
    <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
      <div class="min-w-0">
        <p class="text-sm font-medium text-[var(--text-secondary)]">
          {{ t('channels.modelMapping') }}
        </p>
        <p class="text-xs text-[var(--text-tertiary)]">
          {{ t('channels.modelMappingDesc') }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          class="inline-flex min-h-11 items-center gap-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring disabled:opacity-45 lg:min-h-8 pointer-coarse:min-h-11"
          :disabled="disabled || Boolean(mappingError)"
          :aria-expanded="batchOpen"
          data-batch-redirect-toggle
          @click="batchOpen = !batchOpen"
        >
          <Wand2 :size="12" aria-hidden="true" />
          {{ t('channels.batchRedirect') }}
        </button>
        <div class="flex gap-1 rounded-lg bg-[var(--surface-hover)] p-0.5">
          <button
            type="button"
            class="min-h-11 rounded-md px-2.5 py-1 text-xs font-medium transition-colors lg:min-h-8 pointer-coarse:min-h-11"
            :class="
              tab === 'visual'
                ? 'bg-[var(--surface-solid)] text-[var(--text-primary)] shadow-xs'
                : 'text-[var(--text-tertiary)]'
            "
            @click="onSwitchToVisual"
          >
            {{ t('channels.modelMappingVisual') }}
          </button>
          <button
            type="button"
            class="min-h-11 rounded-md px-2.5 py-1 text-xs font-medium transition-colors lg:min-h-8 pointer-coarse:min-h-11"
            :class="
              tab === 'json'
                ? 'bg-[var(--surface-solid)] text-[var(--text-primary)] shadow-xs'
                : 'text-[var(--text-tertiary)]'
            "
            @click="onSwitchToJson"
          >
            {{ t('channels.modelMappingJson') }}
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="batchOpen"
      data-batch-redirect-panel
      class="mb-3 grid grid-cols-1 gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] p-3 sm:grid-cols-[auto_minmax(0,1fr)_auto] sm:items-center"
    >
      <select
        v-model="batchMode"
        :disabled="disabled"
        :aria-label="t('channels.batchRedirect')"
        class="console-input h-10 w-full px-2.5 text-xs focus-ring sm:w-auto"
      >
        <option value="add_prefix">
          {{ t('channels.batchRedirectAddPrefix') }}
        </option>
        <option value="strip_prefix">
          {{ t('channels.batchRedirectStripPrefix') }}
        </option>
      </select>
      <input
        v-model="batchPrefix"
        type="text"
        :disabled="disabled"
        name="batch-redirect-prefix"
        :placeholder="t('channels.batchRedirectPrefixPlaceholder')"
        class="console-input h-10 w-full min-w-0 px-2.5 font-mono text-xs focus-ring"
      />
      <ConsoleButton
        size="sm"
        class="min-h-11 w-full sm:min-h-10 sm:w-auto"
        :disabled="disabled || !batchPrefix.trim()"
        data-apply-batch-redirect
        @click="runBatchRedirect"
      >
        <Plus :size="13" aria-hidden="true" />
        {{ t('channels.batchRedirectApply') }}
      </ConsoleButton>
    </div>

    <template v-if="tab === 'visual'">
      <div class="space-y-2">
        <p
          v-if="mappingRows.length === 0"
          class="rounded-xl border [border-style:var(--row-divider-style)] border-[var(--border-subtle)] px-3 py-3 text-center text-xs text-[var(--text-tertiary)]"
        >
          {{ t('channels.modelMappingEmpty') }}
        </p>
        <div
          v-for="(row, index) in mappingRows"
          :key="index"
          class="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] items-center gap-1.5"
        >
          <input
            v-model="row.from"
            type="text"
            :disabled="disabled"
            class="console-input h-10 w-full min-w-0 px-3 text-xs focus-ring"
            placeholder="gpt-4"
            :aria-label="t('channels.modelMapping')"
          />
          <ArrowRight
            :size="14"
            class="shrink-0 text-[var(--text-tertiary)]"
            aria-hidden="true"
          />
          <input
            v-model="row.to"
            type="text"
            :disabled="disabled"
            class="console-input h-10 w-full min-w-0 px-3 text-xs focus-ring"
            placeholder="gpt-4-turbo"
            :aria-label="t('channels.modelMapping')"
          />
          <button
            type="button"
            :disabled="disabled"
            :aria-label="t('common.delete')"
            class="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center rounded-lg text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--status-danger)] focus-ring disabled:opacity-45 lg:min-h-8 lg:min-w-8 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
            @click="removeMappingRow(index)"
          >
            <X :size="14" aria-hidden="true" />
          </button>
        </div>
      </div>
      <p
        v-if="visualDraftError"
        :id="`${inputName}-error`"
        role="alert"
        class="mt-1.5 text-xs text-[var(--status-danger-text)]"
      >
        {{ visualDraftError }}
      </p>
      <button
        type="button"
        :disabled="disabled"
        class="mt-2 min-h-11 w-full rounded-xl border [border-style:var(--row-divider-style)] border-[var(--border-subtle)] py-2 text-sm text-[var(--text-tertiary)] transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-secondary)] focus-ring disabled:opacity-45 lg:min-h-9 pointer-coarse:min-h-11"
        @click="addMappingRow"
      >
        {{ t('channels.addMapping') }}
      </button>
    </template>

    <template v-else>
      <textarea
        v-model="mapping"
        :name="inputName"
        :disabled="disabled"
        rows="5"
        class="console-input min-h-[5.5rem] w-full resize-y px-3 py-2 font-mono text-xs focus-ring"
        placeholder='{"gpt-4": "gpt-4-turbo"}'
        :aria-label="t('channels.modelMapping')"
        :aria-invalid="mappingError ? 'true' : undefined"
        :aria-describedby="mappingError ? `${inputName}-error` : undefined"
        @blur="syncRowsFromJson"
      />
      <p
        v-if="mappingError"
        :id="`${inputName}-error`"
        role="alert"
        class="mt-1 text-xs text-[var(--status-danger-text)]"
      >
        {{ mappingError }}
      </p>
    </template>

    <div
      v-if="missingModels.length > 0 && !mappingError"
      role="status"
      data-missing-mapping-models
      class="mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--status-warning)] bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
    >
      <span class="min-w-0 break-words">
        {{
          t('channels.missingMappingModelsWarning', {
            models: missingModels.join(', '),
          })
        }}
      </span>
      <button
        type="button"
        :disabled="disabled"
        data-append-missing-mapping-models
        class="inline-flex min-h-11 shrink-0 items-center rounded-md border border-current px-2.5 py-1 text-xs font-medium transition-colors hover:bg-[var(--state-hover-layer)] focus-ring disabled:opacity-45 lg:min-h-8 pointer-coarse:min-h-11"
        @click="appendMissingModels"
      >
        {{ t('channels.appendMissingMappingModels') }}
      </button>
    </div>
  </div>
</template>
