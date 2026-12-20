import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import ToolPricingEditor from '../ToolPricingEditor.vue'
describe('tool price settings', () => {
  it('shows built-in prices while saving only explicit overrides', async () => {
    const wrapper = mount(ToolPricingEditor, {
      props: {
        value: '{"web_search":12,"custom_fn":3}',
        builtinPrices: {
          web_search: 10,
          'web_search_preview:gpt-4o*': 25,
        },
      },
      global: {
        plugins: [
          createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
        ],
      },
    })
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
    expect(wrapper.text()).toContain('Built-in')
    expect(wrapper.text()).toContain('Override')
    expect(
      (
        wrapper.get(
          '[data-tool-price-key="web_search"] input[inputmode="decimal"]'
        ).element as HTMLInputElement
      ).value
    ).toBe('12')

    await wrapper
      .get('[data-tool-price-key="web_search"] input[inputmode="decimal"]')
      .setValue('10')
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Save tool prices')!
      .trigger('click')
    expect(JSON.parse(String(wrapper.emitted('save')?.[0]?.[0]))).toEqual({
      custom_fn: 3,
    })

    wrapper.unmount()
  })

  it('does not save an incomplete custom price as zero', async () => {
    const wrapper = mount(ToolPricingEditor, {
      props: { value: '{}', builtinPrices: { web_search: 10 } },
      global: {
        plugins: [
          createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
        ],
      },
    })
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Add price dimension')!
      .trigger('click')
    const custom = wrapper
      .findAll('input')
      .filter((input) => !input.attributes('readonly'))
      .at(-2)!
    await custom.setValue('web_search_custom')
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Save tool prices')!
      .trigger('click')
    expect(wrapper.emitted('save')).toBeUndefined()
    await wrapper.findAll('input[inputmode=decimal]').at(-1)!.setValue('0')
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Save tool prices')!
      .trigger('click')
    expect(JSON.parse(String(wrapper.emitted('save')?.[0]?.[0]))).toEqual({
      web_search_custom: 0,
    })
    wrapper.unmount()
  })
})
