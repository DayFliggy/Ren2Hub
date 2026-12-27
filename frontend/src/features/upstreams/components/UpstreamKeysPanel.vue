<script setup lang="ts">
import { Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamGroup,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ActionMenu, {
  type ActionMenuItem,
} from '@/components/common/ActionMenu.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useToast } from '@/composables/useToast'
import { useAuthStore } from '@/stores/auth'
import { formatTime } from '@/utils/format'
import {
  keyExpiryText,
  keyGroupIdentity,
  keyQuotaText,
  keyStatusText,
  keyTone,
  upstreamErrorText,
} from '../lib/upstreamText'
import UpstreamBindChannelModal from './UpstreamBindChannelModal.vue'
import UpstreamCreateChannelModal from './UpstreamCreateChannelModal.vue'
import UpstreamKeyFormModal from './UpstreamKeyFormModal.vue'

// A group link selects an exact group until the user edits the search text.
const filter = defineModel<string | UpstreamGroup>('filterQuery', {
  default: '',
})
const filterQuery = computed({
  get: () =>
    typeof filter.value === 'string' ? filter.value : filter.value.name,
  set: (value: string) => {
    filter.value = value
  },
})

const props = defineProps<{
  account: UpstreamAccount
  keys: UpstreamRemoteKey[]
  bindings: UpstreamBinding[]
  loading: boolean
  error: string
}>()
const emit = defineEmits<{
  reload: []
  retry: []
  showBinding: [channelId: number]
}>()
const { t, te } = useI18n()
const auth = useAuthStore()
const toast = useToast()

type Dialog =
  | { kind: 'form'; key: UpstreamRemoteKey | null }
  | { kind: 'channel' | 'bind' | 'delete'; key: UpstreamRemoteKey }
type StatusFilter = 'all' | 'unbound' | 'abnormal'

// Fixed non-auto column tracks so header and rows stay pixel-aligned at @3xl.
const ROW_COLUMNS =
  '@3xl:grid-cols-[minmax(10rem,1.35fr)_minmax(9rem,1.35fr)_5.5rem_minmax(8.5rem,1.15fr)_minmax(6.75rem,0.9fr)_2.75rem]'
const dialog = ref<Dialog | null>(null)
const busyKey = ref<number | null>(null)
const statusFilter = ref<StatusFilter>('all')

const canWrite = computed(() => auth.hasPermission('upstream', 'write'))
const canSensitiveWrite = computed(() =>
  auth.hasPermission('upstream', 'sensitive_write')
)
const canLinkChannel = computed(
  () => canWrite.value && auth.hasPermission('channel', 'sensitive_write')
)
const inactive = computed(() => props.account.status !== 'active')
const bindingByKeyId = computed(() => {
  const map = new Map<number, UpstreamBinding>()
  for (const binding of props.bindings) map.set(binding.remote_key_id, binding)
  return map
})

const boundCount = computed(
  () => props.keys.filter((item) => bindingByKeyId.value.has(item.id)).length
)
const unboundCount = computed(() => props.keys.length - boundCount.value)
const abnormalCount = computed(
  () => props.keys.filter((item) => isAbnormalKey(item)).length
)

const statusFilterOptions = computed(() => {
  const opts: Array<{ value: StatusFilter; label: string }> = [
    { value: 'all', label: t('upstreams.keys.filters.all') },
  ]
  if (unboundCount.value > 0 || statusFilter.value === 'unbound') {
    opts.push({
      value: 'unbound',
      label: t('upstreams.keys.filters.unbound'),
    })
  }
  if (abnormalCount.value > 0 || statusFilter.value === 'abnormal') {
    opts.push({
      value: 'abnormal',
      label: t('upstreams.keys.filters.abnormal'),
    })
  }
  return opts
})

const showSearchControls = computed(
  () =>
    props.keys.length > 3 ||
    Boolean(filterQuery.value.trim()) ||
    statusFilter.value !== 'all'
)
const hasActiveFilter = computed(
  () => Boolean(filterQuery.value.trim()) || statusFilter.value !== 'all'
)

function isAbnormalKey(key: UpstreamRemoteKey): boolean {
  if (key.status !== 'active') return true
  const binding = bindingByKeyId.value.get(key.id)
  return Boolean(binding?.stale || binding?.ratio_sync_error)
}

interface GroupInfo {
  name: string
  ratio: string
  platform: string
  unlisted: boolean
}

function ratioLabel(ratio: string): string {
  if (ratio === 'auto') return t('upstreams.detail.ratioAuto')
  return ratio ? `${ratio}×` : ''
}

const groupsByIdentity = computed(
  () =>
    new Map(
      props.account.upstream_groups.map((group) => [
        group.id ?? group.name,
        group,
      ])
    )
)

function groupInfo(key: UpstreamRemoteKey): GroupInfo {
  const matched = groupsByIdentity.value.get(
    keyGroupIdentity(props.account, key)
  )
  const explicit = Boolean(key.upstream_group_id || key.upstream_group)
  const name = !explicit
    ? t('upstreams.keys.defaultGroup')
    : matched?.name ||
      key.upstream_group ||
      t('upstreams.detail.subscriptionGroup', { id: key.upstream_group_id })
  return {
    name,
    ratio: matched ? ratioLabel(matched.ratio) : '',
    platform: matched?.platform ?? '',
    unlisted: explicit && !matched,
  }
}

interface LimitsInfo {
  isDefault: boolean
  primary: string
  secondary: string
  title: string
}

function limitsInfo(key: UpstreamRemoteKey): LimitsInfo {
  const quota = keyQuotaText(key, t)
  const expiry = keyExpiryText(key, t, formatTime)
  const unlimited = quota === t('upstreams.keys.unlimited')
  const never = expiry === t('upstreams.keys.never')
  if (unlimited && never) {
    const text = t('upstreams.keys.unlimitedNever')
    return { isDefault: true, primary: text, secondary: '', title: text }
  }
  if (unlimited) {
    return {
      isDefault: false,
      primary: expiry,
      secondary: quota,
      title: `${quota} · ${expiry}`,
    }
  }
  if (never) {
    return {
      isDefault: false,
      primary: quota,
      secondary: '',
      title: `${quota} · ${expiry}`,
    }
  }
  return {
    isDefault: false,
    primary: quota,
    secondary: expiry,
    title: `${quota} · ${expiry}`,
  }
}

const visibleKeys = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  return props.keys.filter((item) => {
    const binding = bindingByKeyId.value.get(item.id)
    if (statusFilter.value === 'unbound' && binding) return false
    if (statusFilter.value === 'abnormal' && !isAbnormalKey(item)) return false
    const group = filter.value
    if (typeof group !== 'string') {
      return keyGroupIdentity(props.account, item) === (group.id ?? group.name)
    }
    if (!q) return true
    const info = groupInfo(item)
    const channelMatch = binding
      ? `#${binding.channel_id}`.includes(q) ||
        String(binding.channel_id).includes(q)
      : false
    return (
      item.name.toLowerCase().includes(q) ||
      item.remote_key_prefix.toLowerCase().includes(q) ||
      info.name.toLowerCase().includes(q) ||
      channelMatch
    )
  })
})

function clearFilters() {
  filterQuery.value = ''
  statusFilter.value = 'all'
}

function canInlineCreateChannel(key: UpstreamRemoteKey): boolean {
  return (
    canLinkChannel.value &&
    !inactive.value &&
    busyKey.value !== key.id &&
    !bindingByKeyId.value.has(key.id) &&
    key.status !== 'missing'
  )
}

function items(key: UpstreamRemoteKey): ActionMenuItem[] {
  const remote = !inactive.value && busyKey.value !== key.id
  const bound = bindingByKeyId.value.has(key.id)
  const enabled = key.status === 'active'
  return [
    {
      key: 'edit',
      label: t('upstreams.keys.actions.edit'),
      disabled: !canWrite.value || !remote,
    },
    {
      key: 'toggle',
      label: enabled
        ? t('upstreams.keys.actions.disable')
        : t('upstreams.keys.actions.enable'),
      disabled: !canWrite.value || !remote || key.status === 'missing',
    },
    {
      key: 'channel',
      label: t('upstreams.keys.actions.createChannel'),
      disabled: !canLinkChannel.value || !remote || bound,
      separated: true,
    },
    {
      key: 'bind',
      label: t('upstreams.keys.actions.bind'),
      disabled: !canLinkChannel.value || bound,
    },
    {
      key: 'delete',
      label: t('upstreams.keys.actions.delete'),
      tone: 'danger',
      disabled: !canSensitiveWrite.value || !remote,
      separated: true,
    },
  ]
}

async function toggle(key: UpstreamRemoteKey) {
  busyKey.value = key.id
  try {
    await upstreamsApi.setKeyEnabled(
      props.account.id,
      key.id,
      key.status !== 'active'
    )
    toast.success(t('upstreams.keys.statusChanged'))
    emit('reload')
  } catch (error) {
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    busyKey.value = null
  }
}

async function remove() {
  const current = dialog.value
  if (current?.kind !== 'delete') return
  busyKey.value = current.key.id
  try {
    await upstreamsApi.removeKey(props.account.id, current.key.id)
    toast.success(t('upstreams.keys.deleted'))
    dialog.value = null
    emit('reload')
  } catch (error) {
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    busyKey.value = null
  }
}

function onSelect(key: UpstreamRemoteKey, action: string) {
  if (action === 'toggle') return void toggle(key)
  if (action === 'edit') dialog.value = { kind: 'form', key }
  if (action === 'channel' || action === 'bind' || action === 'delete')
    dialog.value = { kind: action, key }
}

function openBinding(key: UpstreamRemoteKey) {
  const binding = bindingByKeyId.value.get(key.id)
  if (binding) emit('showBinding', binding.channel_id)
}

function done() {
  dialog.value = null
  emit('reload')
}
</script>

<template>
  <section class="@container space-y-3">
    <div
      class="flex flex-wrap items-center justify-between gap-2.5"
      data-upstream-keys-toolbar
    >
      <div class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
        <p
          v-if="keys.length > 0 && !showSearchControls"
          class="text-xs tabular-nums text-[var(--text-tertiary)]"
          data-upstream-keys-summary
        >
          {{
            t('upstreams.keys.summary', {
              total: keys.length,
              bound: boundCount,
            })
          }}
        </p>
        <template v-else-if="showSearchControls">
          <SearchInput
            v-model="filterQuery"
            :placeholder="t('upstreams.keys.search')"
            :aria-label="t('upstreams.keys.search')"
            name="upstream-keys-filter"
            size="compact"
            class="w-full sm:w-56"
          />
          <SegmentedToggle
            v-if="statusFilterOptions.length > 1"
            v-model="statusFilter"
            :options="statusFilterOptions"
            :label="t('upstreams.keys.filterLabel')"
            size="sm"
          />
          <span
            class="text-xs tabular-nums text-[var(--text-tertiary)]"
            data-upstream-keys-summary
          >
            {{
              hasActiveFilter
                ? t('upstreams.keys.filterCount', {
                    visible: visibleKeys.length,
                    total: keys.length,
                  })
                : t('upstreams.keys.summary', {
                    total: keys.length,
                    bound: boundCount,
                  })
            }}
          </span>
        </template>
      </div>
      <ConsoleButton
        size="sm"
        variant="secondary"
        class="shrink-0"
        :disabled="!canSensitiveWrite || inactive"
        data-upstream-key-create
        @click="dialog = { kind: 'form', key: null }"
      >
        <Plus :size="14" aria-hidden="true" />
        {{ t('upstreams.keys.create') }}
      </ConsoleButton>
    </div>

    <div
      v-if="error"
      role="alert"
      class="flex flex-wrap items-start gap-3 rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 text-sm text-[var(--status-danger-text)]"
    >
      <div class="min-w-0 flex-1">
        <p class="font-semibold">{{ t('upstreams.keys.loadFailed') }}</p>
        <p class="break-words text-xs">{{ error }}</p>
      </div>
      <ConsoleButton size="sm" variant="secondary" @click="emit('retry')">
        {{ t('upstreams.retry') }}
      </ConsoleButton>
    </div>

    <div
      v-else-if="loading && !keys.length"
      role="status"
      :aria-label="t('common.loading')"
      class="space-y-2"
      data-upstream-keys-loading
    >
      <SkeletonBlock
        v-for="index in 3"
        :key="index"
        rounded="xl"
        class="h-14"
      />
    </div>

    <ConsoleCard v-else-if="!keys.length" :padded="false">
      <EmptyState :title="t('upstreams.keys.empty')" />
    </ConsoleCard>

    <ConsoleCard v-else-if="!visibleKeys.length" :padded="false">
      <EmptyState :title="t('upstreams.keys.noMatch')">
        <ConsoleButton
          class="mt-4"
          size="sm"
          variant="secondary"
          data-upstream-keys-clear-filter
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
        data-upstream-keys-header
      >
        <span>{{ t('upstreams.keys.name') }}</span>
        <span>{{ t('upstreams.keys.group') }}</span>
        <span>{{ t('upstreams.keys.status') }}</span>
        <span>{{ t('upstreams.keys.limits') }}</span>
        <span>{{ t('upstreams.keys.channel') }}</span>
        <span />
      </div>
      <ul class="upstream-ledger-list" data-upstream-keys>
        <li
          v-for="key in visibleKeys"
          :key="key.id"
          class="grid grid-cols-[minmax(0,1fr)_auto_auto] items-start gap-x-3 px-3.5 py-3 transition-colors hover:bg-[var(--state-hover-layer)] @3xl:items-center"
          :class="ROW_COLUMNS"
          data-upstream-key-row
        >
          <div class="min-w-0 @3xl:order-1">
            <p
              class="truncate text-sm font-semibold text-[var(--text-primary)]"
              :title="key.name"
            >
              {{ key.name }}
            </p>
            <p class="truncate font-mono text-xs text-[var(--text-tertiary)]">
              {{ key.remote_key_prefix }}
            </p>
          </div>
          <div class="@3xl:order-3">
            <StatusChip :tone="keyTone(key.status)">
              {{ keyStatusText(key.status, t, te) }}
            </StatusChip>
          </div>
          <div class="@3xl:order-6 @3xl:justify-self-end">
            <ActionMenu
              :items="items(key)"
              :label="t('upstreams.keys.actions.menu', { name: key.name })"
              @select="onSelect(key, $event)"
            />
          </div>
          <dl
            class="col-span-3 mt-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs text-[var(--text-secondary)] @3xl:contents"
          >
            <div class="contents @3xl:order-2 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.group') }}
              </dt>
              <dd class="min-w-0">
                <span
                  class="block truncate text-[var(--text-primary)]"
                  :title="groupInfo(key).name"
                >
                  {{ groupInfo(key).name }}
                </span>
                <span
                  v-if="groupInfo(key).ratio || groupInfo(key).platform"
                  class="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[0.6875rem] tabular-nums text-[var(--text-tertiary)]"
                >
                  <span v-if="groupInfo(key).ratio">
                    {{ groupInfo(key).ratio }}
                  </span>
                  <span
                    v-if="groupInfo(key).platform"
                    class="rounded bg-[var(--surface-muted)] px-1 py-0.5 leading-none text-[var(--text-secondary)]"
                  >
                    {{ groupInfo(key).platform }}
                  </span>
                </span>
                <span
                  v-else-if="groupInfo(key).unlisted"
                  class="mt-0.5 inline-flex items-center rounded bg-[var(--surface-muted)] px-1.5 py-0.5 text-[0.6875rem] leading-none text-[var(--text-tertiary)]"
                  :title="t('upstreams.keys.groupUnlistedHint')"
                  data-upstream-key-group-unlisted
                >
                  {{ t('upstreams.keys.groupUnlisted') }}
                </span>
              </dd>
            </div>
            <div class="contents @3xl:order-4 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.limits') }}
              </dt>
              <dd
                class="min-w-0 tabular-nums"
                :title="limitsInfo(key).title"
                data-upstream-key-limits
              >
                <span
                  class="block truncate"
                  :class="
                    limitsInfo(key).isDefault
                      ? 'text-[var(--text-tertiary)]'
                      : 'text-[var(--text-secondary)]'
                  "
                >
                  {{ limitsInfo(key).primary }}
                </span>
                <span
                  v-if="limitsInfo(key).secondary"
                  class="mt-0.5 block truncate text-[0.6875rem] text-[var(--text-tertiary)]"
                >
                  {{ limitsInfo(key).secondary }}
                </span>
              </dd>
            </div>
            <div class="contents @3xl:order-5 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.channel') }}
              </dt>
              <dd class="min-w-0">
                <div
                  v-if="bindingByKeyId.has(key.id)"
                  class="flex flex-wrap items-center gap-1.5"
                >
                  <button
                    type="button"
                    class="font-medium tabular-nums text-[var(--accent-text)] hover:underline focus-ring"
                    data-upstream-key-channel
                    @click="openBinding(key)"
                  >
                    {{
                      t('upstreams.bindings.channel', {
                        id: bindingByKeyId.get(key.id)!.channel_id,
                      })
                    }}
                  </button>
                  <StatusChip
                    v-if="bindingByKeyId.get(key.id)!.stale"
                    tone="warning"
                  >
                    {{ t('upstreams.keys.bindingStale') }}
                  </StatusChip>
                </div>
                <button
                  v-else-if="canInlineCreateChannel(key)"
                  type="button"
                  class="inline-flex min-h-7 items-center gap-1 rounded-md border border-[var(--border-default)] bg-[var(--surface-container-low)] px-2 py-0.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--accent)] hover:text-[var(--accent-text)] focus-ring"
                  data-upstream-key-create-channel
                  @click="dialog = { kind: 'channel', key }"
                >
                  <Plus :size="12" aria-hidden="true" />
                  {{ t('upstreams.keys.createChannelShort') }}
                </button>
                <span v-else class="text-[var(--text-tertiary)]">{{
                  t('upstreams.keys.unbound')
                }}</span>
              </dd>
            </div>
          </dl>
        </li>
      </ul>
    </div>

    <UpstreamKeyFormModal
      v-if="dialog?.kind === 'form'"
      :account="account"
      :remote-key="dialog.key"
      @close="dialog = null"
      @saved="done"
    />
    <UpstreamCreateChannelModal
      v-if="dialog?.kind === 'channel'"
      :account="account"
      :remote-key="dialog.key"
      @close="dialog = null"
      @created="done"
      @partial="emit('reload')"
    />
    <UpstreamBindChannelModal
      v-if="dialog?.kind === 'bind'"
      :account="account"
      :remote-key="dialog.key"
      :bindings="bindings"
      @close="dialog = null"
      @bound="done"
      @partial="emit('reload')"
    />
    <ConfirmDialog
      :open="dialog?.kind === 'delete'"
      :title="t('upstreams.keys.deleteTitle')"
      :message="
        t('upstreams.keys.deleteMessage', { name: dialog?.key?.name ?? '' })
      "
      :confirm-text="t('upstreams.keys.actions.delete')"
      destructive
      :loading="busyKey !== null"
      @confirm="remove"
      @cancel="dialog = null"
    />
  </section>
</template>

<style scoped>
.upstream-ledger-list > li + li {
  border-top: 1px var(--row-divider-style, solid)
    var(--row-divider-color, var(--border-subtle));
}
</style>
