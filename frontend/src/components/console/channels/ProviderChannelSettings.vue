<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '@/components/common/FormField.vue'
import TextInput from '@/components/common/TextInput.vue'
import { channelProviderMessages } from '@/i18n/channelProviders'
import { isVertexRegionValidJsonWithDefault } from '@/utils/channelModelMapping'

defineProps<{ channelType: number; disabled: boolean }>()
const azureApiVersion = defineModel<string>('azureApiVersion', { default: '' })
const azureResponsesVersion = defineModel<string>('azureResponsesVersion', {
  default: '',
})
const awsKeyType = defineModel<string>('awsKeyType', { required: true })
const awsApiType = defineModel<string>('awsApiType', { required: true })
const vertexKeyType = defineModel<string>('vertexKeyType', { required: true })
const vertexApiVersion = defineModel<string>('vertexApiVersion', {
  required: true,
})
const vertexProjectId = defineModel<string>('vertexProjectId', {
  required: true,
})
const vertexRegion = defineModel<string>('vertexRegion', { required: true })
const { t } = useI18n({ useScope: 'local', messages: channelProviderMessages })

const showVertexJsonWarning = computed(
  () =>
    vertexRegion.value.trim().length > 0 &&
    !isVertexRegionValidJsonWithDefault(vertexRegion.value)
)

function wrapVertexRegionJson() {
  const trimmed = vertexRegion.value.trim()
  if (!trimmed) return
  vertexRegion.value = JSON.stringify({ default: trimmed })
}
</script>

<template>
  <div
    v-if="channelType === 3 || channelType === 33 || channelType === 41"
    class="grid gap-4"
  >
    <template v-if="channelType === 3">
      <FormField :label="t('azureApiVersion')" :hint="t('azureApiVersionHint')">
        <TextInput
          v-model="azureApiVersion"
          name="channel-azure-api-version"
          :disabled="disabled"
          placeholder="2024-06-01"
          autocomplete="off"
        />
      </FormField>
      <FormField
        :label="t('azureResponsesVersion')"
        :hint="t('azureResponsesVersionHint')"
      >
        <TextInput
          v-model="azureResponsesVersion"
          name="channel-azure-responses-version"
          :disabled="disabled"
          placeholder="preview"
          autocomplete="off"
        />
      </FormField>
    </template>
    <template v-else-if="channelType === 33">
      <FormField :label="t('awsApiType')" :hint="t('awsHint')">
        <select
          id="channel-aws-api-type"
          v-model="awsApiType"
          :aria-label="t('awsApiType')"
          :disabled="disabled"
          class="console-input h-10 w-full px-3 focus-ring"
        >
          <option value="invoke_model">{{ t('invokeModel') }}</option>
          <option value="mantle">{{ t('mantle') }}</option>
        </select>
      </FormField>
      <FormField :label="t('awsKeyType')">
        <select
          id="channel-aws-key-type"
          v-model="awsKeyType"
          :aria-label="t('awsKeyType')"
          :disabled="disabled"
          class="console-input h-10 w-full px-3 focus-ring"
        >
          <option value="ak_sk">{{ t('awsAccessKey') }}</option>
          <option value="api_key">{{ t('apiKey') }}</option>
        </select>
      </FormField>
      <p class="break-words text-xs text-[var(--text-tertiary)]">
        {{ t('awsCredentials', { separator: '|' }) }}
      </p>
    </template>
    <template v-else>
      <FormField
        :label="t('vertexApiVersion')"
        :hint="t('vertexApiVersionHint')"
      >
        <select
          id="channel-vertex-api-version"
          v-model="vertexApiVersion"
          :aria-label="t('vertexApiVersion')"
          :disabled="disabled"
          class="console-input h-10 w-full px-3 focus-ring"
        >
          <option value="">{{ t('vertexApiDefault') }}</option>
          <option value="v1">v1</option>
          <option value="v1beta1">v1beta1</option>
        </select>
      </FormField>
      <FormField :label="t('vertexKeyType')">
        <select
          id="channel-vertex-key-type"
          v-model="vertexKeyType"
          :aria-label="t('vertexKeyType')"
          :disabled="disabled"
          class="console-input h-10 w-full px-3 focus-ring"
        >
          <option value="json">{{ t('serviceAccount') }}</option>
          <option value="api_key">{{ t('apiKey') }}</option>
        </select>
      </FormField>
      <FormField
        v-if="vertexKeyType === 'api_key'"
        :label="t('projectId')"
        :hint="t('projectHint')"
      >
        <TextInput
          v-model="vertexProjectId"
          name="channel-vertex-project-id"
          :disabled="disabled"
          autocomplete="off"
        />
      </FormField>
      <FormField :label="t('region') + ' *'" :hint="t('regionHint')">
        <textarea
          v-model="vertexRegion"
          name="channel-vertex-region"
          :disabled="disabled"
          rows="3"
          class="console-input w-full resize-y focus-ring"
          required
          :aria-invalid="!vertexRegion.trim()"
          :aria-describedby="
            !vertexRegion.trim() ? 'channel-vertex-region-error' : undefined
          "
          placeholder='{"default": "us-central1"}'
          autocomplete="off"
        ></textarea>
      </FormField>
      <p
        v-if="!vertexRegion.trim()"
        id="channel-vertex-region-error"
        role="alert"
        class="text-xs text-[var(--status-danger)]"
      >
        {{ t('regionRequired') }}
      </p>
      <div
        v-else-if="showVertexJsonWarning"
        role="status"
        data-vertex-region-json-hint
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--status-warning)] bg-[var(--status-warning-soft)] px-3 py-2 text-xs text-[var(--status-warning-text)]"
      >
        <span>{{ t('regionJsonWarning') }}</span>
        <button
          type="button"
          :disabled="disabled"
          data-vertex-region-wrap
          class="inline-flex min-h-11 items-center rounded-md border border-current px-2.5 py-1 text-xs font-medium transition-colors hover:bg-[var(--state-hover-layer)] focus-ring lg:min-h-8 pointer-coarse:min-h-11"
          @click="wrapVertexRegionJson"
        >
          {{ t('regionWrapJson') }}
        </button>
      </div>
    </template>
  </div>
</template>
