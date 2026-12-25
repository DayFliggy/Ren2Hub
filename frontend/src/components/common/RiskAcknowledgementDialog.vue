<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import ConsoleButton from './ConsoleButton.vue'
import ConsoleModal from './ConsoleModal.vue'
import TextInput from './TextInput.vue'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    description?: string
    /** Numbered risk notices shown before acknowledgement checkboxes. */
    risks?: string[]
    /** Mandatory checkbox statements that must all be checked. */
    acknowledgements?: string[]
    /** Optional exact phrase the user must type to unlock confirmation. */
    confirmPhrase?: string
    confirmText?: string
    cancelText?: string
    loading?: boolean
  }>(),
  {
    description: '',
    risks: () => [],
    acknowledgements: () => [],
    confirmPhrase: '',
    confirmText: '',
    cancelText: '',
    loading: false,
  }
)

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()
const phraseInputId = useId()
const checked = ref<boolean[]>([])
const typedPhrase = ref('')

watch(
  () => [props.open, props.acknowledgements.length] as const,
  ([open, count]) => {
    if (open) {
      checked.value = Array.from({ length: count }, () => false)
      typedPhrase.value = ''
    }
  },
  { immediate: true }
)

const allChecked = computed(
  () =>
    props.acknowledgements.length === 0 ||
    (checked.value.length === props.acknowledgements.length &&
      checked.value.every(Boolean))
)

const phraseMatched = computed(() => {
  const target = props.confirmPhrase.trim()
  if (!target) return true
  return typedPhrase.value.trim() === target
})

const canConfirm = computed(
  () => !props.loading && allChecked.value && phraseMatched.value
)

function handleConfirm(): void {
  if (!canConfirm.value) return
  emit('confirm')
}
</script>

<template>
  <ConsoleModal
    :open="open"
    :title="title"
    :subtitle="description || undefined"
    size="lg"
    :show-close-button="!loading"
    :close-disabled="loading"
    header-border
    footer-border
    @close="emit('cancel')"
  >
    <div
      data-risk-acknowledgement
      class="sibling-space-y-4 text-left"
      :aria-busy="loading || undefined"
    >
      <ol
        v-if="risks.length"
        class="list-decimal space-y-2 rounded-xl border border-[var(--outline-variant)] bg-[var(--wallet-tile-surface)] py-3.5 pl-8 pr-4 text-sm leading-relaxed text-[var(--text-primary)]"
      >
        <li v-for="(item, index) in risks" :key="index">
          {{ item }}
        </li>
      </ol>

      <slot />

      <div v-if="acknowledgements.length" class="sibling-space-y-2.5">
        <label
          v-for="(item, index) in acknowledgements"
          :key="index"
          class="flex min-h-11 cursor-pointer items-start gap-3 rounded-xl border border-[var(--outline-variant)] bg-[var(--surface-solid)] px-3.5 py-2.5 text-sm leading-5 text-[var(--text-primary)] transition-colors hover:border-[var(--border-strong)] lg:min-h-10"
        >
          <input
            v-model="checked[index]"
            type="checkbox"
            :disabled="loading"
            class="mt-0.5 h-4 w-4 shrink-0 cursor-pointer accent-[var(--accent)]"
          />
          <span>{{ item }}</span>
        </label>
      </div>

      <div
        v-if="confirmPhrase.trim()"
        class="rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] p-4"
      >
        <label
          :for="phraseInputId"
          class="block text-sm font-medium text-[var(--status-danger-text)]"
        >
          {{ t('common.riskTypeToConfirm', { phrase: confirmPhrase.trim() }) }}
        </label>
        <TextInput
          :id="phraseInputId"
          v-model="typedPhrase"
          class="mt-2"
          :placeholder="t('common.riskInputPlaceholder')"
          :readonly="loading"
          data-risk-phrase-input
        />
      </div>
    </div>

    <template #footer>
      <div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
        <ConsoleButton
          variant="secondary"
          size="md"
          :disabled="loading"
          @click="emit('cancel')"
        >
          {{ cancelText || t('common.cancel') }}
        </ConsoleButton>
        <ConsoleButton
          variant="danger"
          size="md"
          :loading="loading"
          :disabled="!canConfirm"
          data-risk-confirm-btn
          @click="handleConfirm"
        >
          {{ confirmText || t('common.confirm') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
