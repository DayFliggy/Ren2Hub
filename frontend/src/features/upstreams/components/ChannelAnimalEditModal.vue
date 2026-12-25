<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ArrowRight, Shuffle } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

import {
  channelIdentitiesApi,
  type ChannelIdentityItem,
  type ResolvedChannelIdentity,
} from '@/api/channelIdentities'
import ChannelAnimalLogo from '@/components/common/ChannelAnimalLogo.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import FormField from '@/components/common/FormField.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import TextInput from '@/components/common/TextInput.vue'
import {
  ANIMAL_SPECIES,
  localizedNationalLabel,
  lookupAnimalSpecies,
} from '@/constants/animalIdentities'
import { useToast } from '@/composables/useToast'
import { upstreamErrorText } from '../lib/upstreamText'

const props = defineProps<{
  item: ChannelIdentityItem
}>()

const emit = defineEmits<{
  close: []
  saved: [resolved: ResolvedChannelIdentity]
}>()

const { t, te, locale } = useI18n()
const toast = useToast()

const busy = ref(false)
const error = ref('')
const speciesQuery = ref('')
const speciesFilter = ref<'all' | 'common' | 'uncommon' | 'national'>('all')

const form = reactive({
  animalKey: props.item.animal_key,
  displayName: props.item.customized ? props.item.display_name : '',
  displayNameEn: props.item.customized ? props.item.display_name_en : '',
})

watch(
  () => props.item,
  (next) => {
    form.animalKey = next.animal_key
    form.displayName = next.customized ? next.display_name : ''
    form.displayNameEn = next.customized ? next.display_name_en : ''
    error.value = ''
    speciesQuery.value = ''
    speciesFilter.value = 'all'
  }
)

const commonCount = ANIMAL_SPECIES.filter((s) => s.category === 'common').length
const uncommonCount = ANIMAL_SPECIES.filter(
  (s) => s.category === 'uncommon'
).length
const nationalCount = ANIMAL_SPECIES.filter((s) => Boolean(s.nationalZh)).length

const speciesFilterOptions = computed(() => [
  {
    value: 'all',
    label: t('upstreams.animalMap.speciesAll', {
      count: ANIMAL_SPECIES.length,
    }),
  },
  {
    value: 'common',
    label: t('upstreams.animalMap.speciesCommon', { count: commonCount }),
  },
  {
    value: 'uncommon',
    label: t('upstreams.animalMap.speciesUncommon', { count: uncommonCount }),
  },
  {
    value: 'national',
    label: t('upstreams.animalMap.speciesNational', { count: nationalCount }),
  },
])

const selectedSpecies = computed(() => lookupAnimalSpecies(form.animalKey))
const selectedNational = computed(() =>
  localizedNationalLabel(selectedSpecies.value, locale.value)
)

const filteredSpecies = computed(() => {
  const q = speciesQuery.value.trim().toLowerCase()
  return ANIMAL_SPECIES.filter((s) => {
    if (speciesFilter.value === 'common' && s.category !== 'common')
      return false
    if (speciesFilter.value === 'uncommon' && s.category !== 'uncommon')
      return false
    if (speciesFilter.value === 'national' && !s.nationalZh) return false
    if (!q) return true
    return (
      s.nameZh.toLowerCase().includes(q) ||
      s.nameEn.toLowerCase().includes(q) ||
      s.key.includes(q) ||
      (s.nationalZh?.toLowerCase().includes(q) ?? false) ||
      (s.nationalEn?.toLowerCase().includes(q) ?? false)
    )
  })
})

const previewZh = computed(
  () => form.displayName.trim() || selectedSpecies.value.nameZh
)
const previewEn = computed(
  () =>
    form.displayNameEn.trim() ||
    form.displayName.trim() ||
    selectedSpecies.value.nameEn
)
const previewPrimary = computed(() =>
  locale.value.toLowerCase().startsWith('en')
    ? previewEn.value
    : previewZh.value
)

function randomize() {
  const pool =
    filteredSpecies.value.length > 1 ? filteredSpecies.value : ANIMAL_SPECIES
  const candidates = pool.filter((s) => s.key !== form.animalKey)
  if (!candidates.length) return
  const pick = candidates[Math.floor(Math.random() * candidates.length)]!
  form.animalKey = pick.key
}

async function save() {
  busy.value = true
  error.value = ''
  try {
    const resolved = await channelIdentitiesApi.update(props.item.channel_id, {
      animal_key: form.animalKey,
      display_name: form.displayName.trim(),
      display_name_en: form.displayNameEn.trim(),
    })
    toast.success(t('upstreams.animalMap.saved'))
    emit('saved', resolved)
  } catch (cause) {
    error.value = upstreamErrorText(cause, t, te)
  } finally {
    busy.value = false
  }
}

async function resetDefault() {
  busy.value = true
  error.value = ''
  try {
    const resolved = await channelIdentitiesApi.reset(props.item.channel_id)
    toast.success(t('upstreams.animalMap.resetDone'))
    emit('saved', resolved)
  } catch (cause) {
    error.value = upstreamErrorText(cause, t, te)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ConsoleModal
    open
    :title="t('upstreams.animalMap.modalTitle', { id: item.channel_id })"
    size="xl"
    footer-border
    :close-disabled="busy"
    @close="emit('close')"
  >
    <form class="space-y-4" novalidate @submit.prevent="save">
      <div
        class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--surface-container-low)] px-4 py-3"
      >
        <div class="min-w-0">
          <p class="text-xs text-[var(--text-tertiary)]">
            {{ t('upstreams.animalMap.channelRealName') }}
          </p>
          <p
            class="mt-0.5 truncate text-sm font-semibold text-[var(--text-primary)]"
          >
            {{ item.channel_name }}
            <span
              class="ml-1 font-mono text-xs font-normal text-[var(--text-tertiary)]"
            >
              #{{ item.channel_id }}
            </span>
          </p>
        </div>
        <ArrowRight
          :size="16"
          class="hidden shrink-0 text-[var(--text-tertiary)] sm:block"
          aria-hidden="true"
        />
        <div class="flex min-w-0 items-center gap-3">
          <ChannelAnimalLogo
            :animal-key="form.animalKey"
            :channel-id="item.channel_id"
            :size="48"
          />
          <div class="min-w-0">
            <p class="text-[0.6875rem] text-[var(--text-tertiary)]">
              {{ t('upstreams.animalMap.previewLabel') }}
            </p>
            <p
              class="truncate text-sm font-semibold text-[var(--text-primary)]"
              data-animal-preview-name
            >
              {{ previewPrimary }}
            </p>
            <p
              v-if="selectedNational"
              class="truncate text-[0.6875rem] text-[var(--accent-text)]"
            >
              {{
                t('upstreams.animalMap.nationalTag', {
                  country: selectedNational,
                })
              }}
            </p>
          </div>
        </div>
      </div>

      <div class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <SegmentedToggle
            v-model="speciesFilter"
            :options="speciesFilterOptions"
            :label="t('upstreams.animalMap.speciesLabel')"
            size="sm"
          />
          <div class="flex items-center gap-2">
            <SearchInput
              v-model="speciesQuery"
              :placeholder="t('upstreams.animalMap.speciesSearch')"
              :aria-label="t('upstreams.animalMap.speciesSearch')"
              name="animal-species-search"
              size="compact"
              class="w-44"
            />
            <ConsoleButton
              variant="secondary"
              size="sm"
              :disabled="busy"
              data-animal-randomize
              @click="randomize"
            >
              <Shuffle :size="13" aria-hidden="true" />
              {{ t('upstreams.animalMap.random') }}
            </ConsoleButton>
          </div>
        </div>

        <div
          v-if="!filteredSpecies.length"
          class="flex flex-col items-center justify-center gap-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] py-10 text-center"
          data-animal-species-empty
        >
          <p class="text-sm text-[var(--text-tertiary)]">
            {{ t('upstreams.animalMap.speciesNoMatch') }}
          </p>
          <ConsoleButton
            variant="secondary"
            size="sm"
            data-animal-species-reset
            @click="
              () => {
                speciesQuery = ''
                speciesFilter = 'all'
              }
            "
          >
            {{ t('upstreams.animalMap.clearSpeciesFilter') }}
          </ConsoleButton>
        </div>
        <div
          v-else
          class="subtle-scroll grid max-h-72 grid-cols-3 gap-2 overflow-y-auto p-0.5 sm:grid-cols-5 md:grid-cols-6"
          role="radiogroup"
          :aria-label="t('upstreams.animalMap.speciesLabel')"
          data-animal-species-grid
        >
          <button
            v-for="species in filteredSpecies"
            :key="species.key"
            type="button"
            role="radio"
            :aria-checked="form.animalKey === species.key"
            class="flex flex-col items-center gap-1.5 rounded-xl border px-2 py-2 text-center transition-all focus-ring"
            :class="
              form.animalKey === species.key
                ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-text)] ring-1 ring-[var(--accent)]'
                : 'border-[var(--border-subtle)] bg-[var(--surface-container-low)] text-[var(--text-secondary)] hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)]'
            "
            :title="
              localizedNationalLabel(species, locale)
                ? `${species.nameZh} / ${species.nameEn} · ${localizedNationalLabel(species, locale)}`
                : `${species.nameZh} / ${species.nameEn}`
            "
            :data-animal-option="species.key"
            @click="form.animalKey = species.key"
          >
            <ChannelAnimalLogo :animal-key="species.key" :size="44" />
            <span class="max-w-full truncate text-xs font-medium">
              {{
                locale.toLowerCase().startsWith('en')
                  ? species.nameEn
                  : species.nameZh
              }}
            </span>
            <span
              v-if="localizedNationalLabel(species, locale)"
              class="max-w-full truncate text-[0.625rem] text-[var(--text-tertiary)]"
            >
              {{ localizedNationalLabel(species, locale) }}
            </span>
          </button>
        </div>
      </div>

      <div
        class="grid gap-3 border-t border-[var(--border-subtle)] pt-3.5 sm:grid-cols-2"
      >
        <FormField :label="t('upstreams.animalMap.displayNameZh')">
          <TextInput
            v-model="form.displayName"
            name="animal-display-name-zh"
            :placeholder="
              t('upstreams.animalMap.displayNamePlaceholder', {
                name: selectedSpecies.nameZh,
              })
            "
          />
        </FormField>
        <FormField :label="t('upstreams.animalMap.displayNameEn')">
          <TextInput
            v-model="form.displayNameEn"
            name="animal-display-name-en"
            :placeholder="
              t('upstreams.animalMap.displayNamePlaceholder', {
                name: selectedSpecies.nameEn,
              })
            "
          />
        </FormField>
      </div>

      <p
        v-if="error"
        role="alert"
        class="break-words text-sm text-[var(--status-danger-text)]"
      >
        {{ error }}
      </p>
    </form>

    <template #footer>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <ConsoleButton
          v-if="item.customized"
          variant="ghost"
          size="sm"
          class="mr-auto"
          :disabled="busy"
          data-animal-reset
          @click="resetDefault"
        >
          {{ t('upstreams.animalMap.reset') }}
        </ConsoleButton>
        <ConsoleButton
          variant="secondary"
          :disabled="busy"
          @click="emit('close')"
        >
          {{ t('common.cancel') }}
        </ConsoleButton>
        <ConsoleButton :loading="busy" data-animal-save @click="save">
          {{ t('common.save') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
