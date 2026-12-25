<script setup lang="ts">
import { computed } from 'vue'
import { Wrench } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { formatQuota } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    quota: string
    hasToolSurcharge?: boolean
    masked?: boolean
  }>(),
  {
    hasToolSurcharge: false,
    masked: false,
  }
)

const { t } = useI18n()
const amount = computed(() => formatQuota(props.quota.replace(/^-/, '')))
const displayAmount = computed(() => (props.masked ? '••••' : amount.value))
</script>

<template>
  <span class="inline-flex max-w-full items-center justify-end gap-1">
    <span
      data-log-cost
      class="inline-block max-w-full truncate rounded-md border px-2 py-0.5 font-mono text-xs tabular-nums"
      :class="
        quota === '0'
          ? 'border-transparent text-[var(--text-tertiary)]'
          : 'border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] font-semibold text-[var(--text-primary)] dark:font-medium'
      "
      :title="masked ? undefined : amount"
      >{{ displayAmount }}</span
    >
    <span
      v-if="hasToolSurcharge"
      data-log-tool-surcharge
      class="inline-flex h-5 shrink-0 items-center gap-0.5 rounded-full bg-[var(--status-warning-soft)] px-1.5 text-[0.6875rem] font-semibold text-[var(--status-warning-text)]"
      :title="t('logs.toolSurchargeHint')"
      :aria-label="t('logs.toolSurchargeHint')"
    >
      <Wrench :size="10" aria-hidden="true" />
      <span aria-hidden="true">+</span>
    </span>
  </span>
</template>
