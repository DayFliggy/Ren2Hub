<script setup lang="ts">
import { KeyRound } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamKeyInput,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import FormField from '@/components/common/FormField.vue'
import SideDrawerSection from '@/components/common/SideDrawerSection.vue'
import TextInput from '@/components/common/TextInput.vue'
import { useToast } from '@/composables/useToast'
import { formatTime } from '@/utils/format'
import {
  keyExpiryText,
  keyQuotaText,
  upstreamErrorText,
  utf8Bytes,
} from '../lib/upstreamText'
import {
  NEWAPI_NAME_MAX_BYTES,
  buildKeyInput,
  defaultKeyForm,
  groupOptions,
  type KeyForm,
} from '../lib/upstreamKeyForm'
import UpstreamKeyFields from './UpstreamKeyFields.vue'

const props = defineProps<{
  account: UpstreamAccount
  remoteKey: UpstreamRemoteKey | null
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t, te } = useI18n()
const toast = useToast()

const editing = computed(() => props.remoteKey !== null)
const form = ref<KeyForm>(
  defaultKeyForm(props.account.platform, props.remoteKey)
)
const busy = ref(false)
const error = ref('')

watch([() => props.account.id, () => props.remoteKey?.id], () => {
  form.value = defaultKeyForm(props.account.platform, props.remoteKey)
  error.value = ''
})

const title = computed(() =>
  props.remoteKey
    ? t('upstreams.keyForm.editTitle', { name: props.remoteKey.name })
    : t('upstreams.keyForm.createTitle')
)
const groups = computed(() => groupOptions(props.account, editing.value, t))
const nameByteHint = computed(() =>
  props.account.platform === 'newapi'
    ? t('upstreams.keyForm.nameBytes', {
        bytes: utf8Bytes(form.value.name.trim()),
      })
    : ''
)
const nameOverLimit = computed(
  () =>
    props.account.platform === 'newapi' &&
    utf8Bytes(form.value.name.trim()) > NEWAPI_NAME_MAX_BYTES
)

const currentSummary = computed(() => {
  const key = props.remoteKey
  if (!key) return ''
  const group =
    key.upstream_group ||
    props.account.upstream_groups.find((g) => g.id === key.upstream_group_id)
      ?.name ||
    t('upstreams.keys.defaultGroup')
  return t('upstreams.keyForm.currentSummary', {
    group,
    quota: keyQuotaText(key, t),
    expiry: keyExpiryText(key, t, formatTime),
  })
})

async function submit() {
  if (busy.value) return
  const built = buildKeyInput(
    props.account.platform,
    form.value,
    props.remoteKey
  )
  if ('error' in built) {
    error.value = t(built.error, built.values ?? {})
    return
  }
  const input: UpstreamKeyInput = built.input
  if (editing.value && !Object.keys(input).length) {
    error.value = t('upstreams.account.noChange')
    return
  }
  busy.value = true
  error.value = ''
  try {
    if (props.remoteKey)
      await upstreamsApi.updateKey(props.account.id, props.remoteKey.id, input)
    else await upstreamsApi.createKey(props.account.id, input)
    toast.success(
      t(editing.value ? 'upstreams.keyForm.saved' : 'upstreams.keyForm.created')
    )
    emit('saved')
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
    :title="title"
    presentation="drawer"
    size="md"
    footer-border
    :close-disabled="busy"
    @close="emit('close')"
  >
    <form
      class="flex flex-col gap-5"
      :inert="busy"
      novalidate
      @submit.prevent="submit"
    >
      <p
        v-if="currentSummary"
        class="rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3.5 py-2.5 text-xs text-[var(--text-secondary)]"
      >
        {{ currentSummary }}
      </p>
      <SideDrawerSection
        :title="t('upstreams.keyForm.sectionTitle')"
        :description="t('upstreams.keyForm.sectionDesc')"
        tone="info"
      >
        <template #icon>
          <KeyRound :size="16" />
        </template>
        <div class="space-y-4">
          <FormField :label="t('upstreams.keyForm.name')" :hint="nameByteHint">
            <TextInput
              v-model="form.name"
              name="upstream-key-name"
              :aria-invalid="nameOverLimit || undefined"
            />
          </FormField>
          <FormField :label="t('upstreams.keyForm.group')" group>
            <FilterSelect
              v-model="form.group"
              :options="groups"
              :label="t('upstreams.keyForm.group')"
              class="w-full"
            />
          </FormField>
          <UpstreamKeyFields
            v-model:form="form"
            :platform="account.platform"
            :editing="editing"
            :site-meta="account.site_meta"
          />
        </div>
      </SideDrawerSection>
      <p
        v-if="error"
        role="alert"
        class="break-words rounded-xl bg-[var(--status-danger-soft)] px-3.5 py-2.5 text-sm text-[var(--status-danger-text)]"
      >
        {{ error }}
      </p>
    </form>
    <template #footer>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-row sm:justify-end">
        <ConsoleButton
          variant="secondary"
          size="md"
          :disabled="busy"
          @click="emit('close')"
        >
          {{ t('common.cancel') }}
        </ConsoleButton>
        <ConsoleButton
          size="md"
          :loading="busy"
          data-upstream-key-submit
          @click="submit"
        >
          {{ t('common.save') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
