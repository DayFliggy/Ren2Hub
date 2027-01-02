import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import EpayRsaProbePanel from '../EpayRsaProbePanel.vue'
import enConsole from '@/i18n/locales/en/console'
import zhConsole from '@/i18n/locales/zh-CN/console'

function render(
  props: {
    state:
      | { status: 'idle' }
      | { status: 'probing' }
      | { status: 'passed' }
      | {
          status: 'failed'
          code:
            | 'configuration'
            | 'transport'
            | 'gateway'
            | 'missing_signature'
            | 'invalid_signature'
          message: string
        }
    required: boolean
    disabled?: boolean
  },
  locale: 'en' | 'zh-CN' = 'zh-CN'
) {
  return mount(EpayRsaProbePanel, {
    props,
    global: {
      plugins: [
        createI18n({
          legacy: false,
          locale,
          messages: {
            en: enConsole,
            'zh-CN': zhConsole,
          },
        }),
      ],
    },
  })
}

describe('EpayRsaProbePanel', () => {
  it('shows gateway notice, required badge, and emits probe on click', async () => {
    const wrapper = render({ state: { status: 'idle' }, required: true })
    await flushPromises()
    expect(wrapper.get('[data-testid="epay-probe-status"]').text()).toContain(
      '保存前需探测'
    )
    expect(wrapper.text()).toContain('测试建单')
    await wrapper.get('[data-testid="epay-probe-button"]').trigger('click')
    expect(wrapper.emitted('probe')).toHaveLength(1)
  })

  it.each([
    ['configuration', '配置不完整或格式无效'],
    ['transport', '连接易支付网关超时或网络异常'],
    ['gateway', '易支付网关拒绝了测试建单'],
    ['missing_signature', '缺少签名字段'],
    ['invalid_signature', '响应验签失败'],
  ] as const)(
    'renders localized error details for %s failure code',
    async (code, expectedText) => {
      const wrapper = render({
        state: { status: 'failed', code, message: 'probe error' },
        required: true,
      })
      await flushPromises()
      expect(wrapper.get('[data-testid="epay-probe-error"]').text()).toContain(
        expectedText
      )
      expect(wrapper.get('[data-testid="epay-probe-error"]').text()).toContain(
        'probe error'
      )
    }
  )

  it('shows passed status and hint in English', async () => {
    const wrapper = render(
      { state: { status: 'passed' }, required: true },
      'en'
    )
    await flushPromises()
    expect(wrapper.get('[data-testid="epay-probe-status"]').text()).toContain(
      'Probe passed'
    )
    expect(wrapper.text()).toContain('Gateway checkout creation')
  })
})
