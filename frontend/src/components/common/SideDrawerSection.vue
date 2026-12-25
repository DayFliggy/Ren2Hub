<script setup lang="ts">
import { computed } from 'vue'

export type DrawerSectionTone =
  'neutral' | 'accent' | 'info' | 'success' | 'warning' | 'danger'

const props = withDefaults(
  defineProps<{
    title?: string
    description?: string
    tone?: DrawerSectionTone
  }>(),
  {
    title: '',
    description: '',
    tone: 'neutral',
  }
)

const iconStyle = computed(() => {
  switch (props.tone) {
    case 'accent':
      return {
        background: 'var(--accent-soft)',
        color: 'var(--accent-text)',
      }
    case 'info':
      return {
        background: 'var(--status-info-soft)',
        color: 'var(--status-info-text)',
      }
    case 'success':
      return {
        background: 'var(--status-success-soft)',
        color: 'var(--status-success-text)',
      }
    case 'warning':
      return {
        background: 'var(--status-warning-soft)',
        color: 'var(--status-warning-text)',
      }
    case 'danger':
      return {
        background: 'var(--status-danger-soft)',
        color: 'var(--status-danger-text)',
      }
    default:
      return {
        background: 'var(--surface-muted)',
        color: 'var(--text-secondary)',
      }
  }
})
</script>

<template>
  <section
    data-drawer-section
    class="flex flex-col gap-4 border-b border-[var(--border-subtle)] pb-6 last:border-b-0 last:pb-0"
  >
    <div
      v-if="title || description || $slots.icon || $slots.action"
      class="flex items-start justify-between gap-3"
    >
      <div class="flex min-w-0 flex-1 items-start gap-3">
        <span
          v-if="$slots.icon"
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg"
          :style="iconStyle"
          aria-hidden="true"
        >
          <slot name="icon" />
        </span>
        <div class="min-w-0 flex-1">
          <h3
            v-if="title"
            class="text-sm font-semibold leading-snug tracking-tight text-[var(--text-primary)]"
          >
            {{ title }}
          </h3>
          <p
            v-if="description"
            class="mt-1 text-xs leading-5 text-[var(--text-tertiary)]"
          >
            {{ description }}
          </p>
        </div>
      </div>
      <div v-if="$slots.action" class="shrink-0">
        <slot name="action" />
      </div>
    </div>
    <slot />
  </section>
</template>
