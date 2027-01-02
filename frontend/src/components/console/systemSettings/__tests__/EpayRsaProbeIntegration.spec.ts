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

async function mountEpayView(options: Array<{ key: string; value: string }>) {
  setActivePinia(createPinia())
  mocks.getEnvelope.mockResolvedValue({ success: true, data: options })
  mocks.get.mockResolvedValue(options)
  mocks.put.mockResolvedValue(null)
  mocks.refreshStatus.mockResolvedValue(undefined)

  const { default: SystemSettingsDomainView } =
    await import('../SystemSettingsDomainView.vue')
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/system-settings/billing/:section?',
        name: 'system-settings-billing',
        component: SystemSettingsDomainView,
        props: { domain: 'billing' },
      },
    ],
  })
  await router.push('/system-settings/billing/epay')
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
    props: { domain: 'billing' },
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

describe('Epay RSA pre-save probe DOM integration', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.clearAllMocks()
  })

  it('blocks saving RSA changes until probe passes, then allows saving', async () => {
    const wrapper = await mountEpayView([
      { key: 'PayAddress', value: 'https://epay.example.com' },
      { key: 'EpayId', value: '1001' },
      { key: 'payment_setting.epay_sign_type', value: 'MD5' },
      { key: 'Price', value: '7.3' },
      { key: 'MinTopUp', value: '1' },
      {
        key: 'PayMethods',
        value: JSON.stringify([
          { name: 'Alipay', type: 'alipay', color: '#1677ff', min_topup: '1' },
        ]),
      },
    ])

    await wrapper
      .get('[id="setting-payment_setting.epay_sign_type"]')
      .setValue('RSA')
    await flushPromises()

    expect(wrapper.find('[data-testid="epay-rsa-probe-panel"]').exists()).toBe(
      true
    )
    expect(wrapper.get('[data-testid="epay-probe-status"]').text()).toContain(
      '保存前需探测'
    )
    expect(saveButton(wrapper).attributes('disabled')).toBeDefined()

    mocks.post.mockResolvedValueOnce(null)
    await wrapper.get('[data-testid="epay-probe-button"]').trigger('click')
    await flushPromises()

    expect(mocks.post).toHaveBeenCalledWith(
      '/api/option/epay/probe',
      expect.objectContaining({
        pay_address: 'https://epay.example.com',
        epay_id: '1001',
        epay_sign_type: 'RSA',
        payment_method: 'alipay',
      })
    )
    expect(wrapper.get('[data-testid="epay-probe-status"]').text()).toContain(
      '探测通过'
    )
    expect(saveButton(wrapper).attributes('disabled')).toBeUndefined()

    await saveButton(wrapper).trigger('click')
    await flushPromises()
    expect(mocks.error.mock.calls).toEqual([])
    expect(mocks.put).toHaveBeenCalledWith('/api/option/', {
      key: 'payment_setting.epay_sign_type',
      value: 'RSA',
    })
    wrapper.unmount()
  }, 15_000)

  it('invalidates a late probe response when an RSA-relevant field is edited mid-flight', async () => {
    let resolveProbe!: (value: unknown) => void
    mocks.post.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveProbe = resolve
        })
    )

    const wrapper = await mountEpayView([
      { key: 'PayAddress', value: 'https://epay.example.com' },
      { key: 'EpayId', value: '1001' },
      { key: 'payment_setting.epay_sign_type', value: 'RSA' },
      { key: 'Price', value: '7.3' },
      { key: 'MinTopUp', value: '1' },
      {
        key: 'PayMethods',
        value: JSON.stringify([
          { name: 'Alipay', type: 'alipay', color: '#1677ff', min_topup: '1' },
        ]),
      },
    ])

    await wrapper.get('[id="setting-EpayId"]').setValue('1002')
    await flushPromises()
    expect(saveButton(wrapper).attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="epay-probe-button"]').trigger('click')
    await flushPromises()

    await wrapper
      .get('[id="setting-PayAddress"]')
      .setValue('https://epay-v2.example.com')
    await flushPromises()

    resolveProbe(null)
    await flushPromises()

    expect(wrapper.get('[data-testid="epay-probe-status"]').text()).toContain(
      '保存前需探测'
    )
    expect(saveButton(wrapper).attributes('disabled')).toBeDefined()
    wrapper.unmount()
  }, 15_000)
})
