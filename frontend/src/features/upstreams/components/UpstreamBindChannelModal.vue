<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { api } from '@/api/client'
import { parseChannelPage } from '@/api/channelStatus'
import {
  channelUpstreamRatioApi,
  type ChannelUpstreamRatio,
} from '@/api/channelUpstreamRatio'
import { formatMarginWarningSummary } from '@/api/profitControl'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import FormField from '@/components/common/FormField.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TextInput from '@/components/common/TextInput.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { profitControlText } from '@/i18n/profitControl'
import { useAuthStore } from '@/stores/auth'
import type { AdminChannel } from '@/types/console'
import { isValidChannelRatio } from '@/utils/channelRatio'
import {
  RATIO_FACTOR_PRESETS,
  previewUpstreamRatio,
  resolveKeyGroup,
  validateUpstreamRatioSync,
} from '../lib/upstreamKeyForm'
import { keyStatusText, keyTone, upstreamErrorText } from '../lib/upstreamText'
import { useUpstreamRatioFollowUp } from '../lib/useUpstreamRatioFollowUp'

const props = withDefaults(
  defineProps<{
    account: UpstreamAccount
    remoteKey: UpstreamRemoteKey
    bindings?: UpstreamBinding[]
  }>(),
  { bindings: () => [] }
)
const emit = defineEmits<{
  close: []
  bound: [channelId: number]
  partial: []
}>()
const { t, te, locale } = useI18n()
const tp = (key: string, params?: Record<string, string | number>) =>
  profitControlText(locale.value, key, params)
const auth = useAuthStore()
const toast = useToast()
const channelRequest = useLatestRequest()
const ratioRequest = useLatestRequest()

const canReadChannel = computed(() => auth.hasPermission('channel', 'read'))
const canSyncRatio = computed(
  () =>
    auth.hasPermission('upstream', 'write') &&
    auth.hasPermission('channel', 'sensitive_write')
)
const channels = ref<AdminChannel[]>([])
const loadingChannels = ref(false)
const manualMode = ref(!canReadChannel.value)
const selectedChannelRatio = ref<ChannelUpstreamRatio | null>(null)

const loadingChannelRatio = ref(false)

const form = reactive({ channelId: '', ratioSync: false, factor: '1' })
const binding = ref(false)
const error = ref('')

const followUp = useUpstreamRatioFollowUp({
  accountId: () => props.account.id,
  t,
  te,
  followUpFailedKey: 'upstreams.bindForm.followUpFailed',
  marginSkippedKey: 'upstreams.bindForm.marginSkipped',
  verifiedOnKey: 'upstreams.bindForm.ratioStateVerifiedOn',
  verifiedOnErrorKey: 'upstreams.bindForm.ratioStateVerifiedOnError',
  unverifiedKey: 'upstreams.bindForm.ratioStateUnverified',
  successKey: 'upstreams.bindForm.bound',
  onToastSuccess: (msg) => toast.success(msg),
  onToastInfo: (msg) => toast.info(msg),
  onToastError: (msg) => toast.error(msg),
  onComplete: (id) => emit('bound', id),
})

const busy = computed(() => binding.value || followUp.syncingFollowUp.value)
const inFollowUpMode = computed(() => followUp.pendingChannelId.value !== null)
const step1Locked = computed(() => busy.value || inFollowUpMode.value)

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
const keyGroup = computed(() => resolveKeyGroup(props.account, props.remoteKey))
const keyGroupLabel = computed(() => {
  if (keyGroup.value) {
    const ratio =
      keyGroup.value.ratio === 'auto'
        ? t('upstreams.detail.ratioAuto')
        : keyGroup.value.ratio
          ? `${keyGroup.value.ratio}×`
          : ''
    return ratio ? `${keyGroup.value.name} · ${ratio}` : keyGroup.value.name
  }
  if (props.remoteKey.upstream_group) return props.remoteKey.upstream_group
  if (props.remoteKey.upstream_group_id) {
    return t('upstreams.detail.subscriptionGroup', {
      id: props.remoteKey.upstream_group_id,
    })
  }
  return t('upstreams.keys.defaultGroup')
})
const ratioPreview = computed(() =>
  previewUpstreamRatio(keyGroup.value, form.factor, {
    platform: props.account.platform,
    channelRatio: selectedChannelRatio.value,
  })
)
const factorInvalid = computed(
  () => form.ratioSync && !isValidChannelRatio(form.factor.trim())
)
const ratioOutOfRange = computed(
  () => form.ratioSync && ratioPreview.value.kind === 'out_of_range'
)
const ratioLoadingBlocksSubmit = computed(
  () => form.ratioSync && canSyncRatio.value && loadingChannelRatio.value
)

watch(canSyncRatio, (allowed) => {
  if (!allowed && !inFollowUpMode.value) form.ratioSync = false
})

watch([() => props.account.id, () => props.remoteKey.id], () => {
  followUp.resetFollowUp()
  error.value = ''
})

watch(
  [channelId, canReadChannel],
  async ([id, readable]) => {
    ratioRequest.cancel()
    selectedChannelRatio.value = null
    if (!readable || id === null) {
      loadingChannelRatio.value = false
      return
    }
    loadingChannelRatio.value = true
    const result = await ratioRequest.run((signal) =>
      channelUpstreamRatioApi.list([id], signal)
    )
    if (result.stale) return
    loadingChannelRatio.value = false
    if (!result.ok) return
    selectedChannelRatio.value =
      result.value.find((item) => item.channel_id === id) ?? null
  },
  { immediate: true }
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

function validateRatioSync(): string | null {
  return validateUpstreamRatioSync({
    enabled: form.ratioSync,
    canSync: canSyncRatio.value,
    loadingRatio: loadingChannelRatio.value,
    factor: form.factor,
    preview: ratioPreview.value,
    t,
  })
}

async function retryRatioSyncOnly() {
  const id = followUp.pendingChannelId.value
  if (id === null || busy.value || followUp.marginConfirm.value) return
  const ratioErr = validateRatioSync()
  if (ratioErr) {
    error.value = ratioErr
    return
  }
  error.value = ''
  const outcome = await followUp.applyRatioSync(id, form.factor.trim())
  if (outcome === 'ok') {
    followUp.resetFollowUp()
    toast.success(t('upstreams.bindForm.bound', { id }))
    emit('bound', id)
  }
}

async function submit() {
  if (busy.value || followUp.marginConfirm.value) return
  if (inFollowUpMode.value) {
    await retryRatioSyncOnly()
    return
  }
  const id = channelId.value
  if (id === null) {
    error.value = t('upstreams.bindForm.channelIdInvalid')
    return
  }
  const ratioErr = validateRatioSync()
  if (ratioErr) {
    error.value = ratioErr
    return
  }
  binding.value = true
  error.value = ''
  try {
    await upstreamsApi.bindChannel(props.account.id, props.remoteKey.id, id)
  } catch (cause) {
    error.value = upstreamErrorText(cause, t, te)
    binding.value = false
    return
  }
  binding.value = false

  if (form.ratioSync && canSyncRatio.value) {
    const postBindErr = validateRatioSync()
    if (postBindErr) {
      followUp.enterPending(id, postBindErr, 'known_off')
      emit('partial')
      return
    }
    const syncOutcome = await followUp.applyRatioSync(id, form.factor.trim())
    if (syncOutcome !== 'ok') {
      emit('partial')
      return
    }
    followUp.resetFollowUp()
  }
  toast.success(t('upstreams.bindForm.bound', { id }))
  emit('bound', id)
}

function handleRequestClose() {
  if (busy.value) return
  if (inFollowUpMode.value) {
    void followUp.finishFollowUp()
    return
  }
  emit('close')
}
</script>

<template>
  <ConsoleModal
    open
    :title="t('upstreams.bindForm.title', { name: remoteKey.name })"
    size="md"
    footer-border
    :close-disabled="busy"
    @close="handleRequestClose"
  >
    <form class="space-y-4" novalidate @submit.prevent="submit">
      <!-- Remote key summary strip -->
      <div
        class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3.5 py-2.5 text-xs"
        data-upstream-bind-context
      >
        <div class="min-w-0">
          <p class="truncate font-mono font-medium text-[var(--text-primary)]">
            {{ remoteKey.name }} · {{ remoteKey.remote_key_prefix }}
          </p>
          <p class="mt-0.5 truncate text-[var(--text-tertiary)]">
            {{ account.name }} · {{ keyGroupLabel }}
          </p>
        </div>
        <StatusChip :tone="keyTone(remoteKey.status)">
          {{ keyStatusText(remoteKey.status, t, te) }}
        </StatusChip>
      </div>

      <!-- Follow-up recovery banner when bound but ratio sync failed -->
      <div
        v-if="inFollowUpMode"
        role="alert"
        data-upstream-bind-followup-banner
        class="rounded-xl border border-[var(--status-warning)] bg-[var(--status-warning-soft)] px-3.5 py-2.5 text-xs text-[var(--status-warning-text)]"
      >
        <p class="font-semibold">
          {{
            t('upstreams.bindForm.followUpTitle', {
              id: followUp.pendingChannelId.value,
            })
          }}
        </p>
        <p v-if="followUp.followUpError.value" class="mt-1 break-words">
          {{ followUp.followUpError.value }}
        </p>
      </div>

      <div class="space-y-3" :inert="step1Locked">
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
            class="inline-flex min-h-11 items-center text-xs font-medium text-[var(--accent-text)] hover:underline focus-ring lg:min-h-0 pointer-coarse:min-h-11"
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
            class="inline-flex min-h-11 items-center text-xs font-medium text-[var(--accent-text)] hover:underline focus-ring lg:min-h-0 pointer-coarse:min-h-11"
            @click="manualMode = false"
          >
            {{ t('upstreams.bindForm.pickerToggle') }}
          </button>
        </template>
      </div>

      <div
        class="space-y-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] p-3.5"
        :inert="busy"
      >
        <div class="flex items-center justify-between gap-3">
          <div class="min-w-0">
            <span class="text-sm font-medium text-[var(--text-primary)]">
              {{ t('upstreams.channelForm.ratioSync') }}
            </span>
            <p class="mt-0.5 text-xs text-[var(--text-tertiary)]">
              {{
                canSyncRatio
                  ? t('upstreams.channelForm.ratioSyncHint')
                  : t('upstreams.channelForm.ratioSyncNoPermission')
              }}
            </p>
          </div>
          <ConsoleToggle
            v-model="form.ratioSync"
            :label="t('upstreams.channelForm.ratioSync')"
            :disabled="!canSyncRatio || inFollowUpMode"
            name="upstream-bind-ratio-sync"
          />
        </div>
        <template v-if="form.ratioSync && canSyncRatio">
          <div class="space-y-2">
            <FormField :label="t('upstreams.channelForm.factor')">
              <TextInput
                v-model="form.factor"
                name="upstream-bind-factor"
                inputmode="decimal"
                :aria-invalid="factorInvalid || ratioOutOfRange || undefined"
              />
            </FormField>
            <div
              role="group"
              :aria-label="t('upstreams.channelForm.factorPresetsLabel')"
              class="flex flex-wrap gap-1.5"
            >
              <button
                v-for="preset in RATIO_FACTOR_PRESETS"
                :key="preset"
                type="button"
                :data-upstream-bind-factor-preset="preset"
                class="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border px-2.5 py-1 font-mono text-xs font-medium tabular-nums transition-colors focus-ring lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
                :class="
                  form.factor.trim() === preset
                    ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-text)]'
                    : 'border-[var(--border-subtle)] bg-[var(--surface-solid)] text-[var(--text-secondary)] hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)]'
                "
                @click="form.factor = preset"
              >
                {{ preset }}×
              </button>
            </div>
          </div>
          <p
            v-if="factorInvalid"
            role="alert"
            class="text-xs text-[var(--status-danger-text)]"
          >
            {{ t('upstreams.channelForm.factorInvalid') }}
          </p>
          <p
            v-else-if="loadingChannelRatio"
            role="status"
            data-upstream-bind-ratio-loading
            class="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-3 py-2 text-xs text-[var(--text-tertiary)]"
          >
            {{ t('upstreams.channelForm.ratioLoading') }}
          </p>
          <p
            v-else
            :role="ratioPreview.kind === 'out_of_range' ? 'alert' : undefined"
            data-upstream-bind-ratio-preview
            class="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-3 py-2 font-mono text-xs tabular-nums"
            :class="
              ratioPreview.kind === 'out_of_range'
                ? 'text-[var(--status-danger-text)]'
                : ratioPreview.kind === 'computed'
                  ? 'text-[var(--text-primary)]'
                  : 'text-[var(--text-tertiary)]'
            "
          >
            <template v-if="ratioPreview.kind === 'computed'">
              {{
                t(
                  ratioPreview.source === 'channel_effective'
                    ? 'upstreams.channelForm.ratioPreviewEffective'
                    : ratioPreview.source === 'channel_manual'
                      ? 'upstreams.channelForm.ratioPreviewManual'
                      : 'upstreams.channelForm.ratioPreviewEstimate',
                  {
                    upstream: ratioPreview.upstream,
                    factor: ratioPreview.factor,
                    target: ratioPreview.target,
                  }
                )
              }}
            </template>
            <template v-else-if="ratioPreview.kind === 'out_of_range'">
              {{ t('upstreams.channelForm.ratioPreviewOutOfRange') }}
            </template>
            <template v-else-if="ratioPreview.kind === 'auto'">
              {{ t('upstreams.channelForm.ratioPreviewAuto') }}
            </template>
            <template v-else>
              {{ t('upstreams.channelForm.ratioPreviewUnknown') }}
            </template>
          </p>
          <p
            v-if="remoteKey.status !== 'active'"
            data-upstream-bind-ratio-inactive-note
            class="text-xs text-[var(--status-warning-text)]"
          >
            {{ t('upstreams.channelForm.ratioSyncInactiveKeyNote') }}
          </p>
        </template>
      </div>

      <p
        v-if="error"
        role="alert"
        class="break-words rounded-xl bg-[var(--status-danger-soft)] px-3.5 py-2.5 text-sm text-[var(--status-danger-text)]"
      >
        {{ error }}
      </p>
    </form>
    <template #footer>
      <div
        v-if="inFollowUpMode"
        class="grid grid-cols-2 gap-2 sm:flex sm:flex-row sm:justify-end"
      >
        <ConsoleButton
          variant="secondary"
          size="md"
          :disabled="busy"
          data-upstream-bind-finish-without-ratio
          @click="followUp.finishFollowUp()"
        >
          {{
            followUp.followUpKind.value === 'uncertain'
              ? t('upstreams.channelForm.finishAndVerifyRatio')
              : t('upstreams.channelForm.finishWithoutRatioSync')
          }}
        </ConsoleButton>
        <ConsoleButton
          size="md"
          :loading="busy"
          :disabled="
            factorInvalid || ratioOutOfRange || ratioLoadingBlocksSubmit
          "
          data-upstream-bind-retry-ratio-sync
          @click="retryRatioSyncOnly"
        >
          {{ t('upstreams.channelForm.retryRatioSync') }}
        </ConsoleButton>
      </div>
      <div
        v-else
        class="grid grid-cols-2 gap-2 sm:flex sm:flex-row sm:justify-end"
      >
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
          :disabled="
            factorInvalid || ratioOutOfRange || ratioLoadingBlocksSubmit
          "
          data-upstream-bind-submit
          @click="submit"
        >
          {{ t('upstreams.bindForm.submit') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>

  <ConfirmDialog
    :open="followUp.marginConfirm.value !== null"
    :title="tp('marginConfirm.title')"
    :message="
      tp('marginConfirm.body', {
        summary: formatMarginWarningSummary(
          followUp.marginConfirm.value?.warnings ?? []
        ),
      })
    "
    :confirm-text="tp('marginConfirm.confirm')"
    :cancel-text="tp('marginConfirm.cancel')"
    :loading="busy"
    @confirm="followUp.confirmMarginForceSync()"
    @cancel="followUp.cancelMarginForceSync()"
  />
</template>
