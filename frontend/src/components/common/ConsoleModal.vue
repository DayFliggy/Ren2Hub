<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { X } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

import {
  closeModalDialog,
  isTopmostModalDialog,
  lockBodyScroll,
  openModalDialog,
  unlockBodyScroll,
} from '@/utils/modalStack'
import { containsWithFloatingPanels, tabbableElements } from '@/utils/focusable'

const props = withDefaults(
  defineProps<{
    open: boolean
    title?: string
    subtitle?: string
    ariaLabel?: string
    /** Describes the dialog when its text is in the default slot. */
    ariaDescribedby?: string
    size?: 'sm' | 'md' | 'lg' | 'xl' | 'wide' | 'nav'
    closeDisabled?: boolean
    presentation?: 'modal' | 'drawer'
    drawerSide?: 'left' | 'right'
    /** Overrides the shared --z-modal layer, e.g. a proof above a form. */
    zIndex?: number
    /** Draws a subtle divider below the header; drawers default to true. */
    headerBorder?: boolean
    /** Draws a subtle divider and tonal strip above the footer; drawers default to true. */
    footerBorder?: boolean
    /** Shows the top-right close icon button in the default header. */
    showCloseButton?: boolean
    /** Accessible label override for the close icon button. */
    closeLabel?: string
  }>(),
  {
    title: '',
    subtitle: '',
    ariaLabel: '',
    ariaDescribedby: '',
    size: 'md',
    closeDisabled: false,
    presentation: 'modal',
    drawerSide: 'right',
    zIndex: undefined,
    headerBorder: undefined,
    footerBorder: undefined,
    showCloseButton: true,
    closeLabel: '',
  }
)

const { t } = useI18n()

const resolvedHeaderBorder = computed(
  () => props.headerBorder ?? props.presentation === 'drawer'
)
const resolvedFooterBorder = computed(
  () => props.footerBorder ?? props.presentation === 'drawer'
)

const emit = defineEmits<{
  close: []
}>()

const widths = {
  sm: 'max-w-sm',
  md: 'max-w-md',
  lg: 'max-w-2xl',
  xl: 'max-w-4xl',
  wide: 'max-w-5xl',
  nav: 'max-w-[min(22rem,calc(100vw-24px))]',
}

const titleId = useId()
const subtitleId = useId()
const stackEntry = Symbol('ConsoleModal')
const panel = ref<HTMLElement | null>(null)
const viewportHeight = ref<number | null>(null)
let previouslyFocused: HTMLElement | null = null

function syncViewportHeight() {
  viewportHeight.value = window.visualViewport
    ? Math.round(window.visualViewport.height)
    : null
}

function focusableEls(): HTMLElement[] {
  return panel.value ? tabbableElements(panel.value) : []
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing || !props.open || !isTopmostModalDialog(stackEntry)) return
  if (e.key === 'Escape') {
    // A menu or picker inside the dialog already used this Escape to close
    // itself.
    if (e.defaultPrevented) return
    e.preventDefault()
    requestClose()
    return
  }
  if (e.key === 'Tab') {
    // A picker inside the dialog already moved focus for this Tab.
    if (e.defaultPrevented) return
    // Trap focus within the dialog.
    const els = focusableEls()
    if (els.length === 0) {
      e.preventDefault()
      panel.value?.focus()
      return
    }
    const first = els[0]
    const last = els[els.length - 1]
    const active = document.activeElement as HTMLElement
    // A picker panel opened from this dialog handles its own Tab boundary.
    const inside =
      !!panel.value && containsWithFloatingPanels(panel.value, active)
    if (inside && !panel.value?.contains(active)) return
    if (e.shiftKey && (active === first || !inside)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && active === last) {
      e.preventDefault()
      first.focus()
    }
  }
}

function requestClose(): void {
  if (!props.closeDisabled) emit('close')
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      lockBodyScroll(stackEntry)
      openModalDialog(stackEntry)
      previouslyFocused = document.activeElement as HTMLElement | null
      syncViewportHeight()
      window.addEventListener('keydown', onKeydown)
      window.visualViewport?.addEventListener('resize', syncViewportHeight)
      // Move focus into the dialog once it has rendered, preferring content controls over the close button.
      nextTick(() => {
        const els = focusableEls()
        const preferred =
          els.find((el) => !el.hasAttribute('data-modal-close')) ?? els[0]
        ;(preferred ?? panel.value)?.focus()
      })
    } else {
      closeModalDialog(stackEntry)
      unlockBodyScroll(stackEntry)
      window.removeEventListener('keydown', onKeydown)
      window.visualViewport?.removeEventListener('resize', syncViewportHeight)
      viewportHeight.value = null
      const restoreTarget = previouslyFocused
      previouslyFocused = null
      nextTick(() => restoreTarget?.isConnected && restoreTarget.focus())
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  closeModalDialog(stackEntry)
  unlockBodyScroll(stackEntry)
  window.removeEventListener('keydown', onKeydown)
  window.visualViewport?.removeEventListener('resize', syncViewportHeight)
  const restoreTarget = previouslyFocused
  previouslyFocused = null
  nextTick(() => restoreTarget?.isConnected && restoreTarget.focus())
})
</script>

<template>
  <Teleport to="body">
    <Transition name="modal">
      <div
        v-if="open"
        class="fixed inset-0 flex"
        :style="{ zIndex: zIndex ?? 'var(--z-modal)' }"
        :class="
          presentation === 'drawer'
            ? [
                'items-stretch',
                drawerSide === 'left' ? 'justify-start' : 'justify-end',
              ]
            : 'items-center justify-center p-4'
        "
        :data-drawer-side="presentation === 'drawer' ? drawerSide : undefined"
        role="dialog"
        aria-modal="true"
        :aria-labelledby="title ? titleId : undefined"
        :aria-label="!title ? ariaLabel || undefined : undefined"
        :aria-describedby="subtitle ? subtitleId : ariaDescribedby || undefined"
      >
        <div
          class="absolute inset-0 backdrop-blur-[4px] sm:backdrop-blur-md"
          :style="{ background: 'var(--drawer-backdrop)' }"
          @click="requestClose"
        />
        <div
          ref="panel"
          tabindex="-1"
          class="pencil-surface-strong relative flex max-h-[calc(var(--modal-vh,100dvh)-2rem)] w-full flex-col border border-[var(--border-subtle)] bg-[var(--surface-solid)] texture-paper focus:outline-hidden"
          data-handdrawn="modal"
          :style="{
            borderRadius: 'var(--shape-overlay)',
            boxShadow: 'var(--overlay-shadow)',
            '--modal-vh': viewportHeight ? `${viewportHeight}px` : undefined,
          }"
          :class="[
            widths[size],
            presentation === 'drawer'
              ? 'console-drawer-panel'
              : 'animate-scale-in',
          ]"
        >
          <!-- Decorative gold-line top accent (centered modals only) -->
          <div
            v-if="presentation !== 'drawer'"
            class="shrink-0 h-px w-full"
            style="
              background: linear-gradient(
                90deg,
                transparent 10%,
                var(--dec-gold-line) 40%,
                var(--dec-gold-line) 60%,
                transparent 90%
              );
            "
            aria-hidden="true"
          />
          <header
            v-if="title || subtitle || $slots.header"
            class="shrink-0 px-6 pt-5 text-left"
            :class="
              resolvedHeaderBorder
                ? 'border-b border-[var(--border-subtle)] pb-4'
                : 'pb-3'
            "
          >
            <slot
              name="header"
              :title-id="titleId"
              :subtitle-id="subtitleId"
              :close="requestClose"
            >
              <div :class="showCloseButton ? 'pr-10' : ''">
                <h2
                  :id="titleId"
                  class="display-title text-lg font-semibold tracking-tight text-[var(--text-primary)]"
                >
                  {{ title }}
                </h2>
                <p
                  v-if="subtitle"
                  :id="subtitleId"
                  class="mt-1 text-sm text-[var(--text-tertiary)]"
                >
                  {{ subtitle }}
                </p>
              </div>
            </slot>
          </header>
          <div
            v-if="$slots.default"
            class="subtle-scroll min-h-0 overflow-y-auto overscroll-contain px-6 py-4"
            :class="{
              'flex-1 py-5': presentation === 'drawer',
              'console-drawer-scroll': presentation === 'drawer',
            }"
          >
            <slot />
          </div>
          <footer
            v-if="$slots.footer"
            class="shrink-0 px-6"
            :class="[
              resolvedFooterBorder
                ? 'border-t border-[var(--border-subtle)] bg-[var(--surface-muted)] py-4'
                : 'pb-5 pt-3',
              resolvedFooterBorder && presentation !== 'drawer'
                ? 'rounded-b-[inherit]'
                : '',
            ]"
          >
            <slot name="footer" />
          </footer>
          <button
            v-if="showCloseButton && (title || subtitle) && !$slots.header"
            type="button"
            data-modal-close
            :disabled="closeDisabled"
            :aria-label="closeLabel || t('common.closeDialog')"
            class="focus-ring absolute right-3 top-3 inline-flex h-11 w-11 items-center justify-center rounded-lg text-[var(--text-tertiary)] transition-colors hover:bg-[var(--state-hover-layer)] hover:text-[var(--text-primary)] disabled:cursor-not-allowed disabled:opacity-40 lg:right-4 lg:top-4 lg:h-8 lg:w-8"
            @click="requestClose"
          >
            <X :size="16" aria-hidden="true" />
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.console-drawer-panel[data-handdrawn='modal'] {
  height: 100dvh;
  max-height: 100dvh;
  border-radius: 0 !important;
}
.console-drawer-panel {
  padding-block: env(safe-area-inset-top) env(safe-area-inset-bottom);
}
.console-drawer-scroll {
  overflow-anchor: none;
}
.modal-enter-active .console-drawer-panel,
.modal-leave-active .console-drawer-panel {
  transition: transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
}
.modal-enter-from [data-handdrawn='modal'].console-drawer-panel,
.modal-leave-to [data-handdrawn='modal'].console-drawer-panel {
  transform: translateX(100%);
}
.modal-enter-from[data-drawer-side='left'] .console-drawer-panel,
.modal-leave-to[data-drawer-side='left'] .console-drawer-panel {
  transform: translateX(-100%);
}
html.dark .pencil-surface-strong[data-handdrawn='modal'] {
  background: var(--surface-overlay);
  background-image: none;
  backdrop-filter: none;
}
@media (max-width: 639px) {
  [data-handdrawn='modal']:not(.console-drawer-panel) {
    max-height: calc(
      var(--modal-vh, 100dvh) - 2rem - env(safe-area-inset-top) -
        env(safe-area-inset-bottom)
    );
  }
}
@media (prefers-reduced-motion: reduce) {
  .modal-enter-active,
  .modal-leave-active,
  .modal-enter-active .console-drawer-panel,
  .modal-leave-active .console-drawer-panel {
    transition: none;
  }
}
.modal-enter-active,
.modal-leave-active {
  transition: opacity 0.2s ease;
}
.modal-enter-from,
.modal-leave-to {
  opacity: 0;
}
</style>
