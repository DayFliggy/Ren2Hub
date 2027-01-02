<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import StatusChip from '@/components/common/StatusChip.vue'

export type EpayProbeCode =
  | 'configuration'
  | 'transport'
  | 'gateway'
  | 'missing_signature'
  | 'invalid_signature'

export type EpayProbeState =
  | { status: 'idle' }
  | { status: 'probing' }
  | { status: 'passed' }
  | { status: 'failed'; code: EpayProbeCode; message: string }

defineProps<{
  state: EpayProbeState
  required: boolean
  disabled?: boolean
}>()

const emit = defineEmits<{ probe: [] }>()
const { t } = useI18n()

function failureDetailKey(code: EpayProbeCode): string {
  return `systemSettings.epayProbe.codes.${code}`
}
</script>

<template>
  <section
    class="mt-6 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low,var(--surface-muted))] p-4"
    data-testid="epay-rsa-probe-panel"
  >
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <h4 class="text-sm font-semibold text-[var(--text-primary)]">
            {{ t('systemSettings.epayProbe.title') }}
          </h4>
          <StatusChip
            v-if="state.status === 'passed'"
            tone="success"
            data-testid="epay-probe-status"
          >
            {{ t('systemSettings.epayProbe.passed') }}
          </StatusChip>
          <StatusChip
            v-else-if="state.status === 'failed'"
            tone="danger"
            data-testid="epay-probe-status"
          >
            {{ t('systemSettings.epayProbe.failed') }}
          </StatusChip>
          <StatusChip
            v-else-if="required"
            tone="warning"
            data-testid="epay-probe-status"
          >
            {{ t('systemSettings.epayProbe.required') }}
          </StatusChip>
        </div>
        <p class="mt-1 text-xs text-[var(--text-secondary)]">
          {{ t('systemSettings.epayProbe.gatewayNotice') }}
        </p>
      </div>
      <ConsoleButton
        variant="secondary"
        size="sm"
        :loading="state.status === 'probing'"
        :disabled="disabled || state.status === 'probing'"
        data-testid="epay-probe-button"
        @click="emit('probe')"
      >
        {{
          state.status === 'probing'
            ? t('systemSettings.epayProbe.probing')
            : t('systemSettings.epayProbe.action')
        }}
      </ConsoleButton>
    </div>

    <p
      v-if="state.status === 'failed'"
      role="alert"
      class="mt-3 rounded-lg border border-[var(--status-danger)]/30 bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
      data-testid="epay-probe-error"
    >
      {{ t(failureDetailKey(state.code)) }}
      <span v-if="state.message" class="ml-1 opacity-90">
        ({{ state.message }})
      </span>
    </p>
    <p
      v-else-if="state.status === 'passed'"
      role="status"
      class="mt-3 text-xs text-[var(--status-success-text)]"
    >
      {{ t('systemSettings.epayProbe.passedHint') }}
    </p>
  </section>
</template>
