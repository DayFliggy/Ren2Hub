<script setup lang="ts">
import { Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import type { ChannelIdentityItem } from '@/api/channelIdentities'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ActionMenu, {
  type ActionMenuItem,
} from '@/components/common/ActionMenu.vue'
import ChannelAnimalLogo from '@/components/common/ChannelAnimalLogo.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useToast } from '@/composables/useToast'
import {
  defaultChannelAnimal,
  localizedAnimalName,
} from '@/constants/animalIdentities'
import { useAuthStore } from '@/stores/auth'
import { formatTime } from '@/utils/format'
import {
  keyExpiryText,
  keyQuotaText,
  keyStatusText,
  keyTone,
  upstreamErrorText,
} from '../lib/upstreamText'
import UpstreamBindChannelModal from './UpstreamBindChannelModal.vue'
import UpstreamCreateChannelModal from './UpstreamCreateChannelModal.vue'
import UpstreamKeyFormModal from './UpstreamKeyFormModal.vue'

const props = withDefaults(
  defineProps<{
    account: UpstreamAccount
    keys: UpstreamRemoteKey[]
    bindings: UpstreamBinding[]
    identities?: Record<number, ChannelIdentityItem>
    loading: boolean
    error: string
  }>(),
  { identities: () => ({}) }
)
const emit = defineEmits<{
  reload: []
  retry: []
  showBinding: [channelId: number]
}>()
const { t, te, locale } = useI18n()
const auth = useAuthStore()
const toast = useToast()

type Dialog =
  | { kind: 'form'; key: UpstreamRemoteKey | null }
  | { kind: 'channel' | 'bind' | 'delete'; key: UpstreamRemoteKey }

// Fixed non-auto column tracks so header and rows stay pixel-aligned at @3xl.
const ROW_COLUMNS =
  '@3xl:grid-cols-[minmax(9rem,1.5fr)_minmax(5rem,0.9fr)_5.5rem_minmax(8.5rem,1.25fr)_7rem_minmax(7rem,1fr)_2.75rem]'
const dialog = ref<Dialog | null>(null)
const busyKey = ref<number | null>(null)
const filterText = ref('')

const canWrite = computed(() => auth.hasPermission('upstream', 'write'))
const canSensitiveWrite = computed(() =>
  auth.hasPermission('upstream', 'sensitive_write')
)
const canLinkChannel = computed(
  () => canWrite.value && auth.hasPermission('channel', 'sensitive_write')
)
const inactive = computed(() => props.account.status !== 'active')
const boundChannel = computed(() => {
  const map = new Map<number, number>()
  for (const binding of props.bindings)
    map.set(binding.remote_key_id, binding.channel_id)
  return map
})

const visibleKeys = computed(() => {
  const q = filterText.value.trim().toLowerCase()
  if (!q) return props.keys
  return props.keys.filter(
    (item) =>
      item.name.toLowerCase().includes(q) ||
      item.remote_key_prefix.toLowerCase().includes(q) ||
      groupText(item).toLowerCase().includes(q)
  )
})

function groupText(key: UpstreamRemoteKey) {
  if (key.upstream_group) return key.upstream_group
  if (key.upstream_group_id) {
    const group = props.account.upstream_groups.find(
      (item) => item.id === key.upstream_group_id
    )
    return group?.name ?? `#${key.upstream_group_id}`
  }
  return t('upstreams.keys.defaultGroup')
}

function channelAnimal(channelId: number) {
  const item = props.identities?.[channelId]
  if (item) {
    return {
      animalKey: item.animal_key,
      label: localizedAnimalName(
        { name: item.display_name, displayNameEn: item.display_name_en },
        locale.value
      ),
    }
  }
  const fallback = defaultChannelAnimal(channelId)
  return {
    animalKey: fallback.animalKey,
    label: localizedAnimalName(
      { name: fallback.displayName, displayNameEn: fallback.displayNameEn },
      locale.value
    ),
  }
}

function items(key: UpstreamRemoteKey): ActionMenuItem[] {
  const remote = !inactive.value && busyKey.value !== key.id
  const bound = boundChannel.value.has(key.id)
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
  const channelId = boundChannel.value.get(key.id)
  if (channelId) emit('showBinding', channelId)
}

function done() {
  dialog.value = null
  emit('reload')
}
</script>

<template>
  <section class="@container space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div
        v-if="keys.length > 4"
        class="flex w-full flex-wrap items-center gap-2 sm:w-auto"
      >
        <SearchInput
          v-model="filterText"
          :placeholder="t('upstreams.keys.search')"
          :aria-label="t('upstreams.keys.search')"
          name="upstream-keys-filter"
          size="compact"
          class="w-full sm:w-64"
        />
        <span
          v-if="filterText.trim()"
          class="text-xs tabular-nums text-[var(--text-tertiary)]"
        >
          {{
            t('upstreams.keys.filterCount', {
              visible: visibleKeys.length,
              total: keys.length,
            })
          }}
        </span>
      </div>
      <ConsoleButton
        size="sm"
        variant="secondary"
        class="ml-auto"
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
          @click="filterText = ''"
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
        class="hidden items-center gap-x-2.5 border-b border-[var(--border-subtle)] bg-[var(--surface-table-header)] px-3.5 py-2.5 text-xs font-semibold text-[var(--text-tertiary)] @3xl:grid"
        :class="ROW_COLUMNS"
      >
        <span>{{ t('upstreams.keys.name') }}</span>
        <span>{{ t('upstreams.keys.group') }}</span>
        <span>{{ t('upstreams.keys.status') }}</span>
        <span>{{ t('upstreams.keys.quota') }}</span>
        <span>{{ t('upstreams.keys.expiry') }}</span>
        <span>{{ t('upstreams.keys.channel') }}</span>
        <span />
      </div>
      <ul class="upstream-ledger-list" data-upstream-keys>
        <li
          v-for="key in visibleKeys"
          :key="key.id"
          class="grid grid-cols-[minmax(0,1fr)_auto_auto] items-start gap-x-2.5 px-3.5 py-3 transition-colors hover:bg-[var(--state-hover-layer)] @3xl:items-center"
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
          <div class="@3xl:order-7 @3xl:justify-self-end">
            <ActionMenu
              :items="items(key)"
              :label="t('upstreams.keys.actions.menu', { name: key.name })"
              @select="onSelect(key, $event)"
            />
          </div>
          <dl
            class="col-span-3 mt-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs text-[var(--text-secondary)] @3xl:contents"
          >
            <div class="contents @3xl:order-2 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.group') }}
              </dt>
              <dd class="min-w-0 truncate" :title="groupText(key)">
                {{ groupText(key) }}
              </dd>
            </div>
            <div class="contents @3xl:order-4 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.quota') }}
              </dt>
              <dd
                class="min-w-0 truncate tabular-nums"
                :title="keyQuotaText(key, t)"
              >
                {{ keyQuotaText(key, t) }}
              </dd>
            </div>
            <div class="contents @3xl:order-5 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.expiry') }}
              </dt>
              <dd
                class="min-w-0 truncate tabular-nums"
                :title="keyExpiryText(key, t, formatTime)"
              >
                {{ keyExpiryText(key, t, formatTime) }}
              </dd>
            </div>
            <div class="contents @3xl:order-6 @3xl:block @3xl:min-w-0">
              <dt class="text-[var(--text-tertiary)] @3xl:sr-only">
                {{ t('upstreams.keys.channel') }}
              </dt>
              <dd class="min-w-0">
                <button
                  v-if="boundChannel.has(key.id)"
                  type="button"
                  class="inline-flex max-w-full items-center gap-1.5 font-medium text-[var(--accent-text)] hover:underline focus-ring"
                  data-upstream-key-channel
                  @click="openBinding(key)"
                >
                  <ChannelAnimalLogo
                    :animal-key="
                      channelAnimal(boundChannel.get(key.id)!).animalKey
                    "
                    :channel-id="boundChannel.get(key.id)!"
                    :size="18"
                  />
                  <span class="min-w-0 truncate">
                    {{ channelAnimal(boundChannel.get(key.id)!).label }}
                  </span>
                  <span
                    class="shrink-0 font-mono text-[0.6875rem] text-[var(--text-tertiary)]"
                  >
                    #{{ boundChannel.get(key.id) }}
                  </span>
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
