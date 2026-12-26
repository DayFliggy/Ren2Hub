<script setup lang="ts">
import { Pencil } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import type { ChannelIdentityItem } from '@/api/channelIdentities'
import ChannelAnimalLogo from '@/components/common/ChannelAnimalLogo.vue'
import { localizedAnimalName } from '@/constants/animalIdentities'
import ChannelAnimalEditModal from '@/features/upstreams/components/ChannelAnimalEditModal.vue'

const props = defineProps<{
  item?: ChannelIdentityItem
  canWrite: boolean
}>()

const emit = defineEmits<{
  saved: []
}>()

const { t, locale } = useI18n()
const editing = ref(false)

const editableItem = computed(() =>
  props.item && props.item.upstream_account_id === 0 && props.canWrite
    ? props.item
    : null
)

const label = computed(() => {
  if (!props.item) return ''
  return localizedAnimalName(
    {
      name: props.item.display_name,
      displayNameEn: props.item.display_name_en,
    },
    locale.value
  )
})

watch(
  () => editableItem.value?.channel_id,
  () => {
    editing.value = false
  }
)

function openEdit() {
  if (!editableItem.value) return
  editing.value = true
}

function onSaved() {
  editing.value = false
  emit('saved')
}
</script>

<template>
  <template v-if="item">
    <button
      v-if="editableItem"
      type="button"
      class="inline-flex min-h-11 min-w-11 max-w-full shrink-0 items-center gap-1 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-muted)] px-1.5 py-0.5 text-[0.6875rem] font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring xl:min-h-0 xl:min-w-0"
      :title="t('upstreams.animalMap.edit', { name: label })"
      :aria-label="t('upstreams.animalMap.edit', { name: label })"
      data-channel-animal-badge
      data-channel-animal-edit
      @click.stop="openEdit"
    >
      <ChannelAnimalLogo
        :animal-key="item.animal_key"
        :channel-id="item.channel_id"
        :size="14"
      />
      <span class="max-w-24 truncate">{{ label }}</span>
      <Pencil
        :size="10"
        class="shrink-0 text-[var(--text-tertiary)]"
        aria-hidden="true"
      />
    </button>
    <span
      v-else
      class="inline-flex shrink-0 items-center gap-1 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-muted)] px-1.5 py-0.5 text-[0.6875rem] font-medium text-[var(--text-secondary)]"
      :title="t('upstreams.animalMap.publicBadgeTitle', { name: label })"
      data-channel-animal-badge
    >
      <ChannelAnimalLogo
        :animal-key="item.animal_key"
        :channel-id="item.channel_id"
        :size="14"
      />
      <span class="max-w-24 truncate">{{ label }}</span>
    </span>
    <ChannelAnimalEditModal
      v-if="editing && editableItem"
      :item="editableItem"
      @close="editing = false"
      @saved="onSaved"
    />
  </template>
</template>
