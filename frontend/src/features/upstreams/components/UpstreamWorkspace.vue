<script setup lang="ts">
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  Copy,
  PauseCircle,
  Pencil,
  Plus,
  RefreshCw,
  ShieldAlert,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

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
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleTabs from '@/components/common/ConsoleTabs.vue'
import IconButton from '@/components/common/IconButton.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { localizedAnimalName } from '@/constants/animalIdentities'
import { useAuthStore } from '@/stores/auth'
import { relativeTime } from '@/utils/format'
import {
  accountAlert,
  accountStatusText,
  accountTone,
  balanceText,
  nextSyncText,
  upstreamErrorText,
  type AccountAlertAction,
} from '../lib/upstreamText'
import ChannelAnimalEditModal from './ChannelAnimalEditModal.vue'
import UpstreamAccountModal from './UpstreamAccountModal.vue'
import UpstreamBillingPanel from './UpstreamBillingPanel.vue'
import UpstreamBindingsPanel from './UpstreamBindingsPanel.vue'
import UpstreamCreateChannelModal from './UpstreamCreateChannelModal.vue'
import UpstreamGroupsPanel from './UpstreamGroupsPanel.vue'
import UpstreamKeysPanel from './UpstreamKeysPanel.vue'
import UpstreamSiteLogo from './UpstreamSiteLogo.vue'

export type UpstreamWorkspaceTab = 'keys' | 'bindings' | 'groups' | 'billing'
type AccountModalMode = 'settings' | 'reauth' | 'endpoint'

const props = withDefaults(
  defineProps<{
    account: UpstreamAccount
    tab: UpstreamWorkspaceTab
    showBack?: boolean
    initialHighlight?: number | null
  }>(),
  {
    showBack: false,
    initialHighlight: null,
  }
)
const emit = defineEmits<{
  'update:tab': [tab: UpstreamWorkspaceTab]
  delete: [account: UpstreamAccount]
  changed: []
  back: []
}>()
const { t, te, locale } = useI18n()
const auth = useAuthStore()
const toast = useToast()
const keyRequest = useLatestRequest()
const bindingRequest = useLatestRequest()

const panelId = 'upstream-workspace-panel'
const keys = ref<UpstreamRemoteKey[]>([])
const bindings = ref<UpstreamBinding[]>([])
const keysLoading = ref(false)
const bindingsLoading = ref(false)
const keysError = ref('')
const bindingsError = ref('')
const keysLoadedFor = ref<number | null>(null)
let keysRequestedFor: number | null = null
const bindingsLoaded = ref(false)
const highlight = ref<number | null>(props.initialHighlight)
const syncingId = ref<number | null>(null)
const creatingWithNewKey = ref(false)
const accountModal = ref<{ mode: AccountModalMode; id: number } | null>(null)
const editingAnimalAccount = ref<UpstreamAccount | null>(null)
const copiedUrl = ref(false)
let copyTimer: ReturnType<typeof setTimeout> | null = null

onBeforeUnmount(() => {
  if (copyTimer) clearTimeout(copyTimer)
})

async function copyBaseUrl() {
  const url = props.account.base_url
  if (!url) return
  try {
    await navigator.clipboard.writeText(url)
    copiedUrl.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copiedUrl.value = false
    }, 1800)
    toast.success(t('upstreams.urlCopied'))
  } catch {
    toast.error(t('upstreams.copyFailed'))
  }
}

const canOperate = computed(() => auth.hasPermission('upstream', 'operate'))
const canWrite = computed(() => auth.hasPermission('upstream', 'write'))
const canSensitiveWrite = computed(() =>
  auth.hasPermission('upstream', 'sensitive_write')
)
const canCreateWithNewKey = computed(
  () =>
    canSensitiveWrite.value && auth.hasPermission('channel', 'sensitive_write')
)
const active = computed(() => props.account.status === 'active')
const syncing = computed(() => syncingId.value === props.account.id)
const banner = computed(() => accountAlert(props.account, t, te))
const ALERT_CLASSES: Record<string, string> = {
  danger:
    'border-l-[var(--status-danger)] bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]',
  warning:
    'border-l-[var(--status-warning)] bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]',
  neutral:
    'border-l-[var(--border-strong)] bg-[var(--surface-container-low)] text-[var(--text-secondary)]',
}
const alertIcon = computed(() => {
  const tone = banner.value?.tone
  if (tone === 'danger') return ShieldAlert
  if (tone === 'warning') return AlertTriangle
  return PauseCircle
})
const alertAllowed = computed(() => {
  const action = banner.value?.action
  if (action === 'reauth') return canSensitiveWrite.value
  if (action === 'enable') return canWrite.value
  if (action === 'sync') return canOperate.value && !syncing.value
  return false
})
const balance = computed(() => balanceText(props.account, t))
const lastSync = computed(() =>
  props.account.last_sync_at
    ? t('upstreams.lastSyncAt', {
        time: relativeTime(props.account.last_sync_at, locale.value),
      })
    : t('upstreams.neverSynced')
)
const nextSync = computed(() =>
  nextSyncText(props.account, Math.floor(Date.now() / 1000), t, locale.value)
)
const animalName = computed(() => {
  const identity = props.account.identity
  return localizedAnimalName(
    { name: identity.display_name, displayNameEn: identity.display_name_en },
    locale.value
  )
})

const keysCounted = computed(
  () => keysLoadedFor.value === props.account.id && !keysLoading.value
)
const tabs = computed(() =>
  (['keys', 'bindings', 'groups', 'billing'] as const).map((key) => {
    const label = t(`upstreams.detail.tabs.${key}`)
    const count =
      key === 'keys'
        ? keysCounted.value
          ? keys.value.length
          : null
        : key === 'bindings'
          ? bindingsLoaded.value && !bindingsLoading.value
            ? bindings.value.length
            : null
          : key === 'groups'
            ? props.account.upstream_groups.length
            : null
    return {
      key,
      label:
        count === null
          ? label
          : t('upstreams.detail.tabCount', { label, count }),
    }
  })
)
const currentTab = computed({
  get: () => props.tab,
  set: (value: string) => emit('update:tab', value as UpstreamWorkspaceTab),
})

const menuItems = computed<ActionMenuItem[]>(() => [
  {
    key: 'settings',
    label: t('upstreams.actions.edit'),
    disabled: !canWrite.value,
  },
  {
    key: 'reauth',
    label: t('upstreams.actions.reauth'),
    disabled: !canSensitiveWrite.value,
  },
  {
    key: 'endpoint',
    label: t('upstreams.actions.endpoint'),
    disabled: !canSensitiveWrite.value,
  },
  {
    key: 'delete',
    label: t('upstreams.actions.delete'),
    tone: 'danger',
    disabled: !canSensitiveWrite.value,
    separated: true,
  },
])

async function ensureKeys() {
  const id = props.account.id
  if (!active.value || props.tab === 'groups' || props.tab === 'billing') return
  if (keysLoadedFor.value === id || keysRequestedFor === id) return
  keysRequestedFor = id
  keysLoading.value = true
  keysError.value = ''
  const result = await keyRequest.run((signal) => upstreamsApi.keys(id, signal))
  if (result.stale) return
  keysRequestedFor = null
  keysLoading.value = false
  if (result.ok) {
    keys.value = result.value
    keysLoadedFor.value = id
    return
  }
  keys.value = []
  keysError.value = upstreamErrorText(result.error, t, te)
}

function clearKeys() {
  keyRequest.cancel()
  keysRequestedFor = null
  keysLoading.value = false
  keys.value = []
  keysError.value = ''
  keysLoadedFor.value = null
}

async function loadBindings() {
  const id = props.account.id
  bindingsLoading.value = true
  bindingsError.value = ''
  const result = await bindingRequest.run((signal) =>
    upstreamsApi.bindings(id, signal)
  )
  if (result.stale) return
  bindingsLoading.value = false
  bindingsLoaded.value = result.ok
  bindingsError.value = result.ok ? '' : upstreamErrorText(result.error, t, te)
  bindings.value = result.ok ? result.value : []
}

function reload() {
  keyRequest.cancel()
  keysRequestedFor = null
  keysLoadedFor.value = null
  void loadBindings()
  void ensureKeys()
  emit('changed')
}

function settle(id: number) {
  if (props.account.id === id) reload()
  else emit('changed')
}

async function sync() {
  const id = props.account.id
  syncingId.value = id
  try {
    await upstreamsApi.sync(id)
    toast.success(t('upstreams.synced'))
  } catch (error) {
    toast.error(upstreamErrorText(error, t, te))
  } finally {
    syncingId.value = null
  }
  settle(id)
}

function onMenu(key: string) {
  if (key === 'delete') return emit('delete', props.account)
  if (key === 'settings' || key === 'reauth' || key === 'endpoint')
    accountModal.value = { mode: key, id: props.account.id }
}

function onAlertAction(action: AccountAlertAction) {
  if (action === 'sync') return void sync()
  accountModal.value = {
    mode: action === 'enable' ? 'settings' : 'reauth',
    id: props.account.id,
  }
}

function onAccountModalDone(nextMode?: 'reauth') {
  const id = accountModal.value?.id
  if (nextMode === 'reauth' && id === props.account.id) {
    accountModal.value = { mode: 'reauth', id }
    settle(id)
    return
  }
  accountModal.value = null
  if (id) settle(id)
}

function showBinding(channelId: number) {
  highlight.value = channelId
  emit('update:tab', 'bindings')
}

function openAnimalEdit() {
  if (!canWrite.value) return
  editingAnimalAccount.value = props.account
}

function onAnimalSaved() {
  editingAnimalAccount.value = null
  emit('changed')
}

function onChannelCreated(channelId: number) {
  creatingWithNewKey.value = false
  showBinding(channelId)
  reload()
}

watch(
  () => props.initialHighlight,
  (next) => {
    if (next) highlight.value = next
  }
)

watch(
  () => props.account.id,
  () => {
    keyRequest.cancel()
    bindingRequest.cancel()
    keysRequestedFor = null
    keys.value = []
    bindings.value = []
    keysError.value = ''
    bindingsError.value = ''
    keysLoadedFor.value = null
    bindingsLoaded.value = false
    keysLoading.value = false
    highlight.value = props.initialHighlight ?? null
    creatingWithNewKey.value = false
    accountModal.value = null
    editingAnimalAccount.value = null
    void loadBindings()
    void ensureKeys()
  },
  { immediate: true }
)

watch(canWrite, (allowed) => {
  if (!allowed) editingAnimalAccount.value = null
})

watch(
  () => [active.value, props.tab] as const,
  ([isActive, tab]) => {
    if (tab !== 'bindings') highlight.value = null
    if (isActive) void ensureKeys()
    else clearKeys()
  }
)
</script>

<template>
  <div class="@container min-w-0 space-y-5" data-upstream-workspace>
    <!-- Open-canvas site identity header + compact metric strip -->
    <header class="space-y-4">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex min-w-0 flex-1 basis-64 items-start gap-3">
          <IconButton
            v-if="showBack"
            class="mt-1 shrink-0"
            :label="t('upstreams.backToList')"
            data-upstream-back
            @click="emit('back')"
          >
            <ArrowLeft :size="17" aria-hidden="true" />
          </IconButton>
          <UpstreamSiteLogo
            :platform="account.platform"
            :name="account.site_meta.site_name || account.name"
            :base-url="account.base_url"
            :logo-url="account.site_meta.site_logo"
            :size="46"
          />
          <div class="min-w-0 flex-1">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <h2
                class="min-w-0 truncate text-lg font-semibold text-[var(--text-primary)]"
                :title="account.name"
              >
                {{ account.name }}
              </h2>
              <StatusChip :tone="accountTone(account.status)">
                {{ accountStatusText(account.status, t, te) }}
              </StatusChip>
              <StatusChip tone="neutral">
                {{ t(`upstreams.platforms.${account.platform}`) }}
              </StatusChip>
              <StatusChip v-if="account.has_proxy" tone="neutral">
                {{ t('upstreams.proxyBadge') }}
              </StatusChip>
              <button
                v-if="canWrite"
                type="button"
                class="inline-flex min-h-11 min-w-11 max-w-full items-center justify-center gap-1.5 rounded-full border border-[var(--border-subtle)] bg-[var(--surface-container-low)] py-1 pl-2 pr-2.5 text-xs font-medium text-[var(--text-primary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] focus-ring xl:min-h-0 xl:min-w-0 xl:py-0.5 xl:pl-1 xl:pr-2"
                :title="t('upstreams.animalMap.editAccountAction')"
                :aria-label="t('upstreams.animalMap.editAccountAction')"
                data-upstream-animal-edit
                @click="openAnimalEdit"
              >
                <ChannelAnimalLogo
                  :animal-key="account.identity.animal_key"
                  :size="18"
                />
                <span class="truncate" data-upstream-animal-name>
                  {{ animalName }}
                </span>
                <Pencil
                  :size="11"
                  class="shrink-0 text-[var(--text-tertiary)]"
                  aria-hidden="true"
                />
              </button>
              <span
                v-else
                class="inline-flex max-w-full items-center gap-1.5 rounded-full border border-[var(--border-subtle)] bg-[var(--surface-container-low)] py-0.5 pl-1 pr-2 text-xs font-medium text-[var(--text-primary)]"
              >
                <ChannelAnimalLogo
                  :animal-key="account.identity.animal_key"
                  :size="18"
                />
                <span class="truncate" data-upstream-animal-name>
                  {{ animalName }}
                </span>
              </span>
            </div>
            <div class="mt-0.5 flex min-w-0 items-center gap-1">
              <p
                class="min-w-0 break-all font-mono text-xs text-[var(--text-tertiary)]"
              >
                {{ account.base_url }}
              </p>
              <button
                type="button"
                :aria-label="t('upstreams.copyUrl')"
                :title="t('upstreams.copyUrl')"
                class="touch-target relative inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring"
                data-upstream-copy-url
                @click="copyBaseUrl"
              >
                <Check
                  v-if="copiedUrl"
                  :size="13"
                  class="text-[var(--status-success-text)]"
                  aria-hidden="true"
                />
                <Copy v-else :size="13" aria-hidden="true" />
              </button>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2" data-upstream-actions>
          <span class="@xl:hidden">
            <IconButton
              :label="t('upstreams.actions.sync')"
              :disabled="!canOperate || syncing"
              data-upstream-sync
              @click="sync"
            >
              <RefreshCw
                :size="16"
                :class="{ 'animate-spin': syncing }"
                aria-hidden="true"
              />
            </IconButton>
          </span>
          <span class="hidden @xl:inline-flex">
            <ConsoleButton
              variant="secondary"
              size="sm"
              :loading="syncing"
              :disabled="!canOperate"
              data-upstream-sync
              @click="sync"
            >
              <RefreshCw v-if="!syncing" :size="14" aria-hidden="true" />
              {{ t('upstreams.actions.sync') }}
            </ConsoleButton>
          </span>
          <ConsoleButton
            size="sm"
            :disabled="!canCreateWithNewKey || !active"
            :title="t('upstreams.detail.createKeyAndChannel')"
            data-upstream-create-key-channel
            @click="creatingWithNewKey = true"
          >
            <Plus :size="14" aria-hidden="true" />
            <span class="min-w-0 truncate">
              {{ t('upstreams.detail.createKeyAndChannel') }}
            </span>
          </ConsoleButton>
          <ActionMenu
            :items="menuItems"
            :label="t('upstreams.actions.menu', { name: account.name })"
            @select="onMenu"
          />
        </div>
      </div>

      <!-- Semantic tonal metric strip -->
      <dl
        class="grid grid-cols-2 overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] @2xl:grid-cols-4 @2xl:divide-x @2xl:divide-[var(--border-subtle)]"
        data-upstream-metrics
      >
        <div
          class="min-w-0 border-b border-r border-[var(--border-subtle)] px-4 py-3 @2xl:border-b-0 @2xl:border-r-0"
        >
          <dt class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]">
            {{ t('upstreams.metrics.balance') }}
          </dt>
          <dd
            class="display-number mt-1 truncate text-lg leading-tight text-[var(--accent-text)]"
            :title="balance.hint || balance.text"
            data-upstream-balance
          >
            {{ balance.text }}
          </dd>
        </div>

        <div
          class="min-w-0 border-b border-[var(--border-subtle)] px-4 py-3 @2xl:border-b-0"
        >
          <dt class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]">
            {{ t('upstreams.metrics.account') }}
          </dt>
          <dd
            class="mt-1.5 flex min-w-0 items-center gap-1.5 text-sm font-medium text-[var(--text-primary)]"
          >
            <span class="min-w-0 truncate">
              {{ account.site_meta.username || '—' }}
            </span>
            <span
              v-if="account.site_meta.upstream_group"
              class="shrink-0 rounded bg-[var(--surface-muted)] px-1.5 py-0.5 text-[0.6875rem] text-[var(--text-secondary)]"
            >
              {{ account.site_meta.upstream_group }}
            </span>
          </dd>
        </div>

        <div
          class="min-w-0 border-r border-[var(--border-subtle)] px-4 py-3 @2xl:border-r-0"
        >
          <dt class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]">
            {{ t('upstreams.metrics.sync') }}
          </dt>
          <dd
            class="mt-1.5 truncate text-xs font-medium tabular-nums text-[var(--text-primary)]"
          >
            {{ lastSync }}
          </dd>
          <dd
            v-if="nextSync"
            class="mt-0.5 truncate text-[0.6875rem] tabular-nums text-[var(--text-tertiary)]"
            data-upstream-next-sync
          >
            {{ nextSync }}
          </dd>
        </div>

        <div class="min-w-0 px-4 py-3">
          <dt class="text-[0.6875rem] font-medium text-[var(--text-tertiary)]">
            {{ t('upstreams.metrics.rechargePrice') }}
          </dt>
          <dd
            class="mt-1.5 truncate text-sm font-medium tabular-nums text-[var(--text-primary)]"
          >
            {{
              account.default_recharge_price_cny
                ? t('upstreams.metrics.rechargePriceValue', {
                    price: account.default_recharge_price_cny,
                  })
                : '—'
            }}
          </dd>
        </div>
      </dl>

      <!-- Attention banner only when action/recovery is needed -->
      <div
        v-if="banner"
        role="status"
        class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-[var(--border-subtle)] border-l-[3px] px-4 py-3 text-sm"
        :class="ALERT_CLASSES[banner.tone]"
        data-upstream-banner
      >
        <component
          :is="alertIcon"
          :size="18"
          class="shrink-0 opacity-90"
          aria-hidden="true"
        />
        <div class="min-w-0 flex-1 basis-56">
          <p class="font-semibold">{{ banner.title }}</p>
          <p v-if="banner.detail" class="break-words text-xs opacity-90">
            {{ banner.detail }}
          </p>
          <p
            v-if="banner.action && !alertAllowed && !syncing"
            class="text-xs opacity-80"
          >
            {{ t('upstreams.alerts.needPermission') }}
          </p>
        </div>
        <ConsoleButton
          v-if="banner.action"
          size="sm"
          variant="secondary"
          :disabled="!alertAllowed"
          :loading="banner.action === 'sync' && syncing"
          data-upstream-alert-action
          @click="onAlertAction(banner.action)"
        >
          {{
            banner.action === 'reauth'
              ? t('upstreams.actions.reauth')
              : banner.action === 'enable'
                ? t('upstreams.alerts.enable')
                : t('upstreams.alerts.retrySync')
          }}
        </ConsoleButton>
      </div>
    </header>

    <!-- Workspace tabs directly on canvas -->
    <div>
      <ConsoleTabs v-model="currentTab" :items="tabs" :panel-id="panelId" />
    </div>

    <div
      :id="panelId"
      :key="tab"
      role="tabpanel"
      :aria-labelledby="`${panelId}-tab-${tab}`"
      class="console-panel-enter min-w-0"
    >
      <template v-if="tab === 'keys'">
        <p
          v-if="!active"
          class="rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-4 py-3 text-sm text-[var(--text-secondary)]"
          data-upstream-keys-inactive
        >
          {{
            t('upstreams.keys.inactive', {
              status: accountStatusText(account.status, t, te),
            })
          }}
        </p>
        <UpstreamKeysPanel
          v-else
          :key="account.id"
          :account="account"
          :keys="keys"
          :bindings="bindings"
          :loading="keysLoading"
          :error="keysError"
          @reload="reload"
          @retry="ensureKeys"
          @show-binding="showBinding"
        />
      </template>
      <UpstreamBindingsPanel
        v-else-if="tab === 'bindings'"
        :key="account.id"
        :account="account"
        :bindings="bindings"
        :keys="keys"
        :loading="bindingsLoading"
        :error="bindingsError"
        :highlight="highlight"
        @reload="reload"
        @retry="loadBindings"
      />
      <UpstreamBillingPanel v-else-if="tab === 'billing'" :account="account" />
      <UpstreamGroupsPanel v-else :account="account" />
    </div>

    <UpstreamCreateChannelModal
      v-if="creatingWithNewKey"
      :account="account"
      :remote-key="null"
      @close="creatingWithNewKey = false"
      @created="onChannelCreated"
      @partial="reload"
    />
    <UpstreamAccountModal
      v-if="accountModal"
      :mode="accountModal.mode"
      :account="account"
      @close="accountModal = null"
      @done="onAccountModalDone"
    />
    <ChannelAnimalEditModal
      v-if="editingAnimalAccount && canWrite"
      :account="editingAnimalAccount"
      @close="editingAnimalAccount = null"
      @saved="onAnimalSaved"
    />
  </div>
</template>
