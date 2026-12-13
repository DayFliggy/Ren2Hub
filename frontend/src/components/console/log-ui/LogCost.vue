<script setup lang="ts">
import { computed } from 'vue'
import { formatQuota } from '@/utils/format'

const props = defineProps<{ quota: string }>()
const amount = computed(() => formatQuota(props.quota.replace(/^-/, '')))
</script>

<template>
  <span
    data-log-cost
    class="block max-w-full truncate font-mono text-sm tabular-nums"
    :class="
      quota === '0'
        ? 'text-[var(--text-tertiary)]'
        : 'font-semibold dark:font-medium text-[var(--text-primary)]'
    "
    :title="amount"
    >{{ amount }}</span
  >
</template>
