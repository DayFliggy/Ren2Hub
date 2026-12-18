<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import StatusChip from '@/components/common/StatusChip.vue'
import type { LogItem } from '@/types/console'
import { logCallSubkind } from './logClassification'

const props = defineProps<{ log: LogItem }>()
const { t } = useI18n()
const subkind = computed(() => logCallSubkind(props.log))
const labels = {
  violation_fee: { key: 'logs.callSubtypeViolationFee', tone: 'danger' },
  channel_test: { key: 'logs.callSubtypeChannelTest', tone: 'neutral' },
  task_billing: { key: 'logs.callSubtypeTaskBilling', tone: 'info' },
  empty_failure: { key: 'logs.emptyFailure', tone: 'warning' },
  stream_interrupted: { key: 'logs.streamInterrupted', tone: 'warning' },
} as const
</script>

<template>
  <span
    v-if="log.type === 'consume' && !subkind"
    class="inline-flex items-center gap-1.5 text-xs text-[var(--text-secondary)]"
  >
    <span
      aria-hidden="true"
      class="size-1.5 shrink-0 rounded-full bg-[var(--status-success)]"
    />
    {{ t('logs.typeConsume') }}
  </span>
  <span v-else class="inline-flex max-w-full flex-wrap items-center gap-1">
    <StatusChip v-if="log.type === 'error'" tone="danger">{{
      t('logs.typeError')
    }}</StatusChip>
    <StatusChip v-if="subkind" :tone="labels[subkind].tone">{{
      t(labels[subkind].key)
    }}</StatusChip>
  </span>
</template>
