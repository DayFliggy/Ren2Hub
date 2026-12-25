<script setup lang="ts">
import { useElementSize, useMediaQuery } from '@vueuse/core'
import { AlertTriangle, ArrowLeft, Plus, RefreshCw } from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'

import { upstreamsApi, type UpstreamAccount } from '@/api/upstreams'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import IconButton from '@/components/common/IconButton.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import UpstreamAccountList from '@/features/upstreams/components/UpstreamAccountList.vue'
import UpstreamAccountModal from '@/features/upstreams/components/UpstreamAccountModal.vue'
import UpstreamAnimalMappingPanel from '@/features/upstreams/components/UpstreamAnimalMappingPanel.vue'
import UpstreamWorkspace, {
  type UpstreamWorkspaceTab,
} from '@/features/upstreams/components/UpstreamWorkspace.vue'
import {
  accountAlert,
  upstreamErrorText,
} from '@/features/upstreams/lib/upstreamText'
import { useAuthStore } from '@/stores/auth'

const TABS: readonly UpstreamWorkspaceTab[] = ['keys', 'bindings', 'groups']
type PageSection = 'sites' | 'identities'

const { t, te } = useI18n()
const auth = useAuthStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()
const request = useLatestRequest()
const isDesktopViewport = useMediaQuery('(min-width: 1024px)')

const pageRoot = ref<HTMLElement | null>(null)
const { width: containerWidth } = useElementSize(pageRoot)
const animalMapRef = ref<InstanceType<
  typeof UpstreamAnimalMappingPanel
> | null>(null)

const canSensitiveWrite = computed(() =>
  auth.hasPermission('upstream', 'sensitive_write')
)
const canReadChannel = computed(() => auth.hasPermission('channel', 'read'))

// Keep side-by-side split only when the workspace has room for both the rail
// and a comfortable detail column; at 200% root font size it collapses cleanly
// to single-pane instead of squeezing the workspace.
const rootFontPx = computed(() => {
  // Touch containerWidth so font-size changes that shift layout re-read it.
  void containerWidth.value
  if (typeof window === 'undefined') return 16
  const parsed = Number.parseFloat(
    getComputedStyle(document.documentElement).fontSize
  )
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 16
})
const isSplit = computed(() => {
  if (!isDesktopViewport.value) return false
  if (containerWidth.value <= 0) return true
  return containerWidth.value >= 44 * rootFontPx.value
})

const accounts = ref<UpstreamAccount[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const keyword = ref('')
const platform = ref('')
const abnormalOnly = ref(false)
const creating = ref(false)
const deleting = ref<UpstreamAccount | null>(null)
const deleteBusy = ref(false)
/** A missing ?account is reloaded once, never silently swapped. */
const reloadedFor = ref<number | null>(null)

const errorText = (error: unknown) => upstreamErrorText(error, t, te)

const section = computed<PageSection>(() =>
  canReadChannel.value && route.query.view === 'identities'
    ? 'identities'
    : 'sites'
)
const sectionOptions = computed(() => [
  { value: 'sites', label: t('upstreams.sections.sites') },
  { value: 'identities', label: t('upstreams.sections.identities') },
])
const tab = computed<UpstreamWorkspaceTab>(() => {
  const raw = route.query.tab
  return TABS.find((item) => item === raw) ?? 'keys'
})
const selectedId = computed(() => {
  const raw = route.query.account
  const id = typeof raw === 'string' && /^\d+$/.test(raw) ? Number(raw) : 0
  return id > 0 ? id : null
})
const highlightedChannelId = computed(() => {
  const raw = route.query.channel
  const id = typeof raw === 'string' && /^\d+$/.test(raw) ? Number(raw) : 0
  return id > 0 ? id : null
})
const selectedAccount = computed(
  () =>
    accounts.value.find((account) => account.id === selectedId.value) ?? null
)
const needsAttention = (account: UpstreamAccount) =>
  accountAlert(account, t, te) !== null
const abnormalCount = computed(
  () => accounts.value.filter(needsAttention).length
)
const visibleAccounts = computed(() => {
  const query = keyword.value.trim().toLowerCase()
  return accounts.value.filter(
    (account) =>
      (!platform.value || account.platform === platform.value) &&
      (!abnormalOnly.value || needsAttention(account)) &&
      (!query ||
        account.name.toLowerCase().includes(query) ||
        account.base_url.toLowerCase().includes(query))
  )
})
const selectedHidden = computed(
  () =>
    selectedAccount.value !== null &&
    !visibleAccounts.value.includes(selectedAccount.value)
)
const addButtonPrimary = computed(
  () =>
    section.value === 'identities' ||
    !accounts.value.length ||
    (!isSplit.value && !selectedAccount.value)
)

async function load(background = false) {
  if (background) refreshing.value = true
  else loading.value = true
  const result = await request.run((signal) => upstreamsApi.list(signal))
  if (result.stale) return
  loading.value = false
  refreshing.value = false
  if (result.ok) {
    accounts.value = result.value
    loadError.value = ''
    return
  }
  if (background) toast.error(errorText(result.error))
  else loadError.value = errorText(result.error)
}

function refreshCurrent() {
  if (section.value === 'identities') {
    void load(true)
    void animalMapRef.value?.reload()
    return
  }
  void load(true)
}

/** Page query with `patch` applied; null removes a key, invalid tabs drop. */
function routeQuery(patch: Record<string, string | null>): LocationQueryRaw {
  const query: LocationQueryRaw = { ...route.query }
  delete query.tab
  if (tab.value !== 'keys') query.tab = tab.value
  Object.assign(query, patch)
  for (const key of Object.keys(query))
    if (query[key] === null) delete query[key]
  return query
}

function setSection(next: string) {
  const value: PageSection = next === 'identities' ? 'identities' : 'sites'
  void router.replace({
    query: routeQuery({
      view: value === 'identities' ? 'identities' : null,
      channel: null,
    }),
  })
}

function selectAccount(id: number | null) {
  void router.replace({
    query: routeQuery({
      account: id === null ? null : String(id),
      channel: null,
    }),
  })
}

/** The one place that decides which site the page shows. */
function ensureSelection() {
  if (loading.value || loadError.value || section.value !== 'sites') return
  if (route.query.account !== undefined && selectedId.value === null)
    return selectAccount(null)
  const id = selectedId.value
  if (id !== null) {
    if (!selectedAccount.value && reloadedFor.value !== id) {
      reloadedFor.value = id
      void load(true)
    }
    return
  }
  const first = visibleAccounts.value[0]
  if (isSplit.value && first) selectAccount(first.id)
}

function setTab(next: UpstreamWorkspaceTab) {
  void router.replace({
    query: routeQuery({
      tab: next === 'keys' ? null : next,
      channel:
        next === 'bindings' ? (route.query.channel as string) || null : null,
    }),
  })
}

function showList() {
  void router.push({ query: routeQuery({ account: null, channel: null }) })
}

function clearFilters() {
  keyword.value = ''
  platform.value = ''
  abnormalOnly.value = false
}

/** Next visible site after `id`, else the previous one. */
function neighbourOf(id: number) {
  const list = visibleAccounts.value
  const index = list.findIndex((account) => account.id === id)
  if (index < 0) return list[0]?.id ?? null
  return list[index + 1]?.id ?? list[index - 1]?.id ?? null
}

async function confirmDelete() {
  const account = deleting.value
  if (!account) return
  deleteBusy.value = true
  try {
    await upstreamsApi.remove(account.id)
    toast.success(t('upstreams.deleted'))
    deleting.value = null
    const next = isSplit.value ? neighbourOf(account.id) : null
    accounts.value = accounts.value.filter((item) => item.id !== account.id)
    if (selectedId.value === account.id) selectAccount(next)
  } catch (error) {
    toast.error(errorText(error))
  } finally {
    deleteBusy.value = false
  }
  await load(true)
}

async function onCreated() {
  creating.value = false
  await load(true)
}

watch(
  () =>
    [loading.value, route.query.account, isSplit.value, section.value] as const,
  ensureSelection
)

onMounted(() => void load())
</script>

<template>
  <div ref="pageRoot" class="min-w-0 space-y-5" data-upstreams-page>
    <!-- Open-canvas page header band (no enclosing card wrapper) -->
    <header
      class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] pb-4"
      data-upstreams-header
    >
      <div class="flex min-w-0 flex-wrap items-center gap-3">
        <h1
          class="text-xl font-semibold tracking-tight text-[var(--text-primary)]"
        >
          {{ t('upstreams.title') }}
        </h1>
        <SegmentedToggle
          v-if="canReadChannel"
          :model-value="section"
          :options="sectionOptions"
          :label="t('upstreams.title')"
          size="sm"
          data-upstreams-section-toggle
          @update:model-value="setSection"
        />
      </div>
      <div class="flex items-center gap-2">
        <IconButton
          :label="t('upstreams.refresh')"
          :disabled="refreshing || loading"
          data-upstream-refresh
          @click="refreshCurrent"
        >
          <RefreshCw
            :size="15"
            :class="{ 'animate-spin': refreshing }"
            aria-hidden="true"
          />
        </IconButton>
        <ConsoleButton
          size="sm"
          :variant="addButtonPrimary ? 'primary' : 'secondary'"
          :disabled="!canSensitiveWrite"
          :aria-label="t('upstreams.add')"
          data-upstream-add
          @click="creating = true"
        >
          <Plus :size="14" aria-hidden="true" />
          {{ t('upstreams.add') }}
        </ConsoleButton>
      </div>
    </header>

    <!-- Channel Animal Identity Mapping Section -->
    <UpstreamAnimalMappingPanel
      v-if="section === 'identities'"
      ref="animalMapRef"
      :accounts="accounts"
    />

    <!-- Upstream Sites Section -->
    <template v-else>
      <ConsoleCard v-if="loadError" :padded="false">
        <div
          class="flex min-h-64 flex-col items-center justify-center px-6 py-12 text-center"
          role="alert"
        >
          <span
            class="flex h-12 w-12 items-center justify-center rounded-full bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]"
            aria-hidden="true"
          >
            <AlertTriangle :size="24" />
          </span>
          <p class="mt-3 font-semibold text-[var(--text-primary)]">
            {{ t('upstreams.loadFailed') }}
          </p>
          <p class="mt-1 max-w-md text-sm text-[var(--text-tertiary)]">
            {{ loadError }}
          </p>
          <ConsoleButton class="mt-5" variant="secondary" @click="load()">
            {{ t('upstreams.retry') }}
          </ConsoleButton>
        </div>
      </ConsoleCard>

      <ConsoleCard v-else-if="!loading && !accounts.length" :padded="false">
        <EmptyState
          :title="t('upstreams.empty')"
          :hint="t('upstreams.emptyHint')"
        >
          <ConsoleButton
            class="mt-5"
            :disabled="!canSensitiveWrite"
            @click="creating = true"
          >
            <Plus :size="14" aria-hidden="true" />
            {{ t('upstreams.add') }}
          </ConsoleButton>
        </EmptyState>
      </ConsoleCard>

      <!-- Open two-column layout directly on canvas: hairline divider separates rail & workspace -->
      <div
        v-else
        class="flex min-w-0 items-start"
        :class="isSplit ? 'gap-0' : 'gap-0'"
        data-upstream-split
      >
        <aside
          class="min-w-0 flex-col"
          :class="
            isSplit
              ? 'sticky top-4 flex w-[clamp(15rem,27%,19.5rem)] shrink-0 border-r border-[var(--border-subtle)] pr-5'
              : selectedId
                ? 'hidden'
                : 'flex w-full'
          "
          :aria-label="t('upstreams.sites')"
        >
          <UpstreamAccountList
            v-model:keyword="keyword"
            v-model:platform="platform"
            v-model:abnormal-only="abnormalOnly"
            :accounts="visibleAccounts"
            :total="accounts.length"
            :abnormal="abnormalCount"
            :selected-id="selectedId"
            :selected-hidden="selectedHidden"
            :tab="tab"
            :loading="loading"
            :replace="isSplit"
            @clear-filters="clearFilters"
          />
        </aside>

        <section
          class="min-w-0 flex-1 flex-col"
          :class="[
            isSplit || selectedId ? 'flex' : 'hidden',
            isSplit ? 'pl-6' : '',
          ]"
          :aria-label="t('upstreams.workspace')"
        >
          <UpstreamWorkspace
            v-if="selectedAccount"
            :account="selectedAccount"
            :tab="tab"
            :show-back="!isSplit"
            :initial-highlight="highlightedChannelId"
            @update:tab="setTab"
            @delete="deleting = $event"
            @changed="load(true)"
            @back="showList"
          />
          <div
            v-else-if="loading || (selectedId && refreshing)"
            class="space-y-4 py-2"
            aria-hidden="true"
            data-upstream-workspace-loading
          >
            <SkeletonBlock rounded="md" class="h-8 w-1/2" />
            <SkeletonBlock rounded="md" class="h-4 w-2/3" />
            <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <SkeletonBlock
                v-for="idx in 4"
                :key="idx"
                rounded="xl"
                class="h-16"
              />
            </div>
            <SkeletonBlock rounded="md" class="h-10" />
            <SkeletonBlock
              v-for="index in 3"
              :key="index"
              rounded="xl"
              class="h-14"
            />
          </div>
          <div
            v-else-if="selectedId"
            class="flex flex-1 flex-col gap-4 py-4"
            data-upstream-not-found
          >
            <IconButton
              v-if="!isSplit"
              :label="t('upstreams.backToList')"
              data-upstream-back
              @click="showList"
            >
              <ArrowLeft :size="17" aria-hidden="true" />
            </IconButton>
            <ConsoleCard :padded="false" stretch>
              <div class="flex flex-1 items-center justify-center">
                <EmptyState
                  :title="t('upstreams.notFound')"
                  :hint="t('upstreams.notFoundHint')"
                />
              </div>
            </ConsoleCard>
          </div>
          <ConsoleCard v-else-if="isSplit" :padded="false" stretch>
            <div class="flex flex-1 items-center justify-center">
              <EmptyState
                :title="t('upstreams.workspace')"
                :hint="t('upstreams.selectHint')"
              />
            </div>
          </ConsoleCard>
        </section>
      </div>
    </template>

    <UpstreamAccountModal
      v-if="creating"
      mode="create"
      :account="null"
      @close="creating = false"
      @done="onCreated"
    />

    <ConfirmDialog
      :open="deleting !== null"
      :title="t('upstreams.deleteTitle')"
      :message="t('upstreams.deleteMessage', { name: deleting?.name ?? '' })"
      :confirm-text="t('upstreams.actions.delete')"
      destructive
      :loading="deleteBusy"
      @confirm="confirmDelete"
      @cancel="deleting = null"
    />
  </div>
</template>
