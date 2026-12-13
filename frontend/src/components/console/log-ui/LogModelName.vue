<script setup lang="ts">
import { computed } from 'vue'
import VendorLogo from '@/components/console/models/VendorLogo.vue'
import { resolveModelProvider } from '@/utils/modelProvider'

const props = defineProps<{ model: string; mobile?: boolean }>()
const vendor = computed(() => resolveModelProvider(props.model)?.name)
</script>

<template>
  <div class="flex min-w-0 items-center gap-1.5">
    <VendorLogo v-if="vendor" :vendor="vendor" :size="mobile ? 22 : 18" />
    <component
      :is="mobile ? 'h3' : 'span'"
      data-log-model
      class="truncate font-mono leading-5 text-[var(--text-primary)]"
      :class="
        mobile
          ? 'text-[0.9375rem] font-semibold'
          : 'text-[0.8125rem] font-medium'
      "
      :title="model"
      >{{ model || '—' }}</component
    >
  </div>
</template>
