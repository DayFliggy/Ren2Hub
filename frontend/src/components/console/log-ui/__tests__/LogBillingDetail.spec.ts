import { publicCatalogApi } from '@/api/publicCatalog'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import LogBillingDetail from '../LogBillingDetail.vue'
import type { LogItem } from '@/types/console'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('en')
})
describe('native consumption log detail', () => {
  it('matches a historical task to its provider units without borrowing another channel price', async () => {
    const pricing = vi.spyOn(publicCatalogApi, 'pricing').mockResolvedValue({
      vendors: [],
      endpoints: {},
      issues: [],
      models: [
        {
          model_name: 'shared',
          description: '',
          icon: '',
          tags: '',
          vendor_id: 0,
          owner_by: '',
          supported_endpoint_types: [],
          quota_type: 1,
          model_price: 1,
          billing_usage_schema: { count: { unit: 'second' } },
          billing_plugin_usage_schemas: {
            provider: { count: { unit: 'credit' } },
          },
        },
      ],
    })
    const wrapper = mount(LogBillingDetail, {
      props: {
        log: {
          id: 5,
          type: 'consume',
          model: 'shared',
          token_name: 'fixture',
          channel: 'Provider',
          prompt_tokens: 0,
          completion_tokens: 0,
          request_mode: null,
          tps: 0,
          latency: 1,
          first_token_latency: null,
          quota: '1000',
          created: 1710000000,
          content: '',
          other: {
            usage_facts: { count: 3 },
            admin_info: {
              task_plugin: { key: 'provider' },
              task_price_source: 'plugin',
              task_price_model: 'mapped',
            },
          },
        },
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()
    const summary = wrapper
      .findAll('dd')
      .map((node) => node.text())
      .join(' ')
    expect(summary).toContain('3 credit')
    expect(summary).toContain('Using plugin pricing from mapped')
    await wrapper.setProps({
      log: {
        ...wrapper.props('log'),
        other: {
          usage_facts: { count: 4 },
          admin_info: { task_plugin: { key: 'other' } },
        },
      },
    })
    await flushPromises()
    expect(wrapper.text()).not.toMatch(/4 (credit|second)/)
    expect(wrapper.text()).not.toContain('Using plugin pricing from mapped')
    wrapper.unmount()
    pricing.mockRestore()
  })

  it('prefers matching billing_plugin_variants schema and refuses unkeyed default schema when provider identity is unknown', async () => {
    const pricing = vi.spyOn(publicCatalogApi, 'pricing').mockResolvedValue({
      vendors: [],
      endpoints: {},
      issues: [],
      models: [
        {
          model_name: 'video-task',
          description: '',
          icon: '',
          tags: '',
          vendor_id: 0,
          owner_by: '',
          supported_endpoint_types: [],
          quota_type: 1,
          model_price: 1,
          billing_usage_schema: { seconds: { unit: 'second' } },
          billing_plugin_variants: [
            {
              plugin_key: 'alpha',
              plugin_name: 'Alpha',
              billing_mode: 'tiered_expr',
              billing_expr: 'u("seconds") * 0.2',
              billing_usage_schema: { seconds: { unit: 'credit' } },
            },
          ],
          billing_plugin_usage_schemas: {
            alpha: { seconds: { unit: 'count' } },
            beta: { seconds: { unit: 'second' } },
          },
        },
        {
          model_name: 'legacy-unkeyed',
          description: '',
          icon: '',
          tags: '',
          vendor_id: 0,
          owner_by: '',
          supported_endpoint_types: [],
          quota_type: 1,
          model_price: 1,
          billing_usage_schema: { seconds: { unit: 'second' } },
        },
      ],
    })
    const baseLog: LogItem = {
      id: 6,
      type: 'consume',
      model: 'video-task',
      token_name: 'fixture',
      channel: 'Provider',
      prompt_tokens: 0,
      completion_tokens: 0,
      request_mode: null,
      tps: 0,
      latency: 1,
      first_token_latency: null,
      quota: '500000',
      created: 1710000000,
      content: '',
      other: {
        usage_facts: { seconds: 8 },
        admin_info: { task_plugin: { key: 'alpha' } },
      },
    }
    const wrapper = mount(LogBillingDetail, {
      props: { log: baseLog },
      global: { plugins: [i18n] },
    })
    await flushPromises()
    expect(wrapper.text()).toContain('$1.00')
    expect(wrapper.text()).toContain('8 credit')

    // Falls back to keyed billing_plugin_usage_schemas for archived/single-provider schemas
    await wrapper.setProps({
      log: {
        ...baseLog,
        other: {
          usage_facts: { seconds: 9 },
          admin_info: { task_plugin: { key: 'beta' } },
        },
      },
    })
    await flushPromises()
    expect(wrapper.text()).toContain('9 second')
    expect(wrapper.text()).toContain('$1.00')

    // Model with only unkeyed billing_usage_schema must not attach a unit even when task_plugin.key is present
    await wrapper.setProps({
      log: {
        ...baseLog,
        model: 'legacy-unkeyed',
        other: {
          usage_facts: { seconds: 11 },
          admin_info: { task_plugin: { key: 'alpha' } },
        },
      },
    })
    await flushPromises()
    expect(wrapper.text()).toContain('11')
    expect(wrapper.text()).not.toMatch(/11\s*(second|credit|count)/)
    expect(wrapper.text()).toContain('$1.00')

    // Log without admin_info.task_plugin.key shows raw value only and does not borrow default schema
    pricing.mockClear()
    await wrapper.setProps({
      log: {
        ...baseLog,
        model: 'legacy-unkeyed',
        other: {
          usage_facts: { seconds: 12 },
        },
      },
    })
    await flushPromises()
    expect(pricing).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('12')
    expect(wrapper.text()).not.toMatch(/12\s*(second|credit|count)/)
    expect(wrapper.text()).toContain('$1.00')

    wrapper.unmount()
    pricing.mockRestore()
  })
  it('shows observed models, exact usage and copyable request IDs', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    try {
      const wrapper = mount(LogBillingDetail, {
        props: {
          log: {
            id: 7,
            type: 'consume',
            request_id: 'fixture-request',
            upstream_request_id: 'fixture-upstream',
            token_name: 'fixture',
            channel: 'Sample',
            channel_id: 7,
            model: 'alias',
            quota: '7000',
            prompt_tokens: 1234560,
            completion_tokens: 120,
            request_mode: 'stream',
            tps: 30,
            first_token_latency: 0.4,
            latency: 4,
            created: 1710000000,
            content: '',
            other: {
              channel_ratio: '1.5',
              cache_tokens: 617280,
              response_model: {
                upstream_model: 'mapped-model',
                returned_model: 'different-model',
              },
            },
          },
        },
        global: { plugins: [i18n] },
      })
      const summary = wrapper
        .findAll('dd')
        .map((item) => item.text())
        .join(' ')
      for (const value of [
        'mapped-model',
        'different-model',
        '1,234,560',
        '50.00%',
        '0.40s',
        '1.5×',
      ]) {
        expect(summary).toContain(value)
      }
      for (const button of wrapper.findAll('dd button'))
        await button.trigger('click')
      expect(writeText.mock.calls).toEqual([
        ['fixture-request'],
        ['fixture-upstream'],
      ])
      wrapper.unmount()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('shows the charged quota and the original native evidence', () => {
    const wrapper = mount(LogBillingDetail, {
      props: {
        log: {
          model: 'customer-model',
          quota: '9000',
          other: JSON.stringify({
            model_ratio: 2,
            channel_ratio: '1.5',
            upstream_model_name: 'provider-model',
          }),
        } as LogItem,
      },
      global: { plugins: [i18n] },
    })
    expect(wrapper.text()).toContain('customer-model')
    expect(wrapper.text()).toContain('$0.02')
    expect(JSON.parse(wrapper.get('pre').text())).toEqual({
      model_ratio: 2,
      channel_ratio: '1.5',
      upstream_model_name: 'provider-model',
    })
    wrapper.unmount()
  })

  it('does not invent price evidence when native details are absent', () => {
    const wrapper = mount(LogBillingDetail, {
      props: { log: { model: 'test', quota: '0', other: '{}' } as LogItem },
      global: { plugins: [i18n] },
    })
    expect(JSON.parse(wrapper.get('pre').text())).toEqual({})
    expect(wrapper.text()).not.toContain('quote_hash')
    wrapper.unmount()
  })

  it('shows semantic quota delta in quota mode instead of $0.00 final charge', () => {
    const wrapper = mount(LogBillingDetail, {
      props: {
        mode: 'quota',
        log: {
          id: 9,
          type: 'topup',
          model: '',
          quota: '0',
          content: 'Decreased user quota by 1000000',
          other: JSON.stringify({
            op: { action: 'user.quota_subtract', params: { quota: 1000000 } },
          }),
        } as LogItem,
      },
      global: { plugins: [i18n] },
    })
    expect(wrapper.get('[data-quota-detail-amount]').text()).toContain('-$2.00')
    expect(wrapper.text()).not.toContain('Final charge')
    wrapper.unmount()
  })

  it('deduplicates request_plugins from the raw evidence JSON block', () => {
    const wrapper = mount(LogBillingDetail, {
      props: {
        log: {
          model: 'gpt-4o',
          quota: '5000',
          other: JSON.stringify({
            model_ratio: 1,
            request_plugins: [{ name: 'guardrail', applied: true }],
          }),
        } as LogItem,
      },
      global: { plugins: [i18n] },
    })
    expect(
      JSON.parse(wrapper.get('[data-log-request-plugins]').text())
    ).toEqual([{ name: 'guardrail', applied: true }])
    expect(JSON.parse(wrapper.get('[data-log-raw-evidence]').text())).toEqual({
      model_ratio: 1,
    })
    expect(wrapper.get('[data-log-plugin-cards]').text()).toContain('guardrail')
    wrapper.unmount()
  })

  it('renders upstream-aligned anomaly, retry chain, billing breakdown, stream error, and param override sections when present', () => {
    const wrapper = mount(LogBillingDetail, {
      props: {
        log: {
          id: 12,
          type: 'error',
          model: 'gpt-5',
          channel: 'Primary',
          channel_id: 9,
          token_name: 'prod-key',
          ip: '203.0.113.10',
          quota: '250000',
          prompt_tokens: 1000,
          completion_tokens: 200,
          request_mode: 'stream',
          tps: 20,
          first_token_latency: 0.5,
          latency: 10,
          created: 1710000000,
          content: '',
          other: {
            model_ratio: 2.5,
            completion_ratio: 4,
            channel_ratio: '1.2',
            web_search_count: 2,
            web_search_quota: '50000',
            admin_info: {
              use_channel: [3, 9],
              reject_reason: 'upstream rate limited',
            },
            stream_status: {
              status: 'interrupted',
              end_reason: 'eof',
              error_count: 1,
              end_error: 'unexpected EOF',
            },
            po: [{ action: 'set', path: 'temperature', value: 0.2 }],
          },
        } as LogItem,
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.get('[data-log-anomalies]').text()).toContain(
      'upstream rate limited'
    )
    expect(wrapper.text()).toContain('#3 → #9')
    expect(wrapper.text()).toContain('203.0.113.10')
    expect(wrapper.get('[data-log-billing-breakdown]').text()).toContain('2.5×')
    expect(wrapper.get('[data-log-billing-breakdown]').text()).toContain('× 2')
    expect(wrapper.get('[data-log-stream-errors]').text()).toContain(
      'unexpected EOF'
    )
    expect(wrapper.get('[data-log-param-overrides]').text()).toContain(
      'temperature'
    )
    wrapper.unmount()
  })
})
