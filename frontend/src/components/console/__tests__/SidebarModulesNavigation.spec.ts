import { defineComponent, type Component } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'

import { httpTransport, publicHttpTransport } from '@/api/httpTransport'
import { parsePublicStatus } from '@/api/public'
import type { HttpMethod, RequestOptions } from '@/api/transport'
import type { ApiResponse } from '@/api/types'
import CommandPaletteModal from '@/components/console/CommandPaletteModal.vue'
import ConsoleMobileNavDrawer from '@/components/console/ConsoleMobileNavDrawer.vue'
import ConsoleSidebar from '@/components/console/ConsoleSidebar.vue'
import { consoleNavGroups } from '@/constants/navigation/consoleNav'
import { useSystemSettings } from '@/composables/useSystemSettings'
import i18n, { loadMessageDomain } from '@/i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const EmptyRoute = defineComponent({ template: '<div />' })
const originalCSS = globalThis.CSS

afterEach(() => {
  vi.restoreAllMocks()
  globalThis.CSS = originalCSS
})

async function mountNavigation(
  navigation: Component,
  props = {},
  sidebarModules = '{"admin":{"enabled":true,"channel":false}}'
) {
  const pinia = createPinia()
  setActivePinia(pinia)
  // An administrator without ticket:read, so the ticket queue stays idle.
  useAuthStore().persist({
    id: 2,
    username: 'admin',
    display_name: 'Admin',
    email: 'admin@example.com',
    role: 10,
    status: 1,
    quota: 0,
    used_quota: 0,
    request_count: 0,
    permissions: { admin_permissions: { channel: { read: true } } },
  })
  // controller/misc.go publishes the stored option text as is.
  useAppStore().status = parsePublicStatus({
    frontend_capabilities: { admin: 'live', logs: 'live', api_tokens: 'live' },
    SidebarModulesAdmin: sidebarModules,
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', name: 'dashboard', component: EmptyRoute },
      { path: '/activity', name: 'activity', component: EmptyRoute },
      ...consoleNavGroups
        .flatMap((group) => group.items)
        .filter((item) => item.route)
        .map((item) => ({
          path: `/console/${String(item.route)}`,
          name: item.route,
          component: EmptyRoute,
        })),
    ],
  })
  await router.push('/console/users')
  await router.isReady()
  return mount(navigation, {
    props:
      navigation === ConsoleMobileNavDrawer ? { open: true, ...props } : props,
    global: {
      plugins: [router, i18n, pinia],
      stubs: { teleport: navigation === ConsoleMobileNavDrawer },
    },
  })
}

describe('SidebarModulesAdmin in the console navigation', () => {
  it('uses the configured docs URL in the sidebar and disables an unset entry', async () => {
    await loadMessageDomain('console')
    const view = await mountNavigation(ConsoleSidebar)
    const app = useAppStore()
    expect(view.get('[data-console-tool="docs"]').element.tagName).toBe(
      'BUTTON'
    )
    expect(
      view.get('[data-console-tool="docs"]').attributes('disabled')
    ).toBeDefined()
    app.status.docs_link = '/documentation'
    await flushPromises()
    const link = view.get('[data-console-tool="docs"]')
    expect(link.element.tagName).toBe('A')
    expect(link.attributes('href')).toBe(
      new URL('/documentation', location.origin).href
    )
    expect(link.attributes('rel')).toBe('noopener noreferrer')
    app.status.HeaderNavModules = '{"docs":false}'
    await flushPromises()
    expect(
      view.get('[data-console-tool="docs"]').attributes('href')
    ).toBeUndefined()
    expect(
      view.get('[data-console-tool="docs"]').attributes('disabled')
    ).toBeDefined()
    view.unmount()
  })

  it.each([
    ['sidebar', ConsoleSidebar, {}],
    ['mobile drawer', ConsoleMobileNavDrawer, { open: true }],
    ['command palette', CommandPaletteModal, { open: true }],
  ])(
    'keeps the mounted %s current when pre-save status reads finish last',
    async (_, navigation, props) => {
      vi.stubGlobal('CSS', { escape: (value: string) => value })
      await loadMessageDomain('console')
      const wrapper = await mountNavigation(navigation, props, '{}')
      const app = useAppStore()
      const settings = useSystemSettings()
      const hasChannel = () =>
        navigation === CommandPaletteModal
          ? [...document.body.querySelectorAll('[role="option"]')].some(
              (option) =>
                option.textContent?.trim() ===
                i18n.global.t('nav.channelManagement')
            )
          : wrapper
              .find('[data-console-nav-item="channel-management"]')
              .exists()
      expect(hasChannel()).toBe(true)
      expect(app.showPricing).toBe(true)
      const options: Record<string, string> = {
        HeaderNavModules: '{"pricing":true}',
        SidebarModulesAdmin: '{}',
      }
      const finishStatusReads: Array<() => void> = []
      const pending: Array<Promise<unknown>> = []
      const statusRequest = vi
        .spyOn(publicHttpTransport, 'request')
        .mockImplementation(<T>(method: HttpMethod, url: string) => {
          expect([method, url]).toEqual(['GET', '/api/status'])
          // Capture at request time, as a pre-save HTTP response would.
          const snapshot = { ...app.status, ...options }
          return new Promise<ApiResponse<T>>((resolve) => {
            finishStatusReads.push(() =>
              resolve({ success: true, data: snapshot as T })
            )
          })
        })
      const optionRequest = vi
        .spyOn(httpTransport, 'request')
        .mockImplementation(
          async <T>(
            method: HttpMethod,
            url: string,
            request?: RequestOptions
          ) => {
            expect(url).toBe('/api/option/')
            if (method === 'PUT') {
              const { key, value } = request?.data as {
                key: string
                value: string
              }
              options[key] = value
              return { success: true, data: null as T }
            }
            expect(method).toBe('GET')
            return {
              success: true,
              data: Object.entries(options).map(([key, value]) => ({
                key,
                value,
              })) as T,
            }
          }
        )
      expect(await settings.load(true)).toBe(true)

      try {
        const older = app.refreshStatus()
        pending.push(older)
        expect(statusRequest).toHaveBeenCalledTimes(1)
        const saving = settings.saveOptions({
          HeaderNavModules: '{"pricing":false}',
          SidebarModulesAdmin: '{"admin":{"channel":false}}',
        })
        pending.push(saving)
        await flushPromises()
        expect(
          optionRequest.mock.calls.filter(([method]) => method === 'PUT')
        ).toHaveLength(2)
        expect(statusRequest).toHaveBeenCalledTimes(2)
        finishStatusReads[1]!()
        expect(await saving).toBe(true)
        await flushPromises()
        expect(app.showPricing).toBe(false)
        expect(hasChannel()).toBe(false)

        // A later route refresh must not rejoin the still-pending old GET
        // and give its stale payload a newer store request number.
        const latest = app.refreshStatus()
        pending.push(latest)
        expect(statusRequest).toHaveBeenCalledTimes(3)
        finishStatusReads[2]!()
        await latest
        finishStatusReads[0]!()
        await older
        await flushPromises()
        expect(app.showPricing).toBe(false)
        expect(hasChannel()).toBe(false)
      } finally {
        for (const finish of finishStatusReads) finish()
        await Promise.allSettled(pending)
        wrapper.unmount()
      }
    }
  )
  it.each([
    ['sidebar', ConsoleSidebar],
    ['mobile drawer', ConsoleMobileNavDrawer],
  ])('hides a module the option turns off in the %s', async (_, navigation) => {
    await loadMessageDomain('console')
    const wrapper = await mountNavigation(navigation)
    const item = (name: string) =>
      wrapper.find(`[data-console-nav-item="${name}"]`).exists()

    expect(item('channel-management')).toBe(false)
    expect(item('user-management')).toBe(true)
    expect(item('keys')).toBe(true)
    wrapper.unmount()
  })

  it('hides the same module in the command palette', async () => {
    vi.stubGlobal('CSS', { escape: (value: string) => value })
    await loadMessageDomain('console')
    const wrapper = await mountNavigation(CommandPaletteModal, { open: true })
    await flushPromises()
    // ConsoleModal teleports the list to the document body.
    const labels = [...document.body.querySelectorAll('[role="option"]')].map(
      (option) => option.textContent?.trim()
    )

    expect(labels).toContain(i18n.global.t('nav.userManagement'))
    expect(labels).not.toContain(i18n.global.t('nav.channelManagement'))
    expect(
      document.body.querySelectorAll('[role="group"]').length
    ).toBeGreaterThan(0)
    wrapper.unmount()
  })

  it('toggles sidebar collapse with Ctrl/Cmd+B unless typing in an input', async () => {
    await loadMessageDomain('console')
    localStorage.setItem('ren2hub_sidebar_collapsed', 'false')
    const wrapper = await mountNavigation(ConsoleSidebar)
    try {
      expect(wrapper.vm.collapsed).toBe(false)
      document.dispatchEvent(
        new KeyboardEvent('keydown', {
          key: 'b',
          ctrlKey: true,
          bubbles: true,
          cancelable: true,
        })
      )
      await flushPromises()
      expect(wrapper.vm.collapsed).toBe(true)

      const input = document.createElement('input')
      document.body.appendChild(input)
      try {
        input.dispatchEvent(
          new KeyboardEvent('keydown', {
            key: 'b',
            metaKey: true,
            bubbles: true,
            cancelable: true,
          })
        )
        await flushPromises()
        expect(wrapper.vm.collapsed).toBe(true)
      } finally {
        input.remove()
      }
    } finally {
      wrapper.unmount()
    }
  })

  it('shows a themed tooltip and preserves accessible name when collapsed', async () => {
    await loadMessageDomain('console')
    localStorage.setItem('ren2hub_sidebar_collapsed', 'true')
    const wrapper = await mountNavigation(ConsoleSidebar)
    try {
      const navItem = wrapper.get('[data-console-nav-item="keys"]')
      expect(navItem.attributes('aria-label')).toBe(i18n.global.t('nav.keys'))
      await navItem.trigger('pointerenter')
      await flushPromises()
      const tooltip = document.body.querySelector(
        '[data-sidebar-collapsed-tooltip]'
      )
      expect(tooltip?.textContent?.trim()).toBe(i18n.global.t('nav.keys'))

      for (const event of [
        new KeyboardEvent('keydown', { key: 'Escape' }),
        new Event('scroll'),
        new Event('resize'),
      ]) {
        await navItem.trigger('focus')
        expect(
          document.body.querySelector('[data-sidebar-collapsed-tooltip]')
        ).not.toBeNull()
        if (event.type === 'resize') window.dispatchEvent(event)
        else if (event.type === 'scroll') navItem.element.dispatchEvent(event)
        else document.dispatchEvent(event)
        await flushPromises()
        expect(
          document.body.querySelector('[data-sidebar-collapsed-tooltip]')
        ).toBeNull()
      }
      await navItem.trigger('pointerenter')
      await navItem.trigger('pointerleave')
      await flushPromises()
      expect(
        document.body.querySelector('[data-sidebar-collapsed-tooltip]')
      ).toBeNull()
    } finally {
      localStorage.setItem('ren2hub_sidebar_collapsed', 'false')
      wrapper.unmount()
    }
  })
})
