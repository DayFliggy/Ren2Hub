<script setup lang="ts">
import {
  AlertTriangle,
  BookOpen,
  ChevronDown,
  ChevronUp,
  Download,
  KeyRound,
  Settings,
  SlidersHorizontal,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { ApiError } from '@/api/types'
import { formatMarginWarningSummary } from '@/api/profitControl'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamChannelInput,
  type UpstreamModelFetchInput,
  type UpstreamModelSource,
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
import ChannelModelMappingEditor from '@/components/console/channels/ChannelModelMappingEditor.vue'
import FetchedModelsDialog from '@/components/console/channels/FetchedModelsDialog.vue'
import { useLatestRequest } from '@/composables/useLatestRequest'
import { useToast } from '@/composables/useToast'
import { localizedAnimalName } from '@/constants/animalIdentities'
import { getTaskPluginOptions } from '@/features/task-plugins/api'
import type { TaskPluginOption } from '@/features/task-plugins/types'
import { profitControlText } from '@/i18n/profitControl'
import { useAuthStore } from '@/stores/auth'
import {
  findMissingMappingModels,
  isValidStatusCodeMapping,
  reconcileBoundPluginModels,
} from '@/utils/channelModelMapping'
import { isValidChannelRatio } from '@/utils/channelRatio'
import { parseChannelObject } from '@/utils/channelSettings'
import { appendModelNames } from '@/utils/modelEndpoints'
import { parseModelMapping } from '@/utils/modelMapping'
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
const mappingEditorRef = ref<InstanceType<
  typeof ChannelModelMappingEditor
> | null>(null)
const keyForm = ref<KeyForm>(defaultKeyForm(props.account.platform, null))
const form = reactive({
  name: props.remoteKey?.name ?? '',
  models: '',
  modelMapping: '',
  baseUrl: '',
  priority: 0,
  weight: 0,
  maxConcurrency: 0,
  testModel: '',
  autoBan: true,
  tag: '',
  remark: '',
  headerOverride: '',
  paramOverride: '',
  statusCodeMapping: '',
  systemPrompt: '',
  systemPromptOverride: false,
  upstreamModelCheck: false,
  upstreamModelAutoSync: false,
  ratioSync: false,
  factor: '1',
})
const advancedOpen = ref(false)
const missingMappingConfirm = ref<string[] | null>(null)
const pluginOptions = ref<TaskPluginOption[]>([])
const pluginOptionsError = ref(false)
const taskExtendPluginKeys = ref<string[]>([])
let prevExtendPluginKeys: string[] = []
let autoAddedPluginModels: string[] = []
let pluginOptionsRequest: AbortController | null = null
const canBindNewAPIPlugins = computed(
  () =>
    props.account.platform === 'newapi' &&
    auth.hasPermission('task_plugin', 'bind')
)
const availableNewAPIPlugins = computed(() =>
  pluginOptions.value.filter(
    (item) =>
      (item.task !== false || item.provider === true) &&
      item.upstreams?.includes('new_api')
  )
)

watch(
  canBindNewAPIPlugins,
  async (allowed) => {
    pluginOptionsRequest?.abort()
    pluginOptionsError.value = false
    if (!allowed) {
      pluginOptions.value = []
      return
    }
    const req = new AbortController()
    pluginOptionsRequest = req
    try {
      const items = await getTaskPluginOptions(req.signal)
      if (!req.signal.aborted) pluginOptions.value = items
    } catch {
      if (!req.signal.aborted) {
        pluginOptions.value = []
        pluginOptionsError.value = true
      }
    }
  },
  { immediate: true }
)

function onSelectExtendPlugins() {
  const reconciled = reconcileBoundPluginModels(
    form.models,
    prevExtendPluginKeys,
    taskExtendPluginKeys.value,
    pluginOptions.value,
    autoAddedPluginModels
  )
  form.models = reconciled.models
  autoAddedPluginModels = reconciled.autoAdded
  prevExtendPluginKeys = [...taskExtendPluginKeys.value]
}
const nameTouched = ref(Boolean(props.remoteKey))
const creating = ref(false)
const error = ref('')
const compositePartialFailed = ref(false)
const modelsRequest = useLatestRequest()
const fetchingModels = ref(false)
const fetchedModels = ref<string[]>([])
const fetchedModelsSource = ref<UpstreamModelSource | null>(null)
const fetchedModelsTruncated = ref(false)
const modelPickerOpen = ref(false)
const fetchModelsButton = ref<HTMLButtonElement | null>(null)

const canSyncRatio = computed(
  () =>
    auth.hasPermission('upstream', 'write') &&
    auth.hasPermission('channel', 'sensitive_write')
)
const canFetchUpstreamModels = computed(() => {
  if (props.account.status !== 'active') return false
  if (!auth.hasPermission('channel', 'sensitive_write')) return false
  return props.remoteKey
    ? auth.hasPermission('upstream', 'write')
    : auth.hasPermission('upstream', 'sensitive_write')
})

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

function invalidateFetchedModels() {
  modelsRequest.cancel()
  fetchingModels.value = false
  fetchedModels.value = []
  fetchedModelsSource.value = null
  fetchedModelsTruncated.value = false
  modelPickerOpen.value = false
}

watch(
  [
    () => props.account.id,
    () => props.remoteKey?.id,
    () => Boolean(props.remoteKey),
    () => form.baseUrl,
    () => keyForm.value.group,
    canFetchUpstreamModels,
  ],
  () => {
    invalidateFetchedModels()
  }
)

watch([() => props.account.id, () => props.remoteKey?.id], () => {
  invalidateFetchedModels()
  followUp.resetFollowUp()
  compositePartialFailed.value = false
  autoAddedPluginModels = []
  error.value = ''
})

onBeforeUnmount(() => {
  modelsRequest.cancel()
  pluginOptionsRequest?.abort()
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

const modelTags = computed(() =>
  form.models
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
)

function applyFetchedModels(selected: string[]) {
  if (step1Locked.value) return
  form.models = appendModelNames(
    modelTags.value.filter((model) => !fetchedModels.value.includes(model)),
    selected
  ).join(',')
  modelPickerOpen.value = false
}

async function fetchUpstreamModels() {
  if (
    fetchingModels.value ||
    step1Locked.value ||
    !canFetchUpstreamModels.value
  )
    return
  const customBaseUrl = form.baseUrl.trim()
  if (customBaseUrl && !isHttpUrl(customBaseUrl)) {
    error.value = t('upstreams.account.invalidUrl')
    return
  }
  fetchingModels.value = true
  error.value = ''
  const result = await modelsRequest.run((signal) => {
    if (props.remoteKey) {
      return upstreamsApi.fetchModelsForKey(
        props.account.id,
        props.remoteKey.id,
        customBaseUrl ? { base_url: customBaseUrl } : {},
        signal
      )
    }
    const payload: UpstreamModelFetchInput = {}
    if (customBaseUrl) payload.base_url = customBaseUrl
    if (keyForm.value.group) {
      if (props.account.platform === 'sub2api') {
        const parsedId = Number(keyForm.value.group)
        if (Number.isInteger(parsedId) && parsedId > 0) {
          payload.group_id = parsedId
        }
      } else {
        payload.group = keyForm.value.group
      }
    }
    return upstreamsApi.fetchModels(props.account.id, payload, signal)
  })
  if (result.stale || step1Locked.value) return
  fetchingModels.value = false
  if (!result.ok) {
    const msg = upstreamErrorText(result.error, t, te)
    error.value = msg
    toast.error(msg)
    await nextTick()
    if (document.activeElement === document.body) {
      fetchModelsButton.value?.focus()
    }
    return
  }
  const uniqueModels = [...new Set(result.value.models)]
  if (!uniqueModels.length) {
    toast.info(t('upstreams.channelForm.upstreamModelsEmpty'))
    await nextTick()
    if (document.activeElement === document.body) {
      fetchModelsButton.value?.focus()
    }
    return
  }
  fetchedModels.value = uniqueModels
  fetchedModelsSource.value = result.value.source
  fetchedModelsTruncated.value = result.value.truncated
  await nextTick()
  if (step1Locked.value) return
  fetchModelsButton.value?.focus()
  modelPickerOpen.value = true
  toast.success(
    t('upstreams.channelForm.upstreamModelsFetched', {
      count: uniqueModels.length,
    })
  )
}

const MAX_CREATE_PAYLOAD_BYTES = 1_000_000

function isDefinitePreRemoteRejection(cause: unknown): boolean {
  if (!(cause instanceof ApiError)) return false
  return cause.status === 400 || cause.status === 403
}

function channelInput(): UpstreamChannelInput | string {
  modelsInputRef.value?.commitDraft()
  if (mappingEditorRef.value && !mappingEditorRef.value.syncJsonFromRows()) {
    return t('channels.modelMappingInvalidJson')
  }
  const name = form.name.trim()
  const modelList = form.models
    .split(',')
    .map((model) => model.trim())
    .filter(Boolean)
  if (!name) return t('upstreams.keyForm.nameRequired')
  if (!modelList.length) return t('upstreams.channelForm.modelsRequired')
  const overlongModel = modelList.find((model) => utf8Bytes(model) > 255)
  if (overlongModel)
    return t('upstreams.channelForm.modelTooLong', { model: overlongModel })
  const models = [...new Set(modelList)].join(',')
  const baseUrl = form.baseUrl.trim()
  if (!baseUrl && baseUrlRequired.value)
    return t('upstreams.channelForm.baseUrlRequired')
  if (baseUrl && !isHttpUrl(baseUrl)) return t('upstreams.account.invalidUrl')
  const parsedMapping = parseModelMapping(form.modelMapping)
  if (!parsedMapping.ok) {
    return t(parsedMapping.error.key, parsedMapping.error.params ?? {})
  }
  if (!Number.isSafeInteger(form.priority)) {
    return t('upstreams.channelForm.invalidPriority')
  }
  if (
    !Number.isSafeInteger(form.weight) ||
    form.weight < 0 ||
    form.weight > 1_000_000
  ) {
    return t('upstreams.channelForm.invalidWeight')
  }
  if (!Number.isSafeInteger(form.maxConcurrency) || form.maxConcurrency < 0) {
    return t('upstreams.channelForm.invalidMaxConcurrency')
  }
  if (form.headerOverride.trim()) {
    try {
      parseChannelObject(form.headerOverride)
    } catch {
      return t('channels.invalidOverrides')
    }
  }
  if (form.paramOverride.trim()) {
    try {
      parseChannelObject(form.paramOverride)
    } catch {
      return t('channels.invalidOverrides')
    }
  }
  if (!isValidStatusCodeMapping(form.statusCodeMapping)) {
    return t('channels.invalidStatusCodeMapping')
  }
  if (form.remark.length > 255) return t('channels.remarkTooLong')
  const ratioErr = validateRatioSync()
  if (ratioErr) return ratioErr

  const payload: UpstreamChannelInput = baseUrl
    ? { name, models, base_url: baseUrl }
    : { name, models }
  if (form.modelMapping.trim()) payload.model_mapping = form.modelMapping.trim()
  if (form.priority !== 0) payload.priority = form.priority
  if (form.weight > 0) payload.weight = form.weight
  if (form.maxConcurrency > 0) payload.max_concurrency = form.maxConcurrency
  if (form.testModel.trim()) payload.test_model = form.testModel.trim()
  if (!form.autoBan) payload.auto_ban = 0
  if (form.tag.trim()) payload.tag = form.tag.trim()
  if (form.remark.trim()) payload.remark = form.remark.trim()
  if (form.headerOverride.trim())
    payload.header_override = form.headerOverride.trim()
  if (form.paramOverride.trim())
    payload.param_override = form.paramOverride.trim()
  if (form.statusCodeMapping.trim())
    payload.status_code_mapping = form.statusCodeMapping.trim()
  if (form.systemPrompt) payload.system_prompt = form.systemPrompt
  if (form.systemPromptOverride) payload.system_prompt_override = true
  if (form.upstreamModelCheck) {
    payload.upstream_model_update_check_enabled = true
    if (form.upstreamModelAutoSync)
      payload.upstream_model_update_auto_sync_enabled = true
  }
  if (canBindNewAPIPlugins.value && taskExtendPluginKeys.value.length > 0) {
    payload.task_extend_plugin_keys = [...taskExtendPluginKeys.value]
  }
  if (utf8Bytes(JSON.stringify(payload)) > MAX_CREATE_PAYLOAD_BYTES) {
    return t('upstreams.channelForm.payloadTooLarge')
  }
  return payload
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
  const compositePayload = {
    ...input,
    new_key: built.input,
  }
  if (utf8Bytes(JSON.stringify(compositePayload)) > MAX_CREATE_PAYLOAD_BYTES) {
    error.value = t('upstreams.channelForm.payloadTooLarge')
    return null
  }
  try {
    return await upstreamsApi.createKeyAndChannel(
      props.account.id,
      compositePayload
    )
  } catch (cause) {
    if (isDefinitePreRemoteRejection(cause)) {
      error.value = upstreamErrorText(cause, t, te)
      return null
    }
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

async function submit(options: { skipMissingMappingCheck?: boolean } = {}) {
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
  invalidateFetchedModels()
  if (mappingEditorRef.value && !mappingEditorRef.value.syncJsonFromRows()) {
    error.value = t('channels.modelMappingInvalidJson')
    return
  }
  if (!options.skipMissingMappingCheck) {
    const missing = findMissingMappingModels(form.models, form.modelMapping)
    if (missing.length > 0) {
      missingMappingConfirm.value = missing
      return
    }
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

async function confirmAppendMissingAndSubmit() {
  missingMappingConfirm.value = null
  mappingEditorRef.value?.appendMissingModels()
  await submit({ skipMissingMappingCheck: true })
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
    <form class="flex flex-col gap-6" novalidate @submit.prevent="submit()">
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
            >
              <template #actions>
                <button
                  ref="fetchModelsButton"
                  type="button"
                  class="inline-flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring disabled:cursor-not-allowed disabled:opacity-45 lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
                  :disabled="
                    step1Locked || fetchingModels || !canFetchUpstreamModels
                  "
                  data-upstream-fetch-models
                  @click="fetchUpstreamModels"
                >
                  <Download :size="12" aria-hidden="true" />
                  {{
                    fetchingModels
                      ? t('common.loading')
                      : t('upstreams.channelForm.fetchUpstreamModels')
                  }}
                </button>
              </template>
            </ChannelModelChipsInput>
            <ChannelModelMappingEditor
              ref="mappingEditorRef"
              v-model:models="form.models"
              v-model:mapping="form.modelMapping"
              input-name="upstream-channel-model-mapping"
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

            <!-- Collapsible advanced channel settings (shared semantics with ChannelFormModal) -->
            <section
              class="overflow-hidden rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)]"
              data-upstream-channel-advanced
            >
              <button
                type="button"
                class="flex w-full items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--state-hover-layer)] focus-ring"
                :aria-expanded="advancedOpen"
                data-upstream-advanced-toggle
                @click="advancedOpen = !advancedOpen"
              >
                <div class="flex min-w-0 items-center gap-2.5">
                  <Settings
                    :size="15"
                    class="shrink-0 text-[var(--text-tertiary)]"
                    aria-hidden="true"
                  />
                  <div class="min-w-0">
                    <p class="text-xs font-semibold text-[var(--text-primary)]">
                      {{ t('upstreams.channelForm.advancedToggle') }}
                    </p>
                    <p class="truncate text-xs text-[var(--text-tertiary)]">
                      {{ t('upstreams.channelForm.advancedHint') }}
                    </p>
                  </div>
                </div>
                <ChevronUp
                  v-if="advancedOpen"
                  :size="15"
                  class="shrink-0 text-[var(--text-tertiary)]"
                />
                <ChevronDown
                  v-else
                  :size="15"
                  class="shrink-0 text-[var(--text-tertiary)]"
                />
              </button>
              <div
                v-show="advancedOpen"
                class="space-y-4 border-t border-[var(--border-subtle)] bg-[var(--surface-solid)] p-3.5"
              >
                <div class="grid gap-3 sm:grid-cols-3">
                  <FormField :label="t('channels.priority')">
                    <input
                      v-model.number="form.priority"
                      type="number"
                      step="1"
                      name="upstream-channel-priority"
                      class="console-input h-10 w-full px-3 focus-ring"
                    />
                  </FormField>
                  <FormField :label="t('channels.weight')">
                    <input
                      v-model.number="form.weight"
                      type="number"
                      min="0"
                      max="1000000"
                      step="1"
                      name="upstream-channel-weight"
                      class="console-input h-10 w-full px-3 focus-ring"
                    />
                  </FormField>
                  <FormField :label="t('channels.maxConcurrency')">
                    <input
                      v-model.number="form.maxConcurrency"
                      type="number"
                      min="0"
                      step="1"
                      name="upstream-channel-max-concurrency"
                      class="console-input h-10 w-full px-3 focus-ring"
                    />
                  </FormField>
                </div>
                <div class="grid gap-3 sm:grid-cols-2">
                  <FormField
                    :label="t('channels.testModel')"
                    :hint="t('channels.testModelHint')"
                  >
                    <input
                      v-model="form.testModel"
                      type="text"
                      name="upstream-channel-test-model"
                      autocomplete="off"
                      class="console-input h-10 w-full px-3 text-sm focus-ring"
                    />
                  </FormField>
                  <FormField
                    :label="t('channels.channelTag')"
                    :hint="t('channels.channelTagHint')"
                  >
                    <input
                      v-model="form.tag"
                      type="text"
                      name="upstream-channel-tag"
                      autocomplete="off"
                      class="console-input h-10 w-full px-3 text-sm focus-ring"
                    />
                  </FormField>
                </div>
                <FormField
                  :label="t('channels.channelRemark')"
                  :hint="t('channels.channelRemarkHint')"
                >
                  <input
                    v-model="form.remark"
                    type="text"
                    name="upstream-channel-remark"
                    autocomplete="off"
                    class="console-input h-10 w-full px-3 text-sm focus-ring"
                  />
                </FormField>
                <div class="space-y-2">
                  <div
                    class="flex items-start justify-between gap-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3 py-2.5"
                  >
                    <div class="min-w-0">
                      <p class="text-sm font-medium text-[var(--text-primary)]">
                        {{ t('channels.autoBan') }}
                      </p>
                      <p class="mt-0.5 text-xs text-[var(--text-tertiary)]">
                        {{ t('channels.autoBanHint') }}
                      </p>
                    </div>
                    <ConsoleToggle
                      v-model="form.autoBan"
                      :label="t('channels.autoBan')"
                      :disabled="step1Locked"
                    />
                  </div>
                  <div
                    class="flex items-start justify-between gap-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3 py-2.5"
                  >
                    <div class="min-w-0">
                      <p class="text-sm font-medium text-[var(--text-primary)]">
                        {{ t('channels.upstreamModelCheckEnabled') }}
                      </p>
                      <p class="mt-0.5 text-xs text-[var(--text-tertiary)]">
                        {{ t('channels.upstreamModelCheckEnabledHint') }}
                      </p>
                    </div>
                    <ConsoleToggle
                      v-model="form.upstreamModelCheck"
                      :label="t('channels.upstreamModelCheckEnabled')"
                      :disabled="step1Locked"
                    />
                  </div>
                  <div
                    v-if="form.upstreamModelCheck"
                    class="flex items-start justify-between gap-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3 py-2.5"
                  >
                    <div class="min-w-0">
                      <p class="text-sm font-medium text-[var(--text-primary)]">
                        {{ t('channels.upstreamModelAutoSyncEnabled') }}
                      </p>
                      <p class="mt-0.5 text-xs text-[var(--text-tertiary)]">
                        {{ t('channels.upstreamModelAutoSyncEnabledHint') }}
                      </p>
                    </div>
                    <ConsoleToggle
                      v-model="form.upstreamModelAutoSync"
                      :label="t('channels.upstreamModelAutoSyncEnabled')"
                      :disabled="step1Locked"
                    />
                  </div>
                </div>
                <FormField
                  :label="t('channels.systemPrompt')"
                  :hint="t('channels.systemPromptHint')"
                >
                  <textarea
                    v-model="form.systemPrompt"
                    name="upstream-channel-system-prompt"
                    rows="2"
                    class="console-input w-full resize-y px-3 py-2 text-xs focus-ring"
                  />
                </FormField>
                <div
                  class="flex items-start justify-between gap-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--surface-container-low)] px-3 py-2.5"
                >
                  <div class="min-w-0">
                    <p class="text-sm font-medium text-[var(--text-primary)]">
                      {{ t('channels.systemPromptOverride') }}
                    </p>
                    <p class="mt-0.5 text-xs text-[var(--text-tertiary)]">
                      {{ t('channels.systemPromptOverrideHint') }}
                    </p>
                  </div>
                  <ConsoleToggle
                    v-model="form.systemPromptOverride"
                    :label="t('channels.systemPromptOverride')"
                    :disabled="step1Locked"
                  />
                </div>
                <FormField
                  :label="t('channels.headerOverrides')"
                  :hint="t('channels.jsonOverridesHint')"
                >
                  <textarea
                    v-model="form.headerOverride"
                    name="upstream-channel-header-override"
                    rows="2"
                    class="console-input w-full resize-y px-3 py-2 font-mono text-xs focus-ring"
                  />
                </FormField>
                <FormField
                  :label="t('channels.parameterOverrides')"
                  :hint="t('channels.jsonOverridesHint')"
                >
                  <textarea
                    v-model="form.paramOverride"
                    name="upstream-channel-param-override"
                    rows="2"
                    class="console-input w-full resize-y px-3 py-2 font-mono text-xs focus-ring"
                  />
                </FormField>
                <FormField
                  :label="t('channels.statusCodeMapping')"
                  :hint="t('channels.statusCodeMappingHint')"
                >
                  <textarea
                    v-model="form.statusCodeMapping"
                    name="upstream-channel-status-code-mapping"
                    rows="2"
                    class="console-input w-full resize-y px-3 py-2 font-mono text-xs focus-ring"
                  />
                </FormField>
                <p
                  v-if="canBindNewAPIPlugins && pluginOptionsError"
                  role="alert"
                  data-upstream-plugins-error
                  class="text-xs text-[var(--status-warning-text)]"
                >
                  {{ t('upstreams.channelForm.pluginsLoadFailed') }}
                </p>
                <FormField
                  v-else-if="
                    canBindNewAPIPlugins && availableNewAPIPlugins.length > 0
                  "
                  :label="t('taskPlugins.title')"
                >
                  <select
                    v-model="taskExtendPluginKeys"
                    multiple
                    name="upstream-channel-task-plugins"
                    class="console-input min-h-24 w-full p-2 text-xs focus-ring"
                    @change="onSelectExtendPlugins"
                  >
                    <option
                      v-for="item in availableNewAPIPlugins"
                      :key="item.key"
                      :value="item.key"
                    >
                      {{ item.name || item.key }}
                    </option>
                  </select>
                </FormField>
              </div>
            </section>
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
          @click="submit()"
        >
          {{ t('upstreams.channelForm.submit') }}
        </ConsoleButton>
      </div>
    </template>
  </ConsoleModal>

  <ConfirmDialog
    :open="missingMappingConfirm !== null"
    :title="t('channels.missingMappingConfirmTitle')"
    :message="
      t('channels.missingMappingConfirmBody', {
        models: (missingMappingConfirm ?? []).join(', '),
      })
    "
    :confirm-text="t('channels.missingMappingConfirmAppend')"
    :cancel-text="t('common.cancel')"
    :loading="busy"
    @confirm="confirmAppendMissingAndSubmit"
    @cancel="missingMappingConfirm = null"
  />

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

  <FetchedModelsDialog
    :open="modelPickerOpen"
    :models="fetchedModels"
    :notice="
      fetchedModelsSource === 'group_catalog'
        ? t('upstreams.channelForm.upstreamModelsGroupCatalogNotice')
        : undefined
    "
    :warning="
      fetchedModelsTruncated
        ? t('upstreams.channelForm.upstreamModelsTruncatedWarning')
        : undefined
    "
    @close="modelPickerOpen = false"
    @apply="applyFetchedModels"
  />
</template>
