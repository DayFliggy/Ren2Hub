<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import StatusChip from '@/components/common/StatusChip.vue'
import type { ChannelMonitorEffective } from '@/types/systemSettings'

const props = defineProps<{
  effective: ChannelMonitorEffective
  savedEnabled: boolean
  savedInspectMinutes: number | string
  savedRecoveryMinutes: number | string
}>()

const { t } = useI18n()

const modeLabel = computed(() => {
  switch (props.effective.channel_test_mode) {
    case 'auto_ban_only':
      return t('systemSettings.options.autoBanOnly')
    case 'passive_recovery':
      return t('systemSettings.options.passiveRecovery')
    default:
      return t('systemSettings.options.scheduledAll')
  }
})

const envOverrides = computed(() => {
  const list: string[] = []
  if (props.effective.enabled_by) list.push(props.effective.enabled_by)
  if (
    props.effective.interval_by &&
    props.effective.interval_by !== props.effective.enabled_by
  ) {
    list.push(props.effective.interval_by)
  }
  return list
})
const hasEnvOverrides = computed(() => envOverrides.value.length > 0)
</script>

<template>
  <section
    class="mb-6 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low,var(--surface-muted))] p-4"
    data-testid="channel-monitor-summary"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-2">
        <h4 class="text-sm font-semibold text-[var(--text-primary)]">
          {{ t('systemSettings.channelMonitor.title') }}
        </h4>
        <StatusChip
          :tone="effective.auto_test_channel_enabled ? 'success' : 'neutral'"
        >
          {{
            effective.auto_test_channel_enabled
              ? t('systemSettings.channelMonitor.enabled')
              : t('systemSettings.channelMonitor.disabled')
          }}
        </StatusChip>
        <StatusChip v-if="hasEnvOverrides" tone="warning">
          {{
            t('systemSettings.channelMonitor.envOverride', {
              vars: envOverrides.join(', '),
            })
          }}
        </StatusChip>
      </div>
      <span
        v-if="effective.node_name"
        class="font-mono text-xs text-[var(--text-tertiary)]"
      >
        {{ effective.node_name }}
      </span>
    </div>

    <dl class="mt-3 grid gap-3 text-xs sm:grid-cols-2 lg:grid-cols-4">
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('systemSettings.channelMonitor.effectiveInspect') }}
        </dt>
        <dd class="mt-0.5 font-medium tabular-nums text-[var(--text-primary)]">
          {{
            t('systemSettings.channelMonitor.minutesValue', {
              value: effective.auto_test_channel_minutes,
            })
          }}
          <span class="ml-1 text-[var(--text-tertiary)]">
            ({{
              t('systemSettings.channelMonitor.savedValue', {
                value: savedInspectMinutes,
              })
            }})
          </span>
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('systemSettings.channelMonitor.effectiveRecovery') }}
        </dt>
        <dd class="mt-0.5 font-medium tabular-nums text-[var(--text-primary)]">
          {{
            t('systemSettings.channelMonitor.minutesValue', {
              value: effective.channel_recovery_minutes,
            })
          }}
          <span class="ml-1 text-[var(--text-tertiary)]">
            ({{
              Number(savedRecoveryMinutes) === 0
                ? t('systemSettings.channelMonitor.inheritSaved')
                : t('systemSettings.channelMonitor.savedValue', {
                    value: savedRecoveryMinutes,
                  })
            }})
          </span>
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('systemSettings.channelMonitor.scopeMode') }}
        </dt>
        <dd class="mt-0.5 font-medium text-[var(--text-primary)]">
          {{ modeLabel }}
        </dd>
      </div>
      <div>
        <dt class="text-[var(--text-tertiary)]">
          {{ t('systemSettings.channelMonitor.concurrency') }}
        </dt>
        <dd class="mt-0.5 font-medium tabular-nums text-[var(--text-primary)]">
          {{ effective.channel_test_concurrency }}
        </dd>
      </div>
    </dl>
  </section>
</template>
