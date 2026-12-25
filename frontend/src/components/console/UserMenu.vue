<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useToast } from '@/composables/useToast'
import { formatQuota } from '@/utils/format'

const { t } = useI18n()
const router = useRouter()
const app = useAppStore()
const auth = useAuthStore()
const toast = useToast()

const showWallet = computed(() =>
  app.isSidebarModuleEnabled('personal', 'topup')
)
const showSecurity = computed(() =>
  app.isSidebarModuleEnabled('personal', 'security')
)

const open = ref(false)
const root = ref<HTMLElement | null>(null)

const initial = computed(() =>
  (auth.user?.display_name || auth.user?.username || 'U')
    .slice(0, 1)
    .toUpperCase()
)

async function logout() {
  await auth.logout()
  open.value = false
  toast.info(t('common.signedOut'))
  router.push({ name: 'sign-in' })
}

function goto(routeName: string) {
  open.value = false
  router.push({ name: routeName })
}

function onClickOutside(e: MouseEvent) {
  if (root.value && !root.value.contains(e.target as Node)) open.value = false
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') open.value = false
}

onMounted(() => {
  document.addEventListener('click', onClickOutside)
  document.addEventListener('keydown', onKeydown)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onClickOutside)
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div ref="root" class="relative">
    <button
      type="button"
      data-user-menu-trigger
      class="flex h-11 w-11 items-center justify-center rounded-full text-sm font-bold transition-shadow hover:ring-2 hover:ring-[var(--border-strong)] focus-ring"
      style="background: var(--accent-soft); color: var(--accent-text)"
      :aria-label="t('nav.profile')"
      aria-haspopup="menu"
      :aria-expanded="open"
      @click="open = !open"
    >
      {{ initial }}
    </button>

    <div
      v-if="open"
      class="user-menu-panel absolute right-0 top-full z-[var(--z-popover)] mt-1 w-56 rounded-2xl border border-[var(--overlay-border)] bg-[var(--surface-overlay)] animate-scale-in"
      data-handdrawn="menu"
    >
      <button
        v-if="showWallet"
        type="button"
        class="group flex min-h-11 w-full items-center justify-between rounded-none px-4 py-2.5 text-left text-sm font-normal transition-colors hover:bg-[var(--accent-soft)]"
        data-user-menu-item
        data-prefetch-route="wallet"
        @click="goto('wallet')"
      >
        <span
          class="text-[var(--text-secondary)] transition-colors group-hover:text-[var(--accent-text)]"
        >
          {{ t('nav.balance') }}
        </span>
        <span
          class="text-[var(--text-primary)] transition-colors group-hover:text-[var(--accent-text)]"
        >
          {{ formatQuota(auth.user?.quota ?? 0) }}
        </span>
      </button>
      <button
        type="button"
        class="block min-h-11 w-full rounded-none px-4 py-2 text-left text-sm text-[var(--text-primary)] transition-colors hover:bg-[var(--surface-muted)]"
        data-user-menu-item
        data-prefetch-route="profile"
        @click="goto('profile')"
      >
        {{ t('profile.title') }}
      </button>
      <button
        v-if="showSecurity"
        type="button"
        class="block min-h-11 w-full rounded-none px-4 py-2 text-left text-sm text-[var(--text-primary)] transition-colors hover:bg-[var(--surface-muted)]"
        data-user-menu-item
        data-prefetch-route="security"
        @click="goto('security')"
      >
        {{ t('nav.securityAccess') }}
      </button>
      <div class="mx-3 my-1 h-px bg-[var(--border-subtle)]" />
      <button
        type="button"
        class="block min-h-11 w-full rounded-none px-4 py-2.5 text-left text-sm font-normal transition-colors hover:bg-[var(--status-danger-soft)]"
        style="color: var(--status-danger-text)"
        data-user-menu-item
        @click="logout"
      >
        {{ t('common.logout') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.user-menu-panel {
  max-width: calc(100vw - 24px);
  max-height: calc(100dvh - 5rem - env(safe-area-inset-top));
  overflow-y: auto;
  overscroll-behavior: contain;
}
</style>
