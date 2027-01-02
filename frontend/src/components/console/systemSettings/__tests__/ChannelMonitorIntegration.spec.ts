import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  getEnvelope: vi.fn(),
  put: vi.fn(),
  post: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
  refreshStatus: vi.fn(),
}))

vi.mock('@/api/console', () => ({
  api: {
    get: mocks.get,
    getEnvelope: mocks.getEnvelope,
    put: mocks.put,
    post: mocks.post,
  },
}))
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: mocks.success, error: mocks.error }),
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ refreshStatus: mocks.refreshStatus }),
}))

import enConsole from '@/i18n/locales/en/console'
import zhConsole from '@/i18n/locales/zh-CN/console'
import enCommon from '@/i18n/locales/en/common'
import zhCommon from '@/i18n/locales/zh-CN/common'

async function mountRoutingView(
  options: Array<{ key: string; value: string }>,
  channelMonitor: Record<string, unknown>
) {
  setActivePinia(createPinia())
  mocks.getEnvelope.mockResolvedValue({
    success: true,
    data: options,
    channel_monitor: channelMonitor,
  })
  mocks.get.mockResolvedValue(options)
  mocks.put.mockResolvedValue(null)
  mocks.refreshStatus.mockResolvedValue(undefined)

  const { default: SystemSettingsDomainView } =
    await import('../SystemSettingsDomainView.vue')
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/system-settings/models/:section?',
        name: 'system-settings-models',
        component: SystemSettingsDomainView,
        props: { domain: 'models' },
      },
    ],
  })
  await router.push('/system-settings/models/routing')
  await router.isReady()

  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: {
      'zh-CN': { ...zhCommon, ...zhConsole },
      en: { ...enCommon, ...enConsole },
    },
  })

  const wrapper = mount(SystemSettingsDomainView, {
    props: { domain: 'models' },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  return wrapper
}

function saveButton(wrapper: ReturnType<typeof mount>) {
  const btn = wrapper
    .findAll('button')
    .find((b) => b.text().includes('保存更改'))
  expect(btn).toBeDefined()
  return btn!
}

describe('ChannelMonitorSummary DOM integration', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.clearAllMocks()
  })

  it('keeps saved values separate from draft edits, defaults inspection to 10, and refreshes channel_monitor after saving', async () => {
    const wrapper = await mountRoutingView(
      [
        { key: 'monitor_setting.auto_test_channel_enabled', value: 'false' },
        { key: 'monitor_setting.channel_recovery_minutes', value: '0' },
      ],
      {
        node_name: 'node-1',
        auto_test_channel_enabled: false,
        auto_test_channel_minutes: 10,
        channel_recovery_minutes: 10,
        channel_test_mode: 'scheduled_all',
        channel_test_concurrency: 2,
      }
    )

    const summary = wrapper.get('[data-testid="channel-monitor-summary"]')
    expect(summary.text()).toContain('10 分钟')
    expect(summary.text()).toContain('已保存 10')
    expect(summary.text()).toContain('继承巡检周期')

    // Editing draft should not mutate saved values shown in summary.
    await wrapper
      .get('[id="setting-monitor_setting.channel_recovery_minutes"]')
      .setValue('25')
    await flushPromises()
    expect(summary.text()).toContain('继承巡检周期')
    expect(summary.text()).not.toContain('已保存 25')

    // After saving monitor_setting.*, load(true) refreshes effective channel_monitor.
    mocks.getEnvelope.mockResolvedValueOnce({
      success: true,
      data: [
        { key: 'monitor_setting.auto_test_channel_enabled', value: 'false' },
        { key: 'monitor_setting.auto_test_channel_minutes', value: '10' },
        { key: 'monitor_setting.channel_recovery_minutes', value: '25' },
      ],
      channel_monitor: {
        node_name: 'node-1',
        auto_test_channel_enabled: false,
        auto_test_channel_minutes: 10,
        channel_recovery_minutes: 25,
        channel_test_mode: 'scheduled_all',
        channel_test_concurrency: 2,
      },
    })

    await saveButton(wrapper).trigger('click')
    await flushPromises()

    expect(mocks.put).toHaveBeenCalledWith('/api/option/', {
      key: 'monitor_setting.channel_recovery_minutes',
      value: '25',
    })
    expect(mocks.getEnvelope).toHaveBeenCalledTimes(2)
    expect(summary.text()).toContain('25 分钟')
    expect(summary.text()).toContain('已保存 25')
    wrapper.unmount()
  }, 15_000)
})
