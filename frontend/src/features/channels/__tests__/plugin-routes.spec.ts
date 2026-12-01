import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'

import PluginChannelRoutes from '@/features/channels/components/PluginChannelRoutes.vue'
import {
  describePluginRouteConverter,
  enabledPluginRelayPaths,
  nextPluginRouteToggles,
  parsePluginRoutes,
} from '@/features/channels/lib/plugin-routes'
import type {
  PluginRelayRoute,
  TaskPluginOption,
} from '@/features/task-plugins/types'
import { pluginExtensionMessages } from '@/i18n/pluginExtensions'

const i18n = createI18n({
  legacy: false,
  locale: 'en',
  messages: {
    en: { pluginExtensions: pluginExtensionMessages.en },
    'zh-CN': { pluginExtensions: pluginExtensionMessages['zh-CN'] },
  },
})

const sampleRoutes: PluginRelayRoute[] = [
  {
    key: '/v1/chat/completions',
    incoming_path: '/v1/chat/completions',
    upstream_path: '/chat',
    converter: 'none',
    default_enabled: true,
  },
  {
    key: '/v1/responses|gpt-5',
    incoming_path: '/v1/responses',
    upstream_path: '/v1/messages',
    converter: 'openai_responses_to_claude_messages+plugin',
    models: ['gpt-5'],
    default_enabled: false,
  },
]

describe('plugin-routes helpers', () => {
  it('keeps only switches differing from route defaults', () => {
    const enabled = nextPluginRouteToggles(
      sampleRoutes,
      {},
      '/v1/responses|gpt-5',
      true
    )
    expect(enabled).toEqual({ '/v1/responses|gpt-5': true })

    const backToDefault = nextPluginRouteToggles(
      sampleRoutes,
      enabled,
      '/v1/responses|gpt-5',
      false
    )
    expect(backToDefault).toEqual({})

    const droppedUnknown = nextPluginRouteToggles(
      sampleRoutes,
      { '/v1/legacy': true },
      '/v1/chat/completions',
      false
    )
    expect(droppedUnknown).toEqual({ '/v1/chat/completions': false })
  })

  it('classifies native, plugin, and named converters', () => {
    expect(describePluginRouteConverter('')).toEqual({ kind: 'native' })
    expect(describePluginRouteConverter('none')).toEqual({ kind: 'native' })
    expect(describePluginRouteConverter('plugin')).toEqual({ kind: 'plugin' })
    expect(
      describePluginRouteConverter('openai_responses_to_claude_messages+plugin')
    ).toEqual({
      kind: 'named',
      label: 'OpenAI Responses -> Anthropic Messages',
    })
  })

  it('filters enabled relay paths using per-channel route switches', () => {
    const option: TaskPluginOption = {
      key: 'provider-a',
      name: 'Provider A',
      models: ['gpt-5'],
      relayPaths: ['/v1/chat/completions', '/v1/responses'],
      relayRoutes: sampleRoutes,
    }
    expect(enabledPluginRelayPaths(option, {})).toEqual([
      '/v1/chat/completions',
    ])
    expect(
      enabledPluginRelayPaths(option, { '/v1/responses|gpt-5': true })
    ).toEqual(['/v1/chat/completions', '/v1/responses'])
    expect(
      enabledPluginRelayPaths(option, { '/v1/chat/completions': false })
    ).toEqual([])
    expect(enabledPluginRelayPaths(option, null)).toEqual([
      '/v1/chat/completions',
      '/v1/responses',
    ])
    expect(parsePluginRoutes({ '/v1/a': true, bad: 'yes' })).toEqual({
      '/v1/a': true,
    })
  })
})

describe('PluginChannelRoutes component', () => {
  it('renders route count and emits minimal switch diffs on toggle', async () => {
    const wrapper = mount(PluginChannelRoutes, {
      props: {
        routes: sampleRoutes,
        modelValue: {},
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.text()).toContain('1 of 2 on')
    expect(wrapper.text()).toContain('Native forwarding')
    expect(wrapper.text()).toContain('OpenAI Responses -> Anthropic Messages')
    expect(wrapper.text()).toContain('All models')
    expect(wrapper.text()).toContain('gpt-5')

    const switches = wrapper.findAll('button[role="switch"]')
    expect(switches).toHaveLength(2)
    expect(switches[0]?.attributes('aria-checked')).toBe('true')
    expect(switches[1]?.attributes('aria-checked')).toBe('false')

    await switches[1]!.trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([
      { '/v1/responses|gpt-5': true },
    ])
  })
})
