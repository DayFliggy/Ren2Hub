<script setup lang="ts">
import {
  AlertTriangle,
  BookOpen,
  KeyRound,
  SlidersHorizontal,
} from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { formatMarginWarningSummary } from '@/api/profitControl'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamChannelInput,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ConsoleModal from '@/components/common/ConsoleModal.vue'
import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import FilterSelect from '@/components/common/FilterSelect.vue'
import FormField from '@/components/common/FormField.vue'
import SideDrawerSection from '@/components/common/SideDrawerSection.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import TextInput from '@/components/common/TextInput.vue'
import ChannelModelChipsInput from '@/components/console/channels/ChannelModelChipsInput.vue'
import { useToast } from '@/composables/useToast'
import { localizedAnimalName } from '@/constants/animalIdentities'
import { profitControlText } from '@/i18n/profitControl'
import { useAuthStore } from '@/stores/auth'
import { isValidChannelRatio } from '@/utils/channelRatio'
import {
  NEWAPI_NAME_MAX_BYTES,
  RATIO_FACTOR_PRESETS,
  buildKeyInput,
  defaultKeyForm,
  effectiveChannelBaseUrl,
  groupOptions,
  previewUpstreamRatio,
  resolveKeyGroup,
  validateUpstreamRatioSync,
  type KeyForm,
} from '../lib/upstreamKeyForm'
import {
  isHttpUrl,
  keyStatusText,
  keyTone,
  upstreamErrorText,
  utf8Bytes,
} from '../lib/upstreamText'
import { useUpstreamRatioFollowUp } from '../lib/useUpstreamRatioFollowUp'
import UpstreamKeyFields from './UpstreamKeyFields.vue'
import UpstreamSiteLogo from './UpstreamSiteLogo.vue'

const DEFAULT_URL_PLATFORMS = ['openai', 'anthropic', 'gemini', 'composite']

const props = defineProps<{
  account: UpstreamAccount
  /** null creates a new remote key together with the channel. */
  remoteKey: UpstreamRemoteKey | null
}>()
const emit = defineEmits<{
  close: []
  created: [channelId: number]
  partial: []
}>()
const { t, te, locale } = useI18n()
const tp = (key: string, params?: Record<string, string | number>) =>
  profitControlText(locale.value, key, params)
const auth = useAuthStore()
const toast = useToast()

const modelsInputRef = ref<InstanceType<typeof ChannelModelChipsInput> | null>(
  null
)
const keyForm = ref<KeyForm>(defaultKeyForm(props.account.platform, null))
const form = reactive({
  name: props.remoteKey?.name ?? '',
  models: '',
  baseUrl: '',
  ratioSync: false,
  factor: '1',
})
const nameTouched = ref(Boolean(props.remoteKey))
const creating = ref(false)
const error = ref('')
const compositePartialFailed = ref(false)

const canSyncRatio = computed(
  () =>
    auth.hasPermission('upstream', 'write') &&
    auth.hasPermission('channel', 'sensitive_write')
)

const followUp = useUpstreamRatioFollowUp({
  accountId: () => props.account.id,
  t,
  te,
  followUpFailedKey: 'upstreams.channelForm.followUpFailed',
  marginSkippedKey: 'upstreams.channelForm.marginSkipped',
  verifiedOnKey: 'upstreams.channelForm.ratioStateVerifiedOn',
  verifiedOnErrorKey: 'upstreams.channelForm.ratioStateVerifiedOnError',
  unverifiedKey: 'upstreams.channelForm.ratioStateUnverified',
  successKey: 'upstreams.channelForm.created',
  onToastSuccess: (msg) => toast.success(msg),
  onToastInfo: (msg) => toast.info(msg),
  onToastError: (msg) => toast.error(msg),
  onComplete: (channelId) => emit('created', channelId),
})

const busy = computed(() => creating.value || followUp.syncingFollowUp.value)
const inFollowUpMode = computed(() => followUp.pendingChannelId.value !== null)
const step1Locked = computed(
  () => busy.value || compositePartialFailed.value || inFollowUpMode.value
)

// Mirror the new key name into the channel name until the operator edits it directly.
watch(
  () => keyForm.value.name,
  (next) => {
    if (!props.remoteKey && !nameTouched.value) {
      form.name = next
    }
  }
)

watch(canSyncRatio, (allowed) => {
  if (!allowed && !inFollowUpMode.value) form.ratioSync = false
})

watch([() => props.account.id, () => props.remoteKey?.id], () => {
  followUp.resetFollowUp()
  compositePartialFailed.value = false
  error.value = ''
})

const title = computed(() =>
  props.remoteKey
    ? t('upstreams.channelForm.fromKeyTitle', { name: props.remoteKey.name })
    : t('upstreams.channelForm.newKeyTitle')
)
const groups = computed(() => groupOptions(props.account, false, t))
const activeGroup = computed(() =>
  resolveKeyGroup(props.account, props.remoteKey, keyForm.value.group)
)
const activeGroupLabel = computed(() => {
  if (activeGroup.value) {
    const ratio =
      activeGroup.value.ratio === 'auto'
        ? t('upstreams.detail.ratioAuto')
        : activeGroup.value.ratio
          ? `${activeGroup.value.ratio}×`
          : ''
    return ratio
      ? `${activeGroup.value.name} · ${ratio}`
      : activeGroup.value.name
  }
  if (props.remoteKey?.upstream_group) return props.remoteKey.upstream_group
  if (props.remoteKey?.upstream_group_id) {
    return t('upstreams.detail.subscriptionGroup', {
      id: props.remoteKey.upstream_group_id,
    })
  }
  return t('upstreams.keys.defaultGroup')
})
const groupPlatform = computed(() =>
  props.account.platform === 'sub2api'
    ? (activeGroup.value?.platform ?? null)
    : null
)
const baseUrlRequired = computed(() => {
  if (props.account.platform !== 'sub2api') return false
  if (groupPlatform.value === null) return true
  return (
    groupPlatform.value !== 'antigravity' &&
    !DEFAULT_URL_PLATFORMS.includes(groupPlatform.value)
  )
})
const baseUrlHint = computed(() => {
  if (props.account.platform === 'sub2api' && groupPlatform.value === null) {
    return t('upstreams.channelForm.baseUrlUnknownGroupHint')
  }
  if (groupPlatform.value === 'antigravity')
    return t('upstreams.channelForm.antigravityHint')
  if (baseUrlRequired.value)
    return t('upstreams.channelForm.unknownPlatformHint', {
      platform: groupPlatform.value || '?',
    })
  return t('upstreams.channelForm.baseUrlHint')
})
const effectiveBaseUrl = computed(() =>
  effectiveChannelBaseUrl(props.account, groupPlatform.value, form.baseUrl)
)
const animalAlias = computed(() =>
  localizedAnimalName(
    {
      name: props.account.identity.display_name,
      displayNameEn: props.account.identity.display_name_en,
    },
    locale.value
  )
)
const keyNameByteHint = computed(() => {
  if (props.account.platform !== 'newapi') return ''
  const bytes = utf8Bytes(keyForm.value.name.trim())
  return t('upstreams.keyForm.nameBytes', { bytes })
})
const keyNameOverLimit = computed(
  () =>
    props.account.platform === 'newapi' &&
    utf8Bytes(keyForm.value.name.trim()) > NEWAPI_NAME_MAX_BYTES
)
const ratioPreview = computed(() =>
  previewUpstreamRatio(activeGroup.value, form.factor, {
    platform: props.account.platform,
  })
)
const factorInvalid = computed(
  () => form.ratioSync && !isValidChannelRatio(form.factor.trim())
)
const ratioOutOfRange = computed(
  () => form.ratioSync && ratioPreview.value.kind === 'out_of_range'
)

function validateRatioSync(): string | null {
  return validateUpstreamRatioSync({
    enabled: form.ratioSync,
    canSync: canSyncRatio.value,
    factor: form.factor,
    preview: ratioPreview.value,
    t,
  })
}

function channelInput(): UpstreamChannelInput | string {
  modelsInputRef.value?.commitDraft()
  const name = form.name.trim()
  const models = form.models
    .split(',')
    .map((model) => model.trim())
    .filter(Boolean)
    .join(',')
  if (!name) return t('upstreams.keyForm.nameRequired')
  if (!models) return t('upstreams.channelForm.modelsRequired')
  const baseUrl = form.baseUrl.trim()
  if (!baseUrl && baseUrlRequired.value)
    return t('upstreams.channelForm.baseUrlRequired')
  if (baseUrl && !isHttpUrl(baseUrl)) return t('upstreams.account.invalidUrl')
  const ratioErr = validateRatioSync()
  if (ratioErr) return ratioErr
  return baseUrl ? { name, models, base_url: baseUrl } : { name, models }
}

async function create(input: UpstreamChannelInput): Promise<number | null> {
  if (props.remoteKey)
    return upstreamsApi.createChannelFromKey(
      props.account.id,
      props.remoteKey.id,
      input
    )
  const built = buildKeyInput(props.account.platform, keyForm.value, null)
  if ('error' in built) {
    error.value = t(built.error, built.values ?? {})
    return null
  }
  try {
    return await upstreamsApi.createKeyAndChannel(props.account.id, {
      ...input,
      new_key: built.input,
    })
  } catch (cause) {
    compositePartialFailed.value = true
    error.value = t('upstreams.channelForm.partialFailure', {
      text: upstreamErrorText(cause, t, te),
    })
    emit('partial')
    return null
  }
}

async function retryRatioSyncOnly() {
  const channelId = followUp.pendingChannelId.value
  if (channelId === null || busy.value || followUp.marginConfirm.value) return
  const ratioErr = validateRatioSync()
  if (ratioErr) {
    error.value = ratioErr
    return
  }
  error.value = ''
  const outcome = await followUp.applyRatioSync(channelId, form.factor.trim())
  if (outcome === 'ok') {
    followUp.resetFollowUp()
    toast.success(t('upstreams.channelForm.created', { id: channelId }))
    emit('created', channelId)
  }
}

async function submit() {
  if (
    busy.value ||
    followUp.marginConfirm.value ||
    compositePartialFailed.value
  )
    return
  if (inFollowUpMode.value) {
    await retryRatioSyncOnly()
    return
  }
  const input = channelInput()
  if (typeof input === 'string') {
    error.value = input
    return
  }
  creating.value = true
  error.value = ''
  let channelId: number | null = null
  try {
    channelId = await create(input)
  } catch (cause) {
    error.value = upstreamErrorText(cause, t, te)
  } finally {
    creating.value = false
  }
  if (channelId === null) return

  if (form.ratioSync && canSyncRatio.value) {
    const postCreateErr = validateRatioSync()
    if (postCreateErr) {
      followUp.enterPending(channelId, postCreateErr, 'known_off')
      emit('partial')
      return
    }
    const syncOutcome = await followUp.applyRatioSync(
      channelId,
      form.factor.trim()
    )
    if (syncOutcome !== 'ok') {
      emit('partial')
      return
    }
    followUp.resetFollowUp()
  }
  toast.success(t('upstreams.channelForm.created', { id: channelId }))
  emit('created', channelId)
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
    :title="title"
    presentation="drawer"
    size="lg"
    footer-border
    :close-disabled="busy"
    @close="handleRequestClose"
  >
    <form class="flex flex-col gap-6" novalidate @submit.prevent="submit">
      <!-- Context summary strip -->
      <div
        class="flex flex-col gap-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] p-3.5"
        data-upstream-channel-context
      >
        <div class="flex flex-wrap items-center gap-2.5">
          <UpstreamSiteLogo
            :platform="account.platform"
            :name="account.site_meta.site_name || account.name"
            :base-url="account.base_url"
            :logo-url="account.site_meta.site_logo"
            :size="30"
            :show-platform-badge="false"
          />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-1.5">
              <span
                class="truncate text-sm font-semibold text-[var(--text-primary)]"
              >
                {{ account.name }}
              </span>
              <StatusChip tone="neutral">
                {{ t(`upstreams.platforms.${account.platform}`) }}
              </StatusChip>
              <StatusChip v-if="remoteKey" :tone="keyTone(remoteKey.status)">
                {{ keyStatusText(remoteKey.status, t, te) }}
              </StatusChip>
              <StatusChip v-else tone="neutral">
                {{ animalAlias }}
              </StatusChip>
            </div>
            <p
              class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-[var(--text-tertiary)]"
            >
              <template v-if="remoteKey">
                <span class="font-mono text-[var(--text-secondary)]">
                  {{ remoteKey.name }} · {{ remoteKey.remote_key_prefix }}
                </span>
                <span>·</span>
                <span>{{ activeGroupLabel }}</span>
              </template>
              <template v-else>
                <span class="truncate font-mono">{{ account.base_url }}</span>
                <span v-if="account.has_proxy">·</span>
                <span v-if="account.has_proxy">
                  {{ t('upstreams.channelForm.proxyInherited') }}
                </span>
              </template>
            </p>
          </div>
        </div>
        <p
          v-if="remoteKey && remoteKey.status !== 'active'"
          role="status"
          data-upstream-inactive-key-warning
          class="flex items-start gap-2 rounded-lg bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
        >
          <AlertTriangle
            :size="14"
            class="mt-0.5 shrink-0"
            aria-hidden="true"
          />
          <span>
            {{
              t('upstreams.channelForm.inactiveKeyWarning', {
                status: keyStatusText(remoteKey.status, t, te),
              })
            }}
          </span>
        </p>
      </div>

      <!-- Follow-up recovery banner when channel exists but ratio sync failed -->
      <div
        v-if="inFollowUpMode"
        role="alert"
        data-upstream-ratio-followup-banner
        class="rounded-xl border border-[var(--status-warning)] bg-[var(--status-warning-soft)] px-3.5 py-2.5 text-xs text-[var(--status-warning-text)]"
      >
        <p class="font-semibold">
          {{
            t('upstreams.channelForm.followUpTitle', {
              id: followUp.pendingChannelId.value,
            })
          }}
        </p>
        <p v-if="followUp.followUpError.value" class="mt-1 break-words">
          {{ followUp.followUpError.value }}
        </p>
      </div>

      <!-- Step-1 sections: locked once channel is created or composite create partially failed -->
      <div class="flex flex-col gap-6" :inert="step1Locked">
        <!-- Section 1: Remote key (only when creating a new key together) -->
        <SideDrawerSection
          v-if="!remoteKey"
          :title="t('upstreams.channelForm.sectionKey')"
          :description="t('upstreams.channelForm.sectionKeyDesc')"
          :tone="'info'"
        >
          <template #icon>
            <KeyRound :size="16" aria-hidden="true" />
          </template>
          <div class="space-y-4">
            <FormField
              :label="t('upstreams.channelForm.keyName')"
              :hint="keyNameByteHint"
            >
              <TextInput
                v-model="keyForm.name"
                name="upstream-new-key-name"
                :aria-invalid="keyNameOverLimit || undefined"
              />
            </FormField>
            <FormField :label="t('upstreams.channelForm.group')" group>
              <FilterSelect
                v-model="keyForm.group"
                :options="groups"
                :label="t('upstreams.channelForm.group')"
                class="w-full"
              />
            </FormField>
            <UpstreamKeyFields
              v-model:form="keyForm"
              :platform="account.platform"
              :editing="false"
              :site-meta="account.site_meta"
            />
          </div>
        </SideDrawerSection>

        <!-- Section 2: Local channel & models -->
        <SideDrawerSection
          :title="t('upstreams.channelForm.sectionChannel')"
          :description="t('upstreams.channelForm.sectionChannelDesc')"
          :tone="'accent'"
        >
          <template #icon>
            <BookOpen :size="16" aria-hidden="true" />
          </template>
          <div class="space-y-4">
            <FormField :label="t('upstreams.channelForm.name')">
              <TextInput
                v-model="form.name"
                name="upstream-channel-name"
                @update:model-value="nameTouched = true"
              />
            </FormField>
            <ChannelModelChipsInput
              ref="modelsInputRef"
              v-model="form.models"
              :label="t('upstreams.channelForm.models')"
              :hint="t('upstreams.channelForm.modelsHint')"
              :placeholder="t('upstreams.channelForm.modelsPlaceholder')"
              input-name="upstream-channel-models"
              :disabled="step1Locked"
            />
            <FormField
              :label="
                baseUrlRequired
                  ? t('upstreams.channelForm.baseUrlRequiredLabel')
                  : t('upstreams.channelForm.baseUrl')
              "
              :hint="baseUrlHint"
            >
              <TextInput
                v-model="form.baseUrl"
                name="upstream-channel-base-url"
                type="url"
                :placeholder="
                  effectiveBaseUrl || t('upstreams.account.baseUrlPlaceholder')
                "
              />
              <p
                v-if="effectiveBaseUrl"
                class="mt-1.5 truncate font-mono text-xs text-[var(--text-tertiary)]"
                :title="effectiveBaseUrl"
                data-upstream-effective-base-url
              >
                {{
                  t('upstreams.channelForm.baseUrlEffective', {
                    url: effectiveBaseUrl,
                  })
                }}
              </p>
            </FormField>
          </div>
        </SideDrawerSection>
      </div>

      <!-- Section 3: Upstream ratio sync (remains interactive during Step-2 follow-up retry) -->
      <SideDrawerSection
        :title="t('upstreams.channelForm.sectionRatio')"
        :description="t('upstreams.channelForm.sectionRatioDesc')"
        :tone="'success'"
      >
        <template #icon>
          <SlidersHorizontal :size="16" aria-hidden="true" />
        </template>
        <div
          class="space-y-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] p-3.5"
          :inert="busy || compositePartialFailed"
        >
          <div class="flex items-center justify-between gap-3">
            <div class="min-w-0">
              <p class="text-sm font-medium text-[var(--text-primary)]">
                {{ t('upstreams.channelForm.ratioSync') }}
              </p>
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
              name="upstream-channel-ratio-sync"
            />
          </div>
          <template v-if="form.ratioSync && canSyncRatio">
            <div class="space-y-2">
              <FormField :label="t('upstreams.channelForm.factor')">
                <TextInput
                  v-model="form.factor"
                  name="upstream-channel-factor"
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
                  :data-upstream-factor-preset="preset"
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
              v-else
              :role="ratioPreview.kind === 'out_of_range' ? 'alert' : undefined"
              data-upstream-ratio-preview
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
                  t('upstreams.channelForm.ratioPreviewEstimate', {
                    upstream: ratioPreview.upstream,
                    factor: ratioPreview.factor,
                    target: ratioPreview.target,
                  })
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
              v-if="remoteKey && remoteKey.status !== 'active'"
              data-upstream-ratio-inactive-note
              class="text-xs text-[var(--status-warning-text)]"
            >
              {{ t('upstreams.channelForm.ratioSyncInactiveKeyNote') }}
            </p>
          </template>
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
      <div v-if="compositePartialFailed" class="flex justify-end">
        <ConsoleButton
          variant="secondary"
          size="md"
          data-upstream-close-review-keys
          @click="emit('close')"
        >
          {{ t('upstreams.channelForm.closeAndReviewKeys') }}
        </ConsoleButton>
      </div>
      <div
        v-else-if="inFollowUpMode"
        class="grid grid-cols-2 gap-2 sm:flex sm:flex-row sm:justify-end"
      >
        <ConsoleButton
          variant="secondary"
          size="md"
          :disabled="busy"
          data-upstream-finish-without-ratio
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
          :disabled="factorInvalid || ratioOutOfRange"
          data-upstream-retry-ratio-sync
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
          :disabled="factorInvalid || ratioOutOfRange"
          data-upstream-channel-submit
          @click="submit"
        >
          {{ t('upstreams.channelForm.submit') }}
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
