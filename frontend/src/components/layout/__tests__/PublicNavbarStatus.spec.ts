import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'

import StatusDot from '@/components/common/StatusDot.vue'
import AppNavbar from '@/components/layout/AppNavbar.vue'
import MobileNavDrawer from '@/components/layout/MobileNavDrawer.vue'
import NotificationBadge from '@/components/layout/NotificationBadge.vue'
import i18n, { setLocale } from '@/i18n'
import { useAppStore } from '@/stores'

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: { template: '<div />' } },
      { path: '/pricing', name: 'pricing', component: { template: '<div />' } },
      { path: '/sign-in', name: 'sign-in', component: { template: '<div />' } },
      {
        path: '/dashboard',
        name: 'dashboard',
        component: { template: '<div />' },
      },
    ],
  })
}

let visibilityState: DocumentVisibilityState = 'visible'

beforeEach(async () => {
  setActivePinia(createPinia())
  await setLocale('zh-CN')
  visibilityState = 'visible'
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    get: () => visibilityState,
  })
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })
  )
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('Public navbar and drawer status / notice presentation', () => {
  it('shows concise degraded/error labels on desktop status pill without changing tab stops', async () => {
    const app = useAppStore()
    app.phase = 'degraded'
    const router = makeRouter()
    await router.push('/')
    await router.isReady()

    const wrapper = mount(AppNavbar, {
      attachTo: document.body,
      global: { plugins: [router, i18n] },
    })
    await flushPromises()

    const pill = wrapper.get('[data-nav-status-pill]')
    expect(pill.text()).toContain(i18n.global.t('nav.degradedShort'))
    expect(pill.attributes('title')).toBe(i18n.global.t('nav.degraded'))
    expect(pill.attributes('tabindex')).toBeUndefined()
    // Ensure status pill cannot trap or intercept focus before /pricing
    const focusables = wrapper
      .findAll('a[href], button:not([disabled])')
      .map((el) => el.attributes('href') ?? el.attributes('aria-label'))
    expect(focusables.indexOf('/')).toBe(0)
    expect(focusables.indexOf('/pricing')).toBe(1)

    app.phase = 'error'
    await flushPromises()
    expect(pill.text()).toContain(i18n.global.t('nav.unavailableShort'))
    expect(pill.attributes('title')).toBe(i18n.global.t('nav.unavailable'))

    await setLocale('en')
    await flushPromises()
    expect(pill.text()).toContain('Offline')
    app.phase = 'degraded'
    await flushPromises()
    expect(pill.text()).toContain('Degraded')
    wrapper.unmount()
  })

  it('uses high-contrast accent text, title, and inline animation pause on NotificationBadge', async () => {
    const app = useAppStore()
    app.notice = '维护窗口公告：今晚 23:00 进行例行升级'
    const wrapper = mount(NotificationBadge, {
      global: { plugins: [i18n] },
    })

    const badge = wrapper.get('[data-notice-badge]')
    expect(badge.html()).toContain('text-[var(--accent-text)]')
    expect(badge.html()).not.toContain('text-[var(--accent)]')
    expect(badge.attributes('title')).toBe(app.notice)

    const ping = badge.find('span.motion-safe\\:animate-ping')
      .element as HTMLElement
    expect(ping.style.animationPlayState).toBe('')

    visibilityState = 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(ping.style.animationPlayState).toBe('paused')
    wrapper.unmount()
  })

  it('pauses StatusDot ping animation via inline animationPlayState when tab is hidden', async () => {
    const app = useAppStore()
    app.phase = 'ready'
    const wrapper = mount(StatusDot)

    const ping = wrapper.find('span.motion-safe\\:animate-ping')
      .element as HTMLElement
    expect(ping.style.animationPlayState).toBe('')

    visibilityState = 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(ping.style.animationPlayState).toBe('paused')
    wrapper.unmount()
  })

  it('surfaces active notice inside scrollable MobileNavDrawer when open', async () => {
    const app = useAppStore()
    app.notice = '全站最新公告通知内容'
    const router = makeRouter()
    await router.push('/')
    await router.isReady()

    const wrapper = mount(MobileNavDrawer, {
      props: { open: true },
      global: {
        plugins: [router, i18n],
        stubs: { Teleport: true },
      },
    })
    await flushPromises()

    expect(wrapper.get('[data-mobile-nav-notice]').text()).toContain(app.notice)
    expect(wrapper.get('aside').classes()).toContain('overflow-y-auto')
    wrapper.unmount()
  })
})
