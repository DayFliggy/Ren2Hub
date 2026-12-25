<script setup lang="ts">
import {
  computed,
  inject,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  useId,
  watch,
} from 'vue'
import { onClickOutside } from '@vueuse/core'
import {
  Check,
  Download,
  Eye,
  EyeOff,
  GitBranch,
  KeyRound,
  SlidersHorizontal,
} from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterLink, routeLocationKey, routerKey } from 'vue-router'

import { api } from '@/api/console'
import { LOG_EXPORT_STALLED } from '@/api/logExport'
import { useAppStore } from '@/stores/app'
import {
  parseLogPage,
  parseLogStat,
  type LogStatContract,
} from '@/api/liveContracts'
import { ApiError } from '@/api/types'
import type { LogItem } from '@/types/console'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import DataTable, { type TableColumn } from '@/components/common/DataTable.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import FormField from '@/components/common/FormField.vue'
import IconButton from '@/components/common/IconButton.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import PageBreadcrumb from '@/components/console/PageBreadcrumb.vue'
import LogFilterToolbar, {
  type ActiveFilterChip,
} from '@/components/console/log-ui/LogFilterToolbar.vue'
import type { LogSearchField } from '@/components/console/log-ui/LogUnifiedSearch.vue'
import LogStatsBar from '@/components/console/log-ui/LogStatsBar.vue'
import LogsNavTabs from '@/components/console/log-ui/LogsNavTabs.vue'
import TablePagination from '@/components/common/TablePagination.vue'
import LogDetailTrigger from '@/components/console/log-ui/LogDetailTrigger.vue'
import LogBillingDetail from '@/components/console/log-ui/LogBillingDetail.vue'
import { getLocale } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import LogCallStatus from '@/components/console/log-ui/LogCallStatus.vue'
import LogCost from '@/components/console/log-ui/LogCost.vue'
import LogTimestamp from '@/components/console/log-ui/LogTimestamp.vue'
import LogModelName from '@/components/console/log-ui/LogModelName.vue'
import LogModelMismatch from '@/components/console/log-ui/LogModelMismatch.vue'
import LogMobileCard from '@/components/console/log-ui/LogMobileCard.vue'
import {
  CALL_LOG_TYPES_PARAM,
  logCallSubkind,
  logLinkedTask,
} from '@/components/console/log-ui/logClassification'
import {
  getLogRequestPluginsCount,
  getLogRetryChain,
  hasLogQuotaSaturation,
  hasLogToolSurcharge,
} from '@/components/console/log-ui/logDetails'
import {
  logContentText,
  logTokenName,
} from '@/components/console/log-ui/logContent'
import LogReasoningEffort from '@/components/console/log-ui/LogReasoningEffort.vue'
import {
  exportLogFiles,
  LOG_EXPORT_HEADERS,
  LOG_EXPORT_SESSION_CHANGED,
  type LogExportProgress,
  type LogExportType,
} from '@/components/console/log-ui/logExport'
import LogPerformanceCell from '@/components/console/log-ui/LogPerformanceCell.vue'
import LogUsageCell from '@/components/console/log-ui/LogUsageCell.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { localDayEndMs, localDayStartMs } from '@/utils/format'

const { t } = useI18n()
const auth = useAuthStore()
const app = useAppStore()
const route = inject(routeLocationKey, null)
const router = inject(routerKey, null)
const hasRouter = Boolean(router)

const canReadAll = computed(() => auth.isAdmin)
const canExport = computed(
  () => auth.isAdmin || app.status.log_export_enabled !== false
)
const toast = useToast()

function queryStringParam(name: string): string {
  const value = route?.query?.[name]
  return typeof value === 'string' ? value : ''
}

const rows = ref<LogItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(true)
const loadError = ref<string | null>(null)
const logStats = ref<LogStatContract | null>(null)
const statsLoading = ref(false)
const sensitiveVisible = ref(true)

const keyword = ref(queryStringParam('request_id'))
const modelFilter = ref('')
const tokenFilter = ref('')
const usernameFilter = ref('')
const channelFilter = ref('')
const upstreamRequestId = ref('')
const type = ref('')
const scope = ref<'self' | 'all'>(
  queryStringParam('scope') === 'all' && canReadAll.value ? 'all' : 'self'
)
const readingAll = computed(() => scope.value === 'all' && canReadAll.value)
const startDate = ref('')
const endDate = ref('')
const exportOpen = ref(false)
const exportType = ref<LogExportType>('csv')
const exportStartDate = ref('')
const exportEndDate = ref('')

function openExport() {
  exportStartDate.value = startDate.value
  exportEndDate.value = endDate.value
  exportOpen.value = true
}
function closeExport() {
  exportController?.abort()
  exportOpen.value = false
}
const detailLog = ref<LogItem | null>(null)
function openLogDetails(log: LogItem): void {
  detailLog.value = log
}

function closeLogDetails(): void {
  detailLog.value = null
}

// ---------- column visibility ----------

const COL_META = {
  created: { labelKey: 'logs.colTime', width: '82px' },
  status: { labelKey: 'logs.colStatus', width: '86px' },
  account: { labelKey: 'logs.colAccount', width: '96px' },
  token: { labelKey: 'logs.colToken', width: '106px' },
  model: { labelKey: 'logs.colModel', width: '166px' },
  channel: { labelKey: 'logs.colChannel', width: '114px' },
  reasoning: { labelKey: 'logs.colReasoning', width: '82px' },
  performance: { labelKey: 'logs.colPerformance', width: '158px' },
  usage: { labelKey: 'logs.colUsage', width: '150px' },
  cost: { labelKey: 'logs.colCost', width: '80px', align: 'right' },
  content: { labelKey: 'logs.colContent', width: '144px', align: 'right' },
} as const

type ColKey = keyof typeof COL_META
const columnKeys = Object.keys(COL_META) as ColKey[]
const availableCols = computed(() =>
  columnKeys.filter((key) => key !== 'account' || readingAll.value)
)
const visibleCols = ref(
  new Set<ColKey>(columnKeys.filter((key) => key !== 'content'))
)
const columns = computed<TableColumn[]>(() =>
  availableCols.value
    .filter((key) => visibleCols.value.has(key))
    .map((key) => {
      const { labelKey, ...layout } = COL_META[key]
      return { key, label: t(labelKey), ...layout }
    })
)

const minTableWidth = computed(() => {
  const width = columns.value.reduce(
    (sum, column) => sum + Number.parseFloat(column.width ?? '0'),
    0
  )
  return `${Math.max(720, width)}px`
})

const colSettingsOpen = ref(false)
const colSettingsRef = ref<HTMLElement | null>(null)
const colSettingsTriggerRef = ref<InstanceType<typeof IconButton> | null>(null)
const colSettingsPanelRef = ref<HTMLElement | null>(null)
const colSettingsPanelId = useId()
const colSettingsTitleId = useId()
const colSettingsPanelStyle = ref({
  maxHeight: 'min(22rem, calc(100dvh - 2rem))',
})

function updateColSettingsPanelMetrics() {
  const trigger = colSettingsRef.value?.querySelector<HTMLElement>(
    'button[aria-haspopup="dialog"]'
  )
  if (!trigger) return

  const rect = trigger.getBoundingClientRect()
  const viewportBottom = window.visualViewport
    ? window.visualViewport.offsetTop + window.visualViewport.height
    : window.innerHeight
  const availableHeight = Math.max(
    0,
    Math.floor(viewportBottom - rect.bottom - 12)
  )
  colSettingsPanelStyle.value = {
    maxHeight: `${Math.min(352, availableHeight)}px`,
  }
}

async function openColSettings() {
  colSettingsOpen.value = true
  await nextTick()
  updateColSettingsPanelMetrics()
  colSettingsPanelRef.value?.querySelector<HTMLButtonElement>('button')?.focus()
}

function closeColSettings({ restoreFocus = false } = {}) {
  colSettingsOpen.value = false
  if (restoreFocus) nextTick(() => colSettingsTriggerRef.value?.focus())
}

function toggleColSettings() {
  if (colSettingsOpen.value) closeColSettings({ restoreFocus: true })
  else void openColSettings()
}

function isLastVisibleCol(key: ColKey) {
  return columns.value.length === 1 && columns.value[0]?.key === key
}

function toggleCol(key: ColKey) {
  if (isLastVisibleCol(key)) return
  if (visibleCols.value.has(key)) visibleCols.value.delete(key)
  else visibleCols.value.add(key)
}

function onColSettingsKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !colSettingsOpen.value) return
  e.preventDefault()
  e.stopPropagation()
  closeColSettings({ restoreFocus: true })
}

function onColSettingsFocusout() {
  window.requestAnimationFrame(() => {
    if (colSettingsRef.value?.contains(document.activeElement)) return
    closeColSettings()
  })
}

function updateOpenColSettingsPanelMetrics() {
  if (colSettingsOpen.value) updateColSettingsPanelMetrics()
}

onClickOutside(colSettingsRef, () => closeColSettings())

// ---------- call log filter options ----------

const scopeOptions = computed(() => [
  { value: 'self', label: t('logs.scopeSelf') },
  { value: 'all', label: t('logs.scopeAll') },
])

const typeOptions = computed(() => [
  { value: '', label: t('logs.typeAllCalls') },
  { value: 'consume', label: t('logs.typeConsume'), tone: 'accent' as const },
  { value: 'error', label: t('logs.typeError'), tone: 'danger' as const },
])

const activeSearchField = ref('request_id')

const searchFields = computed<LogSearchField[]>(() => [
  {
    key: 'request_id',
    label: t('logs.searchFields.requestId'),
    placeholder: t('logs.keywordPlaceholder'),
    inputName: 'log-search',
  },
  {
    key: 'model',
    label: t('logs.searchFields.model'),
    placeholder: t('logs.modelPlaceholder'),
    inputName: 'log-model-search',
  },
  {
    key: 'token',
    label: t('logs.searchFields.token'),
    placeholder: t('logs.tokenPlaceholder'),
    inputName: 'log-token-search',
  },
  ...(readingAll.value
    ? [
        {
          key: 'username',
          label: t('logs.searchFields.username'),
          placeholder: t('logs.usernamePlaceholder'),
          inputName: 'log-username-search',
        },
        {
          key: 'channel',
          label: t('logs.searchFields.channelId'),
          placeholder: t('logs.channelIdPlaceholder'),
          inputName: 'log-channel-search',
        },
        {
          key: 'upstream_request_id',
          label: t('logs.searchFields.upstreamRequestId'),
          placeholder: t('logs.upstreamRequestIdPlaceholder'),
          inputName: 'log-upstream-request-search',
        },
      ]
    : []),
])

const searchValues = computed<Record<string, string>>(() => ({
  request_id: keyword.value,
  model: modelFilter.value,
  token: tokenFilter.value,
  username: usernameFilter.value,
  channel: channelFilter.value,
  upstream_request_id: upstreamRequestId.value,
}))

function updateSearchValue(key: string, value: string): void {
  if (key === 'request_id') keyword.value = value
  else if (key === 'model') modelFilter.value = value
  else if (key === 'token') tokenFilter.value = value
  else if (key === 'username') usernameFilter.value = value
  else if (key === 'channel') channelFilter.value = value
  else if (key === 'upstream_request_id') upstreamRequestId.value = value
}

const secondaryActiveCount = computed(
  () =>
    Number(Boolean(type.value)) +
    Number(Boolean(startDate.value || endDate.value))
)

const extraActiveChips = computed<ActiveFilterChip[]>(() => {
  const chips: ActiveFilterChip[] = []
  if (type.value) {
    const label =
      typeOptions.value.find((opt) => opt.value === type.value)?.label ??
      type.value
    chips.push({ key: 'type', label: t('logs.typeLabel'), value: label })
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
  if (key === 'type') {
    type.value = ''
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
  keyword.value = ''
  modelFilter.value = ''
  tokenFilter.value = ''
  usernameFilter.value = ''
  channelFilter.value = ''
  upstreamRequestId.value = ''
  type.value = ''
  startDate.value = ''
  endDate.value = ''
}

/**
 * Failed calls and special billing rows get a low-intensity tint so they can be
 * found while scanning; the chips and text keep carrying the actual meaning.
 */
function rowToneClass(row: LogItem): string | undefined {
  if (readingAll.value && hasLogQuotaSaturation(row)) return 'log-row-warning'
  const kind = logCallSubkind(row)
  if (kind === 'empty_failure') return 'log-row-warning'
  if (row.type === 'error' || kind === 'violation_fee') return 'log-row-danger'
  if (kind === 'task_billing') return 'log-row-info'
  return undefined
}

// ---------- data fetching ----------

function listEndpoint(): '/api/log/self' | '/api/log/' {
  return readingAll.value ? '/api/log/' : '/api/log/self'
}

function statEndpoint(): '/api/log/self/stat' | '/api/log/stat' {
  return readingAll.value ? '/api/log/stat' : '/api/log/self/stat'
}

function exportEndpoint(): '/api/log/self/export' | '/api/log/export' {
  return readingAll.value ? '/api/log/export' : '/api/log/self/export'
}

function currentParams(start = startDate.value, end = endDate.value) {
  const typeMap: Record<string, number> = {
    consume: 2,
    error: 5,
  }
  const singleType = type.value ? (typeMap[type.value] ?? 0) : 0
  const requestedStart = start ? Math.floor(localDayStartMs(start) / 1000) : 0
  const endTimestamp = end ? Math.floor(localDayEndMs(end) / 1000) : 0
  const modelName = modelFilter.value.trim()
  const tokenName = tokenFilter.value.trim()
  const username = readingAll.value ? usernameFilter.value.trim() : ''
  const channelText = readingAll.value ? channelFilter.value.trim() : ''
  const channel = /^\d+$/.test(channelText) ? Number(channelText) : 0
  const upstreamId = readingAll.value ? upstreamRequestId.value.trim() : ''

  return {
    p: page.value,
    page_size: pageSize.value,
    request_id: keyword.value.trim(),
    type: singleType,
    ...(singleType === 0 ? { types: CALL_LOG_TYPES_PARAM } : {}),
    ...(modelName ? { model_name: modelName } : {}),
    ...(tokenName ? { token_name: tokenName } : {}),
    ...(username ? { username } : {}),
    ...(channel > 0 ? { channel } : {}),
    ...(upstreamId ? { upstream_request_id: upstreamId } : {}),
    start_timestamp: requestedStart,
    end_timestamp: endTimestamp,
  }
}

const listRequest = useLatestRequest()
const statRequest = useLatestRequest()

async function loadStats() {
  statsLoading.value = true
  const endpoint = statEndpoint()
  const {
    p: _p,
    page_size: _pageSize,
    request_id: _requestId,
    upstream_request_id: _upstreamId,
    types: _types,
    ...statParams
  } = currentParams()
  const result = await statRequest.run(async (signal) =>
    parseLogStat(await api.get<unknown>(endpoint, statParams, { signal }))
  )
  if (result.stale) return
  statsLoading.value = false
  logStats.value = result.ok ? result.value : null
}

async function load() {
  loading.value = true
  loadError.value = null
  const endpoint = listEndpoint()
  const listPromise = listRequest.run(async (signal) =>
    parseLogPage(
      await api.get<unknown>(endpoint, currentParams(), { signal }),
      endpoint
    )
  )
  void loadStats()
  const result = await listPromise
  if (result.stale) return
  loading.value = false
  if (!result.ok) {
    rows.value = []
    total.value = 0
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
watch(
  [
    keyword,
    modelFilter,
    tokenFilter,
    usernameFilter,
    channelFilter,
    upstreamRequestId,
  ],
  () => {
    window.clearTimeout(searchTimer)
    searchTimer = window.setTimeout(reload, 300)
  }
)
watch([type, startDate, endDate], reload)
watch(canReadAll, (allowed) => {
  if (!allowed) scope.value = 'self'
})
watch(scope, (value) => {
  // The account column can be the only selection when leaving the admin list.
  if (!columns.value.length) visibleCols.value.add('created')
  closeLogDetails()
  closeExport()
  rows.value = []
  total.value = 0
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
    () => route.query.request_id,
    (value) => {
      const next = typeof value === 'string' ? value : ''
      if (next !== keyword.value) keyword.value = next
    }
  )
}
watch(pageSize, reload)
watch(page, load)

// ---------- export ----------

const MULTI_FILE_NOTICE_MS = 10_000
const exporting = ref(false)
const exportProgress = ref<LogExportProgress>({ count: 0, files: 0 })
let exportController: AbortController | null = null

function download(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

function exportErrorMessage(error: unknown): string {
  if (error instanceof ApiError && error.code === LOG_EXPORT_STALLED)
    return t('logs.exportStalled')
  if (error instanceof ApiError && error.code === LOG_EXPORT_SESSION_CHANGED)
    return t('logs.exportSessionChanged')
  return error instanceof ApiError ? error.message : String(error)
}

/** Stops the running export; files already downloaded stay downloaded. */
function cancelExport() {
  exportController?.abort()
}

async function doExport() {
  exportController?.abort()
  const controller = new AbortController()
  exportController = controller
  exporting.value = true
  exportProgress.value = { count: 0, files: 0 }
  let savedFiles = 0
  try {
    const {
      p: _p,
      page_size: _pageSize,
      ...filters
    } = currentParams(exportStartDate.value, exportEndDate.value)
    const { count, files } = await exportLogFiles({
      filters,
      endpoint: exportEndpoint(),
      range: { start: exportStartDate.value, end: exportEndDate.value },
      type: exportType.value,
      headers: LOG_EXPORT_HEADERS.map((key) => t(`logs.exportHeaders.${key}`)),
      locale: getLocale(),
      signal: controller.signal,
      save: (blob, filename) => {
        savedFiles++
        download(blob, filename)
      },
      onProgress: (progress) => {
        if (exportController === controller) exportProgress.value = progress
      },
    })
    exportOpen.value = false
    if (files > 1)
      toast.push(
        'success',
        t('logs.exportedParts', { count, files }),
        MULTI_FILE_NOTICE_MS
      )
    else toast.success(t('logs.exported', { count }))
  } catch (error) {
    if (controller.signal.aborted) {
      if (savedFiles > 0)
        toast.warning(t('logs.exportCancelledPartial', { files: savedFiles }))
      return
    }
    const reason = exportErrorMessage(error)
    toast.error(
      savedFiles > 0
        ? t('logs.exportFailedPartial', { reason, files: savedFiles })
        : reason
    )
  } finally {
    if (exportController === controller) {
      exportController = null
      exporting.value = false
    }
  }
}

onMounted(() => {
  window.addEventListener('resize', updateOpenColSettingsPanelMetrics, {
    passive: true,
  })
  window.visualViewport?.addEventListener(
    'resize',
    updateOpenColSettingsPanelMetrics,
    { passive: true }
  )
  void load()
})

onBeforeUnmount(() => {
  exportController?.abort()
  window.clearTimeout(searchTimer)
  window.removeEventListener('resize', updateOpenColSettingsPanelMetrics)
  window.visualViewport?.removeEventListener(
    'resize',
    updateOpenColSettingsPanelMetrics
  )
})
</script>

<template>
  <div data-log-page class="mx-auto max-w-[var(--console-list-width)]">
    <PageBreadcrumb
      :crumbs="[t('logs.breadcrumb.0'), t('relayLogs.tabConsume')]"
    >
      <template #action>
        <LogsNavTabs active="calls" />
      </template>
    </PageBreadcrumb>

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
          :label="t('logs.scopeLabel')"
          :prefix-label="t('logs.scopeLabel') + ':'"
          class="w-full sm:w-auto"
        />
        <FilterSelect
          v-model="type"
          :options="typeOptions"
          :label="t('logs.typeLabel')"
          :prefix-label="t('logs.typeLabel') + ':'"
          class="w-full sm:w-auto"
        />
        <DateRangePicker
          v-model:start="startDate"
          v-model:end="endDate"
          class="w-full sm:w-auto sm:min-w-[15.5rem]"
        />
      </template>

      <template #stats>
        <LogStatsBar
          :stats="logStats"
          :loading="statsLoading"
          :sensitive-visible="sensitiveVisible"
        />
        <IconButton
          data-log-sensitive-toggle
          :label="
            sensitiveVisible ? t('logs.hideSensitive') : t('logs.showSensitive')
          "
          :aria-pressed="!sensitiveVisible"
          class="ml-auto h-11 w-11 border border-[var(--border-default)] bg-[var(--surface-solid)] text-[var(--text-secondary)] lg:h-7 lg:w-7"
          @click="sensitiveVisible = !sensitiveVisible"
        >
          <Eye v-if="sensitiveVisible" :size="15" aria-hidden="true" />
          <EyeOff v-else :size="15" aria-hidden="true" />
        </IconButton>
      </template>

      <template #actions>
        <div
          ref="colSettingsRef"
          class="relative hidden lg:block"
          @keydown="onColSettingsKeydown"
          @focusout="onColSettingsFocusout"
        >
          <IconButton
            ref="colSettingsTriggerRef"
            :label="t('logs.colSettings')"
            class="h-11 w-11 border border-[var(--border-default)] sm:h-10 sm:w-10"
            :class="
              colSettingsOpen
                ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-text)]'
                : 'bg-[var(--surface-solid)] text-[var(--text-secondary)]'
            "
            aria-haspopup="dialog"
            :aria-expanded="colSettingsOpen"
            :aria-controls="colSettingsPanelId"
            @click="toggleColSettings"
          >
            <SlidersHorizontal :size="16" aria-hidden="true" />
          </IconButton>

          <Transition name="col-panel">
            <div
              v-if="colSettingsOpen"
              :id="colSettingsPanelId"
              ref="colSettingsPanelRef"
              data-handdrawn="menu"
              class="subtle-scroll absolute right-0 top-full z-[var(--z-popover)] mt-2 w-44 overflow-y-auto rounded-xl border border-[var(--overlay-border)] bg-[var(--surface-overlay)] py-1.5 shadow-[var(--overlay-shadow)]"
              :style="colSettingsPanelStyle"
              role="dialog"
              aria-modal="false"
              :aria-labelledby="colSettingsTitleId"
            >
              <p
                :id="colSettingsTitleId"
                class="px-3 pb-1 pt-0.5 text-[0.6875rem] font-semibold uppercase tracking-wider text-[var(--text-tertiary)]"
              >
                {{ t('logs.colSettings') }}
              </p>
              <button
                v-for="key in availableCols"
                :key="key"
                type="button"
                class="flex w-full items-center gap-2.5 px-3 py-1.5 text-left text-sm transition-colors hover:bg-[var(--surface-hover)]"
                :class="[
                  visibleCols.has(key)
                    ? 'text-[var(--text-primary)]'
                    : 'text-[var(--text-tertiary)]',
                  isLastVisibleCol(key) ? 'cursor-not-allowed opacity-55' : '',
                ]"
                :aria-pressed="visibleCols.has(key)"
                :aria-disabled="isLastVisibleCol(key)"
                :title="
                  isLastVisibleCol(key) ? t('logs.keepOneColumn') : undefined
                "
                @click="toggleCol(key)"
              >
                <span
                  class="flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border transition-colors"
                  :class="
                    visibleCols.has(key)
                      ? 'border-[var(--accent)] bg-[var(--accent)] text-[var(--accent-contrast)]'
                      : 'border-[var(--border-default)] bg-transparent'
                  "
                  aria-hidden="true"
                >
                  <Check
                    v-if="visibleCols.has(key)"
                    :size="12"
                    :stroke-width="3"
                  />
                </span>
                <span class="truncate">{{ t(COL_META[key].labelKey) }}</span>
              </button>
            </div>
          </Transition>
        </div>

        <ConsoleButton
          v-if="canExport"
          class="w-full sm:w-auto"
          variant="secondary"
          @click="openExport"
        >
          <Download :size="16" aria-hidden="true" />
          {{ t('common.export') }}
        </ConsoleButton>
      </template>
    </LogFilterToolbar>

    <ConsoleCard v-if="loadError && !loading" :padded="false">
      <EmptyState
        role="alert"
        :title="t('logs.loadFailed')"
        :hint="loadError"
        illustration="empty-logs"
      >
        <ConsoleButton class="mt-4" variant="secondary" @click="load">
          {{ t('common.retry') }}
        </ConsoleButton>
      </EmptyState>
    </ConsoleCard>

    <ConsoleCard v-else class="hidden lg:block" :padded="false">
      <DataTable
        :columns="columns"
        :rows="rows"
        row-key="id"
        row-clickable
        :loading="loading"
        :skeleton-rows="pageSize"
        adaptive-scroll
        :page-size="pageSize"
        :min-table-width="minTableWidth"
        :scroll-region-label="t('relayLogs.tabConsume')"
        :row-class="rowToneClass"
        :empty-title="t('logs.emptyTitle')"
        :empty-hint="t('logs.emptyHint')"
        empty-illustration="empty-logs"
        @row-click="openLogDetails($event as LogItem)"
      >
        <template #cell-created="{ row }">
          <LogTimestamp :created="(row as LogItem).created" stacked />
        </template>
        <template #cell-status="{ row }">
          <LogCallStatus :log="row as LogItem" />
        </template>
        <template #cell-account="{ row }">
          <span
            class="block truncate text-xs font-medium"
            :title="sensitiveVisible ? (row as LogItem).username : undefined"
          >
            {{
              (row as LogItem).username
                ? sensitiveVisible
                  ? (row as LogItem).username
                  : '••••'
                : '—'
            }}
          </span>
        </template>
        <template #cell-token="{ row }">
          <span
            v-if="logTokenName(row as LogItem, getLocale())"
            class="inline-flex max-w-full items-center gap-1 rounded-md border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-1.5 py-0.5 font-mono text-xs text-[var(--text-secondary)]"
            :title="
              sensitiveVisible
                ? logTokenName(row as LogItem, getLocale())
                : undefined
            "
          >
            <KeyRound
              :size="11"
              class="shrink-0 opacity-70"
              aria-hidden="true"
            />
            <span class="truncate">{{
              sensitiveVisible
                ? logTokenName(row as LogItem, getLocale())
                : '••••'
            }}</span>
          </span>
          <span v-else class="text-xs text-[var(--text-tertiary)]">—</span>
        </template>
        <template #cell-model="{ row }">
          <LogModelName :model="(row as LogItem).model" />
          <LogModelMismatch :log="row as LogItem" />
          <div
            v-if="getLogRequestPluginsCount(row as LogItem) > 0"
            class="mt-1"
          >
            <StatusChip tone="info" data-log-plugin-badge>
              {{ t('logs.pluginProcessed') }}
            </StatusChip>
          </div>
        </template>
        <template #cell-channel="{ row }">
          <div class="min-w-0">
            <div class="flex items-center gap-1">
              <span
                v-if="readingAll && (row as LogItem).channel_id"
                class="shrink-0 rounded border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-1 font-mono text-[0.6875rem] text-[var(--text-secondary)]"
              >
                #{{ (row as LogItem).channel_id }}
              </span>
              <span
                v-if="getLogRetryChain(row as LogItem).length > 1"
                data-log-retry-chain
                class="inline-flex shrink-0 items-center gap-0.5 rounded bg-[var(--status-warning-soft)] px-1 py-0.5 font-mono text-[0.6875rem] text-[var(--status-warning-text)]"
                :title="`${t('logs.retryChain')}: ${getLogRetryChain(
                  row as LogItem
                )
                  .map((id) => `#${id}`)
                  .join(' → ')}`"
              >
                <GitBranch :size="10" aria-hidden="true" />
                {{ getLogRetryChain(row as LogItem).length }}
              </span>
            </div>
            <p
              class="truncate text-xs text-[var(--text-secondary)]"
              :title="sensitiveVisible ? (row as LogItem).channel : undefined"
            >
              {{
                (row as LogItem).channel
                  ? sensitiveVisible
                    ? (row as LogItem).channel
                    : '••••'
                  : '—'
              }}
            </p>
            <RouterLink
              v-if="hasRouter && logLinkedTask(row as LogItem)"
              :to="{
                name: logLinkedTask(row as LogItem)!.routeName,
                query: logLinkedTask(row as LogItem)!.query,
              }"
              class="mt-0.5 block truncate font-mono text-[0.6875rem] text-[var(--accent-text)] underline-offset-2 hover:underline"
              :title="t('logs.openLinkedTask')"
            >
              {{ logLinkedTask(row as LogItem)!.taskId }}
            </RouterLink>
          </div>
        </template>
        <template #cell-reasoning="{ row }">
          <LogReasoningEffort :log="row as LogItem" />
        </template>
        <template #cell-performance="{ row }">
          <LogPerformanceCell :log="row as LogItem" />
        </template>
        <template #cell-usage="{ row }">
          <LogUsageCell :log="row as LogItem" />
        </template>
        <template #cell-cost="{ row }">
          <LogCost
            :quota="(row as LogItem).quota"
            :has-tool-surcharge="hasLogToolSurcharge(row as LogItem)"
            :masked="!sensitiveVisible"
          />
        </template>
        <template #cell-content="{ row }">
          <LogDetailTrigger
            align="right"
            :content="logContentText(row as LogItem, getLocale())"
            :label="t('logs.viewLogDetails')"
            @activate="openLogDetails(row as LogItem)"
          />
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

    <section
      v-if="!loadError || loading"
      class="lg:hidden"
      :aria-label="t('relayLogs.tabConsume')"
    >
      <div v-if="loading" class="sibling-space-y-3" aria-busy="true">
        <SkeletonBlock
          v-for="index in Math.min(pageSize, 5)"
          :key="index"
          bordered
          rounded="xl"
          class="h-56"
        />
      </div>

      <div v-else-if="rows.length" class="sibling-space-y-3">
        <LogMobileCard
          v-for="row in rows"
          :key="row.id"
          :log="row"
          :show-account="readingAll"
          :sensitive-visible="sensitiveVisible"
          @view-details="openLogDetails"
        />
      </div>

      <div
        v-else
        class="pencil-surface rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
      >
        <EmptyState
          :title="t('logs.emptyTitle')"
          :hint="t('logs.emptyHint')"
          illustration="empty-logs"
        />
      </div>

      <div
        class="pencil-surface mt-3 rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)]"
      >
        <TablePagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :total="total"
        />
      </div>
    </section>

    <ConsoleModal
      :open="detailLog !== null"
      :title="t('logs.detailTitle')"
      size="lg"
      footer-border
      @close="closeLogDetails"
    >
      <template v-if="detailLog">
        <LogBillingDetail :log="detailLog" :show-account="readingAll" />
      </template>
      <template #footer>
        <div class="flex justify-end">
          <ConsoleButton variant="secondary" @click="closeLogDetails">
            {{ t('common.close') }}
          </ConsoleButton>
        </div>
      </template>
    </ConsoleModal>

    <!-- export modal -->
    <ConsoleModal
      :open="exportOpen"
      :title="t('logs.exportTitle')"
      size="lg"
      @close="closeExport"
    >
      <FormField group :label="t('logs.dateRange')">
        <DateRangePicker
          v-model:start="exportStartDate"
          v-model:end="exportEndDate"
          presentation="inline"
          class="w-full"
        />
        <p class="mt-2 text-sm text-[var(--text-secondary)]">
          {{ t('logs.exportRangeHint') }}
        </p>
      </FormField>
      <FormField group :label="t('logs.docType')">
        <FilterSelect
          v-model="exportType"
          :options="[
            { value: 'csv', label: 'CSV' },
            { value: 'excel', label: 'Excel' },
            { value: 'json', label: 'JSON' },
          ]"
          :label="t('logs.docType')"
        />
      </FormField>
      <template #footer>
        <p
          v-if="exporting && exportProgress.files > 0"
          class="mb-2 text-sm text-[var(--text-secondary)]"
        >
          {{ t('logs.exportMultipleFiles') }}
        </p>
        <p
          v-if="exporting"
          class="mb-3 text-sm text-[var(--text-secondary)]"
          role="status"
          aria-live="polite"
        >
          {{
            exportProgress.files > 0
              ? t('logs.exportProgressFiles', exportProgress)
              : t('logs.exportProgress', exportProgress)
          }}
        </p>
        <ConsoleButton
          v-if="exporting"
          size="lg"
          block
          variant="secondary"
          @click="cancelExport"
          >{{ t('logs.cancelExport') }}</ConsoleButton
        >
        <ConsoleButton v-else size="lg" block @click="doExport">{{
          t('common.confirm')
        }}</ConsoleButton>
      </template>
    </ConsoleModal>
  </div>
</template>

<style scoped>
[data-log-page] :deep(.data-table-shell td) {
  padding-inline: 0.5rem;
}
[data-log-page] :deep(.data-table-shell td:first-child) {
  padding-left: 0.875rem;
}
[data-log-page] :deep(.data-table-shell td:last-child) {
  padding-right: 0.875rem;
}
[data-log-page] :deep(.data-table-body-viewport td) {
  padding-block: 0.625rem;
}

.col-panel-enter-active,
.col-panel-leave-active {
  transition:
    opacity 0.15s ease,
    transform 0.15s ease;
}
.col-panel-enter-from,
.col-panel-leave-to {
  opacity: 0;
  transform: translateY(6px) scale(0.97);
}
</style>

<!-- DataTable rows render outside this view's scope, so the row tint is scoped
     by the page root instead of the component. -->
<style>
[data-log-page] tr.log-row-danger {
  background: color-mix(in srgb, var(--status-danger-soft) 55%, transparent);
}

[data-log-page] tr.log-row-danger:hover {
  background: color-mix(
    in srgb,
    var(--status-danger-soft) 55%,
    var(--state-hover-layer)
  );
}

[data-log-page] tr.log-row-info {
  background: color-mix(in srgb, var(--status-info-soft) 55%, transparent);
}

[data-log-page] tr.log-row-info:hover {
  background: color-mix(
    in srgb,
    var(--status-info-soft) 55%,
    var(--state-hover-layer)
  );
}

[data-log-page] tr.log-row-warning {
  background: color-mix(in srgb, var(--status-warning-soft) 55%, transparent);
}

[data-log-page] tr.log-row-warning:hover {
  background: color-mix(
    in srgb,
    var(--status-warning-soft) 55%,
    var(--state-hover-layer)
  );
}
</style>
