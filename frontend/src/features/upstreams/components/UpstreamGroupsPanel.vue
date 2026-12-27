<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import type {
  UpstreamAccount,
  UpstreamGroup,
  UpstreamRemoteKey,
} from '@/api/upstreams'
import SectionHeading from '@/components/common/SectionHeading.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { formatTime } from '@/utils/format'
import { keyGroupIdentity } from '../lib/upstreamText'

const EXPIRY_SOON_MS = 7 * 24 * 60 * 60 * 1000

const props = withDefaults(
  defineProps<{
    account: UpstreamAccount
    keys?: UpstreamRemoteKey[]
    keysLoaded?: boolean
  }>(),
  {
    keys: () => [],
    keysLoaded: false,
  }
)
const emit = defineEmits<{
  filterKeys: [group: UpstreamGroup]
}>()
const { t, te } = useI18n()

const activeSubscriptionGroupIds = computed(() => {
  const set = new Set<number>()
  for (const item of props.account.subscriptions) {
    if (item.status.toLowerCase() === 'active') set.add(item.upstream_group_id)
  }
  return set
})

function ratioText(ratio: string) {
  if (ratio === 'auto') return t('upstreams.detail.ratioAuto')
  return ratio === '' ? t('upstreams.detail.ratioUnknown') : `${ratio}×`
}

function groupById(id: number): UpstreamGroup | undefined {
  return props.account.upstream_groups.find((item) => item.id === id)
}

function groupName(id: number) {
  return groupById(id)?.name ?? t('upstreams.detail.subscriptionGroup', { id })
}

function groupRatioById(id: number) {
  const group = groupById(id)
  return group ? ratioText(group.ratio) : ''
}

function isDefaultGroup(name: string) {
  return Boolean(
    props.account.site_meta.upstream_group &&
    props.account.site_meta.upstream_group === name
  )
}

const keyCounts = computed(() => {
  const counts = new Map<number | string, number>()
  for (const key of props.keys) {
    const group = keyGroupIdentity(props.account, key)
    counts.set(group, (counts.get(group) ?? 0) + 1)
  }
  return counts
})

function keyCountForGroup(group: UpstreamGroup) {
  return keyCounts.value.get(group.id ?? group.name) ?? 0
}

function hasActiveSubscription(group: UpstreamGroup): boolean {
  return Boolean(group.id && activeSubscriptionGroupIds.value.has(group.id))
}

function subStatusTone(status: string): 'success' | 'warning' | 'neutral' {
  const lower = status.toLowerCase()
  if (lower === 'active') return 'success'
  if (lower === 'expired') return 'warning'
  return 'neutral'
}

function subStatusText(status: string) {
  const key = `upstreams.detail.subscriptionStatuses.${status.toLowerCase()}`
  return te(key) ? t(key) : status
}

function formatExpiry(raw: string) {
  if (!raw) return ''
  const ms = Date.parse(raw)
  return Number.isNaN(ms) ? raw : formatTime(Math.floor(ms / 1000))
}

function isExpiringSoon(raw: string, status: string): boolean {
  if (!raw || status.toLowerCase() !== 'active') return false
  const ms = Date.parse(raw)
  if (Number.isNaN(ms)) return false
  const diff = ms - Date.now()
  return diff > 0 && diff <= EXPIRY_SOON_MS
}
</script>

<template>
  <section class="@container space-y-6">
    <div>
      <SectionHeading tag="h3" class="mb-3">
        {{ t('upstreams.detail.groups') }}
      </SectionHeading>
      <p
        v-if="!account.upstream_groups.length"
        class="rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-4 py-5 text-sm text-[var(--text-tertiary)]"
      >
        {{ t('upstreams.detail.noGroups') }}
      </p>
      <ul
        v-else
        class="grid gap-2.5 @lg:grid-cols-2 @3xl:grid-cols-3"
        data-upstream-groups
      >
        <li
          v-for="group in account.upstream_groups"
          :key="`${group.id ?? ''}:${group.name}`"
          class="flex min-w-0 flex-col gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-3.5 py-3 text-sm shadow-[var(--elevation-1)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)]"
          data-upstream-group-card
        >
          <div class="flex min-w-0 items-center justify-between gap-2">
            <span class="flex min-w-0 items-center gap-1.5">
              <span
                class="min-w-0 truncate font-medium text-[var(--text-primary)]"
                :title="group.name"
              >
                {{ group.name }}
              </span>
              <StatusChip v-if="isDefaultGroup(group.name)" tone="accent">
                {{ t('upstreams.defaultBadge') }}
              </StatusChip>
            </span>
            <span
              class="shrink-0 font-mono text-xs font-semibold tabular-nums text-[var(--text-secondary)]"
            >
              {{ ratioText(group.ratio) }}
            </span>
          </div>
          <div
            v-if="group.platform || hasActiveSubscription(group) || keysLoaded"
            class="flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--text-tertiary)]"
          >
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <span
                v-if="group.platform"
                class="rounded bg-[var(--surface-muted)] px-1.5 py-0.5 font-mono text-[0.6875rem] text-[var(--text-secondary)]"
              >
                {{ group.platform }}
              </span>
              <span
                v-if="hasActiveSubscription(group)"
                class="inline-flex items-center gap-1 text-[var(--status-success-text)]"
              >
                <span
                  class="h-1.5 w-1.5 rounded-full bg-[var(--status-success)]"
                  aria-hidden="true"
                />
                {{ t('upstreams.detail.subscriptionActive') }}
              </span>
            </div>
            <button
              v-if="keysLoaded && keyCountForGroup(group) > 0"
              type="button"
              class="shrink-0 font-medium tabular-nums text-[var(--accent-text)] hover:underline focus-ring"
              :title="t('upstreams.detail.filterGroupKeys')"
              data-upstream-group-keys
              @click="emit('filterKeys', group)"
            >
              {{
                t('upstreams.detail.groupKeyCount', {
                  count: keyCountForGroup(group),
                })
              }}
            </button>
            <span
              v-else-if="keysLoaded"
              class="shrink-0 tabular-nums text-[var(--text-tertiary)]"
            >
              {{ t('upstreams.detail.groupKeyCount', { count: 0 }) }}
            </span>
          </div>
        </li>
      </ul>
    </div>

    <div v-if="account.platform === 'sub2api' || account.subscriptions.length">
      <SectionHeading tag="h3" class="mb-3">
        {{ t('upstreams.detail.subscriptions') }}
      </SectionHeading>
      <p
        v-if="!account.subscriptions.length"
        class="rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-4 py-5 text-sm text-[var(--text-tertiary)]"
      >
        {{ t('upstreams.detail.noSubscriptions') }}
      </p>
      <ul
        v-else
        class="upstream-sub-list overflow-hidden rounded-2xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] shadow-[var(--elevation-1)]"
        data-upstream-subscriptions
      >
        <li
          v-for="item in account.subscriptions"
          :key="item.id"
          class="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-sm transition-colors hover:bg-[var(--state-hover-layer)]"
        >
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <span class="truncate font-medium text-[var(--text-primary)]">
              {{ groupName(item.upstream_group_id) }}
            </span>
            <StatusChip :tone="subStatusTone(item.status)">
              {{ subStatusText(item.status) }}
            </StatusChip>
            <span
              v-if="groupRatioById(item.upstream_group_id)"
              class="font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
            >
              {{
                t('upstreams.detail.groupRatioLabel', {
                  ratio: groupRatioById(item.upstream_group_id),
                })
              }}
            </span>
          </div>
          <span
            v-if="item.expires_at"
            class="shrink-0 font-mono text-xs tabular-nums"
            :class="
              isExpiringSoon(item.expires_at, item.status)
                ? 'font-medium text-[var(--status-warning-text)]'
                : 'text-[var(--text-tertiary)]'
            "
          >
            {{ t('upstreams.detail.expiresAt') }}
            {{ formatExpiry(item.expires_at) }}
          </span>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.upstream-sub-list > li + li {
  border-top: 1px var(--row-divider-style, solid)
    var(--row-divider-color, var(--border-subtle));
}
</style>
