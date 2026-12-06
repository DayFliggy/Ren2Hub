<template>
  <span class="relative flex h-2 w-2" aria-hidden="true">
    <span
      v-if="phase === 'ready'"
      class="absolute inline-flex h-full w-full rounded-full opacity-70 motion-safe:animate-ping"
      :style="{
        background: 'var(--status-success)',
        animationPlayState: visibility === 'hidden' ? 'paused' : undefined,
      }"
    />
    <span
      class="relative inline-flex h-2 w-2 rounded-full"
      :style="{ background: color }"
    />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useDocumentVisibility } from '@vueuse/core'
import { storeToRefs } from 'pinia'

import { useAppStore } from '@/stores'

const visibility = useDocumentVisibility()
const { phase } = storeToRefs(useAppStore())
const color = computed(() => {
  if (phase.value === 'ready') return 'var(--status-success)'
  if (phase.value === 'degraded') return 'var(--status-warning)'
  if (phase.value === 'error') return 'var(--status-danger)'
  return 'var(--text-tertiary)'
})
</script>
