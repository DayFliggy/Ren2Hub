<script setup lang="ts">
import { computed } from 'vue'
import { formatDate } from '@/utils/format'

const props = defineProps<{ created: number; stacked?: boolean }>()
const date = computed(() => formatDate(props.created))
const time = computed(() =>
  new Date(props.created * 1000).toTimeString().slice(0, 8)
)
</script>

<template>
  <time
    class="whitespace-nowrap font-mono text-xs tabular-nums"
    :title="`${date} ${time}`"
  >
    <template v-if="stacked">
      <span class="block text-[var(--text-secondary)]">{{ time }}</span>
      <span class="block text-[0.6875rem] text-[var(--text-tertiary)]">{{
        date.slice(5)
      }}</span>
    </template>
    <template v-else>{{ date }} {{ time }}</template>
  </time>
</template>
