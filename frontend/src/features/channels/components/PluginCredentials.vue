<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import StatusChip from '@/components/common/StatusChip.vue'
import {
  getPluginCredentials,
  type PluginCredentialSummary,
} from '../lib/plugin-login'
import PluginLoginDialog from './PluginLoginDialog.vue'
const props = defineProps<{ channelId: number; canWrite: boolean }>()
const { t, locale } = useI18n()
const credentials = ref<PluginCredentialSummary[]>([])
const loading = ref(false)
const error = ref('')
const login = ref(false)
let request: AbortController | undefined
function credentialStatus(credential: PluginCredentialSummary): {
  tone: 'success' | 'warning' | 'danger'
  label: string
} {
  if (credential.needs_login)
    return { tone: 'danger', label: t('pluginExtensions.needsLogin') }
  if (
    typeof credential.expires_at === 'number' &&
    credential.expires_at > 0 &&
    credential.expires_at * 1000 <= Date.now()
  )
    return { tone: 'warning', label: t('pluginExtensions.credentialExpired') }
  return { tone: 'success', label: t('pluginExtensions.credentialActive') }
}
function credentialExpiryText(credential: PluginCredentialSummary): string {
  if (typeof credential.expires_at !== 'number' || credential.expires_at <= 0)
    return ''
  return t('pluginExtensions.credentialExpiresAt', {
    time: new Date(credential.expires_at * 1000).toLocaleString(locale.value),
  })
}
async function load() {
  request?.abort()
  request = new AbortController()
  const active = request
  loading.value = true
  error.value = ''
  try {
    const result = await getPluginCredentials(props.channelId, active.signal)
    if (!active.signal.aborted) credentials.value = result
  } catch (cause) {
    if (!active.signal.aborted)
      error.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (!active.signal.aborted) loading.value = false
  }
}
watch(
  () => props.channelId,
  () => {
    login.value = false
    void load()
  },
  { immediate: true }
)
onBeforeUnmount(() => request?.abort())
</script>
<template>
  <div class="sibling-space-y-2">
    <p v-if="error" role="alert" class="text-sm text-[var(--status-danger)]">
      {{ error }}
    </p>
    <div
      v-for="(credential, index) in credentials"
      :key="index"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border-subtle)] p-2"
      data-plugin-credential-row
    >
      <div class="min-w-0 sibling-space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <span class="break-all text-sm">{{
            credential.label ||
            credential.account_id ||
            t('pluginExtensions.credential')
          }}</span>
          <StatusChip :tone="credentialStatus(credential).tone">
            {{ credentialStatus(credential).label }}
          </StatusChip>
        </div>
        <p
          v-if="credentialExpiryText(credential)"
          class="text-xs text-[var(--text-tertiary)]"
        >
          {{ credentialExpiryText(credential) }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-1.5">
        <ConsoleButton
          size="sm"
          variant="ghost"
          :disabled="loading"
          data-plugin-credential-refresh
          @click="load"
          >{{ t('common.refresh') }}</ConsoleButton
        >
        <ConsoleButton
          v-if="canWrite"
          size="sm"
          variant="secondary"
          data-plugin-credential-relogin
          @click="login = true"
          >{{ t('pluginExtensions.relogin') }}</ConsoleButton
        >
      </div>
    </div>
    <ConsoleButton
      v-if="canWrite && !credentials.length"
      size="sm"
      @click="login = true"
      >{{ t('pluginExtensions.signIn') }}</ConsoleButton
    ><PluginLoginDialog
      v-if="login"
      :channel-id="channelId"
      @close="login = false"
      @done="load"
    />
  </div>
</template>
