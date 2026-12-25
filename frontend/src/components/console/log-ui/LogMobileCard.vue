<script setup lang="ts">
import { computed, inject } from 'vue'
import { ChevronRight, GitBranch } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterLink, routerKey } from 'vue-router'

import StatusChip from '@/components/common/StatusChip.vue'
import { getLocale } from '@/i18n'
import type { LogItem } from '@/types/console'

import { logCallSubkind, logLinkedTask } from './logClassification'
import {
  getLogRequestPluginsCount,
  getLogRetryChain,
  hasLogQuotaSaturation,
  hasLogToolSurcharge,
} from './logDetails'
import LogCallStatus from './LogCallStatus.vue'
import LogCost from './LogCost.vue'
import LogTimestamp from './LogTimestamp.vue'
import LogModelName from './LogModelName.vue'
import { logContentText, logTokenName } from './logContent'
import LogDetailTrigger from './LogDetailTrigger.vue'
import LogModelMismatch from './LogModelMismatch.vue'
import LogPerformanceCell from './LogPerformanceCell.vue'
import LogReasoningEffort from './LogReasoningEffort.vue'
import LogUsageCell from './LogUsageCell.vue'

const props = withDefaults(
  defineProps<{
    log: LogItem
    showAccount?: boolean
    showDetailPreview?: boolean
    sensitiveVisible?: boolean
  }>(),
  {
    showAccount: false,
    showDetailPreview: false,
    sensitiveVisible: true,
  }
)

const emit = defineEmits<{
  'view-details': [log: LogItem]
}>()

function onCardClick(event: MouseEvent): void {
  if (
    event.target instanceof Element &&
    event.target.closest(
      'a, button, input, select, textarea, [role="button"], [role="link"]'
    )
  ) {
    return
  }
  // Selecting text to copy a model name or id must not open the detail modal.
  if (window.getSelection()?.toString()) return
  emit('view-details', props.log)
}

const { t } = useI18n()
const hasRouter = Boolean(inject(routerKey, null))

const subkind = computed(() => logCallSubkind(props.log))
const linkedTask = computed(() => logLinkedTask(props.log))
const retryChain = computed(() => getLogRetryChain(props.log))
const pluginCount = computed(() => getLogRequestPluginsCount(props.log))
const quotaSaturated = computed(
  () => props.showAccount && hasLogQuotaSaturation(props.log)
)
const toolSurcharge = computed(() => hasLogToolSurcharge(props.log))
</script>

<template>
  <article
    data-log-mobile-card
    :data-log-type="log.type"
    :data-log-subkind="subkind ?? undefined"
    :data-log-warning="
      quotaSaturated || subkind === 'empty_failure' ? 'true' : undefined
    "
    class="pencil-surface min-w-0 cursor-pointer rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-4 transition-colors hover:border-[var(--border-strong)]"
    :aria-label="t('logs.mobileCardLabel', { model: log.model })"
    @click="onCardClick"
  >
    <header>
      <div class="flex min-w-0 items-center gap-2">
        <div class="min-w-0 flex-1">
          <LogModelName :model="log.model" mobile />
        </div>
        <div class="max-w-[44%]">
          <LogCost
            :quota="log.quota"
            :has-tool-surcharge="toolSurcharge"
            :masked="!sensitiveVisible"
          />
        </div>
        <button
          type="button"
          data-log-card-trigger
          class="touch-target focus-ring relative inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)]"
          :aria-label="t('logs.viewLogDetails')"
          @click="emit('view-details', log)"
        >
          <ChevronRight :size="16" aria-hidden="true" />
        </button>
      </div>
      <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
        <LogCallStatus :log="log" />
        <LogTimestamp
          :created="log.created"
          class="text-[var(--text-tertiary)]"
        />
        <StatusChip v-if="pluginCount > 0" tone="info">
          {{ t('logs.pluginProcessed') }}
        </StatusChip>
        <span
          v-if="retryChain.length > 1"
          class="inline-flex items-center gap-0.5 rounded bg-[var(--status-warning-soft)] px-1.5 py-0.5 font-mono text-[0.6875rem] text-[var(--status-warning-text)]"
          :title="`${t('logs.retryChain')}: ${retryChain.map((id) => `#${id}`).join(' → ')}`"
        >
          <GitBranch :size="10" aria-hidden="true" />
          {{ retryChain.length }}
        </span>
      </div>
      <LogModelMismatch :log="log" />
    </header>

    <section
      class="mt-3 flex min-w-0 flex-col gap-2 rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-3 py-3"
    >
      <LogPerformanceCell :log="log" :interactive="false" />
      <LogUsageCell :log="log" mobile />
      <dl
        class="grid min-w-0 grid-cols-2 gap-x-4 gap-y-2 border-t border-[var(--row-divider-color)] pt-2 text-xs [border-top-style:var(--row-divider-style)]"
      >
        <div class="min-w-0">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.colChannel') }}
          </dt>
          <dd
            class="mt-0.5 truncate text-[0.8125rem] text-[var(--text-secondary)]"
            :title="sensitiveVisible ? log.channel : undefined"
          >
            {{ log.channel ? (sensitiveVisible ? log.channel : '••••') : '—' }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-[var(--text-tertiary)]">{{ t('logs.colToken') }}</dt>
          <dd
            class="mt-0.5 truncate text-[0.8125rem] font-mono text-[var(--text-secondary)]"
            :title="
              sensitiveVisible ? logTokenName(log, getLocale()) : undefined
            "
          >
            {{
              logTokenName(log, getLocale())
                ? sensitiveVisible
                  ? logTokenName(log, getLocale())
                  : '••••'
                : '—'
            }}
          </dd>
        </div>
        <div v-if="showAccount" class="min-w-0">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.colAccount') }}
          </dt>
          <dd
            class="mt-0.5 truncate text-[0.8125rem] text-[var(--text-secondary)]"
            :title="sensitiveVisible ? log.username : undefined"
          >
            {{
              log.username ? (sensitiveVisible ? log.username : '••••') : '—'
            }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-[var(--text-tertiary)]">
            {{ t('logs.colReasoning') }}
          </dt>
          <dd class="mt-1">
            <LogReasoningEffort :log="log" mobile />
          </dd>
        </div>
      </dl>
    </section>

    <RouterLink
      v-if="linkedTask && hasRouter"
      :to="{ name: linkedTask.routeName, query: linkedTask.query }"
      class="mt-2 inline-flex min-h-11 max-w-full items-center [overflow-wrap:anywhere] text-xs font-medium text-[var(--accent-text)] underline-offset-2 hover:underline"
    >
      {{ t('logs.openLinkedTask') }} · {{ linkedTask.taskId }}
    </RouterLink>

    <div v-if="showDetailPreview" class="mt-2 min-w-0">
      <LogDetailTrigger
        :content="logContentText(log, getLocale())"
        :label="t('logs.viewLogDetails')"
        @activate="emit('view-details', log)"
      />
    </div>
  </article>
</template>

<style scoped>
/* Low-intensity semantic tint for failed calls and special billing rows; the
   text keeps its own colour so the tint never carries meaning alone. */
[data-log-mobile-card][data-log-warning='true'] {
  background: color-mix(
    in srgb,
    var(--status-warning-soft) 55%,
    var(--surface-solid)
  );
}

[data-log-mobile-card][data-log-type='error'],
[data-log-mobile-card][data-log-subkind='violation_fee'] {
  background: color-mix(
    in srgb,
    var(--status-danger-soft) 55%,
    var(--surface-solid)
  );
}

[data-log-mobile-card][data-log-subkind='task_billing']:not(
    [data-log-type='error']
  ) {
  background: color-mix(
    in srgb,
    var(--status-info-soft) 55%,
    var(--surface-solid)
  );
}
</style>
