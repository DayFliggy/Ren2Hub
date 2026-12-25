import { nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'

import ConfirmDialog from '@/components/common/ConfirmDialog.vue'

function makeI18n() {
  return createI18n({
    legacy: false,
    locale: 'en',
    messages: {
      en: { common: { cancel: 'Cancel', confirm: 'Confirm' } },
    },
  })
}

describe('ConfirmDialog', () => {
  it('renders left-aligned header without close X, emits cancel/confirm, and applies danger variant when destructive', async () => {
    const wrapper = mount(ConfirmDialog, {
      attachTo: document.body,
      props: {
        open: true,
        title: 'Delete channel',
        message: 'This action cannot be undone.',
        confirmText: 'Delete',
        destructive: true,
      },
      global: { plugins: [makeI18n()] },
    })
    try {
      await nextTick()
      const dialog = document.body.querySelector('[role="dialog"]')!
      expect(dialog.querySelector('h2')?.textContent?.trim()).toBe(
        'Delete channel'
      )
      expect(dialog.textContent).toContain('This action cannot be undone.')
      expect(dialog.querySelector('[data-modal-close]')).toBeNull()

      const buttons = Array.from(dialog.querySelectorAll('button'))
      expect(buttons).toHaveLength(2)
      expect(buttons[0].textContent?.trim()).toBe('Cancel')
      expect(buttons[1].textContent?.trim()).toBe('Delete')
      expect(buttons[1].className).toContain('bg-[var(--status-danger)]')

      buttons[1].click()
      expect(wrapper.emitted('confirm')).toHaveLength(1)
      buttons[0].click()
      expect(wrapper.emitted('cancel')).toHaveLength(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('omits empty body wrapper when no default slot is provided and renders slot when provided', async () => {
    const plain = mount(ConfirmDialog, {
      attachTo: document.body,
      props: { open: true, title: 'Reset', message: 'Confirm reset' },
      global: { plugins: [makeI18n()] },
    })
    try {
      await nextTick()
      expect(document.body.querySelector('.subtle-scroll')).toBeNull()
    } finally {
      plain.unmount()
    }

    const rich = mount(ConfirmDialog, {
      attachTo: document.body,
      props: { open: true, title: 'Review changes', size: 'lg' },
      slots: { default: '<p data-review-body>3 models changed</p>' },
      global: { plugins: [makeI18n()] },
    })
    try {
      await nextTick()
      expect(
        document.body.querySelector('[data-review-body]')?.textContent
      ).toBe('3 models changed')
    } finally {
      rich.unmount()
    }
  })

  it('supports extra actions slot and hideConfirm for multi-action dialogs', async () => {
    const wrapper = mount(ConfirmDialog, {
      attachTo: document.body,
      props: {
        open: true,
        title: 'Remove plugin',
        confirmText: 'Delete',
        hideConfirm: true,
      },
      slots: {
        actions: '<button type="button" data-alt-action>Keep data</button>',
      },
      global: { plugins: [makeI18n()] },
    })
    try {
      await nextTick()
      const buttons = Array.from(
        document.body.querySelectorAll<HTMLButtonElement>('footer button')
      )
      expect(buttons.map((btn) => btn.textContent?.trim())).toEqual([
        'Cancel',
        'Keep data',
      ])
    } finally {
      wrapper.unmount()
    }
  })
})
