<script setup lang="ts">
import { Copy, Plus, RefreshCw, Trash2, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import { metadataApi, type PrefillGroup } from '@/api/adminManagement'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import { useToast } from '@/composables/useToast'
import { useAuthStore } from '@/stores/auth'
import { appendModelNames } from '@/utils/modelEndpoints'

const props = withDefaults(
  defineProps<{
    label?: string
    hint?: string
    placeholder?: string
    inputName?: string
    disabled?: boolean
    showPrefill?: boolean
  }>(),
  {
    label: '',
    hint: '',
    placeholder: '',
    inputName: 'channel-models',
    disabled: false,
    showPrefill: true,
  }
)

const model = defineModel<string>({ default: '' })

const { t } = useI18n()
const auth = useAuthStore()
const toast = useToast()
const inputId = useId()
const prefillSelectId = useId()

const draft = ref('')
const prefillGroups = ref<PrefillGroup[]>([])
const prefillId = ref('')
const prefillLoading = ref(false)
const prefillError = ref('')
let prefillController: AbortController | null = null

const canUsePrefill = computed(() => props.showPrefill && auth.isAdmin)

const tags = computed(() =>
  model.value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
)

function parseModelList(raw: string): string[] {
  return raw
    .split(/[\n,;]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function addModels(raw: string) {
  if (props.disabled) return
  const incoming = parseModelList(raw)
  if (!incoming.length) return
  model.value = appendModelNames(tags.value, incoming).join(',')
  draft.value = ''
}

function removeTag(tag: string) {
  if (props.disabled) return
  model.value = tags.value.filter((item) => item !== tag).join(',')
}

function commitDraft() {
  if (draft.value.trim()) addModels(draft.value)
}

function onKeydown(event: KeyboardEvent) {
  if (event.isComposing || props.disabled) return
  if ((event.key === 'Enter' || event.key === ',') && draft.value.trim()) {
    event.preventDefault()
    addModels(draft.value)
    return
  }
  if (event.key === 'Backspace' && !draft.value && tags.value.length) {
    removeTag(tags.value[tags.value.length - 1]!)
  }
}

function onPaste(event: ClipboardEvent) {
  if (props.disabled) return
  const text = event.clipboardData?.getData('text') ?? ''
  if (!/[\n,;]/.test(text)) return
  event.preventDefault()
  const input = event.target as HTMLInputElement | null
  const start = input?.selectionStart ?? draft.value.length
  const end = input?.selectionEnd ?? draft.value.length
  const combined = draft.value.slice(0, start) + text + draft.value.slice(end)
  addModels(combined)
}

async function copyAll() {
  if (!tags.value.length) return
  try {
    await navigator.clipboard.writeText(tags.value.join(','))
    toast.success(t('channels.modelsCopied'))
  } catch {
    toast.error(t('common.copyFailed'))
  }
}

function clearAll() {
  if (props.disabled) return
  model.value = ''
  draft.value = ''
}

async function loadPrefillGroups() {
  prefillController?.abort()
  if (!canUsePrefill.value) return
  const controller = new AbortController()
  prefillController = controller
  prefillLoading.value = true
  prefillError.value = ''
  try {
    const rows = await metadataApi.groups(controller.signal, 'model')
    if (!controller.signal.aborted) {
      prefillGroups.value = rows.filter((row) => row.type === 'model')
    }
  } catch (cause) {
    if (!controller.signal.aborted) {
      prefillError.value =
        cause instanceof Error ? cause.message : String(cause)
    }
  } finally {
    if (prefillController === controller) prefillLoading.value = false
  }
}

function appendPrefillGroup() {
  if (props.disabled) return
  const group = prefillGroups.value.find(
    (row) => row.id === Number(prefillId.value)
  )
  if (!group || group.type !== 'model') return
  model.value = appendModelNames(tags.value, group.items).join(',')
}

onMounted(() => {
  if (canUsePrefill.value) void loadPrefillGroups()
})

onBeforeUnmount(() => {
  prefillController?.abort()
})

defineExpose({ commitDraft })
</script>

<template>
  <div class="space-y-2.5" data-channel-models-input>
    <div class="flex items-center justify-between gap-2">
      <label
        v-if="label"
        :for="inputId"
        class="text-sm font-medium text-[var(--text-secondary)]"
      >
        {{ label }}
      </label>
      <span
        class="ml-auto text-xs tabular-nums text-[var(--text-tertiary)]"
        data-channel-models-count
      >
        {{ t('channels.modelsSelectedCount', { count: tags.length }) }}
      </span>
    </div>

    <div
      class="flex min-h-11 flex-wrap items-center gap-1.5 rounded-xl border border-[var(--border-default)] bg-[var(--surface-solid)] px-3 py-2 transition-colors focus-within:border-[var(--accent)]"
      :class="{ 'opacity-60': disabled }"
    >
      <span
        v-for="tag in tags"
        :key="tag"
        data-channel-model-chip
        class="inline-flex max-w-full items-center gap-1 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-muted)] py-0.5 pl-2 pr-1 font-mono text-xs font-medium text-[var(--text-primary)]"
      >
        <span class="min-w-0 truncate">{{ tag }}</span>
        <button
          type="button"
          :disabled="disabled"
          :aria-label="t('channels.removeModel', { model: tag })"
          data-channel-model-remove
          class="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center rounded-sm text-[var(--text-tertiary)] transition-colors hover:text-[var(--text-primary)] focus-ring disabled:cursor-not-allowed lg:min-h-5 lg:min-w-5 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
          @click="removeTag(tag)"
        >
          <X :size="12" aria-hidden="true" />
        </button>
      </span>
      <input
        :id="inputId"
        v-model="draft"
        :name="inputName"
        type="text"
        :disabled="disabled"
        autocomplete="off"
        spellcheck="false"
        class="min-w-[9rem] flex-1 bg-transparent text-sm text-[var(--text-primary)] outline-hidden placeholder:text-[var(--text-tertiary)]"
        :placeholder="tags.length ? '' : placeholder"
        @keydown="onKeydown"
        @paste="onPaste"
        @blur="commitDraft"
      />
    </div>

    <p v-if="hint" class="text-xs text-[var(--text-tertiary)]">
      {{ hint }}
    </p>

    <div
      v-if="
        canUsePrefill &&
        (prefillLoading || prefillGroups.length || prefillError)
      "
      class="space-y-1.5"
      data-channel-models-prefill
    >
      <label
        :for="prefillSelectId"
        class="block text-xs font-medium text-[var(--text-tertiary)]"
      >
        {{ t('channels.prefillGroups') }}
      </label>
      <div class="flex flex-wrap items-center gap-2">
        <select
          :id="prefillSelectId"
          v-model="prefillId"
          :disabled="disabled || prefillLoading || !prefillGroups.length"
          class="console-input h-11 min-w-0 flex-1 text-xs lg:h-9 pointer-coarse:h-11"
        >
          <option value="">
            {{
              prefillLoading
                ? t('common.loading')
                : t('channels.selectPrefillGroup')
            }}
          </option>
          <option
            v-for="group in prefillGroups"
            :key="group.id"
            :value="String(group.id)"
          >
            {{ group.name }}
          </option>
        </select>
        <ConsoleButton
          variant="secondary"
          size="sm"
          :disabled="disabled || !prefillId || prefillLoading"
          data-channel-models-prefill-append
          @click="appendPrefillGroup"
        >
          <Plus :size="13" aria-hidden="true" />
          {{ t('channels.appendPrefillGroup') }}
        </ConsoleButton>
        <ConsoleButton
          v-if="prefillError"
          variant="ghost"
          size="sm"
          :loading="prefillLoading"
          @click="loadPrefillGroups"
        >
          <RefreshCw :size="13" aria-hidden="true" />
          {{ t('common.retry') }}
        </ConsoleButton>
      </div>
      <p
        v-if="prefillError"
        role="alert"
        class="text-xs text-[var(--status-danger-text)]"
      >
        {{ prefillError }}
      </p>
    </div>

    <div class="flex flex-wrap items-center gap-1.5">
      <slot name="actions" />
      <button
        type="button"
        class="inline-flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring disabled:cursor-not-allowed disabled:opacity-45 lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
        :disabled="disabled || tags.length === 0"
        data-channel-models-copy
        @click="copyAll"
      >
        <Copy :size="12" aria-hidden="true" />
        {{ t('channels.quickCopyAll') }}
      </button>
      <button
        type="button"
        class="inline-flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring disabled:cursor-not-allowed disabled:opacity-45 lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
        :disabled="disabled || tags.length === 0"
        data-channel-models-clear
        @click="clearAll"
      >
        <Trash2 :size="12" aria-hidden="true" />
        {{ t('channels.quickClearAll') }}
      </button>
    </div>
  </div>
</template>
