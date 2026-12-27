<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import { api } from '@/api/client'
import { parseChannelPage } from '@/api/channelStatus'
import {
  channelUpstreamRatioApi,
  type ChannelUpstreamRatio,
} from '@/api/channelUpstreamRatio'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  type ProfitMarginWarning,
} from '@/api/profitControl'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamBindingUpdate,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TextInput from '@/components/common/TextInput.vue'
import { upstreamRatioValue } from '@/components/console/channels/upstreamRatioText'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { profitControlText } from '@/i18n/profitControl'
import { useAuthStore } from '@/stores/auth'
import type { AdminChannel } from '@/types/console'
import { isValidChannelRatio } from '@/utils/channelRatio'
import { compareDecimal, isDecimal, multiplyDecimal } from '@/utils/decimal'
import { keyStatusText, keyTone, upstreamErrorText } from '../lib/upstreamText'

const props = defineProps<{
  account: UpstreamAccount
  bindings: UpstreamBinding[]
  keys: UpstreamRemoteKey[]
  loading: boolean
  error: string
  highlight: number | null
}>()
const emit = defineEmits<{
  reload: []
  retry: []
}>()

// Explicit fixed non-auto column tracks so header and every row align strictly.
const ROW_COLUMNS =
  '@3xl:grid-cols-[minmax(11rem,1.4fr)_minmax(8rem,1.1fr)_5.25rem_4.5rem_5.5rem_7.75rem]'
const root = ref<HTMLElement | null>(null)
const { t, te, locale } = useI18n()
const tp = (key: string, params?: Record<string, string | number>) =>
  profitControlText(locale.value, key, params)
const auth = useAuthStore()
const toast = useToast()
const marginConfirm = ref<{
  binding: UpstreamBinding
  update: UpstreamBindingUpdate
  warnings: ProfitMarginWarning[]
} | null>(null)

const canReadChannel = computed(() => auth.hasPermission('channel', 'read'))
const canEdit = computed(
  () =>
    auth.hasPermission('upstream', 'write') &&
    auth.hasPermission('channel', 'sensitive_write')
)
const drafts = reactive<Record<number, { enabled: boolean; factor: string }>>(
  {}
)
const busyChannel = ref<number | null>(null)
const unbinding = ref<UpstreamBinding | null>(null)
const filterText = ref('')
const issuesOnly = ref(false)
const keyById = computed(() => new Map(props.keys.map((key) => [key.id, key])))
const channelById = ref<Record<number, AdminChannel>>({})
const ratioByChannelId = ref<Record<number, ChannelUpstreamRatio>>({})
const metaLoadFailed = ref(false)
const metaRequest = useLatestRequest()

async function loadChannelMeta() {
  const ids = [...new Set(props.bindings.map((item) => item.channel_id))]
  if (!canReadChannel.value || !ids.length) {
    metaRequest.cancel()
    metaLoadFailed.value = false
    channelById.value = {}
    ratioByChannelId.value = {}
    return
  }
  metaLoadFailed.value = false
  const result = await metaRequest.run(async (signal) => {
    const [channelsRes, ratiosRes] = await Promise.allSettled([
      api
        .get<unknown>(
          '/api/channel/',
          { upstream_account: props.account.id, p: 1, page_size: 500 },
          { signal }
        )
        .then((raw) => parseChannelPage(raw).items),
      channelUpstreamRatioApi.list(ids.slice(0, 500), signal),
    ])
    return {
      channels: channelsRes.status === 'fulfilled' ? channelsRes.value : [],
      ratios: ratiosRes.status === 'fulfilled' ? ratiosRes.value : [],
      partialFailure:
        channelsRes.status === 'rejected' || ratiosRes.status === 'rejected',
    }
  })
  if (result.stale || !result.ok) return
  metaLoadFailed.value = result.value.partialFailure
  channelById.value = Object.fromEntries(
    result.value.channels.map((ch) => [ch.id, ch])
  )
  ratioByChannelId.value = Object.fromEntries(
    result.value.ratios.map((item) => [item.channel_id, item])
  )
}

watch(
  () => [props.account.id, props.bindings, canReadChannel.value] as const,
  () => void loadChannelMeta(),
  { immediate: true }
)

function ratioPreview(binding: UpstreamBinding): {
  upstream: string
  target: string
  current: string
  matched: boolean
} | null {
  const ratioView = ratioByChannelId.value[binding.channel_id]
  const channel = channelById.value[binding.channel_id]
  const upstream = ratioView ? upstreamRatioValue(ratioView) : ''
  const current = channel?.channel_ratio ?? ''
  const draft = drafts[binding.channel_id]
  const factor = draft?.factor.trim() ?? binding.ratio_sync_factor
  if (!upstream && !current) return null
  let target = ''
  if (
    upstream &&
    isDecimal(upstream) &&
    compareDecimal(upstream, '0') > 0 &&
    isValidChannelRatio(factor)
  ) {
    const product = multiplyDecimal(upstream, factor)
    if (
      compareDecimal(product, '0') > 0 &&
      compareDecimal(product, '1000') <= 0
    ) {
      target = product
    }
  }
  const matched =
    Boolean(target) &&
    Boolean(current) &&
    isDecimal(current) &&
    compareDecimal(target, current) === 0
  return { upstream, target, current, matched }
}

async function reverify(binding: UpstreamBinding) {
  if (!canEdit.value) return
  busyChannel.value = binding.channel_id
  try {
    await upstreamsApi.reverifyBinding(props.account.id, binding.channel_id)
    toast.success(t('upstreams.bindings.reverified'))
    emit('reload')
    void loadChannelMeta()
  } catch (error) {
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    busyChannel.value = null
  }
}

function remoteKeyText(binding: UpstreamBinding) {
  const key = keyById.value.get(binding.remote_key_id)
  if (!key)
    return t('upstreams.bindings.remoteKey', { id: binding.remote_key_id })
  return t('upstreams.bindings.remoteKeyName', {
    name: key.name,
    prefix: key.remote_key_prefix,
  })
}

watch(
  () => [props.highlight, props.bindings] as const,
  async ([channelId]) => {
    if (!channelId) return
    await nextTick()
    root.value
      ?.querySelector(`[data-upstream-binding="${channelId}"]`)
      ?.scrollIntoView({ block: 'nearest' })
  },
  { immediate: true }
)

watch(
  () => props.bindings,
  (bindings) => {
    for (const key of Object.keys(drafts)) delete drafts[Number(key)]
    for (const binding of bindings)
      drafts[binding.channel_id] = {
        enabled: binding.ratio_sync_enabled,
        factor: binding.ratio_sync_factor,
      }
  },
  { immediate: true }
)

function draftUpdate(binding: UpstreamBinding): UpstreamBindingUpdate {
  const draft = drafts[binding.channel_id]
  const update: UpstreamBindingUpdate = {}
  if (!draft) return update
  if (draft.enabled !== binding.ratio_sync_enabled)
    update.ratio_sync_enabled = draft.enabled
  if (draft.factor.trim() !== binding.ratio_sync_factor)
    update.ratio_sync_factor = draft.factor.trim()
  return update
}

function factorValid(binding: UpstreamBinding) {
  const draft = drafts[binding.channel_id]
  return !!draft && isValidChannelRatio(draft.factor.trim())
}

function isDirty(binding: UpstreamBinding) {
  return Object.keys(draftUpdate(binding)).length > 0
}

function isBindingIssue(binding: UpstreamBinding) {
  return Boolean(
    binding.stale ||
    binding.ratio_sync_error ||
    binding.remote_status !== 'active'
  )
}

const syncedCount = computed(
  () => props.bindings.filter((item) => item.ratio_sync_enabled).length
)
const issuesCount = computed(
  () => props.bindings.filter((item) => isBindingIssue(item)).length
)
const unsavedCount = computed(
  () => props.bindings.filter((item) => isDirty(item)).length
)
const showSearchControls = computed(
  () =>
    props.bindings.length > 4 ||
    Boolean(filterText.value.trim()) ||
    issuesOnly.value
)
const visibleBindings = computed(() => {
  const q = filterText.value.trim().toLowerCase()
  return props.bindings.filter((binding) => {
    if (issuesOnly.value && !isBindingIssue(binding) && !isDirty(binding))
      return false
    if (!q) return true
    const channelName = channelById.value[binding.channel_id]?.name ?? ''
    const key = keyById.value.get(binding.remote_key_id)
    return (
      channelName.toLowerCase().includes(q) ||
      String(binding.channel_id).includes(q) ||
      `#${binding.channel_id}`.includes(q) ||
      (key?.name.toLowerCase().includes(q) ?? false) ||
      (key?.remote_key_prefix.toLowerCase().includes(q) ?? false)
    )
  })
})

function clearFilters() {
  filterText.value = ''
  issuesOnly.value = false
}

function ratioErrorText(code: string) {
  for (const key of [
    `upstreams.bindings.ratioErrors.${code}`,
    `upstreams.errors.${code}`,
  ])
    if (te(key)) return t(key)
  return code
}

async function save(
  binding: UpstreamBinding,
  force = false,
  presetUpdate?: UpstreamBindingUpdate
) {
  const update = presetUpdate ?? draftUpdate(binding)
  if (!Object.keys(update).length || !factorValid(binding)) return
  busyChannel.value = binding.channel_id
  try {
    if (force) {
      await upstreamsApi.updateBinding(
        props.account.id,
        binding.channel_id,
        update,
        undefined,
        true
      )
    } else {
      await upstreamsApi.updateBinding(
        props.account.id,
        binding.channel_id,
        update
      )
    }
    toast.success(t('upstreams.bindings.saved'))
    emit('reload')
    void loadChannelMeta()
  } catch (error) {
    const warnings = extractMarginFloorWarnings(error)
    if (warnings) {
      marginConfirm.value = { binding, update, warnings }
      return
    }
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    busyChannel.value = null
  }
}

function confirmMarginForceSave() {
  const pending = marginConfirm.value
  marginConfirm.value = null
  if (pending) void save(pending.binding, true, pending.update)
}

async function unbind() {
  const binding = unbinding.value
  if (!binding) return
  busyChannel.value = binding.channel_id
  try {
    await upstreamsApi.unbind(props.account.id, binding.channel_id)
    toast.success(t('upstreams.bindings.unbound'))
    unbinding.value = null
    emit('reload')
  } catch (error) {
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    busyChannel.value = null
  }
}
</script>

<template>
  <section ref="root" class="@container space-y-3">
    <div
      v-if="metaLoadFailed"
      role="status"
      data-upstream-bindings-meta-error
      class="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[var(--status-warning-soft)] px-3.5 py-2.5 text-xs text-[var(--status-warning-text)]"
    >
      <span>{{ t('upstreams.bindings.metaLoadFailed') }}</span>
      <ConsoleButton size="sm" variant="secondary" @click="loadChannelMeta">
        {{ t('upstreams.retry') }}
      </ConsoleButton>
    </div>

    <div
      v-if="error"
      role="alert"
      class="flex flex-wrap items-start gap-3 rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 text-sm text-[var(--status-danger-text)]"
    >
      <div class="min-w-0 flex-1">
        <p class="font-semibold">{{ t('upstreams.bindings.loadFailed') }}</p>
        <p class="break-words text-xs">{{ error }}</p>
      </div>
      <ConsoleButton size="sm" variant="secondary" @click="emit('retry')">
        {{ t('upstreams.retry') }}
      </ConsoleButton>
    </div>

    <div
      v-else-if="loading && !bindings.length"
      role="status"
      :aria-label="t('common.loading')"
      class="space-y-2"
      data-upstream-bindings-loading
    >
      <SkeletonBlock
        v-for="index in 3"
        :key="index"
        rounded="xl"
        class="h-16"
      />
    </div>

    <ConsoleCard v-else-if="!bindings.length" :padded="false">
      <EmptyState :title="t('upstreams.bindings.empty')" />
    </ConsoleCard>

    <template v-else>
      <div
        class="flex flex-wrap items-center justify-between gap-2.5"
        data-upstream-bindings-toolbar
      >
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <p
            class="text-xs tabular-nums text-[var(--text-tertiary)]"
            data-upstream-bindings-summary
          >
            {{
              issuesCount > 0
                ? t('upstreams.bindings.summaryWithIssues', {
                    total: bindings.length,
                    synced: syncedCount,
                    issues: issuesCount,
                  })
                : t('upstreams.bindings.summary', {
                    total: bindings.length,
                    synced: syncedCount,
                  })
            }}
          </p>
          <StatusChip
            v-if="unsavedCount > 0"
            tone="accent"
            data-upstream-bindings-unsaved
          >
            {{ t('upstreams.bindings.unsavedCount', { count: unsavedCount }) }}
          </StatusChip>
        </div>
        <div
          v-if="showSearchControls || issuesCount > 0"
          class="flex w-full flex-wrap items-center gap-2 sm:w-auto"
        >
          <SearchInput
            v-if="showSearchControls"
            v-model="filterText"
            :placeholder="t('upstreams.bindings.search')"
            :aria-label="t('upstreams.bindings.search')"
            name="upstream-bindings-filter"
            size="compact"
            class="w-full sm:w-56"
          />
          <button
            v-if="issuesCount > 0 || issuesOnly"
            type="button"
            :aria-pressed="issuesOnly"
            class="inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors focus-ring lg:min-h-8"
            :class="
              issuesOnly
                ? 'border-[var(--status-warning)] bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]'
                : 'border-[var(--border-subtle)] bg-[var(--surface-solid)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)]'
            "
            data-upstream-bindings-issues-only
            @click="issuesOnly = !issuesOnly"
          >
            <span
              class="h-1.5 w-1.5 rounded-full bg-[var(--status-warning)]"
              aria-hidden="true"
            />
            {{ t('upstreams.bindings.issuesOnly', { count: issuesCount }) }}
          </button>
        </div>
      </div>

      <ConsoleCard v-if="!visibleBindings.length" :padded="false">
        <EmptyState :title="t('upstreams.bindings.noMatch')">
          <ConsoleButton
            class="mt-4"
            size="sm"
            variant="secondary"
            data-upstream-bindings-clear-filter
            @click="clearFilters"
          >
            {{ t('upstreams.clearFilters') }}
          </ConsoleButton>
        </EmptyState>
      </ConsoleCard>

      <div
        v-else
        class="overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] shadow-[var(--elevation-1)]"
      >
        <div
          aria-hidden="true"
          class="hidden items-center gap-x-3 border-b border-[var(--border-subtle)] bg-[var(--surface-table-header)] px-3.5 py-2.5 text-xs font-semibold text-[var(--text-tertiary)] @3xl:grid"
          :class="ROW_COLUMNS"
          data-upstream-bindings-header
        >
          <span>{{ t('upstreams.keys.channel') }}</span>
          <span>{{ t('upstreams.keys.prefix') }}</span>
          <span>{{ t('upstreams.bindings.remoteStatus') }}</span>
          <span>{{ t('upstreams.bindings.ratioSync') }}</span>
          <span>{{ t('upstreams.bindings.factor') }}</span>
          <span class="text-right" />
        </div>

        <ul class="upstream-ledger-list" data-upstream-bindings>
          <li
            v-for="binding in visibleBindings"
            :key="binding.id"
            class="relative px-3.5 py-3.5 transition-colors hover:bg-[var(--state-hover-layer)] @3xl:py-3"
            :class="[
              highlight === binding.channel_id ? 'bg-[var(--accent-soft)]' : '',
              isDirty(binding) ? 'shadow-[inset_3px_0_0_var(--accent)]' : '',
            ]"
            :data-upstream-binding="binding.channel_id"
            :data-highlighted="highlight === binding.channel_id || undefined"
            :data-dirty="isDirty(binding) || undefined"
          >
            <div
              class="@3xl:grid @3xl:items-center @3xl:gap-x-3"
              :class="ROW_COLUMNS"
            >
              <div class="flex items-start justify-between gap-2 @3xl:contents">
                <div class="min-w-0">
                  <RouterLink
                    v-if="canReadChannel"
                    :to="{
                      name: 'channels',
                      query: { upstream_account: String(account.id) },
                    }"
                    class="block truncate text-sm font-semibold text-[var(--accent-text)] hover:underline focus-ring"
                    :title="
                      channelById[binding.channel_id]?.name ||
                      t('upstreams.bindings.openChannels')
                    "
                  >
                    {{
                      channelById[binding.channel_id]?.name ||
                      t('upstreams.bindings.openChannels')
                    }}
                  </RouterLink>
                  <span
                    class="font-mono text-xs text-[var(--text-secondary)]"
                    >{{
                      t('upstreams.bindings.channel', {
                        id: binding.channel_id,
                      })
                    }}</span
                  >
                </div>

                <span
                  class="hidden min-w-0 truncate text-xs text-[var(--text-secondary)] @3xl:block"
                  :title="remoteKeyText(binding)"
                >
                  {{ remoteKeyText(binding) }}
                </span>

                <span class="shrink-0">
                  <StatusChip :tone="keyTone(binding.remote_status)">
                    {{ keyStatusText(binding.remote_status, t, te) }}
                  </StatusChip>
                </span>
              </div>

              <p
                class="mt-1.5 truncate text-xs text-[var(--text-tertiary)] @3xl:hidden"
                :title="remoteKeyText(binding)"
              >
                {{ remoteKeyText(binding) }}
              </p>

              <!-- Ratio sync toggle + factor + actions -->
              <div
                v-if="drafts[binding.channel_id]"
                class="mt-3 flex flex-wrap items-center gap-3 border-t border-[var(--border-subtle)] pt-3 @3xl:contents @3xl:border-0 @3xl:pt-0"
              >
                <label
                  class="inline-flex items-center gap-2 text-xs font-medium text-[var(--text-secondary)]"
                >
                  <ConsoleToggle
                    v-model="drafts[binding.channel_id].enabled"
                    :label="t('upstreams.bindings.ratioSync')"
                    :disabled="!canEdit || busyChannel === binding.channel_id"
                    :name="`upstream-ratio-sync-${binding.channel_id}`"
                  />
                  <span class="@3xl:sr-only">{{
                    t('upstreams.bindings.ratioSync')
                  }}</span>
                </label>

                <label class="flex items-center gap-1.5 @3xl:block @3xl:w-full">
                  <span
                    class="shrink-0 text-xs text-[var(--text-tertiary)] @3xl:sr-only"
                  >
                    {{ t('upstreams.bindings.factor') }}
                  </span>
                  <TextInput
                    v-model="drafts[binding.channel_id].factor"
                    :name="`upstream-ratio-factor-${binding.channel_id}`"
                    inputmode="decimal"
                    :readonly="!canEdit"
                    class="w-24 @3xl:w-full"
                  />
                </label>

                <div
                  class="ml-auto flex shrink-0 items-center justify-end gap-1.5 @3xl:ml-0"
                >
                  <ConsoleButton
                    size="sm"
                    :variant="isDirty(binding) ? 'primary' : 'secondary'"
                    :disabled="
                      !canEdit || !factorValid(binding) || !isDirty(binding)
                    "
                    :loading="busyChannel === binding.channel_id"
                    @click="save(binding)"
                  >
                    {{ t('upstreams.bindings.save') }}
                  </ConsoleButton>
                  <ConsoleButton
                    size="sm"
                    variant="ghost"
                    :disabled="!canEdit || busyChannel === binding.channel_id"
                    @click="unbinding = binding"
                  >
                    {{ t('upstreams.bindings.unbind') }}
                  </ConsoleButton>
                </div>
              </div>
            </div>

            <p
              v-if="drafts[binding.channel_id] && !factorValid(binding)"
              class="mt-1.5 text-xs text-[var(--status-danger-text)]"
            >
              {{ t('upstreams.channelForm.factorInvalid') }}
            </p>
            <p
              v-else-if="ratioPreview(binding)"
              class="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg bg-[var(--surface-container-low)] px-2.5 py-1.5 font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
              data-upstream-binding-ratio-preview
            >
              <StatusChip
                v-if="isDirty(binding)"
                tone="accent"
                class="font-sans"
              >
                {{ t('upstreams.bindings.unsaved') }}
              </StatusChip>
              <template
                v-if="
                  drafts[binding.channel_id]?.enabled &&
                  ratioPreview(binding)!.target
                "
              >
                <span class="text-[var(--text-secondary)]">
                  {{
                    t('upstreams.bindings.ratioFormula', {
                      upstream: ratioPreview(binding)!.upstream,
                      factor:
                        drafts[binding.channel_id]?.factor.trim() ||
                        binding.ratio_sync_factor,
                      target: ratioPreview(binding)!.target,
                    })
                  }}
                </span>
                <span
                  v-if="ratioPreview(binding)!.current"
                  :class="
                    ratioPreview(binding)!.matched
                      ? 'text-[var(--status-success-text)]'
                      : 'text-[var(--status-warning-text)]'
                  "
                >
                  ·
                  {{
                    ratioPreview(binding)!.matched
                      ? t('upstreams.bindings.ratioFormulaMatched', {
                          current: ratioPreview(binding)!.current,
                        })
                      : t('upstreams.bindings.ratioFormulaDiff', {
                          current: ratioPreview(binding)!.current,
                        })
                  }}
                </span>
              </template>
              <template v-else>
                <span v-if="ratioPreview(binding)!.upstream">
                  {{
                    t('upstreams.bindings.upstreamRatio', {
                      upstream: ratioPreview(binding)!.upstream,
                    })
                  }}
                </span>
                <span v-if="ratioPreview(binding)!.current">
                  {{
                    t('upstreams.bindings.channelRatio', {
                      current: ratioPreview(binding)!.current,
                    })
                  }}
                </span>
              </template>
            </p>

            <div
              v-if="binding.stale"
              role="alert"
              class="mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
              data-upstream-binding-stale
            >
              <span>{{ t('upstreams.bindings.stale') }}</span>
              <ConsoleButton
                v-if="canEdit"
                size="sm"
                variant="secondary"
                :loading="busyChannel === binding.channel_id"
                data-upstream-binding-reverify
                @click="reverify(binding)"
              >
                {{ t('upstreams.bindings.reverify') }}
              </ConsoleButton>
            </div>
            <p
              v-if="binding.ratio_sync_error"
              role="alert"
              class="mt-2 rounded-lg bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
            >
              {{
                t('upstreams.bindings.ratioError', {
                  text: ratioErrorText(binding.ratio_sync_error),
                })
              }}
            </p>
          </li>
        </ul>
      </div>
    </template>

    <ConfirmDialog
      :open="unbinding !== null"
      :title="t('upstreams.bindings.unbindTitle')"
      :message="
        t('upstreams.bindings.unbindMessage', {
          id: unbinding?.channel_id ?? '',
        })
      "
      :confirm-text="t('upstreams.bindings.unbind')"
      destructive
      :loading="busyChannel !== null"
      @confirm="unbind"
      @cancel="unbinding = null"
    />
    <ConfirmDialog
      :open="marginConfirm !== null"
      :title="tp('marginConfirm.title')"
      :message="
        tp('marginConfirm.body', {
          summary: formatMarginWarningSummary(marginConfirm?.warnings ?? []),
        })
      "
      :confirm-text="tp('marginConfirm.confirm')"
      :cancel-text="tp('marginConfirm.cancel')"
      :loading="busyChannel !== null"
      @confirm="confirmMarginForceSave"
      @cancel="marginConfirm = null"
    />
  </section>
</template>

<style scoped>
.upstream-ledger-list > li + li {
  border-top: 1px var(--row-divider-style, solid)
    var(--row-divider-color, var(--border-subtle));
}
</style>
