<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { pricingConfigApi, type ToolPriceDefaults } from '@/api/pricingConfig'
import { useSystemSettings } from '@/composables/useSystemSettings'
import ConsoleCard from '@/components/common/ConsoleCard.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import ToolPricingEditor from './ToolPricingEditor.vue'
import { modelPricingMessages } from '@/i18n/modelPricing'
// The saved setting is the editor's baseline. A new revision (page reload)
// or a completed save rebuilds the editor, discarding its rows even when the
// saved text did not change.
defineProps<{ revision: number }>()
const emit = defineEmits<{ dirty: [value: boolean]; saved: [] }>()
const settings = useSystemSettings()
const { t } = useI18n({ useScope: 'local', messages: modelPricingMessages })
const saved = computed(() =>
  String(settings.rawValue('tool_price_setting.prices', '{}'))
)
const saves = ref(0)
const builtinPrices = ref<ToolPriceDefaults>({})
const loading = ref(true)
const error = ref('')
let controller: AbortController | undefined

async function loadBuiltInPrices() {
  controller?.abort()
  const request = new AbortController()
  controller = request
  loading.value = true
  error.value = ''
  try {
    builtinPrices.value = await pricingConfigApi.toolPricingDefaults(
      request.signal
    )
  } catch (cause) {
    if (!request.signal.aborted)
      error.value = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (controller === request) {
      loading.value = false
      controller = undefined
    }
  }
}

onMounted(loadBuiltInPrices)
onBeforeUnmount(() => controller?.abort())

async function save(value: string) {
  if (!(await settings.saveOptions({ 'tool_price_setting.prices': value })))
    return
  saves.value++
  emit('saved')
}
</script>
<template>
  <ConsoleCard :padded="true">
    <div
      v-if="loading"
      class="py-8 text-center text-xs text-[var(--text-tertiary)]"
    >
      {{ t('toolDefaultsLoading') }}
    </div>
    <template v-else>
      <p
        v-if="error"
        class="mb-4 flex flex-wrap items-center gap-2 text-xs text-[var(--status-danger-text)]"
        role="alert"
      >
        <span>{{ t('toolDefaultsLoadFailed') }}</span>
        <ConsoleButton variant="ghost" size="sm" @click="loadBuiltInPrices">
          {{ t('retry') }}
        </ConsoleButton>
      </p>
      <ToolPricingEditor
        :key="`${revision}:${saves}`"
        :value="saved"
        :builtin-prices="builtinPrices"
        @save="save"
        @dirty="emit('dirty', $event)"
      />
    </template>
  </ConsoleCard>
</template>
