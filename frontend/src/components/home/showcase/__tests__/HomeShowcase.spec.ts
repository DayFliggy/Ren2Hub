import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import HomeShowcase from '../HomeShowcase.vue'

const mocks = vi.hoisted(() => ({ homeMetrics: vi.fn() }))
vi.mock('@/api/public', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/public')>()
  return {
    ...actual,
    publicApi: { ...actual.publicApi, homeMetrics: mocks.homeMetrics },
  }
})

type Callback = (entries: Partial<IntersectionObserverEntry>[]) => void
let observed: Callback | null = null
let disconnected = false
class RecordingObserver {
  constructor(callback: Callback) {
    observed = callback
  }
  observe() {}
  disconnect() {
    disconnected = true
  }
  unobserve() {}
  takeRecords() {
    return []
  }
}

beforeEach(() => {
  setActivePinia(createPinia())
  observed = null
  disconnected = false
  vi.stubGlobal('IntersectionObserver', RecordingObserver)
  mocks.homeMetrics.mockResolvedValue({
    available: true,
    generated_at: 1,
    requests_24h: 752,
    hourly_requests: Array(24).fill(0),
  })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('HomeShowcase visibility', () => {
  it('loads request metrics when a batched observer callback ends visible', async () => {
    const wrapper = mount(HomeShowcase, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: {} })],
        stubs: { RuntimePulseBand: true },
      },
    })
    await flushPromises()
    expect(observed).not.toBeNull()
    expect(mocks.homeMetrics).not.toHaveBeenCalled()
    // The observer may deliver the initial hidden record together with the
    // visible one after a scroll; only the newest record is the current state.
    observed!([{ isIntersecting: false }, { isIntersecting: true }])
    await flushPromises()
    expect(mocks.homeMetrics).toHaveBeenCalledTimes(1)
    wrapper.unmount()
    expect(disconnected).toBe(true)
  })

  it('passes warning and danger status tones to RuntimePulseBand based on app phase and metrics', async () => {
    const { useAppStore } = await import('@/stores')
    const app = useAppStore()
    app.phase = 'ready'
    mocks.homeMetrics.mockResolvedValueOnce({
      available: false,
      generated_at: 1,
      requests_24h: null,
      hourly_requests: Array(24).fill(0),
    })
    const i18n = (await import('@/i18n')).default
    const wrapper = mount(HomeShowcase, {
      global: { plugins: [i18n] },
    })
    await flushPromises()
    observed!([{ isIntersecting: true }])
    await flushPromises()
    // Ready phase but unavailable metrics should already signal warning
    expect(wrapper.get('.runtime-status-dot').classes()).toContain(
      'runtime-status-dot--warning'
    )

    app.phase = 'error'
    await flushPromises()
    expect(wrapper.get('.runtime-status-dot').classes()).toContain(
      'runtime-status-dot--danger'
    )

    app.phase = 'degraded'
    await flushPromises()
    expect(wrapper.get('.runtime-status-dot').classes()).toContain(
      'runtime-status-dot--warning'
    )
    wrapper.unmount()
  })
})
