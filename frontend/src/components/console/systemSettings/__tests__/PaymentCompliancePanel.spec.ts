import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en/console'
import zh from '@/i18n/locales/zh-CN/console'
import PaymentCompliancePanel from '../PaymentCompliancePanel.vue'

vi.mock('@/composables/useSystemSettings', () => ({
  useSystemSettings: () => ({ rawValue: () => false }),
}))

it.each([en, zh])(
  'shows the compliance notice once and requires consent',
  async (messages) => {
    const i18n = createI18n({
      legacy: false,
      locale: 'test',
      messages: { test: messages },
    })
    const wrapper = mount(PaymentCompliancePanel, {
      global: { plugins: [i18n] },
    })
    try {
      await wrapper.get('button').trigger('click')
      const dialog = document.body.querySelector('[data-risk-acknowledgement]')!
      const notice = messages.systemSettings.paymentCompliance.dialogMessage
      expect(dialog.textContent?.split(notice)).toHaveLength(2)
      const confirm = document.body.querySelector<HTMLButtonElement>(
        '[data-risk-confirm-btn]'
      )!
      expect(confirm.disabled).toBe(true)
      dialog.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click()
      await nextTick()
      expect(confirm.disabled).toBe(false)
    } finally {
      wrapper.unmount()
    }
  }
)
