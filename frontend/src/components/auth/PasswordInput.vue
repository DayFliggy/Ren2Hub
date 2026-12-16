<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Eye, EyeOff } from 'lucide-vue-next'
import TextInput from '@/components/common/TextInput.vue'
defineOptions({ inheritAttrs: false })
const model = defineModel<string>({ default: '' })
const visible = ref(false)
const { t } = useI18n()
</script>
<template>
  <div class="relative">
    <TextInput
      v-bind="$attrs"
      v-model="model"
      :type="visible ? 'text' : 'password'"
      class="[&_input]:pr-12"
    />
    <button
      type="button"
      class="focus-ring absolute inset-y-0 right-0 flex min-h-11 w-11 items-center justify-center rounded-md text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
      :aria-label="
        t(visible ? 'passwordFeedback.hide' : 'passwordFeedback.show')
      "
      :aria-pressed="visible"
      @click="visible = !visible"
    >
      <EyeOff v-if="visible" :size="18" aria-hidden="true" /><Eye
        v-else
        :size="18"
        aria-hidden="true"
      />
    </button>
  </div>
</template>
