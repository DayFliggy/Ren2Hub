<script setup lang="ts">
import { ArrowRight, Route, Shuffle } from 'lucide-vue-next'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import ConsoleToggle from '@/components/common/ConsoleToggle.vue'
import {
  describePluginRouteConverter,
  nextPluginRouteToggles,
} from '@/features/channels/lib/plugin-routes'
import type { PluginRelayRoute } from '@/features/task-plugins/types'

const props = withDefaults(
  defineProps<{
    routes: PluginRelayRoute[]
    modelValue: Record<string, boolean>
    disabled?: boolean
  }>(),
  { disabled: false }
)

const emit = defineEmits<{
  'update:modelValue': [value: Record<string, boolean>]
}>()

const { t } = useI18n()

function isRouteOn(route: PluginRelayRoute): boolean {
  return props.modelValue[route.key] ?? route.default_enabled
}

const enabledCount = computed(
  () => props.routes.filter((route) => isRouteOn(route)).length
)

function converterText(converter?: string): string {
  const described = describePluginRouteConverter(converter)
  if (described.kind === 'native') return t('pluginExtensions.nativeForwarding')
  if (described.kind === 'plugin') return t('pluginExtensions.pluginConverted')
  return described.label
}

function isNativeConverter(converter?: string): boolean {
  return describePluginRouteConverter(converter).kind === 'native'
}

function routeAriaLabel(route: PluginRelayRoute): string {
  return route.models?.length
    ? `${route.incoming_path} (${route.models.join(', ')})`
    : route.incoming_path
}

function toggleRoute(route: PluginRelayRoute, checked: boolean) {
  emit(
    'update:modelValue',
    nextPluginRouteToggles(props.routes, props.modelValue, route.key, checked)
  )
}
</script>

<template>
  <div
    role="group"
    :aria-label="t('pluginExtensions.pluginRoutes')"
    class="plugin-channel-routes"
    data-plugin-channel-routes
  >
    <div class="plugin-channel-routes-head">
      <div class="plugin-channel-routes-title">
        <Route :size="14" aria-hidden="true" />
        <span>{{ t('pluginExtensions.pluginRoutes') }}</span>
      </div>
      <span class="plugin-channel-routes-count">
        {{
          t('pluginExtensions.pluginRoutesOn', {
            on: enabledCount,
            total: routes.length,
          })
        }}
      </span>
    </div>

    <ul class="plugin-channel-routes-list">
      <li
        v-for="route in routes"
        :key="route.key"
        class="plugin-channel-route-row"
      >
        <div
          class="plugin-channel-route-meta"
          :class="{ 'is-off': !isRouteOn(route) }"
        >
          <div class="plugin-channel-route-paths">
            <span class="break-all">{{ route.incoming_path }}</span>
            <ArrowRight
              :size="13"
              class="shrink-0 text-[var(--text-tertiary)]"
              aria-hidden="true"
            />
            <span class="break-all text-[var(--text-secondary)]">
              {{ route.upstream_path }}
            </span>
          </div>
          <div class="plugin-channel-route-badges">
            <span
              class="plugin-channel-route-badge"
              :class="{ 'is-native': isNativeConverter(route.converter) }"
            >
              <ArrowRight
                v-if="isNativeConverter(route.converter)"
                :size="11"
                aria-hidden="true"
              />
              <Shuffle v-else :size="11" aria-hidden="true" />
              <span>{{ converterText(route.converter) }}</span>
            </span>
            <span class="plugin-channel-route-badge is-models">
              {{
                route.models?.length
                  ? route.models.join(', ')
                  : t('pluginExtensions.allModels')
              }}
            </span>
          </div>
        </div>

        <ConsoleToggle
          :model-value="isRouteOn(route)"
          :disabled="disabled"
          :label="routeAriaLabel(route)"
          @update:model-value="toggleRoute(route, $event)"
        />
      </li>
    </ul>
  </div>
</template>

<style scoped>
.plugin-channel-routes {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.plugin-channel-routes-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.plugin-channel-routes-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.plugin-channel-routes-count {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-muted);
  font-size: 11px;
  font-weight: 500;
  color: var(--text-secondary);
}

.plugin-channel-routes-list {
  margin: 0;
  padding: 0;
  list-style: none;
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  background: var(--surface-solid);
  overflow: hidden;
}

.plugin-channel-route-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
}

.plugin-channel-route-row + .plugin-channel-route-row {
  border-top: 1px solid var(--border-subtle);
}

.plugin-channel-route-meta {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: opacity 0.15s ease;
}

.plugin-channel-route-meta.is-off {
  opacity: 0.5;
}

.plugin-channel-route-paths {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 13px;
  color: var(--text-primary);
}

.plugin-channel-route-badges {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.plugin-channel-route-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  font-size: 11px;
  color: var(--text-secondary);
}

.plugin-channel-route-badge.is-native {
  background: var(--surface-muted);
}
</style>
