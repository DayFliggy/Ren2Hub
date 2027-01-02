import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'

import PluginChannelRoutes from '@/features/channels/components/PluginChannelRoutes.vue'
import {
  describePluginRouteConverter,
  enabledPluginRelayPaths,
  enabledPluginTestPaths,
  hasPluginImageGenerationTask,
  IMAGE_GENERATION_ENDPOINT_PATH,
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

  it('merges manual image generation path when channel models or redirects match imageGenerationModels', () => {
    const option: TaskPluginOption = {
      key: 'mixed-provider',
      name: 'Mixed Provider',
      models: ['gpt-5', 'Flux-Pro'],
      relayPaths: ['/v1/chat/completions', '/v1/responses'],
      relayRoutes: sampleRoutes,
      imageGenerationModels: ['  Flux-Pro  '],
    }
    expect(
      hasPluginImageGenerationTask(option, '  flux-pro , gpt-5 ', '')
    ).toBe(true)
    expect(
      hasPluginImageGenerationTask(
        option,
        'alias-image',
        JSON.stringify({ 'alias-image': ' FLUX-PRO ' })
      )
    ).toBe(true)
    expect(
      hasPluginImageGenerationTask(option, 'gpt-5', JSON.stringify({ a: 'b' }))
    ).toBe(false)
    // Stale mapping whose alias was removed from channel models must not expose image generation
    expect(
      hasPluginImageGenerationTask(
        option,
        'gpt-5',
        JSON.stringify({ 'removed-alias': 'Flux-Pro' })
      )
    ).toBe(false)
    // Multi-hop mapping matches only the final target, never an intermediate node
    expect(
      hasPluginImageGenerationTask(
        option,
        'chat-alias',
        JSON.stringify({ 'chat-alias': 'Flux-Pro', 'Flux-Pro': 'gpt-5' })
      )
    ).toBe(false)
    expect(
      hasPluginImageGenerationTask(
        option,
        'img-alias',
        JSON.stringify({ 'img-alias': 'hop-1', 'hop-1': '  FLUX-PRO ' })
      )
    ).toBe(true)
    // Cyclic mapping is ignored and does not expose image generation
    expect(
      hasPluginImageGenerationTask(
        option,
        'loop-a',
        JSON.stringify({ 'loop-a': 'Flux-Pro', 'Flux-Pro': 'loop-a' })
      )
    ).toBe(false)

    // Respects relay toggles while merging /v1/images/generations
    expect(enabledPluginTestPaths(option, {}, { models: 'flux-pro' })).toEqual([
      '/v1/chat/completions',
      IMAGE_GENERATION_ENDPOINT_PATH,
    ])
    expect(
      enabledPluginTestPaths(
        option,
        { '/v1/chat/completions': false },
        {
          models: 'custom-alias',
          model_mapping: JSON.stringify({ 'custom-alias': '  FLUX-PRO ' }),
        }
      )
    ).toEqual([IMAGE_GENERATION_ENDPOINT_PATH])
    // Redacted settings (toggles=null) keeps relayPaths and merges image generation
    expect(
      enabledPluginTestPaths(option, null, { models: 'flux-pro' })
    ).toEqual([
      '/v1/chat/completions',
      '/v1/responses',
      IMAGE_GENERATION_ENDPOINT_PATH,
    ])
    // Does not duplicate when already in relay paths
    const withImageRelay: TaskPluginOption = {
      ...option,
      relayRoutes: [
        ...sampleRoutes,
        {
          key: IMAGE_GENERATION_ENDPOINT_PATH,
          incoming_path: IMAGE_GENERATION_ENDPOINT_PATH,
          upstream_path: '/images',
          default_enabled: true,
        },
      ],
    }
    expect(
      enabledPluginTestPaths(withImageRelay, {}, { models: 'flux-pro' })
    ).toEqual(['/v1/chat/completions', IMAGE_GENERATION_ENDPOINT_PATH])
    // Non-matching models do not expose manual image generation
    expect(enabledPluginTestPaths(option, {}, { models: 'gpt-5' })).toEqual([
      '/v1/chat/completions',
    ])
    // Unrestricted plugin (no relayRoutes / relayPaths) stays unrestricted
    expect(
      enabledPluginTestPaths(
        {
          key: 'unrestricted',
          name: 'Unrestricted',
          models: ['flux-pro'],
          imageGenerationModels: ['flux-pro'],
        },
        {},
        { models: 'flux-pro' }
      )
    ).toBeNull()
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
