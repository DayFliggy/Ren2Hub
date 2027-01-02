import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'

import { parsePricingModels } from '@/api/liveContracts'
import ModelPriceItems from '../ModelPriceItems.vue'

describe('ModelPriceItems', () => {
  it('shows a small 1K token price without rounding it to zero', () => {
    const [pricing] = parsePricingModels([
      {
        model_name: 'test-model',
        quota_type: 0,
        billing_mode: 'ratio',
        model_ratio: 0.05,
      },
    ])
    const wrapper = mount(ModelPriceItems, {
      props: { pricing, unit: 'K' },
      global: {
        plugins: [
          createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
        ],
      },
    })
    expect(wrapper.text()).toContain('<$0.001 / 1K tokens')
    expect(wrapper.text()).not.toContain('$0.000 / 1K tokens')
    wrapper.unmount()
  })
})

it('displays native task formulas without inventing sample amounts', () => {
  const [pricing] = parsePricingModels([
    {
      model_name: 'task',
      quota_type: 0,
      billing_mode: 'tiered_expr',
      billing_expr: 'u("seconds") * 0.2',
      billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
      billing_plugin_variants: [
        {
          plugin_key: 'a',
          plugin_name: 'Provider A',
          billing_mode: 'tiered_expr',
          billing_expr: 'u("seconds") * 0.1',
        },
      ],
    },
  ])
  const wrapper = mount(ModelPriceItems, {
    props: { pricing },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(wrapper.text()).toContain('u("seconds") * 0.2')
  expect(wrapper.get('details').text()).toContain('Provider A')
  expect(wrapper.get('details').text()).toContain('u("seconds") * 0.1')
  expect(wrapper.text()).not.toContain('$')
  wrapper.unmount()
})

it('renders global numeric prices without a business group multiplier', () => {
  const [pricing] = parsePricingModels([
    {
      model_name: 'native',
      quota_type: 0,
      model_ratio: 0.5,
      completion_ratio: 3,
    },
  ])
  const wrapper = mount(ModelPriceItems, {
    props: { pricing },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(wrapper.text()).toContain('$1.000')
  expect(wrapper.text()).toContain('$3.000')
  expect(wrapper.findAll('dl')).toHaveLength(1)
  expect(pricing!.model_ratio).toBe(0.5)
  wrapper.unmount()
})

it('shows unavailable notice for price_unavailable ordinary models instead of a zero rate', () => {
  const [pricing] = parsePricingModels([
    {
      model_name: 'ordinary-unconfigured',
      quota_type: 0,
      model_ratio: 0,
      completion_ratio: 0,
      price_unavailable: true,
    },
  ])
  const wrapper = mount(ModelPriceItems, {
    props: { pricing: pricing! },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(wrapper.text()).toContain('Price not configured')
  expect(wrapper.text()).not.toContain('$0.000')
  expect(wrapper.findAll('dl')).toHaveLength(0)
  wrapper.unmount()
})

it('renders explicit zero prices without treating them as unavailable', () => {
  const [tokenFree, callFree] = parsePricingModels([
    {
      model_name: 'free-token',
      quota_type: 0,
      billing_mode: 'ratio',
      model_ratio: 0,
      completion_ratio: 1,
    },
    {
      model_name: 'free-call',
      quota_type: 1,
      billing_mode: 'ratio',
      model_price: 0,
    },
  ])
  const tokenWrapper = mount(ModelPriceItems, {
    props: { pricing: tokenFree! },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(tokenWrapper.text()).toContain('$0.000')
  expect(tokenWrapper.text()).not.toContain('Price not configured')
  tokenWrapper.unmount()

  const callWrapper = mount(ModelPriceItems, {
    props: { pricing: callFree! },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(callWrapper.text()).toContain('$0.000')
  expect(callWrapper.text()).not.toContain('Price not configured')
  callWrapper.unmount()
})

it('only describes an inherited price when the model has a visible rate', async () => {
  const [pricing] = parsePricingModels([
    {
      model_name: 'multi-provider-task',
      quota_type: 0,
      billing_mode: 'unconfigured',
      billing_plugin_variants: [
        {
          plugin_key: 'alpha',
          plugin_name: 'Provider Alpha',
          billing_mode: 'tiered_expr',
          billing_expr: 'u("seconds") * 0.2',
        },
        {
          plugin_key: 'beta',
          plugin_name: 'Provider Beta',
          billing_mode: 'ratio',
          billing_expr: '',
        },
        {
          plugin_key: 'gamma',
          plugin_name: 'Provider Gamma',
          billing_mode: 'unconfigured',
          billing_expr: '',
        },
      ],
    },
  ])
  const wrapper = mount(ModelPriceItems, {
    props: { pricing: pricing! },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
    },
  })
  expect(wrapper.findAll('dl')).toHaveLength(0)
  expect(wrapper.findAll('[data-reference-prices]')).toHaveLength(0)
  const details = wrapper.findAll('details')
  expect(details).toHaveLength(3)
  expect(details[0]?.text()).toContain('Provider Alpha')
  expect(details[0]?.text()).toContain('u("seconds") * 0.2')
  expect(details[1]?.text()).toContain('Provider Beta')
  expect(details[1]?.text()).toContain('Price not configured')
  expect(details[2]?.text()).toContain('Provider Gamma')
  expect(details[2]?.text()).toContain('Price not configured')

  await wrapper.setProps({
    pricing: { ...pricing!, billing_mode: 'ratio', model_ratio: 0 },
  })
  expect(wrapper.get('dl').text()).toContain('$0.000')
  expect(wrapper.findAll('details')[1]?.text()).toContain(
    'Uses the model unit prices shown above.'
  )

  await wrapper.setProps({
    pricing: {
      ...pricing!,
      ordinary_pricing: true,
      billing_mode: 'tiered_expr',
      billing_expr: 'tier("input", p * 2)',
    },
  })
  expect(wrapper.get('[data-reference-prices]').text()).toContain('$2.000')
  wrapper.unmount()
})
