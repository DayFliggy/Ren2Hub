<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { topupBonusApi } from '@/api/topupBonus'
import { topupBonusMessages } from '@/i18n/topupBonus'
import {
  TOPUP_BONUS_RECONCILIATION_STATES,
  type TopupBonusReconciliationRow,
  type TopupBonusReconciliationState,
} from '@/types/topupBonus'
import { ApiError } from '@/api/types'

import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ErrorBanner from '@/components/common/ErrorBanner.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'

const emit = defineEmits<{
  (e: 'resolved'): void
}>()

const { t, locale } = useI18n({
  useScope: 'local',
  messages: topupBonusMessages,
})

const items = ref<TopupBonusReconciliationRow[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const selectedState = ref<TopupBonusReconciliationState | ''>('')
const dateStart = ref('')
const dateEnd = ref('')
const loading = ref(false)
const error = ref('')

// Resolve Dialog
const resolveTarget = ref<TopupBonusReconciliationRow | null>(null)
const resolving = ref(false)
const resolveError = ref('')
const resolveQuota = ref('')
const resolveEvidence = ref('')

const notice = ref('')
function displayTime(seconds: number) {
  return (
    new Date(seconds * 1000).toLocaleString(locale.value, {
      timeZone: 'UTC',
      hour12: false,
    }) + ' UTC'
  )
}
const request = useLatestRequest()
const resolveRequest = useLatestRequest()

async function load() {
  loading.value = true
  error.value = ''

  const start = dateStart.value
    ? Math.floor(new Date(dateStart.value).getTime() / 1000)
    : undefined
  const end = dateEnd.value
    ? Math.floor(new Date(dateEnd.value).getTime() / 1000) + 86400
    : undefined

  const run = await request.run((signal) =>
    topupBonusApi.listReconciliation(
      {
        page: page.value,
        page_size: pageSize,
        state: selectedState.value || undefined,
        start,
        end,
      },
      signal
    )
  )
  if (run.stale) return
  loading.value = false
  if (run.ok) {
    items.value = run.value.items
    total.value = run.value.total
  } else {
    items.value = []
    total.value = 0
    error.value = t('reconciliation.failed')
  }
}

function openResolve(row: TopupBonusReconciliationRow) {
  resolveTarget.value = row
  resolveQuota.value = ''
  notice.value = ''
  resolveEvidence.value = ''
  resolveError.value = ''
}

async function doResolve() {
  if (!resolveTarget.value || resolving.value || loading.value) return
  const target = resolveTarget.value
  const quota = Number(resolveQuota.value)
  const evidence = resolveEvidence.value.trim()
  if (
    !/^(0|[1-9][0-9]*)$/.test(resolveQuota.value) ||
    !Number.isSafeInteger(quota) ||
    !evidence ||
    [...evidence].length > 500
  ) {
    resolveError.value = t('reconciliation.invalid')
    return
  }
  resolving.value = true
  resolveError.value = ''

  const run = await resolveRequest.run((signal) =>
    topupBonusApi.resolveReconciliation(
      target.id,
      {
        expected_version: target.version,
        quota,
        evidence,
      },
      signal
    )
  )

  if (run.stale) return
  resolving.value = false
  if (run.ok) {
    resolveTarget.value = null
    emit('resolved')
    await load()
  } else {
    if (run.error instanceof ApiError && run.error.status === 409) {
      resolveTarget.value = null
      notice.value = t('reconciliation.conflict')
      await load() // Auto refresh to resolve conflict
    } else {
      resolveError.value = t('reconciliation.failed')
    }
  }
}

function changePage(delta: number) {
  page.value = Math.max(1, page.value + delta)
  load()
}

watch([selectedState, dateStart, dateEnd], () => {
  page.value = 1
  load()
})

onMounted(load)
</script>

<template>
  <section data-reconciliation class="bonus-block min-w-0 text-sm">
    <div class="flex flex-col gap-4 mb-4">
      <div class="flex justify-between items-center">
        <h3 class="font-bold">{{ t('reconciliation.title') }}</h3>
        <ConsoleButton
          variant="secondary"
          size="sm"
          :disabled="loading"
          @click="load"
          >{{ t('status.refresh') }}</ConsoleButton
        >
      </div>

      <p class="admin-muted">{{ t('reconciliation.scope') }}</p>
      <p v-if="notice" role="alert">{{ notice }}</p>
      <div class="flex gap-2 items-center flex-wrap">
        <div class="admin-field">
          <label class="text-xs">{{ t('reconciliation.filter.start') }}</label>
          <input
            v-model="dateStart"
            :aria-label="t('reconciliation.filter.start')"
            type="date"
            class="admin-input"
          />
        </div>
        <div class="admin-field">
          <label class="text-xs">{{ t('reconciliation.filter.end') }}</label>
          <input
            v-model="dateEnd"
            :aria-label="t('reconciliation.filter.end')"
            type="date"
            class="admin-input"
          />
        </div>
        <div class="admin-field">
          <label class="text-xs">{{ t('reconciliation.filter.state') }}</label>
          <select
            v-model="selectedState"
            :aria-label="t('reconciliation.filter.state')"
            class="admin-input"
          >
            <option value="">{{ t('reconciliation.all') }}</option>
            <option
              v-for="s in TOPUP_BONUS_RECONCILIATION_STATES"
              :key="s"
              :value="s"
            >
              {{ t(`reconciliation.state.${s}`) }}
            </option>
          </select>
        </div>
        <ConsoleButton class="mt-4" size="sm" @click="load">{{
          t('reconciliation.filter.apply')
        }}</ConsoleButton>
      </div>
    </div>

    <ErrorBanner v-if="error" :message="error" @retry="load" />

    <SkeletonBlock v-if="loading && items.length === 0" class="h-32" />
    <p v-else-if="!items.length && !error" class="admin-muted">
      {{ t('reconciliation.empty') }}
    </p>
    <div
      v-for="row of items"
      :key="row.id"
      class="grid min-w-0 gap-2 border-t border-[var(--border-subtle)] py-3"
      data-usage-record
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center flex-wrap gap-2">
          <StatusChip
            :tone="
              row.state === 'resolved'
                ? 'success'
                : row.state === 'pending'
                  ? 'info'
                  : 'warning'
            "
            >{{ t('reconciliation.state.' + row.state) }}</StatusChip
          >
          <strong>{{
            row.user_id
              ? t('reconciliation.user', { id: row.user_id })
              : t('reconciliation.site')
          }}</strong>
          <span class="tabular-nums admin-muted">{{
            displayTime(row.hour_utc)
          }}</span>
        </div>
        <ConsoleButton
          v-if="row.state === 'unknown'"
          data-resolve
          size="sm"
          :disabled="loading || resolving"
          @click="openResolve(row)"
          >{{ t('reconciliation.resolve') }}</ConsoleButton
        >
      </div>
      <details class="[overflow-wrap:anywhere]">
        <summary class="cursor-pointer">
          {{ t('reconciliation.detail') }} ·
          {{ row.state === 'gap' ? '—' : row.quota }}
        </summary>
        <code>{{ row.id }}</code>
        <p v-if="row.state === 'gap'">{{ t('reconciliation.missing') }}</p>
        <template v-if="row.state === 'resolved'"
          ><p>
            {{
              t('reconciliation.audit', {
                original: row.original_quota,
                actor: row.resolved_by,
                time: displayTime(row.resolved_at),
              })
            }}
          </p>
          <p class="whitespace-pre-wrap">{{ row.evidence }}</p></template
        >
      </details>
    </div>
    <div
      v-if="total > pageSize || page > 1"
      class="flex flex-wrap justify-between items-center gap-2"
    >
      <ConsoleButton
        size="sm"
        variant="secondary"
        :disabled="loading || page <= 1"
        @click="changePage(-1)"
        >{{ t('reconciliation.prev') }}</ConsoleButton
      >
      <span>{{ t('reconciliation.page', { page, count: total }) }}</span>
      <ConsoleButton
        size="sm"
        variant="secondary"
        :disabled="loading || page * pageSize >= total"
        @click="changePage(1)"
        >{{ t('reconciliation.next') }}</ConsoleButton
      >
    </div>
    <ConfirmDialog
      v-if="resolveTarget"
      :open="!!resolveTarget"
      :title="t('reconciliation.resolveTitle')"
      :confirm-text="t('reconciliation.resolveConfirm')"
      :loading="resolving"
      @confirm="doResolve"
      @cancel="resolveTarget = null"
    >
      <div class="grid gap-4">
        <p v-if="resolveTarget">
          {{ t('reconciliation.user', { id: resolveTarget.user_id }) }} ·
          {{ displayTime(resolveTarget.hour_utc) }} ·
          {{ resolveTarget.original_quota }}
        </p>
        <p>{{ t('reconciliation.scope') }}</p>
        <p v-if="resolveError" role="alert" class="admin-error">
          {{ resolveError }}
        </p>
        <div class="admin-field">
          <label>{{ t('reconciliation.quota') }}</label>
          <input
            v-model="resolveQuota"
            :aria-label="t('reconciliation.quota')"
            type="text"
            inputmode="numeric"
            class="admin-input"
          />
          <p class="admin-muted text-xs">{{ t('reconciliation.quotaHint') }}</p>
        </div>
        <div class="admin-field">
          <label>{{ t('reconciliation.evidence') }}</label>
          <textarea
            v-model="resolveEvidence"
            :aria-label="t('reconciliation.evidence')"
            :placeholder="t('reconciliation.evidencePlaceholder')"
            class="admin-input"
            rows="3"
            maxlength="500"
          />
        </div>
      </div>
    </ConfirmDialog>
  </section>
</template>
