<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import { useTheme } from '@/composables/useTheme'
import {
  ANIMAL_TONE_STYLES,
  animalPortraitUrl,
  lookupAnimalSpecies,
} from '@/constants/animalIdentities'

const props = withDefaults(
  defineProps<{
    animalKey?: string | null
    channelId?: number
    size?: number
    label?: string
  }>(),
  {
    animalKey: null,
    channelId: undefined,
    size: 28,
    label: '',
  }
)

const { resolvedTheme } = useTheme()
const imageFailed = ref(false)

const species = computed(() =>
  lookupAnimalSpecies(props.animalKey, props.channelId)
)
const palette = computed(() => ANIMAL_TONE_STYLES[species.value.tone])
const portraitSrc = computed(() =>
  animalPortraitUrl(species.value.key, resolvedTheme.value)
)
const radius = computed(() =>
  props.size >= 40 ? '0.75rem' : props.size >= 24 ? '0.5rem' : '0.375rem'
)
const initial = computed(() => species.value.nameZh.slice(0, 1))

watch(portraitSrc, () => {
  imageFailed.value = false
})
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center overflow-hidden border transition-colors"
    :style="{
      width: `${size}px`,
      height: `${size}px`,
      borderRadius: radius,
      background: imageFailed
        ? palette.bg
        : resolvedTheme === 'dark'
          ? '#262a34'
          : '#fffdf8',
      color: palette.fg,
      borderColor: palette.border,
    }"
    :title="label || undefined"
    :aria-label="label || undefined"
    :aria-hidden="label ? undefined : 'true'"
    :data-animal-logo="species.key"
    :data-animal-theme="resolvedTheme"
  >
    <img
      v-if="!imageFailed"
      :src="portraitSrc"
      data-theme-asset
      alt=""
      loading="lazy"
      decoding="async"
      class="h-full w-full object-cover"
      @error="imageFailed = true"
    />
    <span
      v-else
      class="font-semibold leading-none"
      :style="{ fontSize: `${Math.max(10, Math.round(size * 0.48))}px` }"
    >
      {{ initial }}
    </span>
  </span>
</template>
