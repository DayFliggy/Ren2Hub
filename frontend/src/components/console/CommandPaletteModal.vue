<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import ConsoleModal from '@/components/common/ConsoleModal.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import {
  consoleNavTools,
  getAccessibleConsoleNavGroups,
} from '@/constants/navigation/consoleNav'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [] }>()

const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const app = useAppStore()

interface PaletteEntry {
  route: string
  labelKey: string
  icon: string
  groupKey: string
  groupLabelKey: string
}

// Routes, labels, icons and access rules stay aligned with the sidebar.
const entries = computed<PaletteEntry[]>(() => {
  const grouped = getAccessibleConsoleNavGroups({
    isAdmin: auth.isAdmin,
    isRoot: auth.isRoot,
    featureStatus: (feature) => app.featureStatus(feature),
    isSidebarModuleEnabled: app.isSidebarModuleEnabled,
    hasPermission: auth.hasPermission,
  }).flatMap((group) =>
    group.items
      .filter((item) => item.route && !item.disabled)
      .map((item) => ({
        route: item.route as string,
        labelKey: item.labelKey,
        icon: item.icon,
        groupKey: group.key,
        groupLabelKey: group.labelKey,
      }))
  )
  const tools = consoleNavTools
    .filter((item) => item.route && !item.disabled)
    .map((item) => ({
      route: item.route as string,
      labelKey: item.labelKey,
      icon: item.icon,
      groupKey: 'tools',
      groupLabelKey: 'nav.navigation',
    }))
  return [...grouped, ...tools]
})

const query = ref('')
const activeIndex = ref(0)
const inputWrap = ref<HTMLElement | null>(null)
const listRef = ref<HTMLElement | null>(null)
const listboxId = useId()

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return entries.value
  return entries.value.filter(
    (entry) =>
      t(entry.labelKey).toLowerCase().includes(q) ||
      t(entry.groupLabelKey).toLowerCase().includes(q)
  )
})

const groupedFiltered = computed(() => {
  const groups: Array<{
    key: string
    labelKey: string
    items: Array<PaletteEntry & { flatIndex: number }>
  }> = []
  const byKey = new Map<string, (typeof groups)[number]>()
  filtered.value.forEach((entry, flatIndex) => {
    let group = byKey.get(entry.groupKey)
    if (!group) {
      group = { key: entry.groupKey, labelKey: entry.groupLabelKey, items: [] }
      byKey.set(entry.groupKey, group)
      groups.push(group)
    }
    group.items.push({ ...entry, flatIndex })
  })
  return groups
})

const activeOptionId = computed(() =>
  filtered.value.length ? `${listboxId}-option-${activeIndex.value}` : undefined
)

function go(routeName: string) {
  emit('close')
  router.push({ name: routeName })
}

function moveActive(delta: number) {
  const count = filtered.value.length
  if (!count) return
  activeIndex.value = (activeIndex.value + delta + count) % count
  nextTick(() => {
    listRef.value
      ?.querySelector<HTMLElement>(`#${CSS.escape(activeOptionId.value ?? '')}`)
      ?.scrollIntoView({ block: 'nearest' })
  })
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    moveActive(1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    moveActive(-1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const entry = filtered.value[activeIndex.value]
    if (entry) go(entry.route)
  }
}

watch(filtered, () => {
  activeIndex.value = 0
})

watch(
  () => props.open,
  async (open) => {
    if (!open) return
    query.value = ''
    activeIndex.value = 0
    await nextTick()
    inputWrap.value?.querySelector('input')?.focus()
  }
)
</script>

<template>
  <ConsoleModal
    :open="open"
    :aria-label="t('nav.search')"
    @close="emit('close')"
  >
    <div @keydown="onKeydown">
      <div ref="inputWrap">
        <SearchInput
          v-model="query"
          :placeholder="t('nav.search')"
          :aria-label="t('nav.search')"
          name="command-search"
          role="combobox"
          aria-autocomplete="list"
          :aria-expanded="filtered.length > 0"
          :aria-controls="listboxId"
          :aria-activedescendant="activeOptionId"
        />
      </div>
      <div
        :id="listboxId"
        ref="listRef"
        role="listbox"
        :aria-label="t('nav.search')"
        class="subtle-scroll mt-3 max-h-80 sibling-space-y-3 overflow-y-auto"
      >
        <div
          v-for="group in groupedFiltered"
          :key="group.key"
          role="group"
          :aria-label="t(group.labelKey)"
        >
          <p
            class="px-3 pb-1 text-[0.6875rem] font-semibold uppercase tracking-[0.12em] text-[var(--text-tertiary-overlay,var(--text-tertiary))]"
          >
            {{ t(group.labelKey) }}
          </p>
          <button
            v-for="entry in group.items"
            :id="`${listboxId}-option-${entry.flatIndex}`"
            :key="entry.route"
            type="button"
            role="option"
            :aria-selected="entry.flatIndex === activeIndex"
            class="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-sm text-[var(--text-primary)] transition-colors hover:bg-[var(--surface-muted)]"
            :class="{
              'bg-[var(--surface-muted)]': entry.flatIndex === activeIndex,
            }"
            @click="go(entry.route)"
            @mousemove="activeIndex = entry.flatIndex"
          >
            <svg
              width="15"
              height="15"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              class="shrink-0 text-[var(--text-tertiary)]"
            >
              <path :d="entry.icon" />
            </svg>
            {{ t(entry.labelKey) }}
          </button>
        </div>
        <div
          v-if="!filtered.length"
          class="flex flex-col items-center gap-2 px-3 py-6 text-center"
        >
          <p class="text-sm text-[var(--text-tertiary)]">
            {{ t('nav.searchNoResults') }}
          </p>
        </div>
      </div>
    </div>
  </ConsoleModal>
</template>
