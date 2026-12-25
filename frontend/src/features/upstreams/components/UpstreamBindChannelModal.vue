<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { api } from '@/api/client'
import { parseChannelPage } from '@/api/channelStatus'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import FormField from '@/components/common/FormField.vue'
import TextInput from '@/components/common/TextInput.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { useAuthStore } from '@/stores/auth'
import type { AdminChannel } from '@/types/console'
import { isValidChannelRatio } from '@/utils/channelRatio'
import { upstreamErrorText } from '../lib/upstreamText'

const props = withDefaults(
  defineProps<{
    account: UpstreamAccount
    remoteKey: UpstreamRemoteKey
    bindings?: UpstreamBinding[]
  }>(),
  { bindings: () => [] }
)
const emit = defineEmits<{ close: []; bound: [channelId: number] }>()
const { t, te } = useI18n()
const auth = useAuthStore()
const toast = useToast()
const channelRequest = useLatestRequest()

const canReadChannel = computed(() => auth.hasPermission('channel', 'read'))
const channels = ref<AdminChannel[]>([])
const loadingChannels = ref(false)
const manualMode = ref(!canReadChannel.value)

const form = reactive({ channelId: '', ratioSync: false, factor: '1' })
const busy = ref(false)
const error = ref('')

const boundChannelIds = computed(
  () => new Set(props.bindings.map((b) => b.channel_id))
)
const channelOptions = computed(() =>
  channels.value
    .filter((ch) => !boundChannelIds.value.has(ch.id))
    .map((ch) => ({
      value: String(ch.id),
      label: `#${ch.id} · ${ch.name}`,
    }))
)

const channelId = computed(() =>
  /^[1-9]\d{0,9}$/.test(form.channelId.trim()) ? Number(form.channelId) : null
)

async function loadChannels() {
  if (!canReadChannel.value) return
  loadingChannels.value = true
  const result = await channelRequest.run(async (signal) => {
    const raw = await api.get<unknown>(
      '/api/channel/',
      { p: 1, page_size: 200 },
      { signal }
    )
    return parseChannelPage(raw).items
  })
  if (result.stale) return
  loadingChannels.value = false
  if (!result.ok) {
    manualMode.value = true
    return
  }
  channels.value = result.value
  if (!channelOptions.value.length) {
    manualMode.value = true
  }
}

onMounted(() => void loadChannels())

async function submit() {
  const id = channelId.value
  if (id === null) {
    error.value = t('upstreams.bindForm.channelIdInvalid')
    return
  }
  if (form.ratioSync && !isValidChannelRatio(form.factor.trim())) {
    error.value = t('upstreams.channelForm.factorInvalid')
    return
  }
  busy.value = true
  error.value = ''
  try {
    await upstreamsApi.bindChannel(props.account.id, props.remoteKey.id, id)
  } catch (cause) {
    error.value = upstreamErrorText(cause, t, te)
    busy.value = false
    return
  }
  if (form.ratioSync) {
    try {
      await upstreamsApi.updateBinding(props.account.id, id, {
        ratio_sync_enabled: true,
        ratio_sync_factor: form.factor.trim(),
      })
    } catch (cause) {
      toast.error(
        t('upstreams.channelForm.followUpFailed', {
          id,
          text: upstreamErrorText(cause, t, te),
        })
      )
    }
  }
  busy.value = false
  toast.success(t('upstreams.bindForm.bound', { id }))
  emit('bound', id)
}
</script>

<template>
  <ConsoleModal
    open
    :title="t('upstreams.bindForm.title', { name: remoteKey.name })"
    size="sm"
    footer-border
    :close-disabled="busy"
    @close="emit('close')"
  >
    <form class="space-y-4" novalidate @submit.prevent="submit">
      <template v-if="!manualMode && canReadChannel">
        <FormField :label="t('upstreams.bindForm.selectChannel')" group>
          <p
            v-if="loadingChannels"
            role="status"
            class="text-xs text-[var(--text-tertiary)]"
          >
            {{ t('common.loading') }}
          </p>
          <FilterSelect
            v-else
            v-model="form.channelId"
            :options="channelOptions"
            :label="t('upstreams.bindForm.selectChannel')"
            :placeholder="t('upstreams.bindForm.selectChannelPlaceholder')"
            class="w-full"
          />
        </FormField>
        <button
          type="button"
          class="text-xs font-medium text-[var(--accent-text)] hover:underline focus-ring"
          @click="manualMode = true"
        >
          {{ t('upstreams.bindForm.manualIdToggle') }}
        </button>
      </template>
      <template v-else>
        <FormField :label="t('upstreams.bindForm.channelId')">
          <TextInput
            v-model="form.channelId"
            name="upstream-bind-channel-id"
            inputmode="numeric"
          />
        </FormField>
        <button
          v-if="canReadChannel && channelOptions.length"
          type="button"
          class="text-xs font-medium text-[var(--accent-text)] hover:underline focus-ring"
          @click="manualMode = false"
        >
          {{ t('upstreams.bindForm.pickerToggle') }}
        </button>
      </template>

      <div
        class="space-y-3 rounded-xl border border-[var(--border-default)] bg-[var(--surface-container-low)] px-3.5 py-2.5"
      >
        <div class="flex items-center justify-between gap-3">
          <span class="text-sm font-medium text-[var(--text-primary)]">
            {{ t('upstreams.channelForm.ratioSync') }}
          </span>
          <ConsoleToggle
            v-model="form.ratioSync"
            :label="t('upstreams.channelForm.ratioSync')"
            name="upstream-bind-ratio-sync"
          />
        </div>
        <FormField
          v-if="form.ratioSync"
          :label="t('upstreams.channelForm.factor')"
        >
          <TextInput
            v-model="form.factor"
            name="upstream-bind-factor"
            inputmode="decimal"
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
          variant="secondary"
          :disabled="busy"
          @click="emit('close')"
        >
          {{ t('common.cancel') }}
        </ConsoleButton>
        <ConsoleButton
          :loading="busy"
          data-upstream-bind-submit
          @click="submit"
        >
          {{ t('upstreams.bindForm.submit') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>
</template>
