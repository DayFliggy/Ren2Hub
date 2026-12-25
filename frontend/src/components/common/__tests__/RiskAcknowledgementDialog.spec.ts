import { nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'

import RiskAcknowledgementDialog from '@/components/common/RiskAcknowledgementDialog.vue'

function makeI18n() {
  return createI18n({
    legacy: false,
    locale: 'en',
    messages: {
      en: {
        common: {
          cancel: 'Cancel',
          confirm: 'Confirm',
          riskTypeToConfirm: 'Type "{phrase}" to confirm this action',
          riskInputPlaceholder: 'Enter confirmation phrase',
        },
      },
    },
  })
}

describe('RiskAcknowledgementDialog', () => {
  it('blocks confirmation until all acknowledgements are checked and phrase matches (IME-safe)', async () => {
    const wrapper = mount(RiskAcknowledgementDialog, {
      attachTo: document.body,
      props: {
        open: true,
        title: 'Enable direct gateway billing',
        description: 'Review every risk before proceeding.',
        risks: ['Bypasses default limits', 'Applies immediately'],
        acknowledgements: ['I understand the billing risk'],
        confirmPhrase: 'I ACCEPT',
      },
      global: { plugins: [makeI18n()] },
    })
    try {
      await nextTick()
      const confirmBtn = document.body.querySelector<HTMLButtonElement>(
        '[data-risk-confirm-btn]'
      )!
      const checkbox = document.body.querySelector<HTMLInputElement>(
        'input[type="checkbox"]'
      )!
      const input = document.body.querySelector<HTMLInputElement>(
        'input[data-risk-phrase-input]'
      )!

      expect(confirmBtn.disabled).toBe(true)

      checkbox.click()
      await nextTick()
      expect(confirmBtn.disabled).toBe(true)

      // During IME composition, partial text must not prematurely unlock confirm.
      input.dispatchEvent(new CompositionEvent('compositionstart'))
      input.value = 'I ACCEPT'
      input.dispatchEvent(new Event('input', { bubbles: true }))
      await nextTick()
      expect(confirmBtn.disabled).toBe(true)

      input.dispatchEvent(new CompositionEvent('compositionend'))
      await nextTick()
      expect(confirmBtn.disabled).toBe(false)

      confirmBtn.click()
      expect(wrapper.emitted('confirm')).toHaveLength(1)

      // Reopening resets checks and typed phrase.
      await wrapper.setProps({ open: false })
      await wrapper.setProps({ open: true })
      await nextTick()
      const resetConfirm = document.body.querySelector<HTMLButtonElement>(
        '[data-risk-confirm-btn]'
      )!
      expect(resetConfirm.disabled).toBe(true)
    } finally {
      wrapper.unmount()
    }
  })
})
