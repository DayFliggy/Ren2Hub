<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import { Plus } from 'lucide-vue-next'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import FormField from '@/components/common/FormField.vue'
import TextInput from '@/components/common/TextInput.vue'
import {
  clearAffiliateAttribution,
  getAffiliateAttribution,
  storeAffiliateAttribution,
} from '@/utils/affiliate'

const props = defineProps<{
  disabled?: boolean
  error?: string
  optional?: boolean
}>()
const expanded = ref(false)
const field = ref<HTMLElement | null>(null)
const code = defineModel<string>({ required: true })
const confirmed = defineModel<boolean>('confirmed', { default: false })
const emit = defineEmits<{ changed: [] }>()
const route = useRoute()
const router = useRouter()
const { t } = useI18n()

async function reveal() {
  expanded.value = true
  await nextTick()
  field.value?.querySelector('input')?.focus()
}

function update(value: string) {
  code.value = value
  confirmed.value = Boolean(value.trim())
  if (confirmed.value) storeAffiliateAttribution(value)
  else clearAffiliateAttribution()
  emit('changed')
}

watch(confirmed, (value) => {
  if (value && code.value.trim()) storeAffiliateAttribution(code.value)
  else clearAffiliateAttribution()
})

function syncAttribution(value: unknown) {
  confirmed.value = false
  const fromLink = typeof value === 'string'
  const restored = fromLink ? value.trim() : getAffiliateAttribution()
  if (fromLink) clearAffiliateAttribution()
  code.value = restored
  if (restored) expanded.value = true
}

// Initialize after the parent has mounted so its v-model listener receives
// the restored attribution instead of being overwritten by the initial prop.
onMounted(() => syncAttribution(route.query.aff))
// An explicitly empty aff query means no attribution. Only an absent query
// falls back to the stored code, so clearing cannot resurrect a stale invite.
watch(() => route.query.aff, syncAttribution)

async function clear() {
  if (props.disabled) return
  update('')
  const query = { ...route.query }
  delete query.aff
  if (typeof route.query.aff === 'string') await router.replace({ query })
}
</script>

<template>
  <div ref="field" data-affiliate-attribution :class="{ 'mt-5': !optional }">
    <button
      v-if="optional && !expanded && !code && !error"
      type="button"
      :disabled="disabled"
      class="focus-ring -my-1 inline-flex min-h-11 items-center gap-1.5 rounded-md text-sm font-medium text-[var(--accent-text)] hover:underline"
      @click="reveal"
    >
      <Plus :size="16" aria-hidden="true" />
      {{ t('auth.addInviteCode') }}
    </button>
    <div v-else class="sibling-space-y-2">
      <FormField
        :label="t('auth.inviteCode')"
        :hint="optional ? '' : t('auth.inviteAttributionHint')"
      >
        <TextInput
          :model-value="code"
          :disabled="disabled"
          :placeholder="t('auth.inviteCodePlaceholder')"
          autocomplete="off"
          @update:model-value="update"
        />
      </FormField>
      <div
        v-if="code.trim()"
        class="flex flex-wrap items-center justify-between gap-x-2"
      >
        <label
          class="flex min-h-11 items-center gap-2 text-sm text-[var(--text-secondary)]"
        >
          <input
            v-model="confirmed"
            type="checkbox"
            class="h-4 w-4 accent-[var(--accent)]"
            :disabled="disabled"
          />
          <span>{{ t('auth.confirmInviteCode') }}</span>
        </label>
        <ConsoleButton
          type="button"
          size="sm"
          variant="secondary"
          :disabled="disabled"
          @click="clear"
          >{{ t('auth.clearInviteCode') }}</ConsoleButton
        >
      </div>
      <p
        v-if="error"
        role="alert"
        class="text-sm text-[var(--status-danger-text)]"
      >
        {{ error }}
        <template v-if="!optional">{{ t('auth.inviteRecoveryHint') }}</template>
      </p>
    </div>
  </div>
</template>
