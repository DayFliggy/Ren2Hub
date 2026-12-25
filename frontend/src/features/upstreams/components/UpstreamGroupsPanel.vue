<script setup lang="ts">
import { useI18n } from 'vue-i18n'

import type { UpstreamAccount } from '@/api/upstreams'
import SectionHeading from '@/components/common/SectionHeading.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import { formatTime } from '@/utils/format'

const props = defineProps<{ account: UpstreamAccount }>()
const { t, te } = useI18n()

function ratioText(ratio: string) {
  if (ratio === 'auto') return t('upstreams.detail.ratioAuto')
  return ratio === '' ? t('upstreams.detail.ratioUnknown') : `${ratio}×`
}

function groupName(id: number) {
  const group = props.account.upstream_groups.find((item) => item.id === id)
  return group?.name ?? t('upstreams.detail.subscriptionGroup', { id })
}

function isDefaultGroup(name: string) {
  return Boolean(
    props.account.site_meta.upstream_group &&
    props.account.site_meta.upstream_group === name
  )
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
        class="grid gap-2.5 @lg:grid-cols-2 @4xl:grid-cols-3"
        data-upstream-groups
      >
        <li
          v-for="group in account.upstream_groups"
          :key="`${group.id ?? ''}:${group.name}`"
          class="flex min-w-0 items-center justify-between gap-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-3.5 py-2.5 text-sm shadow-[var(--elevation-1)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)]"
        >
          <span class="flex min-w-0 items-center gap-1.5">
            <span
              class="min-w-0 truncate font-medium text-[var(--text-primary)]"
            >
              {{ group.name }}
            </span>
            <StatusChip v-if="isDefaultGroup(group.name)" tone="accent">
              {{ t('upstreams.defaultBadge') }}
            </StatusChip>
            <span
              v-if="group.platform"
              class="shrink-0 text-xs text-[var(--text-tertiary)]"
            >
              {{ group.platform }}
            </span>
          </span>
          <span
            class="shrink-0 font-mono text-xs font-semibold tabular-nums text-[var(--text-secondary)]"
          >
            {{ ratioText(group.ratio) }}
          </span>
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
          <div class="flex min-w-0 items-center gap-2">
            <span class="truncate font-medium text-[var(--text-primary)]">
              {{ groupName(item.upstream_group_id) }}
            </span>
            <StatusChip :tone="subStatusTone(item.status)">
              {{ subStatusText(item.status) }}
            </StatusChip>
          </div>
          <span
            v-if="item.expires_at"
            class="shrink-0 font-mono text-xs tabular-nums text-[var(--text-tertiary)]"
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
