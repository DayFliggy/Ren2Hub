<script setup lang="ts">
import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Copy, Shield, Wrench } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterLink, routeLocationKey, routerKey } from 'vue-router'

import { api } from '@/api/console'
import { parseTaskLogPage } from '@/api/liveContracts'
import { ApiError } from '@/api/types'
import type { RelayTaskLogItem } from '@/types/console'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import DataTable, { type TableColumn } from '@/components/common/DataTable.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TablePagination from '@/components/common/TablePagination.vue'
import PageBreadcrumb from '@/components/console/PageBreadcrumb.vue'
import AsyncTaskSubTabs from '@/components/console/log-ui/AsyncTaskSubTabs.vue'
import LogFilterToolbar, {
  type ActiveFilterChip,
} from '@/components/console/log-ui/LogFilterToolbar.vue'
import type { LogSearchField } from '@/components/console/log-ui/LogUnifiedSearch.vue'
import LogsNavTabs from '@/components/console/log-ui/LogsNavTabs.vue'
import {
  TASK_PLATFORM_PRESETS,
  taskPlatformLabel,
} from '@/components/console/log-ui/logClassification'
import {
  relayTaskDurationSeconds,
  relayTaskStatusMeta,
} from '@/components/console/log-ui/relayTaskStatus'
import TaskArtifactsCell from '@/components/console/log-ui/TaskArtifactsCell.vue'
import { taskPreviewMode } from '@/components/console/log-ui/taskArtifacts'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { getLocale } from '@/i18n'
import { translateServerText } from '@/i18n/serverMessages'
import { useAuthStore } from '@/stores/auth'
import {
  formatQuota,
  formatTime,
  localDayEndMs,
  localDayStartMs,
} from '@/utils/format'

const { t } = useI18n()
const auth = useAuthStore()
const route = inject(routeLocationKey, null)
const router = inject(routerKey, null)
const hasRouter = Boolean(router)

const canReadAll = computed(() => auth.isAdmin)

function queryStringParam(name: string): string {
  const value = route?.query?.[name]
  return typeof value === 'string' ? value : ''
}

/** Gateway fail reasons are fixed English sentences; provider text passes through. */
function failReason(row: { fail_reason: string }): string {
  return translateServerText(getLocale(), row.fail_reason)
}
const toast = useToast()

const CUSTOM_PLATFORM_VALUE = '__custom__'

const rows = ref<RelayTaskLogItem[]>([])

/** Failed tasks are tinted so a scan finds them without reading every chip. */
function rowToneClass(row: RelayTaskLogItem): string | undefined {
  return relayTaskStatusMeta(row.status).tone === 'danger'
    ? 'log-row-danger'
    : undefined
}
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(true)
const loadError = ref<string | null>(null)

const taskId = ref(queryStringParam('task_id'))
const platformPreset = ref('')
const customPlatform = ref('')
const status = ref('')
const channelId = ref('')
const scope = ref<'self' | 'all'>(
  queryStringParam('scope') === 'all' && canReadAll.value ? 'all' : 'self'
)
const readingAll = computed(() => scope.value === 'all' && canReadAll.value)
const startDate = ref('')
const endDate = ref('')

const failureRow = ref<RelayTaskLogItem | null>(null)

const scopeOptions = computed(() => [
  { value: 'self', label: t('relayLogs.scopeSelf') },
  { value: 'all', label: t('relayLogs.scopeAll') },
])

const platformOptions = computed(() => [
  { value: '', label: t('relayLogs.platformAll') },
  ...TASK_PLATFORM_PRESETS.map((item) => ({
    value: item.value,
    label: item.label,
  })),
  { value: CUSTOM_PLATFORM_VALUE, label: t('relayLogs.platformCustom') },
])

const statusOptions = computed(() => [
  { value: '', label: t('relayLogs.statusAll') },
  {
    value: 'SUCCESS',
    label: t('relayLogs.statusSuccess'),
    tone: 'success' as const,
  },
  {
    value: 'IN_PROGRESS',
    label: t('relayLogs.statusInProgress'),
    tone: 'info' as const,
  },
  {
    value: 'QUEUED',
    label: t('relayLogs.statusQueued'),
    tone: 'warning' as const,
  },
  {
    value: 'NOT_START',
    label: t('relayLogs.statusNotStart'),
  },
  {
    value: 'FAILURE',
    label: t('relayLogs.statusFailed'),
    tone: 'danger' as const,
  },
])

const columns = computed<TableColumn[]>(() => [
  { key: 'submitted', label: t('relayLogs.colSubmitted'), width: '170px' },
  ...(readingAll.value
    ? [{ key: 'account', label: t('relayLogs.colAccount'), width: '140px' }]
    : []),
  { key: 'task', label: t('relayLogs.colTask'), width: '216px' },
  { key: 'platform', label: t('relayLogs.colPlatform'), width: '128px' },
  { key: 'progress', label: t('relayLogs.colProgress'), width: '124px' },
  { key: 'result', label: t('relayLogs.colResult') },
  {
    key: 'cost',
    label: t('relayLogs.colCost'),
    width: '100px',
    align: 'right',
  },
])

const resolvedPlatform = computed(() => {
  if (platformPreset.value === CUSTOM_PLATFORM_VALUE) {
    return customPlatform.value.trim()
  }
  return platformPreset.value.trim()
})

const activeSearchField = ref('task_id')

const searchFields = computed<LogSearchField[]>(() => [
  {
    key: 'task_id',
    label: t('logs.searchFields.taskId'),
    placeholder: t('relayLogs.taskIdPlaceholder'),
    inputName: 'task-log-search',
  },
  ...(platformPreset.value === CUSTOM_PLATFORM_VALUE
    ? [
        {
          key: 'custom_platform',
          label: t('logs.searchFields.customPlatform'),
          placeholder: t('relayLogs.platformPlaceholder'),
          inputName: 'task-log-platform',
        },
      ]
    : []),
  ...(readingAll.value
    ? [
        {
          key: 'channel_id',
          label: t('logs.searchFields.channelId'),
          placeholder: t('relayLogs.channelIdPlaceholder'),
          inputName: 'task-log-channel',
        },
      ]
    : []),
])

const searchValues = computed<Record<string, string>>(() => ({
  task_id: taskId.value,
  custom_platform: customPlatform.value,
  channel_id: channelId.value,
}))

function updateSearchValue(key: string, value: string): void {
  if (key === 'task_id') taskId.value = value
  else if (key === 'custom_platform') customPlatform.value = value
  else if (key === 'channel_id') channelId.value = value
}

watch(platformPreset, (next) => {
  if (next === CUSTOM_PLATFORM_VALUE) {
    activeSearchField.value = 'custom_platform'
  } else if (activeSearchField.value === 'custom_platform') {
    activeSearchField.value = 'task_id'
  }
})

const secondaryActiveCount = computed(
  () =>
    Number(Boolean(platformPreset.value)) +
    Number(Boolean(status.value)) +
    Number(Boolean(startDate.value || endDate.value))
)

const extraActiveChips = computed<ActiveFilterChip[]>(() => {
  const chips: ActiveFilterChip[] = []
  if (platformPreset.value && platformPreset.value !== CUSTOM_PLATFORM_VALUE) {
    const label =
      platformOptions.value.find((opt) => opt.value === platformPreset.value)
        ?.label ?? platformPreset.value
    chips.push({
      key: 'platform',
      label: t('relayLogs.platformLabel'),
      value: label,
    })
  }
  if (status.value) {
    const label =
      statusOptions.value.find((opt) => opt.value === status.value)?.label ??
      status.value
    chips.push({
      key: 'status',
      label: t('relayLogs.statusLabel'),
      value: label,
    })
  }
  if (startDate.value || endDate.value) {
    chips.push({
      key: 'date',
      label: t('logs.dateRange'),
      value: `${startDate.value || '…'} ~ ${endDate.value || '…'}`,
    })
  }
  return chips
})

const hasActiveFilters = computed(() => {
  const hasSearch = searchFields.value.some((f) =>
    Boolean(searchValues.value[f.key]?.trim())
  )
  return hasSearch || secondaryActiveCount.value > 0
})

function clearFilterChip(key: string): void {
  if (key === 'platform') {
    platformPreset.value = ''
    customPlatform.value = ''
    return
  }
  if (key === 'status') {
    status.value = ''
    return
  }
  if (key === 'date') {
    startDate.value = ''
    endDate.value = ''
    return
  }
  updateSearchValue(key, '')
}

function resetFilters(): void {
  taskId.value = ''
  platformPreset.value = ''
  customPlatform.value = ''
  status.value = ''
  channelId.value = ''
  startDate.value = ''
  endDate.value = ''
}

function endpoint(): '/api/task/self' | '/api/task' {
  return readingAll.value ? '/api/task' : '/api/task/self'
}

function currentParams() {
  // /api/task filters compare against second-precision submit_time values;
  // an unset date is omitted, matching the drawing log page.
  const startTimestamp = startDate.value
    ? Math.floor(localDayStartMs(startDate.value) / 1000)
    : undefined
  const endTimestamp = endDate.value
    ? Math.floor(localDayEndMs(endDate.value) / 1000)
    : undefined
  const platformVal = resolvedPlatform.value
  const statusVal = status.value.trim()
  const channelVal = readingAll.value ? channelId.value.trim() : ''
  return {
    p: page.value,
    page_size: pageSize.value,
    task_id: taskId.value.trim(),
    platform: platformVal || undefined,
    status: statusVal || undefined,
    ...(channelVal ? { channel_id: channelVal } : {}),
    start_timestamp: startTimestamp,
    end_timestamp: endTimestamp,
  }
}

const listRequest = useLatestRequest()

function clearResults() {
  loading.value = true
  loadError.value = null
  rows.value = []
  total.value = 0
}

async function load() {
  window.clearTimeout(searchTimer)
  clearResults()
  const target = endpoint()
  const result = await listRequest.run(async (signal) =>
    parseTaskLogPage(
      await api.get<unknown>(target, currentParams(), { signal }),
      target
    )
  )
  if (result.stale) return
  loading.value = false
  if (!result.ok) {
    loadError.value =
      result.error instanceof ApiError
        ? result.error.message
        : t('common.failed')
    toast.error(loadError.value)
    return
  }
  const pageResult = result.value
  rows.value = pageResult.items
  total.value = pageResult.total
}

let searchTimer = 0
function reload() {
  window.clearTimeout(searchTimer)
  if (page.value === 1) load()
  else page.value = 1
}
watch([taskId, customPlatform, channelId], () => {
  // The input already describes a new query during the debounce interval.
  listRequest.cancel()
  clearResults()
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(reload, 300)
})
watch([platformPreset, status, startDate, endDate], reload)
watch(scope, (value) => {
  if (router && route) {
    void router.replace({
      query: { ...route.query, scope: value === 'all' ? 'all' : undefined },
    })
  }
  reload()
})
if (route) {
  watch(
    () => route.query.scope,
    (value) => {
      scope.value = value === 'all' && canReadAll.value ? 'all' : 'self'
    }
  )
  watch(
    () => route.query.task_id,
    (value) => {
      const next = typeof value === 'string' ? value : ''
      if (next !== taskId.value) taskId.value = next
    }
  )
}
watch(pageSize, reload)
watch(page, load)
onMounted(load)
onBeforeUnmount(() => window.clearTimeout(searchTimer))

function formatDuration(row: RelayTaskLogItem): string {
  const seconds = relayTaskDurationSeconds(
    row.submit_time,
    row.finish_time,
    'seconds'
  )
  return seconds === null ? '-' : `${seconds.toFixed(0)}s`
}

async function copyTaskText(text: string): Promise<void> {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    toast.success(t('common.copied'))
  } catch {
    toast.error(t('common.copyFailed'))
  }
}

function hasAdminDetails(row: RelayTaskLogItem): boolean {
  return Boolean(
    row.username ||
    row.user_id ||
    row.channel_id ||
    row.admin_info?.request_id ||
    row.admin_info?.request_path ||
    row.admin_info?.task_plugin
  )
}

function hasRootDiagnostics(row: RelayTaskLogItem): boolean {
  const r = row.root_info
  return Boolean(
    r &&
    (r.api_version ||
      r.plugin_generation !== undefined ||
      r.upstream_task_id ||
      r.node_name)
  )
}
</script>

<template>
  <div data-task-log-page class="mx-auto max-w-[var(--console-list-width)]">
    <PageBreadcrumb
      :crumbs="[t('logs.breadcrumb.0'), t('relayLogs.tasksBreadcrumb')]"
    >
      <template #action>
        <LogsNavTabs active="tasks" />
      </template>
    </PageBreadcrumb>

    <AsyncTaskSubTabs active="general" :scope-all="readingAll" />

    <!-- filter toolbar -->
    <LogFilterToolbar
      :search-fields="searchFields"
      :search-values="searchValues"
      :search-field="activeSearchField"
      :secondary-active-count="secondaryActiveCount"
      :active-chips="extraActiveChips"
      :has-active-filters="hasActiveFilters"
      @update:search-value="updateSearchValue"
      @update:search-field="activeSearchField = $event"
      @clear-chip="clearFilterChip"
      @reset="resetFilters"
    >
      <template #filters>
        <FilterSelect
          v-if="canReadAll"
          v-model="scope"
          :options="scopeOptions"
          :label="t('relayLogs.scopeLabel')"
          :prefix-label="t('relayLogs.scopeLabel') + ':'"
          class="w-full sm:w-auto"
        />
        <FilterSelect
          v-model="platformPreset"
          :options="platformOptions"
          :label="t('relayLogs.platformLabel')"
          :prefix-label="t('relayLogs.platformLabel') + ':'"
          class="w-full sm:w-auto"
        />
        <FilterSelect
          v-model="status"
          :options="statusOptions"
          :label="t('relayLogs.statusLabel')"
          :prefix-label="t('relayLogs.statusLabel') + ':'"
          class="w-full sm:w-auto"
        />
        <DateRangePicker
          v-model:start="startDate"
          v-model:end="endDate"
          class="w-full sm:w-auto sm:min-w-[15.5rem]"
        />
      </template>
    </LogFilterToolbar>

    <ConsoleCard class="hidden lg:block" :padded="false">
      <EmptyState
        v-if="loadError"
        role="alert"
        :title="t('logs.loadFailed')"
        :hint="loadError"
        illustration="empty-logs"
      >
        <ConsoleButton class="mt-4" variant="secondary" @click="load">
          {{ t('common.retry') }}
        </ConsoleButton>
      </EmptyState>
      <DataTable
        v-else
        :columns="columns"
        :rows="rows"
        row-key="id"
        row-clickable
        :loading="loading"
        :skeleton-rows="pageSize"
        adaptive-scroll
        :page-size="pageSize"
        min-table-width="940px"
        :row-class="rowToneClass"
        :scroll-region-label="t('relayLogs.tasksBreadcrumb')"
        :empty-title="t('relayLogs.emptyTitle')"
        :empty-hint="t('relayLogs.emptyHint')"
        empty-illustration="empty-logs"
        @row-click="failureRow = $event as unknown as RelayTaskLogItem"
      >
        <template #cell-submitted="{ row }">
          <div class="flex min-w-0 flex-col items-start gap-1.5">
            <span
              class="whitespace-nowrap font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
            >
              {{ formatTime((row as RelayTaskLogItem).submit_time) }}
            </span>
            <StatusChip
              :tone="relayTaskStatusMeta((row as RelayTaskLogItem).status).tone"
            >
              {{
                t(
                  relayTaskStatusMeta((row as RelayTaskLogItem).status).labelKey
                )
              }}
            </StatusChip>
          </div>
        </template>
        <template #cell-account="{ row }">
          <div class="flex min-w-0 flex-col items-start gap-0.5">
            <span
              class="block max-w-full truncate text-xs font-semibold text-[var(--text-primary)]"
            >
              {{
                (row as RelayTaskLogItem).username ||
                ((row as RelayTaskLogItem).user_id
                  ? t('relayLogs.userIdBadge', {
                      id: (row as RelayTaskLogItem).user_id,
                    })
                  : '-')
              }}
            </span>
            <span
              v-if="(row as RelayTaskLogItem).channel_id"
              class="font-mono text-[0.6875rem] text-[var(--text-tertiary)]"
            >
              {{
                t('relayLogs.channelIdBadge', {
                  id: (row as RelayTaskLogItem).channel_id,
                })
              }}
            </span>
          </div>
        </template>
        <template #cell-task="{ row }">
          <div class="flex min-w-0 flex-col items-start gap-1">
            <span
              v-if="(row as RelayTaskLogItem).origin_model_name"
              class="block max-w-full truncate font-mono text-xs font-semibold text-[var(--text-primary)]"
              :title="(row as RelayTaskLogItem).origin_model_name"
            >
              {{ (row as RelayTaskLogItem).origin_model_name }}
            </span>
            <span
              class="text-xs"
              :class="
                (row as RelayTaskLogItem).origin_model_name
                  ? 'text-[var(--text-secondary)]'
                  : 'font-semibold text-[var(--text-primary)]'
              "
              :title="(row as RelayTaskLogItem).action"
            >
              {{ (row as RelayTaskLogItem).action || '-' }}
            </span>
            <span
              class="block max-w-full truncate font-mono text-xs text-[var(--text-tertiary)]"
              :title="(row as RelayTaskLogItem).task_id"
            >
              {{ (row as RelayTaskLogItem).task_id || '-' }}
            </span>
            <RouterLink
              v-if="
                hasRouter && (row as RelayTaskLogItem).admin_info?.request_id
              "
              :to="{
                name: 'logs',
                query: {
                  request_id: (row as RelayTaskLogItem).admin_info!.request_id!,
                  ...(readingAll ? { scope: 'all' } : {}),
                },
              }"
              class="text-[0.6875rem] text-[var(--accent-text)] underline-offset-2 hover:underline"
            >
              {{ t('relayLogs.openCallLog') }}
            </RouterLink>
          </div>
        </template>
        <template #cell-platform="{ row }">
          <StatusChip
            tone="info"
            :title="(row as RelayTaskLogItem).platform || '-'"
          >
            {{ taskPlatformLabel((row as RelayTaskLogItem).platform) }}
          </StatusChip>
        </template>
        <template #cell-progress="{ row }">
          <div
            class="flex min-w-0 flex-col items-start gap-1 font-mono tabular-nums"
          >
            <span class="text-xs text-[var(--text-secondary)]">
              {{ (row as RelayTaskLogItem).progress || '-' }}
            </span>
            <span class="text-xs text-[var(--text-tertiary)]">
              {{ formatDuration(row as RelayTaskLogItem) }}
            </span>
          </div>
        </template>
        <template #cell-result="{ row }">
          <button
            v-if="(row as RelayTaskLogItem).fail_reason"
            type="button"
            class="block max-w-[17.5rem] truncate text-left text-xs text-[var(--status-danger-text)] underline-offset-2 hover:underline"
            :title="t('relayLogs.viewDetails')"
            @click="failureRow = row as RelayTaskLogItem"
          >
            {{ failReason(row as RelayTaskLogItem) }}
          </button>
          <TaskArtifactsCell v-else :task="row as RelayTaskLogItem" />
        </template>
        <template #cell-cost="{ row }">
          <span
            class="whitespace-nowrap font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]"
          >
            {{ formatQuota((row as RelayTaskLogItem).quota) }}
          </span>
        </template>

        <template #footer>
          <div class="border-t border-[var(--border-subtle)]">
            <TablePagination
              v-model:page="page"
              v-model:page-size="pageSize"
              :total="total"
            />
          </div>
        </template>
      </DataTable>
    </ConsoleCard>

    <!-- mobile cards -->
    <section class="lg:hidden" :aria-label="t('relayLogs.tasksBreadcrumb')">
      <div v-if="loading" class="sibling-space-y-3" aria-busy="true">
        <SkeletonBlock
          v-for="index in Math.min(pageSize, 5)"
          :key="index"
          bordered
          rounded="xl"
          class="h-36"
        />
      </div>

      <EmptyState
        v-else-if="loadError"
        role="alert"
        class="pencil-surface rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
        :title="t('logs.loadFailed')"
        :hint="loadError"
        illustration="empty-logs"
      >
        <ConsoleButton class="mt-4" variant="secondary" @click="load">
          {{ t('common.retry') }}
        </ConsoleButton>
      </EmptyState>

      <div v-else-if="rows.length" class="sibling-space-y-3">
        <article
          v-for="row in rows"
          :key="row.id"
          class="pencil-surface rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-4"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-1.5">
              <StatusChip :tone="relayTaskStatusMeta(row.status).tone">
                {{ t(relayTaskStatusMeta(row.status).labelKey) }}
              </StatusChip>
              <StatusChip tone="info" :title="row.platform || '-'">
                {{ taskPlatformLabel(row.platform) }}
              </StatusChip>
            </div>
            <span
              class="font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
            >
              {{ formatTime(row.submit_time) }}
            </span>
          </div>
          <p
            v-if="readingAll && (row.username || row.user_id || row.channel_id)"
            class="mt-1.5 truncate text-xs text-[var(--text-secondary)]"
          >
            {{
              row.username ||
              (row.user_id
                ? t('relayLogs.userIdBadge', { id: row.user_id })
                : '')
            }}
            <template v-if="row.channel_id">
              · {{ t('relayLogs.channelIdBadge', { id: row.channel_id }) }}
            </template>
          </p>
          <p
            v-if="row.origin_model_name"
            class="mt-2 truncate font-mono text-sm font-semibold text-[var(--text-primary)]"
          >
            {{ row.origin_model_name }}
          </p>
          <p
            class="mt-1 truncate font-mono text-xs text-[var(--text-tertiary)]"
          >
            {{ row.action || '-' }} · {{ row.task_id || '-' }}
          </p>
          <button
            v-if="row.fail_reason"
            type="button"
            class="mt-2 block min-h-11 w-full truncate text-left text-sm text-[var(--status-danger-text)] underline-offset-2 hover:underline lg:min-h-9"
            @click="failureRow = row"
          >
            {{ failReason(row) }}
          </button>
          <div class="mt-3 flex items-center justify-between gap-2">
            <span
              class="font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
            >
              {{ row.progress || '-' }} · {{ formatDuration(row) }}
            </span>
            <span class="font-mono text-sm font-semibold tabular-nums">
              {{ formatQuota(row.quota) }}
            </span>
          </div>
          <div
            v-if="
              (!row.fail_reason && taskPreviewMode(row) !== 'none') ||
              (hasRouter && row.admin_info?.request_id)
            "
            class="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-2"
          >
            <TaskArtifactsCell
              v-if="!row.fail_reason && taskPreviewMode(row) !== 'none'"
              :task="row"
            />
            <RouterLink
              v-if="hasRouter && row.admin_info?.request_id"
              :to="{
                name: 'logs',
                query: {
                  request_id: row.admin_info.request_id,
                  ...(readingAll ? { scope: 'all' } : {}),
                },
              }"
              class="inline-flex min-h-11 items-center text-xs font-medium text-[var(--accent-text)] underline-offset-2 hover:underline lg:min-h-8"
            >
              {{ t('relayLogs.openCallLog') }}
            </RouterLink>
          </div>
        </article>
      </div>

      <div
        v-else
        class="pencil-surface rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
      >
        <EmptyState
          :title="t('relayLogs.emptyTitle')"
          :hint="t('relayLogs.emptyHint')"
          illustration="empty-logs"
        />
      </div>

      <div
        v-if="!loadError"
        class="pencil-surface mt-3 rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
      >
        <TablePagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :total="total"
        />
      </div>
    </section>

    <!-- task details (upstream TaskDetailsDialog structure: Basic / Admin / Root) -->
    <ConsoleModal
      :open="failureRow !== null"
      :title="t('relayLogs.detailTitle')"
      size="lg"
      footer-border
      @close="failureRow = null"
    >
      <div
        v-if="failureRow"
        data-task-detail-dialog
        class="sibling-space-y-4 text-left"
      >
        <section
          class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4"
        >
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-xs font-semibold text-[var(--text-secondary)]">
              {{ t('relayLogs.basicInfo') }}
            </h3>
            <StatusChip :tone="relayTaskStatusMeta(failureRow.status).tone">
              {{ t(relayTaskStatusMeta(failureRow.status).labelKey) }}
            </StatusChip>
          </div>
          <dl class="grid gap-x-5 gap-y-3 text-xs sm:grid-cols-2">
            <div class="min-w-0 sm:col-span-2">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.taskIdLabel') }}
              </dt>
              <dd
                class="mt-1 flex items-center gap-2 break-all font-mono text-[var(--text-primary)]"
              >
                <span>{{ failureRow.task_id || '-' }}</span>
                <button
                  v-if="failureRow.task_id"
                  type="button"
                  class="focus-ring inline-flex size-9 shrink-0 items-center justify-center rounded-md text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)] lg:size-6"
                  :aria-label="t('common.copy')"
                  @click="copyTaskText(failureRow.task_id)"
                >
                  <Copy :size="13" aria-hidden="true" />
                </button>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.colPlatform') }}
              </dt>
              <dd class="mt-1 font-medium text-[var(--text-primary)]">
                {{ taskPlatformLabel(failureRow.platform) }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.actionLabel') }}
              </dt>
              <dd class="mt-1 font-mono text-[var(--text-primary)]">
                {{ failureRow.action || '-' }}
              </dd>
            </div>
            <div v-if="failureRow.origin_model_name" class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.modelLabel') }}
              </dt>
              <dd class="mt-1 break-all font-mono text-[var(--text-primary)]">
                {{ failureRow.origin_model_name }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.colCost') }}
              </dt>
              <dd
                class="mt-1 font-mono font-semibold tabular-nums text-[var(--accent-text)]"
              >
                {{ formatQuota(failureRow.quota) }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.colProgress') }}
              </dt>
              <dd
                class="mt-1 font-mono tabular-nums text-[var(--text-primary)]"
              >
                {{ failureRow.progress || '-' }} ·
                {{ formatDuration(failureRow) }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.submitTimeLabel') }}
              </dt>
              <dd
                class="mt-1 font-mono tabular-nums text-[var(--text-primary)]"
              >
                {{ formatTime(failureRow.submit_time) }}
              </dd>
            </div>
            <div v-if="failureRow.finish_time" class="min-w-0">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.finishTimeLabel') }}
              </dt>
              <dd
                class="mt-1 font-mono tabular-nums text-[var(--text-primary)]"
              >
                {{ formatTime(failureRow.finish_time) }}
              </dd>
            </div>
          </dl>
        </section>

        <section
          v-if="failureRow.fail_reason"
          class="rounded-xl border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] p-3.5"
        >
          <p
            class="mb-1 text-xs font-semibold text-[var(--status-danger-text)]"
          >
            {{ t('relayLogs.failReason') }}
          </p>
          <p
            class="whitespace-pre-wrap break-words text-sm leading-6 text-[var(--status-danger-text)]"
          >
            {{ failReason(failureRow) }}
          </p>
        </section>

        <section
          v-if="hasAdminDetails(failureRow)"
          data-task-admin-info
          class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4 text-xs"
        >
          <h3
            class="mb-3 flex items-center gap-1.5 font-semibold text-[var(--status-info-text)]"
          >
            <Shield :size="14" aria-hidden="true" />
            {{ t('relayLogs.adminInfo') }}
          </h3>
          <dl class="grid gap-x-5 gap-y-2.5 sm:grid-cols-2">
            <div v-if="failureRow.username || failureRow.user_id">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('logs.colAccount') }}
              </dt>
              <dd class="mt-0.5 text-[var(--text-primary)]">
                {{
                  failureRow.username ||
                  t('relayLogs.userIdBadge', { id: failureRow.user_id })
                }}
              </dd>
            </div>
            <div v-if="failureRow.channel_id">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('logs.colChannel') }}
              </dt>
              <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
                #{{ failureRow.channel_id }}
              </dd>
            </div>
            <div
              v-if="failureRow.admin_info?.task_plugin"
              class="sm:col-span-2"
            >
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.pluginLabel') }}
              </dt>
              <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
                {{
                  failureRow.admin_info.task_plugin.name ||
                  failureRow.admin_info.task_plugin.key
                }}
                <template v-if="failureRow.admin_info.task_plugin.version">
                  @ {{ failureRow.admin_info.task_plugin.version }}
                </template>
              </dd>
            </div>
            <div
              v-if="failureRow.admin_info?.request_path"
              class="sm:col-span-2"
            >
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.requestPathLabel') }}
              </dt>
              <dd class="mt-0.5 break-all font-mono text-[var(--text-primary)]">
                {{ failureRow.admin_info.request_path }}
              </dd>
            </div>
            <div v-if="failureRow.admin_info?.request_id" class="sm:col-span-2">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('logs.requestIdLabel') }}
              </dt>
              <dd
                class="mt-0.5 flex flex-wrap items-center gap-2 break-all font-mono text-[var(--text-primary)]"
              >
                <span>{{ failureRow.admin_info.request_id }}</span>
                <RouterLink
                  v-if="hasRouter"
                  :to="{
                    name: 'logs',
                    query: {
                      request_id: failureRow.admin_info.request_id,
                      ...(readingAll ? { scope: 'all' } : {}),
                    },
                  }"
                  class="font-sans text-xs font-medium text-[var(--accent-text)] underline-offset-2 hover:underline"
                >
                  {{ t('relayLogs.openCallLog') }}
                </RouterLink>
              </dd>
            </div>
          </dl>
        </section>

        <section
          v-if="hasRootDiagnostics(failureRow)"
          data-task-root-info
          class="rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] p-4 text-xs"
        >
          <h3
            class="mb-3 flex items-center gap-1.5 font-semibold text-[var(--status-warning-text)]"
          >
            <Wrench :size="14" aria-hidden="true" />
            {{ t('relayLogs.rootDiagnostics') }}
          </h3>
          <dl class="grid gap-x-5 gap-y-2.5 sm:grid-cols-2">
            <div v-if="failureRow.root_info?.api_version">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.apiVersion') }}
              </dt>
              <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
                {{ failureRow.root_info.api_version }}
              </dd>
            </div>
            <div v-if="failureRow.root_info?.plugin_generation !== undefined">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.pluginGeneration') }}
              </dt>
              <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
                {{ failureRow.root_info.plugin_generation }}
              </dd>
            </div>
            <div v-if="failureRow.root_info?.node_name">
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.nodeName') }}
              </dt>
              <dd class="mt-0.5 font-mono text-[var(--text-primary)]">
                {{ failureRow.root_info.node_name }}
              </dd>
            </div>
            <div
              v-if="failureRow.root_info?.upstream_task_id"
              class="sm:col-span-2"
            >
              <dt class="text-[var(--text-tertiary)]">
                {{ t('relayLogs.upstreamTaskId') }}
              </dt>
              <dd class="mt-0.5 break-all font-mono text-[var(--text-primary)]">
                {{ failureRow.root_info.upstream_task_id }}
              </dd>
            </div>
          </dl>
        </section>
      </div>
      <template #footer>
        <div class="flex justify-end">
          <ConsoleButton variant="secondary" @click="failureRow = null">
            {{ t('common.close') }}
          </ConsoleButton>
        </div>
      </template>
    </ConsoleModal>
  </div>
</template>

<!-- DataTable rows render outside this view's scope, so the row tint is scoped
     by the page root instead of the component. -->
<style>
[data-task-log-page] tr.log-row-danger {
  background: color-mix(in srgb, var(--status-danger-soft) 55%, transparent);
}

[data-task-log-page] tr.log-row-danger:hover {
  background: color-mix(
    in srgb,
    var(--status-danger-soft) 55%,
    var(--state-hover-layer)
  );
}
</style>
