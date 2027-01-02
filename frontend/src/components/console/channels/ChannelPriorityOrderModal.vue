<script setup lang="ts">
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Equal,
  GripVertical,
  LoaderCircle,
  RefreshCw,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useToast } from '@/composables/useToast'
import {
  type ChannelPriorityChange,
  type ChannelPriorityItem,
  type ChannelPriorityPosition,
  fetchChannelPriorityOrder,
  isChannelPriorityConflictError,
  reorderChannelPriority,
  sortChannelPriorityItems,
} from '@/features/channels/lib/channel-priority-order'
import type { AdminChannel } from '@/types/console'

const props = defineProps<{
  open: boolean
  channels: AdminChannel[]
  canWrite: boolean
  canMutate: boolean
}>()

const emit = defineEmits<{
  close: []
  reordered: []
}>()

const { t } = useI18n()
const toast = useToast()

const loading = ref(false)
const previewing = ref(false)
const committing = ref(false)
const error = ref('')
const conflict = ref(false)
const revision = ref('')
const items = ref<ChannelPriorityItem[]>([])

const draggedId = ref<number | null>(null)
const dropTarget = ref<{
  id: number
  position: ChannelPriorityPosition
} | null>(null)

const mobileSourceId = ref<number | null>(null)
const mobileTargetId = ref<number | null>(null)
const mobilePosition = ref<ChannelPriorityPosition>('before')

const pendingPreview = ref<{
  revision: string
  id: number
  targetId: number
  position: ChannelPriorityPosition
  changes: ChannelPriorityChange[]
  nextItems: ChannelPriorityItem[]
} | null>(null)

let controller: AbortController | null = null
let previewController: AbortController | null = null
let sessionEpoch = 0

const channelMap = computed(() => {
  const map = new Map<number, AdminChannel>()
  for (const channel of props.channels) map.set(channel.id, channel)
  return map
})

const sortedItems = computed(() => sortChannelPriorityItems(items.value))

const canEdit = computed(
  () => props.canWrite && props.canMutate && !loading.value && !committing.value
)

function labelFor(id: number): string {
  const channel = channelMap.value.get(id)
  return channel ? `#${id} ${channel.name}` : `#${id}`
}

function formatPriority(value: number | null): string {
  return String(value ?? 0)
}

function cancelPendingPreviewRequest() {
  previewController?.abort()
  previewController = null
  previewing.value = false
}

async function loadOrder() {
  sessionEpoch += 1
  const epoch = sessionEpoch
  controller?.abort()
  cancelPendingPreviewRequest()
  const active = new AbortController()
  controller = active
  loading.value = true
  error.value = ''
  conflict.value = false
  pendingPreview.value = null
  try {
    const snapshot = await fetchChannelPriorityOrder(active.signal)
    if (active.signal.aborted || epoch !== sessionEpoch || !props.open) return
    revision.value = snapshot.revision
    items.value = snapshot.items
    const sorted = sortChannelPriorityItems(snapshot.items)
    if (
      sorted.length >= 2 &&
      (mobileSourceId.value === null ||
        !sorted.some((item) => item.id === mobileSourceId.value))
    ) {
      mobileSourceId.value = sorted[0]!.id
      mobileTargetId.value = sorted[1]!.id
    }
  } catch (cause) {
    if (active.signal.aborted || epoch !== sessionEpoch || !props.open) return
    error.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (controller === active) {
      controller = null
      loading.value = false
    }
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      void loadOrder()
    } else {
      sessionEpoch += 1
      controller?.abort()
      controller = null
      loading.value = false
      cancelPendingPreviewRequest()
      pendingPreview.value = null
      draggedId.value = null
      dropTarget.value = null
      conflict.value = false
      error.value = ''
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  sessionEpoch += 1
  controller?.abort()
  controller = null
  cancelPendingPreviewRequest()
})

async function requestPreview(
  id: number,
  targetId: number,
  position: ChannelPriorityPosition
) {
  if (
    !canEdit.value ||
    previewing.value ||
    committing.value ||
    id === targetId ||
    !revision.value
  )
    return
  const epoch = sessionEpoch
  const expectedRevision = revision.value
  cancelPendingPreviewRequest()
  const active = new AbortController()
  previewController = active
  previewing.value = true
  error.value = ''
  conflict.value = false
  try {
    const result = await reorderChannelPriority(
      {
        revision: expectedRevision,
        id,
        target_id: targetId,
        position,
        preview: true,
      },
      active.signal
    )
    if (
      active.signal.aborted ||
      epoch !== sessionEpoch ||
      !props.open ||
      revision.value !== expectedRevision
    ) {
      return
    }
    if (result.changes.length === 0) {
      pendingPreview.value = null
      toast.info(t('channels.priorityReorderNoChange'))
      return
    }
    pendingPreview.value = {
      revision: expectedRevision,
      id,
      targetId,
      position,
      changes: result.changes,
      nextItems: result.items,
    }
  } catch (cause) {
    if (
      active.signal.aborted ||
      epoch !== sessionEpoch ||
      !props.open ||
      revision.value !== expectedRevision
    ) {
      return
    }
    pendingPreview.value = null
    if (isChannelPriorityConflictError(cause)) {
      conflict.value = true
      error.value = t('channels.priorityConflict')
    } else {
      error.value = cause instanceof Error ? cause.message : String(cause)
    }
  } finally {
    if (previewController === active) {
      previewController = null
      previewing.value = false
    }
  }
}

async function confirmPreview() {
  const preview = pendingPreview.value
  if (!preview || !canEdit.value || committing.value || !revision.value) return
  if (preview.revision !== revision.value) {
    pendingPreview.value = null
    return
  }
  const epoch = sessionEpoch
  committing.value = true
  error.value = ''
  conflict.value = false
  try {
    const result = await reorderChannelPriority({
      revision: preview.revision,
      id: preview.id,
      target_id: preview.targetId,
      position: preview.position,
      preview: false,
    })
    if (epoch !== sessionEpoch || !props.open) return
    revision.value = result.revision
    items.value = result.items
    pendingPreview.value = null
    toast.success(t('channels.priorityReorderApplied'))
    emit('reordered')
  } catch (cause) {
    if (epoch !== sessionEpoch || !props.open) return
    pendingPreview.value = null
    if (isChannelPriorityConflictError(cause)) {
      conflict.value = true
      error.value = t('channels.priorityConflict')
    } else {
      error.value = cause instanceof Error ? cause.message : String(cause)
    }
  } finally {
    committing.value = false
  }
}

function moveByOffset(index: number, delta: -1 | 1) {
  const list = sortedItems.value
  const item = list[index]
  const target = list[index + delta]
  if (!item || !target) return
  void requestPreview(item.id, target.id, delta < 0 ? 'before' : 'after')
}

function onRowKeydown(event: KeyboardEvent, index: number) {
  if (!canEdit.value) return
  if (event.key === 'ArrowUp' && index > 0) {
    event.preventDefault()
    moveByOffset(index, -1)
  } else if (
    event.key === 'ArrowDown' &&
    index < sortedItems.value.length - 1
  ) {
    event.preventDefault()
    moveByOffset(index, 1)
  }
}

function onDragStart(event: DragEvent, id: number) {
  if (!canEdit.value) return
  draggedId.value = id
  event.dataTransfer?.setData('text/plain', String(id))
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function onDragOver(event: DragEvent, targetId: number) {
  if (
    !canEdit.value ||
    draggedId.value === null ||
    draggedId.value === targetId
  )
    return
  event.preventDefault()
  const row = event.currentTarget as HTMLElement | null
  if (!row) return
  const rect = row.getBoundingClientRect()
  const ratio = rect.height > 0 ? (event.clientY - rect.top) / rect.height : 0.5
  const position: ChannelPriorityPosition =
    ratio < 0.33 ? 'before' : ratio > 0.67 ? 'after' : 'same'
  dropTarget.value = { id: targetId, position }
}

function onDrop(event: DragEvent, targetId: number) {
  event.preventDefault()
  const sourceId = draggedId.value
  const position =
    dropTarget.value?.id === targetId ? dropTarget.value.position : 'before'
  draggedId.value = null
  dropTarget.value = null
  if (sourceId === null || sourceId === targetId) return
  void requestPreview(sourceId, targetId, position)
}

function onDragEnd() {
  draggedId.value = null
  dropTarget.value = null
}

function applyMobileMove() {
  if (
    mobileSourceId.value === null ||
    mobileTargetId.value === null ||
    mobileSourceId.value === mobileTargetId.value
  )
    return
  void requestPreview(
    mobileSourceId.value,
    mobileTargetId.value,
    mobilePosition.value
  )
}
</script>

<template>
  <ConsoleModal
    :open="open"
    :title="t('channels.priorityReorderTitle')"
    size="lg"
    footer-border
    @close="emit('close')"
  >
    <div class="sibling-space-y-4" data-priority-reorder-modal>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="text-xs text-[var(--text-secondary)]">
          {{ t('channels.priorityReorderDesc') }}
        </p>
        <ConsoleButton
          variant="secondary"
          size="sm"
          :disabled="loading || committing"
          data-priority-refresh
          @click="loadOrder"
        >
          <RefreshCw :size="14" :class="loading ? 'animate-spin' : ''" />
          {{ t('channels.priorityReorderRefresh') }}
        </ConsoleButton>
      </div>

      <div
        v-if="conflict"
        role="alert"
        data-priority-conflict
        class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-warning)] bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
      >
        <span class="inline-flex items-center gap-1.5">
          <AlertTriangle :size="14" aria-hidden="true" />
          {{ t('channels.priorityConflict') }}
        </span>
        <ConsoleButton
          size="sm"
          variant="secondary"
          data-priority-conflict-refresh
          @click="loadOrder"
        >
          {{ t('channels.priorityReorderRefresh') }}
        </ConsoleButton>
      </div>
      <p
        v-else-if="error"
        role="alert"
        class="text-xs text-[var(--status-danger-text)]"
      >
        {{ error }}
      </p>

      <div
        v-if="pendingPreview"
        data-priority-preview
        class="sibling-space-y-3 rounded-xl border border-[var(--border-default)] bg-[var(--surface-muted)] p-3"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h4 class="text-sm font-semibold text-[var(--text-primary)]">
            {{ t('channels.priorityPreviewTitle') }}
          </h4>
          <StatusChip tone="info">
            {{ t(`channels.priorityPosition.${pendingPreview.position}`) }}
          </StatusChip>
        </div>
        <ul class="sibling-space-y-1.5 text-xs">
          <li
            v-for="change in pendingPreview.changes"
            :key="change.id"
            class="flex items-center justify-between gap-2 font-mono tabular-nums"
          >
            <span class="truncate font-sans text-[var(--text-primary)]">
              {{ labelFor(change.id) }}
            </span>
            <span class="shrink-0 text-[var(--text-secondary)]">
              {{ formatPriority(change.previous) }} →
              <strong class="text-[var(--text-primary)]">
                {{ formatPriority(change.priority) }}
              </strong>
            </span>
          </li>
        </ul>
        <div class="flex flex-wrap justify-end gap-2">
          <ConsoleButton
            variant="secondary"
            size="sm"
            :disabled="committing"
            data-priority-preview-cancel
            @click="pendingPreview = null"
          >
            {{ t('common.cancel') }}
          </ConsoleButton>
          <ConsoleButton
            size="sm"
            :disabled="committing"
            data-priority-preview-confirm
            @click="confirmPreview"
          >
            <LoaderCircle v-if="committing" :size="14" class="animate-spin" />
            {{ t('channels.priorityPreviewConfirm') }}
          </ConsoleButton>
        </div>
      </div>

      <div
        v-if="sortedItems.length >= 2 && canWrite"
        data-priority-mobile-controls
        class="grid gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] sm:items-end"
      >
        <label class="grid gap-1 text-xs">
          <span class="text-[var(--text-secondary)]">
            {{ t('channels.priorityMoveSource') }}
          </span>
          <select
            v-model.number="mobileSourceId"
            class="console-input h-9 px-2 text-xs focus-ring"
            :disabled="!canEdit || previewing"
            data-priority-source-select
          >
            <option v-for="item in sortedItems" :key="item.id" :value="item.id">
              {{ labelFor(item.id) }} ({{ formatPriority(item.priority) }})
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-xs">
          <span class="text-[var(--text-secondary)]">
            {{ t('channels.priorityMoveRelation') }}
          </span>
          <select
            v-model="mobilePosition"
            class="console-input h-9 px-2 text-xs focus-ring"
            :disabled="!canEdit || previewing"
            data-priority-position-select
          >
            <option value="before">
              {{ t('channels.priorityPosition.before') }}
            </option>
            <option value="after">
              {{ t('channels.priorityPosition.after') }}
            </option>
            <option value="same">
              {{ t('channels.priorityPosition.same') }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-xs">
          <span class="text-[var(--text-secondary)]">
            {{ t('channels.priorityMoveTarget') }}
          </span>
          <select
            v-model.number="mobileTargetId"
            class="console-input h-9 px-2 text-xs focus-ring"
            :disabled="!canEdit || previewing"
            data-priority-target-select
          >
            <option v-for="item in sortedItems" :key="item.id" :value="item.id">
              {{ labelFor(item.id) }} ({{ formatPriority(item.priority) }})
            </option>
          </select>
        </label>
        <ConsoleButton
          size="sm"
          variant="secondary"
          :disabled="
            !canEdit ||
            previewing ||
            mobileSourceId === null ||
            mobileTargetId === null ||
            mobileSourceId === mobileTargetId
          "
          data-priority-mobile-preview
          @click="applyMobileMove"
        >
          {{ t('channels.priorityPreviewAction') }}
        </ConsoleButton>
      </div>

      <div
        v-if="loading && sortedItems.length === 0"
        class="flex items-center justify-center py-8 text-sm text-[var(--text-tertiary)]"
      >
        <LoaderCircle :size="16" class="mr-2 animate-spin" />
        {{ t('common.loading') }}
      </div>

      <ul
        v-else
        class="max-h-96 divide-y divide-[var(--border-subtle)] overflow-y-auto rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
        data-priority-order-list
      >
        <li
          v-for="(item, index) in sortedItems"
          :key="item.id"
          :draggable="canEdit"
          tabindex="0"
          :data-priority-item="item.id"
          :class="[
            'flex items-center justify-between gap-2 px-3 py-2.5 text-sm transition-colors focus-ring',
            dropTarget?.id === item.id && dropTarget.position === 'before'
              ? 'border-t-2 border-t-[var(--accent)]'
              : '',
            dropTarget?.id === item.id && dropTarget.position === 'after'
              ? 'border-b-2 border-b-[var(--accent)]'
              : '',
            dropTarget?.id === item.id && dropTarget.position === 'same'
              ? 'bg-[var(--surface-muted)]'
              : '',
          ]"
          @keydown="onRowKeydown($event, index)"
          @dragstart="onDragStart($event, item.id)"
          @dragover="onDragOver($event, item.id)"
          @drop="onDrop($event, item.id)"
          @dragend="onDragEnd"
        >
          <div class="flex min-w-0 items-center gap-2">
            <GripVertical
              v-if="canEdit"
              :size="14"
              class="shrink-0 cursor-grab text-[var(--text-tertiary)]"
              aria-hidden="true"
            />
            <span class="truncate font-medium text-[var(--text-primary)]">
              {{ labelFor(item.id) }}
            </span>
          </div>
          <div class="flex shrink-0 items-center gap-1.5">
            <StatusChip class="font-mono tabular-nums" tone="neutral">
              {{ formatPriority(item.priority) }}
            </StatusChip>
            <template v-if="canEdit">
              <button
                type="button"
                class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)] disabled:opacity-40 focus-ring"
                :disabled="index === 0 || previewing"
                :aria-label="t('channels.priorityMoveUp')"
                :data-priority-up="item.id"
                @click="moveByOffset(index, -1)"
              >
                <ArrowUp :size="13" />
              </button>
              <button
                type="button"
                class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)] disabled:opacity-40 focus-ring"
                :disabled="index === sortedItems.length - 1 || previewing"
                :aria-label="t('channels.priorityMoveDown')"
                :data-priority-down="item.id"
                @click="moveByOffset(index, 1)"
              >
                <ArrowDown :size="13" />
              </button>
              <button
                v-if="index > 0"
                type="button"
                class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)] disabled:opacity-40 focus-ring"
                :disabled="previewing"
                :aria-label="t('channels.priorityMatchPrev')"
                :data-priority-same="item.id"
                @click="
                  requestPreview(item.id, sortedItems[index - 1]!.id, 'same')
                "
              >
                <Equal :size="13" />
              </button>
            </template>
          </div>
        </li>
      </ul>
    </div>
    <template #footer>
      <div class="flex justify-end">
        <ConsoleButton variant="secondary" @click="emit('close')">
          {{ t('common.close') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
