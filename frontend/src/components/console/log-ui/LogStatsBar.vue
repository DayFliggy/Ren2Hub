<script setup lang="ts">
import { useI18n } from 'vue-i18n'

import type { LogStatContract } from '@/api/liveContracts'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import { formatNumber, formatQuota } from '@/utils/format'

withDefaults(
  defineProps<{
    stats: LogStatContract | null
    loading?: boolean
    sensitiveVisible?: boolean
  }>(),
  {
    loading: false,
    sensitiveVisible: true,
  }
)

const { t } = useI18n()
</script>

<template>
  <div
    v-if="loading || stats"
    data-log-stats-bar
    class="flex flex-wrap items-center gap-2"
  >
    <template v-if="loading && !stats">
      <SkeletonBlock class="h-7 w-32" rounded="md" />
      <SkeletonBlock class="h-7 w-24" rounded="md" />
      <SkeletonBlock class="h-7 w-28" rounded="md" />
    </template>
    <template v-else-if="stats">
      <span
        data-log-stat="usage"
        class="inline-flex h-7 items-center gap-2 rounded-md border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-2.5 text-xs"
      >
        <span
          class="h-3.5 w-0.5 rounded-full bg-[var(--status-info)]"
          aria-hidden="true"
        />
        <span class="text-[var(--text-tertiary)]">{{
          t('logs.statUsage')
        }}</span>
        <span
          class="font-mono font-semibold tabular-nums text-[var(--text-primary)]"
        >
          {{ sensitiveVisible ? formatQuota(stats.quota) : '••••' }}
        </span>
      </span>

      <span
        data-log-stat="rpm"
        class="inline-flex h-7 items-center gap-2 rounded-md border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-2.5 text-xs"
      >
        <span
          class="h-3.5 w-0.5 rounded-full bg-[var(--accent)]"
          aria-hidden="true"
        />
        <span class="text-[var(--text-tertiary)]">{{ t('logs.statRpm') }}</span>
        <span
          class="font-mono font-semibold tabular-nums text-[var(--text-primary)]"
        >
          {{ formatNumber(stats.rpm) }}
        </span>
      </span>

      <span
        data-log-stat="tpm"
        class="inline-flex h-7 items-center gap-2 rounded-md border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] px-2.5 text-xs"
      >
        <span
          class="h-3.5 w-0.5 rounded-full bg-[var(--signal)]"
          aria-hidden="true"
        />
        <span class="text-[var(--text-tertiary)]">{{ t('logs.statTpm') }}</span>
        <span
          class="font-mono font-semibold tabular-nums text-[var(--text-primary)]"
        >
          {{ formatNumber(stats.tpm) }}
        </span>
      </span>
    </template>
  </div>
</template>
