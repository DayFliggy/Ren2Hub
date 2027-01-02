<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId } from 'vue'
import { MoreHorizontal, Trash2 } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { systemManagementApi, type SystemTask } from '@/api/systemManagement'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import OpsCard from './OpsCard.vue'
import TablePagination from '@/components/common/TablePagination.vue'
import SystemTaskSection from '@/components/admin/SystemTaskSection.vue'
import { useSystemManagement } from '@/composables/useSystemManagement'
import { opsMonitorMessages } from '@/i18n/opsMonitor'
import { systemManagementMessages } from '@/i18n/systemManagement'
import { formatTimestamp } from '@/utils/opsFormat'
import '@/components/admin/admin.css'

// One local composer per component: Vue I18n reuses the first local scope.
const { t, te, locale } = useI18n({
  useScope: 'local',
  messages: {
    'zh-CN': {
      ...systemManagementMessages['zh-CN'],
      ops: opsMonitorMessages['zh-CN'],
    },
    en: { ...systemManagementMessages.en, ops: opsMonitorMessages.en },
  },
})
const {
  active,
  history,
  activeTasks,
  historyTasks,
  taskTypes,
  historyType,
  historyStatus,
  historyPage,
  historyPageSize,
  historyTotal,
} = useSystemManagement()

const typeLabel = (type: string) => (te(type) ? t(type) : type)
const date = (stamp: number | null) => formatTimestamp(stamp, locale.value)
// The cleanup boundary is picked to the second, so confirm it to the second.
const cleanupDate = (stamp: number) =>
  new Intl.DateTimeFormat(locale.value, {
    dateStyle: 'medium',
    timeStyle: 'medium',
  }).format(stamp * 1000)
const taskTypesId = useId()

const result = ref('')
const taskDetail = ref<SystemTask | null>(null)
let disposed = false
onBeforeUnmount(() => {
  disposed = true
})

const historyTarget = ref<{
  type: string
  status: '' | 'succeeded' | 'failed'
} | null>(null)
const clearingHistory = ref(false)
const historyDeleteError = ref('')
const historyDeleteMessage = computed(() =>
  t('deleteHistoryMessage', {
    type: historyTarget.value?.type
      ? typeLabel(historyTarget.value.type)
      : t('allTypes'),
    status: historyTarget.value?.status
      ? t(historyTarget.value.status)
      : t('allStatuses'),
  })
)

function confirmHistoryCleanup() {
  historyDeleteError.value = ''
  historyTarget.value = { type: historyType.value, status: historyStatus.value }
}

async function deleteHistory() {
  if (!historyTarget.value || clearingHistory.value) return
  clearingHistory.value = true
  historyDeleteError.value = ''
  try {
    const count = await systemManagementApi.deleteHistory(historyTarget.value)
    if (disposed) return
    result.value = t('historyDeleted', { count })
    historyTarget.value = null
    if (historyPage.value !== 1) historyPage.value = 1
    else await history.refresh()
  } catch (cause) {
    if (!disposed)
      historyDeleteError.value =
        cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (!disposed) clearingHistory.value = false
  }
}

const logDialog = ref(false)
const logMenu = ref<HTMLDetailsElement | null>(null)
const before = ref('')
const logTarget = ref<number | null>(null)
const creating = ref(false)
const logError = ref('')

function openLogDialog() {
  if (logMenu.value) logMenu.value.open = false
  logError.value = ''
  logDialog.value = true
}

function confirmLogCleanup() {
  const timestamp = Date.parse(before.value)
  if (
    !Number.isFinite(timestamp) ||
    timestamp <= 0 ||
    timestamp >= Date.now()
  ) {
    logError.value = t('invalidDate')
    return
  }
  logError.value = ''
  logTarget.value = Math.floor(timestamp / 1000)
}

async function refreshTasks() {
  await Promise.all([active.refresh(), history.refresh()])
}

async function cleanLogs() {
  if (!logTarget.value || creating.value) return
  creating.value = true
  logError.value = ''
  result.value = ''
  try {
    const task = await systemManagementApi.cleanup(logTarget.value)
    if (disposed) return
    result.value = t('cleanupCreated', { id: task.task_id })
    logTarget.value = null
    logDialog.value = false
    await Promise.all([active.refresh(), history.refresh()])
  } catch (cause) {
    if (!disposed)
      logError.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (!disposed) creating.value = false
  }
}
</script>

<template>
  <OpsCard
    :title="t('ops.tasks.title')"
    :scope="t('ops.rootOnly')"
    :loading="active.loading.value || history.loading.value"
    :loaded="active.data.value !== null || history.data.value !== null"
    :error="
      [active.error.value, history.error.value].filter(Boolean).join(' · ')
    "
    :updated-at="Math.max(active.updatedAt.value, history.updatedAt.value)"
    data-ops-section="tasks"
    @retry="refreshTasks"
  >
    <p v-if="result" class="ops-result" role="status">{{ result }}</p>
    <SystemTaskSection
      :title="t('activeTasks')"
      :empty-text="t('emptyActive')"
      :description="t('ops.native.taskSummaryUnavailable')"
      :tasks="activeTasks"
      :loading="active.loading.value"
      :loaded="active.data.value !== null"
      :error="active.error.value"
      :updated-at="active.updatedAt.value"
      data-ops-task-summary-unavailable
      @refresh="active.refresh"
      @details="taskDetail = $event"
    >
      <template #actions
        ><details
          ref="logMenu"
          class="ops-menu"
          @keydown.esc="logMenu && (logMenu.open = false)"
        >
          <summary :aria-label="t('actions')" :title="t('actions')">
            <MoreHorizontal :size="18" />
          </summary>
          <div class="ops-menu-content" data-handdrawn="menu">
            <button type="button" @click="openLogDialog">
              <Trash2 :size="15" />{{ t('cleanupLogs') }}
            </button>
          </div>
        </details></template
      >
    </SystemTaskSection>
    <SystemTaskSection
      :title="t('historyTasks')"
      :empty-text="t('emptyHistory')"
      :tasks="historyTasks"
      :total="historyTotal"
      collapsible
      data-ops-task-history
      :loading="history.loading.value"
      :loaded="history.data.value !== null"
      :error="history.error.value"
      :updated-at="history.updatedAt.value"
      @refresh="history.refresh"
      @details="taskDetail = $event"
    >
      <template #actions>
        <ConsoleButton
          variant="ghost"
          size="sm"
          :disabled="history.loading.value || !historyTotal || clearingHistory"
          @click="confirmHistoryCleanup"
        >
          <Trash2 :size="15" />{{ t('deleteHistory') }}
        </ConsoleButton>
      </template>
      <template #filters>
        <div class="ops-history-filters">
          <label class="admin-field"
            ><span>{{ t('filterType') }}</span
            ><input
              v-model="historyType"
              :disabled="clearingHistory"
              :list="taskTypesId"
              maxlength="64"
              :placeholder="t('allTypes')"
            />
            <datalist :id="taskTypesId">
              <option v-for="type in taskTypes" :key="type" :value="type">
                {{ typeLabel(type) }}
              </option>
            </datalist></label
          >
          <label class="admin-field"
            ><span>{{ t('filterStatus') }}</span
            ><select v-model="historyStatus" :disabled="clearingHistory">
              <option value="">{{ t('allStatuses') }}</option>
              <option value="succeeded">{{ t('succeeded') }}</option>
              <option value="failed">{{ t('failed') }}</option>
            </select></label
          >
        </div>
      </template>
      <template #footer>
        <TablePagination
          v-model:page="historyPage"
          v-model:page-size="historyPageSize"
          :total="historyTotal"
        />
      </template>
    </SystemTaskSection>
  </OpsCard>

  <ConsoleModal
    :open="taskDetail !== null"
    :title="t('taskDetails')"
    size="lg"
    footer-border
    @close="taskDetail = null"
  >
    <template v-if="taskDetail"
      ><dl class="admin-values">
        <div>
          <dt>{{ t('type') }}</dt>
          <dd>{{ typeLabel(taskDetail.type) }}</dd>
        </div>
        <div>
          <dt>{{ t('status') }}</dt>
          <dd>{{ t(taskDetail.status) }}</dd>
        </div>
        <div>
          <dt>{{ t('taskId') }}</dt>
          <dd>{{ taskDetail.task_id }}</dd>
        </div>
        <div>
          <dt>{{ t('executor') }}</dt>
          <dd>{{ taskDetail.locked_by || '--' }}</dd>
        </div>
        <div>
          <dt>{{ t('created') }}</dt>
          <dd>{{ date(taskDetail.created_at) }}</dd>
        </div>
        <div>
          <dt>{{ t('updated') }}</dt>
          <dd>{{ date(taskDetail.updated_at) }}</dd>
        </div>
        <div>
          <dt>{{ t('processed') }}</dt>
          <dd>
            {{ taskDetail.processed ?? '--' }} / {{ taskDetail.total ?? '--' }}
          </dd>
        </div>
        <div>
          <dt>{{ t('deletedLogs') }}</dt>
          <dd>{{ taskDetail.deleted_count ?? '--' }}</dd>
        </div>
        <template
          v-if="
            taskDetail.type === 'channel_test' && taskDetail.tested !== null
          "
        >
          <div>
            <dt>{{ t('channelTestStats') }}</dt>
            <dd class="tabular-nums">
              {{
                t('channelTestStatsSummary', {
                  tested: taskDetail.tested ?? 0,
                  succeeded: taskDetail.succeeded ?? 0,
                  failed: taskDetail.failed ?? 0,
                  skipped: taskDetail.skipped ?? 0,
                  unsupported: taskDetail.unsupported ?? 0,
                })
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('channelTestStatusChanges') }}</dt>
            <dd class="tabular-nums">
              {{
                t('channelTestChangesSummary', {
                  enabled: taskDetail.enabled ?? 0,
                  disabled: taskDetail.disabled ?? 0,
                })
              }}
            </dd>
          </div>
        </template>
      </dl>
      <div
        v-if="
          taskDetail.recovery_failures.length > 0 ||
          taskDetail.omitted_failures > 0
        "
        class="mt-4 space-y-2"
        data-testid="task-recovery-failures"
      >
        <h3 class="text-sm font-semibold text-[var(--text-primary)]">
          {{ t('recoveryFailures') }}
        </h3>
        <ul class="space-y-1.5 text-xs">
          <li
            v-for="(failure, idx) in taskDetail.recovery_failures"
            :key="`${failure.channel_id}-${idx}`"
            class="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-container-low,var(--surface-muted))] px-3 py-2"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-[var(--text-primary)]">
                #{{ failure.channel_id }}
                <code v-if="failure.model" class="ml-1">{{
                  failure.model
                }}</code>
              </span>
              <span class="font-mono text-[var(--text-tertiary)]">
                {{ failure.elapsed_ms }}ms
                <template v-if="failure.status_code">
                  · HTTP {{ failure.status_code }}</template
                >
              </span>
            </div>
            <p class="mt-0.5 text-[var(--status-danger-text)]">
              {{ failure.reason }}
            </p>
          </li>
        </ul>
        <p
          v-if="taskDetail.omitted_failures > 0"
          class="text-xs text-[var(--text-tertiary)]"
        >
          {{ t('omittedFailures', { count: taskDetail.omitted_failures }) }}
        </p>
      </div>
      <div v-if="taskDetail.error" class="ops-task-detail-error">
        <h3>{{ t('error') }}</h3>
        <pre class="admin-log admin-error">{{ taskDetail.error }}</pre>
      </div></template
    >
    <template #footer
      ><ConsoleButton variant="secondary" @click="taskDetail = null">{{
        t('cancel')
      }}</ConsoleButton></template
    >
  </ConsoleModal>
  <ConsoleModal
    :open="logDialog"
    :title="t('cleanupLogs')"
    :close-disabled="creating"
    @close="logDialog = false"
  >
    <form
      id="log-cleanup-form"
      class="admin-form"
      @submit.prevent="confirmLogCleanup"
    >
      <label class="admin-field"
        ><span>{{ t('cleanupBefore') }}</span
        ><input
          v-model="before"
          type="datetime-local"
          step="1"
          required
          :disabled="creating"
      /></label>
      <p v-if="logError && !logTarget" class="admin-error" role="alert">
        {{ logError }}
      </p>
    </form>
    <template #footer
      ><div class="admin-row-actions">
        <ConsoleButton
          type="submit"
          form="log-cleanup-form"
          :disabled="creating"
          >{{ t('continue') }}</ConsoleButton
        ><ConsoleButton
          variant="secondary"
          :disabled="creating"
          @click="logDialog = false"
          >{{ t('cancel') }}</ConsoleButton
        >
      </div></template
    >
  </ConsoleModal>
  <ConfirmDialog
    :open="logTarget !== null"
    :title="t('cleanupConfirm')"
    :message="
      t('cleanupMessage', { date: logTarget ? cleanupDate(logTarget) : '--' })
    "
    :confirm-text="t('remove')"
    destructive
    :loading="creating"
    @confirm="cleanLogs"
    @cancel="logTarget = null"
    ><p v-if="logError" class="admin-error mt-3" role="alert">
      {{ logError }}
    </p></ConfirmDialog
  >
  <ConfirmDialog
    :open="historyTarget !== null"
    :title="t('deleteHistory')"
    :message="historyDeleteMessage"
    :confirm-text="t('remove')"
    destructive
    :loading="clearingHistory"
    @confirm="deleteHistory"
    @cancel="historyTarget = null"
  >
    <p v-if="historyDeleteError" class="admin-error mt-3" role="alert">
      {{ historyDeleteError }}
    </p>
  </ConfirmDialog>
</template>
