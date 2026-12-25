<script setup lang="ts">
// Thin adapter over ConfirmDialog keeping the task-plugins call-site API.
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'

withDefaults(
  defineProps<{
    open: boolean
    title: string
    message?: string
    confirmText: string
    destructive?: boolean
    loading?: boolean
    hideConfirm?: boolean
  }>(),
  { message: '', destructive: false, loading: false, hideConfirm: false }
)
const emit = defineEmits<{ confirm: []; cancel: [] }>()
</script>

<template>
  <ConfirmDialog
    :open="open"
    :title="title"
    :message="message"
    :confirm-text="confirmText"
    :destructive="destructive"
    :loading="loading"
    :hide-confirm="hideConfirm"
    size="md"
    @confirm="emit('confirm')"
    @cancel="emit('cancel')"
  >
    <template v-if="$slots.default" #default>
      <div class="sibling-space-y-3 break-words">
        <slot />
      </div>
    </template>
    <template v-if="$slots.actions" #actions>
      <slot name="actions" />
    </template>
  </ConfirmDialog>
</template>
