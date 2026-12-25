<script setup lang="ts">
import { useSlots } from 'vue'
import { useI18n } from 'vue-i18n'

import ConsoleButton from './ConsoleButton.vue'
import ConsoleModal from './ConsoleModal.vue'

withDefaults(
  defineProps<{
    open: boolean
    title: string
    message?: string
    confirmText?: string
    cancelText?: string
    loading?: boolean
    /** Highlights the confirm button with destructive styling (upstream ConfirmDialog). */
    destructive?: boolean
    /** Hides the primary confirm button when alternative actions are provided. */
    hideConfirm?: boolean
    /** Wider dialogs list their content, such as the price change review. */
    size?: 'sm' | 'md' | 'lg'
  }>(),
  {
    message: '',
    confirmText: '',
    cancelText: '',
    loading: false,
    destructive: false,
    hideConfirm: false,
    size: 'sm',
  }
)

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()
const slots = useSlots()
</script>

<template>
  <ConsoleModal
    :open="open"
    :title="title"
    :aria-label="title"
    :subtitle="message || undefined"
    :size="size"
    :show-close-button="false"
    :close-disabled="loading"
    footer-border
    @close="emit('cancel')"
  >
    <template v-if="slots.default" #default>
      <div
        class="text-left text-sm text-[var(--text-secondary)]"
        :aria-busy="loading || undefined"
      >
        <slot />
      </div>
    </template>
    <template #footer>
      <div
        class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end"
        :aria-busy="loading || undefined"
      >
        <ConsoleButton
          variant="secondary"
          size="md"
          :disabled="loading"
          @click="emit('cancel')"
        >
          {{ cancelText || t('common.cancel') }}
        </ConsoleButton>
        <slot name="actions" />
        <ConsoleButton
          v-if="!hideConfirm"
          :variant="destructive ? 'danger' : 'primary'"
          size="md"
          :loading="loading"
          @click="emit('confirm')"
        >
          {{ confirmText || t('common.confirm') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
