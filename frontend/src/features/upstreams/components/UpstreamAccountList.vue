<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, type RouteLocationRaw } from 'vue-router'

import { UPSTREAM_PLATFORMS, type UpstreamAccount } from '@/api/upstreams'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import SkeletonBlock from '@/components/common/SkeletonBlock.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { relativeTime } from '@/utils/format'
import {
  accountAlert,
  accountStatusText,
  accountTone,
  balanceText,
  siteHost,
} from '../lib/upstreamText'
import UpstreamSiteLogo from './UpstreamSiteLogo.vue'
import type { UpstreamWorkspaceTab } from './UpstreamWorkspace.vue'

const keyword = defineModel<string>('keyword', { required: true })
const platform = defineModel<string>('platform', { required: true })
const abnormalOnly = defineModel<boolean>('abnormalOnly', { required: true })
const props = defineProps<{
  accounts: UpstreamAccount[]
  total: number
  abnormal: number
  selectedId: number | null
  selectedHidden: boolean
  tab: UpstreamWorkspaceTab
  loading: boolean
  /** Split layout switches sites in place; stacked screens push history. */
  replace: boolean
}>()
const emit = defineEmits<{ clearFilters: [] }>()
const { t, te, locale } = useI18n()

const list = ref<HTMLElement | null>(null)
const filtered = computed(
  () => !!keyword.value.trim() || !!platform.value || abnormalOnly.value
)
const platformOptions = computed(() => [
  { value: '', label: t('upstreams.allPlatforms') },
  ...UPSTREAM_PLATFORMS.map((value) => ({
    value,
    label: t(`upstreams.platforms.${value}`),
  })),
])

const STATUS_DOT: Record<string, string> = {
  success: 'bg-[var(--status-success)]',
  warning: 'bg-[var(--status-warning)]',
  danger: 'bg-[var(--status-danger)]',
  neutral: 'bg-[var(--text-tertiary)]',
  info: 'bg-[var(--status-info)]',
}

const rows = computed(() =>
  props.accounts.map((account) => {
    const alert = accountAlert(account, t, te)
    const tone = accountTone(account.status)
    return {
      account,
      alert,
      tone,
      dotClass: STATUS_DOT[tone] ?? STATUS_DOT.neutral,
      host: siteHost(account.base_url),
      balance: balanceText(account, t),
      label: t('upstreams.siteLabel', {
        name: account.name,
        status: alert?.title ?? accountStatusText(account.status, t, te),
      }),
    }
  })
)

function linkTo(account: UpstreamAccount): RouteLocationRaw {
  return {
    name: 'upstreams',
    query: {
      account: String(account.id),
      ...(props.tab !== 'keys' ? { tab: props.tab } : {}),
    },
  }
}

function syncText(account: UpstreamAccount) {
  return account.last_sync_at
    ? relativeTime(account.last_sync_at, locale.value)
    : t('upstreams.neverSynced')
}

watch(
  () => [props.selectedId, props.loading] as const,
  async () => {
    await nextTick()
    list.value
      ?.querySelector('[aria-current="page"]')
      ?.scrollIntoView({ block: 'nearest' })
  },
  { immediate: true }
)
</script>

<template>
  <div class="flex min-h-0 flex-col gap-3">
    <!-- Filter controls directly on open canvas -->
    <div class="space-y-2.5">
      <SearchInput
        v-model="keyword"
        :placeholder="t('upstreams.search')"
        :aria-label="t('upstreams.search')"
        name="upstream-search"
        size="compact"
        class="w-full"
      />
      <div>
        <SegmentedToggle
          v-model="platform"
          :options="platformOptions"
          :label="t('upstreams.platformFilter')"
          size="sm"
          class="w-full"
        />
      </div>
      <div class="flex min-h-8 items-center justify-between gap-2">
        <p
          class="text-xs tabular-nums text-[var(--text-tertiary)]"
          aria-live="polite"
          data-upstream-summary
        >
          {{
            filtered
              ? t('upstreams.siteFiltered', {
                  visible: accounts.length,
                  total,
                })
              : t('upstreams.siteSummary', { total })
          }}
        </p>
        <button
          v-if="abnormal > 0 || abnormalOnly"
          type="button"
          :aria-pressed="abnormalOnly"
          class="inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors focus-ring lg:min-h-7"
          :class="
            abnormalOnly
              ? 'border-[var(--status-warning)] bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]'
              : 'border-[var(--border-subtle)] bg-[var(--surface-solid)] text-[var(--text-secondary)] hover:bg-[var(--state-hover-layer)]'
          "
          data-upstream-abnormal
          @click="abnormalOnly = !abnormalOnly"
        >
          <span
            class="h-1.5 w-1.5 rounded-full bg-[var(--status-warning)]"
            aria-hidden="true"
          />
          {{ t('upstreams.abnormalOnly', { count: abnormal }) }}
        </button>
      </div>
    </div>

    <button
      v-if="selectedHidden"
      type="button"
      class="min-h-11 rounded-xl border border-[var(--border-default)] bg-[var(--surface-solid)] px-3 py-2 text-left text-xs text-[var(--text-secondary)] transition-colors hover:bg-[var(--state-hover-layer)] focus-ring lg:min-h-0"
      data-upstream-selected-hidden
      @click="emit('clearFilters')"
    >
      {{ t('upstreams.selectedHidden') }}
    </button>

    <div
      ref="list"
      class="subtle-scroll min-h-0 lg:max-h-[calc(100dvh-16rem)] lg:overflow-y-auto"
      :aria-busy="loading"
      data-upstream-site-list
    >
      <div v-if="loading" class="space-y-2">
        <SkeletonBlock
          v-for="index in 5"
          :key="index"
          rounded="xl"
          class="h-18"
        />
      </div>
      <ConsoleCard v-else-if="!accounts.length" :padded="false">
        <EmptyState :title="t('upstreams.noMatch')">
          <ConsoleButton
            class="mt-4"
            size="sm"
            variant="secondary"
            data-upstream-clear-filters
            @click="emit('clearFilters')"
          >
            {{ t('upstreams.clearFilters') }}
          </ConsoleButton>
        </EmptyState>
      </ConsoleCard>
      <ul v-else role="list" class="space-y-1.5 pb-1">
        <li v-for="row in rows" :key="row.account.id">
          <RouterLink
            :to="linkTo(row.account)"
            :replace="replace"
            :aria-label="row.label"
            :aria-current="row.account.id === selectedId ? 'page' : undefined"
            class="upstream-site-item relative flex items-start gap-3 rounded-xl border px-3 py-2.5 transition-all focus-ring"
            :class="
              row.account.id === selectedId
                ? 'upstream-site-item--active border-[var(--border-default)] bg-[var(--surface-solid)] shadow-[var(--elevation-1)]'
                : 'border-transparent hover:bg-[var(--state-hover-layer)]'
            "
            data-upstream-site
          >
            <span
              v-if="row.account.id === selectedId"
              class="pointer-events-none absolute inset-y-2 left-0 w-[3px] rounded-r-full bg-[var(--accent)]"
              aria-hidden="true"
            />
            <UpstreamSiteLogo
              :platform="row.account.platform"
              :name="row.account.site_meta.site_name || row.account.name"
              :base-url="row.account.base_url"
              :logo-url="row.account.site_meta.site_logo"
              :size="36"
              class="mt-0.5"
            />
            <span class="min-w-0 flex-1">
              <span class="flex items-center justify-between gap-2">
                <span class="flex min-w-0 items-center gap-1.5">
                  <span
                    class="h-1.5 w-1.5 shrink-0 rounded-full"
                    :class="row.dotClass"
                    aria-hidden="true"
                  />
                  <span
                    class="min-w-0 truncate text-sm font-semibold"
                    :class="
                      row.account.id === selectedId
                        ? 'text-[var(--accent-text)]'
                        : 'text-[var(--text-primary)]'
                    "
                  >
                    {{ row.account.name }}
                  </span>
                </span>
                <span
                  class="shrink-0 text-xs font-medium tabular-nums"
                  :class="
                    row.account.id === selectedId
                      ? 'text-[var(--accent-text)]'
                      : 'text-[var(--text-secondary)]'
                  "
                  :title="row.balance.hint"
                >
                  {{ row.balance.text }}
                </span>
              </span>
              <span
                class="mt-1 flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]"
              >
                <span class="min-w-0 truncate" :title="row.account.base_url">
                  {{ row.host }}
                </span>
                <span
                  v-if="row.account.has_proxy"
                  class="shrink-0 rounded bg-[var(--surface-muted)] px-1.5 py-0.5 text-[0.6875rem] leading-none text-[var(--text-secondary)]"
                >
                  {{ t('upstreams.proxyBadge') }}
                </span>
                <span class="ml-auto shrink-0 tabular-nums">
                  {{ syncText(row.account) }}
                </span>
              </span>
              <span
                v-if="row.alert"
                class="mt-1.5 flex min-w-0 items-center gap-1.5 text-xs"
                data-upstream-site-alert
              >
                <StatusChip
                  v-if="row.account.status !== 'active'"
                  :tone="row.tone"
                  class="shrink-0"
                >
                  {{ accountStatusText(row.account.status, t, te) }}
                </StatusChip>
                <span
                  class="min-w-0 truncate"
                  :class="
                    row.alert.tone === 'danger'
                      ? 'text-[var(--status-danger-text)]'
                      : 'text-[var(--text-secondary)]'
                  "
                  :title="row.alert.detail || row.alert.title"
                >
                  {{ row.alert.detail || row.alert.title }}
                </span>
              </span>
            </span>
          </RouterLink>
        </li>
      </ul>
    </div>
  </div>
</template>
