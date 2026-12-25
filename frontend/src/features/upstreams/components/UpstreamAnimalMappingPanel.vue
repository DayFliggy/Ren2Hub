<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Pencil, RotateCcw } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import {
  channelIdentitiesApi,
  type ChannelIdentityItem,
  type ResolvedChannelIdentity,
} from '@/api/channelIdentities'
import type { UpstreamAccount } from '@/api/upstreams'
import ChannelAnimalLogo from '@/components/common/ChannelAnimalLogo.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import IconButton from '@/components/common/IconButton.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { localizedAnimalName } from '@/constants/animalIdentities'
import { useAuthStore } from '@/stores/auth'
import { upstreamErrorText } from '../lib/upstreamText'
import ChannelAnimalEditModal from './ChannelAnimalEditModal.vue'

const props = defineProps<{
  accounts: UpstreamAccount[]
}>()

const { t, te, locale } = useI18n()
const auth = useAuthStore()
const toast = useToast()
const request = useLatestRequest()

const canReadChannel = computed(() => auth.hasPermission('channel', 'read'))
const canWriteChannel = computed(() => auth.hasPermission('channel', 'write'))

const items = ref<ChannelIdentityItem[]>([])
const loading = ref(true)
const error = ref('')
const keyword = ref('')
const modeFilter = ref('all')
const editing = ref<ChannelIdentityItem | null>(null)
const resettingId = ref<number | null>(null)

const accountNameById = computed(
  () => new Map(props.accounts.map((acc) => [acc.id, acc.name]))
)

const modeOptions = computed(() => [
  { value: 'all', label: t('upstreams.animalMap.filterAll') },
  { value: 'custom', label: t('upstreams.animalMap.filterCustomized') },
  { value: 'default', label: t('upstreams.animalMap.filterDefault') },
])

const customizedCount = computed(
  () => items.value.filter((item) => item.customized).length
)

const visibleItems = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (modeFilter.value === 'custom' && !item.customized) return false
    if (modeFilter.value === 'default' && item.customized) return false
    if (!q) return true
    return (
      item.channel_name.toLowerCase().includes(q) ||
      item.display_name.toLowerCase().includes(q) ||
      item.display_name_en.toLowerCase().includes(q) ||
      item.animal_key.toLowerCase().includes(q) ||
      String(item.channel_id) === q.replace(/^#/, '')
    )
  })
})

async function load() {
  if (!canReadChannel.value) {
    loading.value = false
    items.value = []
    return
  }
  loading.value = true
  error.value = ''
  const result = await request.run((signal) =>
    channelIdentitiesApi.list(undefined, signal)
  )
  if (result.stale) return
  loading.value = false
  if (result.ok) {
    items.value = result.value.items
    return
  }
  error.value = upstreamErrorText(result.error, t, te)
}

function applyResolved(resolved: ResolvedChannelIdentity) {
  items.value = items.value.map((item) =>
    item.channel_id === resolved.channel_id
      ? {
          ...item,
          animal_key: resolved.animal_key,
          display_name: resolved.display_name,
          display_name_en: resolved.display_name_en,
          customized: resolved.customized,
          updated_at: resolved.updated_at,
        }
      : item
  )
}

function onSaved(resolved: ResolvedChannelIdentity) {
  editing.value = null
  applyResolved(resolved)
}

async function quickReset(item: ChannelIdentityItem) {
  if (!canWriteChannel.value || !item.customized) return
  resettingId.value = item.channel_id
  try {
    const resolved = await channelIdentitiesApi.reset(item.channel_id)
    applyResolved(resolved)
    toast.success(t('upstreams.animalMap.resetDone'))
  } catch (cause) {
    toast.error(upstreamErrorText(cause, t, te))
  } finally {
    resettingId.value = null
  }
}

function primaryAnimalLabel(item: ChannelIdentityItem) {
  return localizedAnimalName(
    { name: item.display_name, displayNameEn: item.display_name_en },
    locale.value
  )
}

function secondaryAnimalLabel(item: ChannelIdentityItem) {
  return locale.value.toLowerCase().startsWith('en')
    ? item.display_name
    : item.display_name_en
}

function clearFilters() {
  keyword.value = ''
  modeFilter.value = 'all'
}

onMounted(() => void load())
defineExpose({ reload: load })
</script>

<template>
  <section class="space-y-4" data-upstream-animal-map>
    <div
      v-if="!canReadChannel"
      class="rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-5 py-8 text-center text-sm text-[var(--text-tertiary)]"
    >
      {{ t('upstreams.animalMap.noPermission') }}
    </div>

    <template v-else>
      <div class="flex flex-wrap items-center gap-2.5">
        <SearchInput
          v-model="keyword"
          :placeholder="t('upstreams.animalMap.search')"
          :aria-label="t('upstreams.animalMap.search')"
          name="animal-map-search"
          size="compact"
          class="w-full sm:w-72"
        />
        <SegmentedToggle
          v-model="modeFilter"
          :options="modeOptions"
          :label="t('upstreams.animalMap.colMode')"
          size="sm"
        />
        <div
          class="ml-auto flex items-center gap-3 text-xs tabular-nums text-[var(--text-tertiary)]"
        >
          <span>{{
            t('upstreams.animalMap.count', {
              visible: visibleItems.length,
              total: items.length,
            })
          }}</span>
          <span v-if="customizedCount > 0" class="text-[var(--accent-text)]">
            {{
              t('upstreams.animalMap.customizedCount', {
                count: customizedCount,
              })
            }}
          </span>
        </div>
      </div>

      <div
        v-if="error"
        role="alert"
        class="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 text-sm text-[var(--status-danger-text)]"
      >
        <div>
          <p class="font-semibold">{{ t('upstreams.animalMap.loadFailed') }}</p>
          <p class="text-xs">{{ error }}</p>
        </div>
        <ConsoleButton size="sm" variant="secondary" @click="load">
          {{ t('upstreams.retry') }}
        </ConsoleButton>
      </div>

      <div v-else-if="loading" class="grid gap-3 lg:grid-cols-2 xl:grid-cols-3">
        <SkeletonBlock v-for="idx in 6" :key="idx" rounded="xl" class="h-28" />
      </div>

      <ConsoleCard v-else-if="!items.length" :padded="false">
        <EmptyState :title="t('upstreams.animalMap.empty')" />
      </ConsoleCard>

      <ConsoleCard v-else-if="!visibleItems.length" :padded="false">
        <EmptyState :title="t('upstreams.animalMap.noMatch')">
          <ConsoleButton
            class="mt-4"
            size="sm"
            variant="secondary"
            @click="clearFilters"
          >
            {{ t('upstreams.clearFilters') }}
          </ConsoleButton>
        </EmptyState>
      </ConsoleCard>

      <ul
        v-else
        class="grid gap-3 lg:grid-cols-2 xl:grid-cols-3"
        data-animal-map-grid
      >
        <li
          v-for="item in visibleItems"
          :key="item.channel_id"
          class="group flex flex-col justify-between gap-3 rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] p-3.5 shadow-[var(--elevation-1)] transition-all hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)]"
          :data-animal-map-row="item.channel_id"
        >
          <div class="flex items-start gap-3">
            <ChannelAnimalLogo
              :animal-key="item.animal_key"
              :channel-id="item.channel_id"
              :size="48"
              class="mt-0.5"
            />
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <p
                  class="min-w-0 truncate text-sm font-semibold text-[var(--text-primary)]"
                >
                  {{ primaryAnimalLabel(item) }}
                </p>
                <StatusChip
                  :tone="item.customized ? 'accent' : 'neutral'"
                  class="shrink-0"
                >
                  {{
                    item.customized
                      ? t('upstreams.animalMap.modeCustom')
                      : t('upstreams.animalMap.modeDefault')
                  }}
                </StatusChip>
              </div>
              <p
                v-if="
                  secondaryAnimalLabel(item) &&
                  secondaryAnimalLabel(item) !== primaryAnimalLabel(item)
                "
                class="mt-0.5 truncate text-xs text-[var(--text-tertiary)]"
              >
                {{ secondaryAnimalLabel(item) }}
              </p>
            </div>
            <div class="flex shrink-0 items-center gap-0.5">
              <IconButton
                v-if="item.customized"
                :label="t('upstreams.animalMap.reset')"
                :disabled="!canWriteChannel || resettingId === item.channel_id"
                @click="quickReset(item)"
              >
                <RotateCcw :size="14" aria-hidden="true" />
              </IconButton>
              <IconButton
                :label="t('upstreams.animalMap.edit')"
                :disabled="!canWriteChannel"
                :data-animal-edit="item.channel_id"
                @click="editing = item"
              >
                <Pencil :size="15" aria-hidden="true" />
              </IconButton>
            </div>
          </div>
          <div
            class="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-xl bg-[var(--surface-container-low)] px-2.5 py-2 text-xs"
          >
            <span
              class="min-w-0 truncate font-medium text-[var(--text-secondary)]"
              :title="item.channel_name"
            >
              {{ item.channel_name }}
            </span>
            <span class="shrink-0 font-mono text-[var(--text-tertiary)]">
              #{{ item.channel_id }}
            </span>
            <RouterLink
              v-if="item.upstream_account_id > 0"
              :to="{
                name: 'upstreams',
                query: {
                  account: String(item.upstream_account_id),
                  tab: 'bindings',
                  channel: String(item.channel_id),
                },
              }"
              class="ml-auto shrink-0 font-medium text-[var(--accent-text)] hover:underline focus-ring"
            >
              {{
                accountNameById.get(item.upstream_account_id) ||
                t('upstreams.animalMap.sourceBound', {
                  id: item.upstream_account_id,
                })
              }}
            </RouterLink>
            <span v-else class="ml-auto shrink-0 text-[var(--text-tertiary)]">
              {{ t('upstreams.animalMap.sourceDirect') }}
            </span>
          </div>
        </li>
      </ul>
    </template>

    <ChannelAnimalEditModal
      v-if="editing"
      :item="editing"
      @close="editing = null"
      @saved="onSaved"
    />
  </section>
</template>
