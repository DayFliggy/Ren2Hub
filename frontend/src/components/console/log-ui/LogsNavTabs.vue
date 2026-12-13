<script setup lang="ts">
/**
 * Shared switcher for the log center. Rendered inside the PageBreadcrumb action
 * slot so the breadcrumb and the four primary categories share one row:
 * Calls (/usage-logs), Async tasks (/usage-logs/task & /usage-logs/drawing),
 * Quota ledger (/usage-logs/quota), and Audit logs (/usage-logs/audit).
 */
import { ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useTableScrollFade } from '@/composables/useTableScrollFade'
import { useAppStore } from '@/stores/app'

defineProps<{ active: 'calls' | 'tasks' | 'quota' | 'audit' }>()

const { t } = useI18n()
const app = useAppStore()
const scrollContainer = ref<HTMLElement | null>(null)
const { canScrollLeft, canScrollRight, updateScrollFade } =
  useTableScrollFade(scrollContainer)

const tabs = [
  { key: 'calls', routeName: 'logs', labelKey: 'relayLogs.tabConsume' },
  { key: 'tasks', routeName: 'logs-tasks', labelKey: 'relayLogs.tabTasks' },
  { key: 'quota', routeName: 'logs-quota', labelKey: 'relayLogs.tabQuota' },
  {
    key: 'audit',
    routeName: 'logs-audit',
    labelKey: 'relayLogs.tabAudit',
    feature: 'audit',
  },
] as const
</script>

<template>
  <div
    class="logs-nav-tabs relative w-full max-w-full sm:w-auto overflow-hidden rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] sm:ml-auto"
  >
    <div
      v-if="canScrollLeft"
      class="logs-nav-fade logs-nav-fade--start"
      aria-hidden="true"
    />
    <div
      v-if="canScrollRight"
      class="logs-nav-fade logs-nav-fade--end"
      aria-hidden="true"
    />
    <div
      ref="scrollContainer"
      class="subtle-scroll max-w-full overflow-x-auto"
      @scroll.passive="updateScrollFade"
    >
      <nav
        class="flex min-w-full w-max items-center gap-1 p-1"
        :aria-label="t('relayLogs.tabsLabel')"
      >
        <RouterLink
          v-for="tab in tabs.filter(
            (item) => !('feature' in item) || app.isFeatureEnabled(item.feature)
          )"
          :key="tab.key"
          :to="{ name: tab.routeName }"
          class="logs-nav-tab flex min-h-11 flex-1 items-center justify-center whitespace-nowrap rounded-lg px-1 py-1.5 text-xs sm:flex-none sm:px-3 sm:text-sm font-medium transition-colors focus-ring lg:min-h-8"
          :class="
            active === tab.key
              ? 'is-active bg-[var(--accent-soft)] text-[var(--accent-text)] font-semibold shadow-none'
              : 'text-[var(--text-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--text-primary)]'
          "
          :aria-current="active === tab.key ? 'page' : undefined"
        >
          {{ t(tab.labelKey) }}
        </RouterLink>
      </nav>
    </div>
  </div>
</template>

<style scoped>
.logs-nav-fade {
  pointer-events: none;
  position: absolute;
  top: 0;
  bottom: 0;
  z-index: 10;
  width: 1.5rem;
}
.logs-nav-fade--start {
  left: 0;
  background: linear-gradient(to right, var(--surface-solid), transparent);
}
.logs-nav-fade--end {
  right: 0;
  background: linear-gradient(to left, var(--surface-solid), transparent);
}

html.dark .logs-nav-fade--start {
  background: linear-gradient(
    to right,
    var(--studio-control-track),
    transparent
  );
}
html.dark .logs-nav-fade--end {
  background: linear-gradient(
    to left,
    var(--studio-control-track),
    transparent
  );
}
html.dark .logs-nav-tabs {
  background: var(--studio-control-track);
  border-color: var(--outline-variant);
  box-shadow: inset 0 1px 2px rgba(0, 0, 0, 0.22);
}

html.dark .logs-nav-tab.is-active {
  background: var(--studio-control-thumb);
  color: var(--text-primary);
  box-shadow: var(--studio-control-thumb-shadow);
}

@media (pointer: coarse) {
  .logs-nav-tab {
    min-height: 2.75rem;
  }
}
</style>
