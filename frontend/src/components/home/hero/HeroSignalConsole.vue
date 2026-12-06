<template>
  <aside
    class="signal-console pointer-events-none font-mono"
    :class="`signal-console--${snapshot.phase}`"
    :data-phase="snapshot.phase"
    :data-motion-paused="motionPaused ? '' : undefined"
    :aria-label="t('signalConsole.a11y')"
  >
    <div
      class="signal-console__rail"
      data-hero-map-exclude
      aria-hidden="true"
    />

    <div class="signal-console__body">
      <!-- The only interactive part of the rail. It deliberately absorbs map input. -->
      <section
        ref="traceHeadEl"
        class="signal-console__telemetry-head"
        data-canvas-interaction-boundary
        data-hero-map-exclude
        @pointerenter="onInspectorPointerEnter"
        @pointerleave="onInspectorPointerLeave"
        @focusin="onInspectorFocusIn"
        @focusout="onInspectorFocusOut"
        @mousemove.stop
        @pointerdown.stop
      >
        <button
          ref="traceInspectorEl"
          type="button"
          class="signal-console__telemetry-trigger"
          :aria-label="t('signalConsole.traceInspectorLabel')"
          :aria-expanded="traceDrawerOpen"
          aria-controls="signal-trace-drawer"
          @click.stop="toggleTraceDrawer"
        >
          <span class="signal-console__telemetry-content" aria-hidden="true">
            <span class="signal-console__eyebrow">
              <span class="signal-console__live-dot" :data-tone="dotTone" />
              <span>{{ t('signalConsole.live') }}</span>
              <span class="signal-console__phase"
                >[{{ phaseLabel(snapshot.phase) }}]</span
              >
            </span>

            <span class="signal-console__telemetry">
              <span class="signal-console__telemetry-row">
                <span class="signal-console__telemetry-index">[01]</span>
                <span class="signal-console__telemetry-label">{{
                  t('signalConsole.terminal.inbound')
                }}</span>
                <span class="signal-console__telemetry-value">{{
                  inboundLine
                }}</span>
              </span>
              <span class="signal-console__telemetry-row is-target">
                <span class="signal-console__telemetry-index">[02]</span>
                <span class="signal-console__telemetry-label">{{
                  t('signalConsole.terminal.target')
                }}</span>
                <span class="signal-console__telemetry-value">{{
                  targetLine
                }}</span>
              </span>
              <span class="signal-console__telemetry-row is-more">
                <span class="signal-console__telemetry-index">[..]</span>
                <span class="signal-console__telemetry-label">{{
                  t('signalConsole.terminal.more')
                }}</span>
                <span class="signal-console__telemetry-value">{{
                  moreLine
                }}</span>
                <span class="signal-console__more-dots" aria-hidden="true"
                  >. . .</span
                >
              </span>
            </span>
          </span>
        </button>

        <Transition name="signal-trace-drawer">
          <div
            v-if="traceDrawerOpen"
            id="signal-trace-drawer"
            class="signal-console__trace-drawer"
            role="region"
            tabindex="0"
            :aria-label="t('signalConsole.traceInspectorLabel')"
          >
            <p class="signal-console__trace-drawer-title" aria-hidden="true">
              <span>{{ t('signalConsole.terminal.traceIndex') }}</span>
              <span>{{ recordsLabel }}</span>
            </p>
            <p class="sr-only">
              {{
                t('signalConsole.announce.traceCount', {
                  count: drawerTraces.length,
                })
              }}
            </p>

            <ol v-if="drawerTraces.length" class="signal-console__trace-list">
              <li
                v-for="trace in drawerTraces"
                :key="trace.id"
                class="signal-console__trace-record"
                :class="{
                  'is-focus': trace.id === focusedTrace?.id,
                  'is-complete': Boolean(trace.completedAt),
                  'is-pointer': trace.origin === 'pointer',
                }"
              >
                <p class="sr-only">{{ describeRecord(trace) }}</p>
                <p class="signal-console__trace-meta" aria-hidden="true">
                  <span>[{{ originToken(trace) }}]</span>
                  <span>{{ phaseLabel(trace.phase) }}</span>
                  <span
                    v-if="trace.completedAt"
                    class="signal-console__trace-latency"
                  >
                    {{ formatLatency(trace.latencyMs) }}
                  </span>
                </p>
                <p class="signal-console__trace-chain" aria-hidden="true">
                  <span class="signal-console__trace-source">{{
                    sourceLine(trace)
                  }}</span>
                  <span class="signal-console__trace-arrow" aria-hidden="true"
                    >→</span
                  >
                  <span class="signal-console__trace-hub">{{
                    trace.hubLabel || t('signalConsole.terminal.gateway')
                  }}</span>
                  <template
                    v-for="hop in trace.hops"
                    :key="`${trace.id}-${hop.modelId}`"
                  >
                    <span class="signal-console__trace-arrow" aria-hidden="true"
                      >→</span
                    >
                    <span
                      class="signal-console__trace-hop"
                      :data-state="hop.state"
                      >{{ hop.modelName }}</span
                    >
                  </template>
                  <template v-if="trace.completedAt">
                    <span class="signal-console__trace-arrow" aria-hidden="true"
                      >→</span
                    >
                    <span class="signal-console__trace-response"
                      >{{ t('signalConsole.terminal.response') }}
                      {{ formatLatency(trace.latencyMs) }}</span
                    >
                  </template>
                </p>
              </li>
            </ol>
            <p v-else class="signal-console__trace-empty">
              <span aria-hidden="true">{{
                t('signalConsole.terminal.empty')
              }}</span>
              <span class="sr-only">{{
                t('signalConsole.announce.empty')
              }}</span>
            </p>
          </div>
        </Transition>
      </section>

      <!-- An intentional clear field: this is reserved for the live Canvas hub and routes. -->
      <div class="signal-console__canvas-window" aria-hidden="true" />

      <!-- Lower deck: the ledger stays anchored so the map has room to breathe. -->
      <div class="signal-console__lower-deck" data-hero-map-exclude>
        <div class="signal-console__rule" aria-hidden="true">
          . . . . . . . . . . . . . . . .
        </div>

        <ul class="signal-console__capabilities">
          <li
            v-for="(capability, index) in SIGNAL_CAPABILITIES"
            :key="capability.id"
            class="signal-console__capability"
            :class="{ 'is-active': capability.id === phaseCapability }"
          >
            <span class="signal-console__capability-index" aria-hidden="true"
              >[{{ formatIndex(index + 1) }}]</span
            >
            <span class="signal-console__node" aria-hidden="true">
              {{ capability.id === phaseCapability ? '[+]' : '[ ]' }}
            </span>
            <span>
              <span class="signal-console__capability-title">{{
                t(capability.titleKey)
              }}</span>
              <span class="signal-console__capability-detail">{{
                t(capability.detailKey)
              }}</span>
            </span>
          </li>
        </ul>

        <div class="signal-console__baseline">
          <SignalDotMatrix
            compact
            :phase="snapshot.phase"
            :motion-paused="motionPaused"
            :active-capability="phaseCapability"
            :active-requests="snapshot.activeRequests ?? 0"
            :target-count="snapshot.targetCount ?? 0"
          />
          <div class="signal-console__baseline-readout">
            <p class="signal-console__origin" :title="countryTitle">
              <span class="signal-console__origin-label" aria-hidden="true">{{
                countryPrefix
              }}</span>
              <span class="signal-console__origin-value" aria-hidden="true">{{
                countryLine
              }}</span>
              <span class="sr-only">{{ countryTitle }}</span>
            </p>
            <SignalLatencyMeter
              :average-latency-ms="snapshot.averageLatencyMs"
              :tier="snapshot.latencyTier"
              :event-id="snapshot.latencyEventId"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- 移动端单行 Live Ticker（桌面端由完整 rail + baseline 承载，CSS 控制显隐） -->
    <div class="signal-console__ticker" aria-hidden="true">
      <span class="signal-console__ticker-dot" :data-tone="dotTone" />
      <span class="signal-console__ticker-demo">{{
        t('signalConsole.demo')
      }}</span>
      <span class="signal-console__ticker-phase">{{
        phaseLabel(snapshot.phase)
      }}</span>
      <span class="signal-console__ticker-sep" aria-hidden="true">·</span>
      <span class="signal-console__ticker-target">{{ tickerTarget }}</span>
      <span class="signal-console__ticker-latency">{{ tickerLatency }}</span>
    </div>

    <p class="sr-only">{{ screenReaderStatus }}</p>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import SignalDotMatrix from './SignalDotMatrix.vue'
import SignalLatencyMeter from './SignalLatencyMeter.vue'
import type { PublicLoadState } from '@/stores/app'
import { hasOpenModalDialog } from '@/utils/modalStack'
import {
  SIGNAL_CAPABILITIES,
  type SignalCapabilityId,
  type SignalConsolePhase,
  type SignalConsoleSnapshot,
  type SignalRequestTrace,
} from '@/constants/home/signalConsole'

const HOLD_OPEN_DELAY_MS = 650
const LEAVE_CLOSE_DELAY_MS = 100

const props = defineProps<{
  snapshot: SignalConsoleSnapshot
  systemPhase?: PublicLoadState
  motionPaused?: boolean
}>()

const { t, locale } = useI18n()
const traceHeadEl = ref<HTMLElement | null>(null)
const traceInspectorEl = ref<HTMLElement | null>(null)
const traceDrawerOpen = ref(false)
const traceDrawerPinned = ref(false)
const pointerWithinInspector = ref(false)
const focusWithinInspector = ref(false)
let traceOpenTimer: number | undefined
let leaveCloseTimer: number | undefined
let focusCheckTimer: number | undefined
// An explicit close holds until pointer and focus have both left, so the
// lingering hover or the trigger's own focus cannot re-arm the auto-open.
let traceDrawerDismissed = false
let restoringFocus = false

const dotTone = computed<'success' | 'warning' | 'danger'>(() => {
  if (props.systemPhase === 'error') return 'danger'
  if (props.systemPhase === 'degraded') return 'warning'
  return 'success'
})

const formatIndex = (index: number) =>
  String(Math.max(0, index)).padStart(2, '0')

const phaseLabel = (phase: SignalConsolePhase) =>
  phase.replace('_', ' ').toUpperCase()

const phaseCapability = computed<SignalCapabilityId>(() => {
  switch (props.snapshot.phase) {
    case 'gather':
    case 'hub_hold':
      return 'access'
    case 'route':
      return 'observe'
    case 'respond':
    case 'settle':
      return 'billing'
    case 'idle':
    default:
      return 'governance'
  }
})

const allTraces = computed(() => props.snapshot.traces ?? [])
const activeTraces = computed(() =>
  allTraces.value.filter((trace) => !trace.completedAt)
)
const recentTraces = computed(() =>
  allTraces.value
    .filter((trace) => Boolean(trace.completedAt))
    .sort((left, right) => (right.completedAt ?? 0) - (left.completedAt ?? 0))
    .slice(0, 4)
)
const drawerTraces = computed(() => [
  ...activeTraces.value,
  ...recentTraces.value,
])

const focusedTrace = computed(() => {
  const traces = allTraces.value
  const focused = props.snapshot.focusRequestId

  return (
    (focused ? traces.find((trace) => trace.id === focused) : undefined) ??
    activeTraces.value.find((trace) => trace.origin === 'pointer') ??
    activeTraces.value[0] ??
    recentTraces.value[0]
  )
})

const countryCodes = computed(() => {
  const trace = focusedTrace.value
  if (!trace) return []

  return [
    ...new Set(
      trace.sources
        .map((source) => source.country)
        .filter((country): country is string => Boolean(country))
    ),
  ]
})

const listFormat = computed(
  () => new Intl.ListFormat(locale.value, { type: 'conjunction' })
)

const countryLine = computed(() =>
  summarizeChain(countryCodes.value, t('signalConsole.terminal.global'))
)
const countryPrefix = computed(() =>
  t(
    activeTraces.value.length
      ? 'signalConsole.terminal.from'
      : 'signalConsole.terminal.last'
  )
)
const countryTitle = computed(() => {
  if (!countryCodes.value.length) return t('signalConsole.announce.noCountry')
  return t(
    activeTraces.value.length
      ? 'signalConsole.announce.activeCountry'
      : 'signalConsole.announce.lastCountry',
    { countries: listFormat.value.format(countryCodes.value) }
  )
})

const sourceLabels = (trace: SignalRequestTrace) =>
  trace.sources.map((source) => source.label).filter(Boolean)

const modelNames = (trace: SignalRequestTrace) =>
  trace.hops.map((hop) => hop.modelName).filter(Boolean)

function sourceLine(trace: SignalRequestTrace) {
  const labels = sourceLabels(trace)
  if (labels.length) return labels.join(' + ')
  if (trace.sourceCount > 0)
    return t('signalConsole.terminal.sources', {
      count: formatIndex(trace.sourceCount),
    })
  return t('signalConsole.terminal.edgeSource')
}

/* One-line rows (telemetry, origin, mobile ticker) show the first item and a
   count so a long chain never ends in a mid-word ellipsis; the trace drawer,
   the origin title and the screen-reader status keep the full list. */
function summarizeChain(items: string[], fallback: string) {
  if (!items.length) return fallback
  if (items.length === 1) return items[0]
  return `${items[0]} +${items.length - 1}`
}

function targetSummary(trace: SignalRequestTrace) {
  return summarizeChain(modelNames(trace), t('signalConsole.terminal.gateway'))
}

function formatLatency(latency?: number) {
  return typeof latency === 'number'
    ? `${Math.round(latency)}MS`
    : t('signalConsole.terminal.pending')
}

const terminalPair = (left: string, right: string) => `${left} // ${right}`

const originToken = (trace: SignalRequestTrace) =>
  t(
    trace.origin === 'pointer'
      ? 'signalConsole.terminal.pointer'
      : 'signalConsole.terminal.auto'
  )

const recordsLabel = computed(() =>
  t('signalConsole.terminal.records', {
    count: formatIndex(drawerTraces.value.length),
  })
)

const inboundLine = computed(() => {
  const trace = focusedTrace.value
  if (trace) {
    const sources = summarizeChain(sourceLabels(trace), sourceLine(trace))
    return terminalPair(sources, phaseLabel(trace.phase))
  }

  const sourceCount = props.snapshot.sourceCount ?? 0
  const standby = t('signalConsole.terminal.standby')
  return sourceCount > 0
    ? terminalPair(
        t('signalConsole.terminal.sources', {
          count: formatIndex(sourceCount),
        }),
        standby
      )
    : terminalPair(t('signalConsole.terminal.edgeReady'), standby)
})

const targetLine = computed(() => {
  const trace = focusedTrace.value
  if (trace)
    return terminalPair(targetSummary(trace), formatLatency(trace.latencyMs))

  const { modelName, latencyMs, targetCount = 0 } = props.snapshot
  if (modelName) return terminalPair(modelName, formatLatency(latencyMs))
  if (targetCount > 0)
    return terminalPair(
      t('signalConsole.terminal.selecting'),
      t('signalConsole.terminal.nodes', { count: formatIndex(targetCount) })
    )
  return terminalPair(
    t('signalConsole.terminal.gatewayWarm'),
    t('signalConsole.terminal.ready')
  )
})

const moreLine = computed(() => {
  if (traceDrawerOpen.value)
    return terminalPair(
      t('signalConsole.terminal.traceIndex'),
      recordsLabel.value
    )
  const traceCount = drawerTraces.value.length
  const hold = t('signalConsole.terminal.hold')
  return traceCount
    ? terminalPair(
        hold,
        t('signalConsole.terminal.traces', { count: formatIndex(traceCount) })
      )
    : terminalPair(hold, t('signalConsole.terminal.traceIndex'))
})

/** One localized sentence per trace for screen readers; the visual terminal
 *  rows stay aria-hidden. */
function describeTrace(trace: SignalRequestTrace) {
  const sources = sourceLabels(trace)
  const models = modelNames(trace)
  const latency = trace.latencyMs
  return t('signalConsole.announce.route', {
    source: sources.length
      ? listFormat.value.format(sources)
      : t('signalConsole.announce.edgeSource'),
    target: models.length
      ? listFormat.value.format(models)
      : t('signalConsole.announce.pendingTarget'),
    phase: t(`signalConsole.phases.${trace.phase}`),
    latency:
      typeof latency === 'number'
        ? t('signalConsole.latency.measured', { ms: Math.round(latency) })
        : t('signalConsole.latency.pending'),
  })
}

function describeRecord(trace: SignalRequestTrace) {
  const origin = t(
    trace.origin === 'pointer'
      ? 'signalConsole.announce.pointer'
      : 'signalConsole.announce.auto'
  )
  return t('signalConsole.announce.record', {
    origin,
    trace: describeTrace(trace),
  })
}

const screenReaderStatus = computed(() => {
  const trace = focusedTrace.value
  if (!trace) return t('signalConsole.a11yIdle')
  return t('signalConsole.announce.status', { trace: describeTrace(trace) })
})

// 移动端 ticker：目标行（模型链或待命）+ 当前延迟
const tickerTarget = computed(() => {
  const trace = focusedTrace.value
  if (trace) return targetSummary(trace)
  return props.snapshot.modelName ?? t('signalConsole.terminal.gatewayReady')
})

const tickerLatency = computed(() => {
  const latency = focusedTrace.value?.latencyMs ?? props.snapshot.latencyMs
  return typeof latency === 'number' ? `${Math.round(latency)}ms` : '--'
})

function clearTraceOpenTimer() {
  if (!traceOpenTimer) return
  window.clearTimeout(traceOpenTimer)
  traceOpenTimer = undefined
}

function clearLeaveCloseTimer() {
  if (!leaveCloseTimer) return
  window.clearTimeout(leaveCloseTimer)
  leaveCloseTimer = undefined
}

function syncTraceDrawer() {
  const shouldRemainOpen =
    pointerWithinInspector.value || focusWithinInspector.value
  if (!shouldRemainOpen) {
    clearTraceOpenTimer()
    if (!traceDrawerPinned.value) {
      traceDrawerOpen.value = false
      traceDrawerDismissed = false
    }
    return
  }

  if (traceDrawerOpen.value || traceOpenTimer || traceDrawerDismissed) return
  traceOpenTimer = window.setTimeout(() => {
    traceOpenTimer = undefined
    if (pointerWithinInspector.value || focusWithinInspector.value)
      traceDrawerOpen.value = true
  }, HOLD_OPEN_DELAY_MS)
}

function onInspectorPointerEnter() {
  // A new hover visit is a fresh request, even if focus stayed on the trigger.
  clearLeaveCloseTimer()
  traceDrawerDismissed = false
  pointerWithinInspector.value = true
  syncTraceDrawer()
}

function onInspectorPointerLeave() {
  clearLeaveCloseTimer()
  if (traceDrawerPinned.value || !traceDrawerOpen.value) {
    pointerWithinInspector.value = false
    syncTraceDrawer()
    return
  }
  leaveCloseTimer = window.setTimeout(() => {
    leaveCloseTimer = undefined
    pointerWithinInspector.value = false
    syncTraceDrawer()
  }, LEAVE_CLOSE_DELAY_MS)
}

function restoreInspectorFocus() {
  const button = traceInspectorEl.value
  if (!button) return
  restoringFocus = true
  try {
    button.focus()
  } finally {
    restoringFocus = false
  }
}

function onInspectorFocusIn() {
  // Programmatic focus return after closing the drawer must update
  // focusWithinInspector without clearing traceDrawerDismissed.
  if (restoringFocus) {
    focusWithinInspector.value = true
    return
  }
  // Focus arriving from outside is a fresh keyboard visit, even while the
  // pointer still rests on the head.
  if (!focusWithinInspector.value) traceDrawerDismissed = false
  focusWithinInspector.value = true
  syncTraceDrawer()
}

function onInspectorFocusOut() {
  if (focusCheckTimer) window.clearTimeout(focusCheckTimer)
  focusCheckTimer = window.setTimeout(() => {
    focusCheckTimer = undefined
    // The scrollable drawer belongs to the inspector too; checking only the
    // trigger would close the drawer as soon as focus moved into it.
    const active = document.activeElement
    const inside = Boolean(traceHeadEl.value?.contains(active))
    focusWithinInspector.value = inside
    if (
      !inside &&
      traceDrawerPinned.value &&
      active instanceof HTMLElement &&
      active !== document.body &&
      active !== document.documentElement
    ) {
      traceDrawerPinned.value = false
    }
    syncTraceDrawer()
  }, 0)
}

function closeTraceDrawer(restoreFocus = true) {
  const hadFocusInside =
    focusWithinInspector.value ||
    Boolean(traceHeadEl.value?.contains(document.activeElement))
  clearTraceOpenTimer()
  clearLeaveCloseTimer()
  traceDrawerPinned.value = false
  traceDrawerOpen.value = false
  traceDrawerDismissed = true
  if (restoreFocus && hadFocusInside) nextTick(restoreInspectorFocus)
}

function toggleTraceDrawer() {
  clearTraceOpenTimer()
  clearLeaveCloseTimer()
  if (traceDrawerOpen.value) {
    closeTraceDrawer(true)
    return
  }
  traceDrawerOpen.value = true
  traceDrawerPinned.value = true
  traceDrawerDismissed = false
}

function onDocumentPointerDown(event: Event) {
  if (event instanceof PointerEvent && event.button > 0) return
  if (!traceDrawerOpen.value || !traceDrawerPinned.value) return
  const target = event.target
  if (target instanceof Node && traceHeadEl.value?.contains(target)) return
  closeTraceDrawer(false)
  traceDrawerDismissed = focusWithinInspector.value
}

function onDocumentKeydown(event: KeyboardEvent) {
  if (event.defaultPrevented || hasOpenModalDialog()) return
  if (event.key !== 'Escape' || !traceDrawerOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  closeTraceDrawer(true)
}

onMounted(() => {
  document.addEventListener('pointerdown', onDocumentPointerDown, {
    passive: true,
  })
  document.addEventListener('keydown', onDocumentKeydown)
})

onBeforeUnmount(() => {
  clearTraceOpenTimer()
  clearLeaveCloseTimer()
  if (focusCheckTimer) window.clearTimeout(focusCheckTimer)
  document.removeEventListener('pointerdown', onDocumentPointerDown)
  document.removeEventListener('keydown', onDocumentKeydown)
})
</script>
