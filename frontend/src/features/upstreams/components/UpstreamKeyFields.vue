<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import type { UpstreamPlatform, UpstreamSiteMeta } from '@/api/upstreams'
import FormField from '@/components/common/FormField.vue'
import SegmentedToggle from '@/components/common/SegmentedToggle.vue'
import TextInput from '@/components/common/TextInput.vue'
import {
  NEWAPI_EXPIRY_DAY_PRESETS,
  SUB2API_EXPIRY_DAY_PRESETS,
  expiryModes,
  presetExpiryDateTimeLocal,
  previewNewapiQuotaAmount,
  quotaModes,
  type KeyForm,
} from '../lib/upstreamKeyForm'

const props = defineProps<{
  platform: UpstreamPlatform
  editing: boolean
  siteMeta?: UpstreamSiteMeta
}>()
const form = defineModel<KeyForm>('form', { required: true })
const { t } = useI18n()

const expiryOptions = computed(() =>
  expiryModes(props.platform, props.editing).map((value) => ({
    value,
    label: t(`upstreams.keyForm.expiryModes.${value}`),
  }))
)
const quotaOptions = computed(() =>
  quotaModes(props.editing).map((value) => ({
    value,
    label: t(`upstreams.keyForm.quotaModes.${value}`),
  }))
)
const convertedQuota = computed(() =>
  props.platform === 'newapi' && form.value.quotaMode === 'limited'
    ? previewNewapiQuotaAmount(form.value.quota, props.siteMeta)
    : null
)

function presetLabel(days: number): string {
  return days === 365
    ? t('upstreams.keyForm.expiryPresetYear')
    : t('upstreams.keyForm.expiryPresetDays', { days })
}

function applyExpiryDays(days: number) {
  form.value.days = String(days)
}

function applyExpiryDatePreset(days: number) {
  form.value.expiresAt = presetExpiryDateTimeLocal(days)
}
</script>

<template>
  <div class="space-y-4">
    <FormField :label="t('upstreams.keyForm.expiry')" group>
      <SegmentedToggle
        v-model="form.expiryMode"
        :options="expiryOptions"
        :label="t('upstreams.keyForm.expiry')"
        size="sm"
      />
    </FormField>
    <div v-if="form.expiryMode === 'date'" class="space-y-2">
      <FormField :label="t('upstreams.keyForm.expiresAt')">
        <TextInput
          v-model="form.expiresAt"
          name="upstream-key-expires-at"
          type="datetime-local"
        />
      </FormField>
      <div
        role="group"
        :aria-label="t('upstreams.keyForm.expiryPresetsLabel')"
        class="flex flex-wrap gap-1.5"
      >
        <button
          v-for="days in NEWAPI_EXPIRY_DAY_PRESETS"
          :key="days"
          type="button"
          :data-upstream-expiry-preset="days"
          class="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-solid)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] focus-ring lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
          @click="applyExpiryDatePreset(days)"
        >
          +{{ presetLabel(days) }}
        </button>
      </div>
    </div>
    <div v-if="form.expiryMode === 'days'" class="space-y-2">
      <FormField :label="t('upstreams.keyForm.expiresInDays')">
        <TextInput
          v-model="form.days"
          name="upstream-key-days"
          inputmode="numeric"
        />
      </FormField>
      <div
        role="group"
        :aria-label="t('upstreams.keyForm.expiryPresetsLabel')"
        class="flex flex-wrap gap-1.5"
      >
        <button
          v-for="days in SUB2API_EXPIRY_DAY_PRESETS"
          :key="days"
          type="button"
          :data-upstream-expiry-preset="days"
          class="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors focus-ring lg:min-h-8 lg:min-w-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
          :class="
            form.days.trim() === String(days)
              ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-text)]'
              : 'border-[var(--border-subtle)] bg-[var(--surface-solid)] text-[var(--text-secondary)] hover:border-[var(--border-default)] hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)]'
          "
          @click="applyExpiryDays(days)"
        >
          {{ presetLabel(days) }}
        </button>
      </div>
    </div>
    <FormField :label="t('upstreams.keyForm.quota')" group>
      <SegmentedToggle
        v-model="form.quotaMode"
        :options="quotaOptions"
        :label="t('upstreams.keyForm.quota')"
        size="sm"
      />
    </FormField>
    <FormField
      v-if="form.quotaMode === 'limited'"
      :label="
        platform === 'newapi'
          ? t('upstreams.keyForm.remainQuota')
          : t('upstreams.keyForm.sub2apiQuota')
      "
      :hint="
        convertedQuota
          ? t('upstreams.keyForm.quotaConvertedPreview', {
              amount: convertedQuota,
            })
          : ''
      "
    >
      <TextInput
        v-model="form.quota"
        name="upstream-key-quota"
        inputmode="decimal"
      />
    </FormField>
  </div>
</template>
