import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import ChannelTestModal from '@/components/console/channels/ChannelTestModal.vue'
import type {
  ChannelModelTestOptions,
  ChannelModelTestResult,
} from '@/composables/useAdminChannels'
import * as taskPluginApi from '@/features/task-plugins/api'
import type { TaskPluginOption } from '@/features/task-plugins/types'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import type { AdminChannel } from '@/types/console'

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

let mounted: VueWrapper[] = []

afterEach(() => {
  mounted.forEach((wrapper) => wrapper.unmount())
  mounted = []
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

function makeChannel(
  models: string,
  overrides: Partial<AdminChannel> = {}
): AdminChannel {
  return {
    id: 7,
    name: 'PICOAI-国模-A',
    type: 1,
    channel_ratio: '1',
    max_concurrency: 0,
    in_flight: 0,
    lab: { id: 'openai', name: 'OpenAI', source: 'vendor' },
    status: 1,
    priority: 0,
    weight: 0,

    used_quota: 0,
    balance: 0,
    response_time: 0,
    test_time: 0,
    base_url: '',
    models,
    model_mapping: '',
    ...overrides,
  }
}

interface MountOptions {
  models?: string
  channelOverrides?: Partial<AdminChannel>
  canWrite?: boolean
  testModel?: (
    channel: AdminChannel,
    model: string,
    options: ChannelModelTestOptions,
    signal?: AbortSignal
  ) => Promise<ChannelModelTestResult>
  removeModels?: (channel: AdminChannel, models: string[]) => Promise<boolean>
}

function render(options: MountOptions = {}): {
  wrapper: VueWrapper
  testModel: ReturnType<typeof vi.fn>
  removeModels: ReturnType<typeof vi.fn>
} {
  const testModel = vi.fn(
    options.testModel ?? (async () => ({ ok: true, timeMs: 261 }))
  )
  const removeModels = vi.fn(options.removeModels ?? (async () => true))
  const wrapper = mount(ChannelTestModal, {
    attachTo: document.body,
    props: {
      open: true,
      channel: makeChannel(
        options.models ?? 'glm-5-turbo,qwen3.7-max,glm-5.2',
        options.channelOverrides
      ),
      canWrite: options.canWrite ?? true,
      testModel,
      removeModels,
    },
    global: { plugins: [i18n] },
  })
  mounted.push(wrapper)
  return { wrapper, testModel, removeModels }
}

async function openEndpointOptionLabels(): Promise<string[]> {
  const combobox = Array.from(
    document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')
  ).find((el) => el.textContent?.includes('自动检测'))
  expect(combobox, 'endpoint combobox').toBeTruthy()
  combobox!.click()
  await flushPromises()
  return Array.from(
    document.body.querySelectorAll<HTMLElement>('[role="option"]')
  ).map((option) => option.textContent?.trim() ?? '')
}

function bodyText(): string {
  return document.body.textContent ?? ''
}

function rowFor(model: string): HTMLTableRowElement {
  const rows = Array.from(document.body.querySelectorAll('tbody tr'))
  const row = rows.find((item) => item.textContent?.includes(model))
  expect(row, `row for ${model}`).toBeTruthy()
  return row as HTMLTableRowElement
}

function visibleModels(): string[] {
  return Array.from(document.body.querySelectorAll('tbody tr'))
    .map((row) => row.querySelector('td:nth-child(2)')?.textContent?.trim())
    .filter((model): model is string => Boolean(model))
}

function batchTestButton(): HTMLButtonElement {
  const button = document.body.querySelector(
    '[data-channel-model-batch-test]'
  ) as HTMLButtonElement | null
  expect(button, 'batch test button').toBeTruthy()
  return button as HTMLButtonElement
}

async function goToNextPage(): Promise<void> {
  const button = document.body.querySelector(
    '[data-pagination-variant="modal-footer"] button[aria-label="下一页"]'
  ) as HTMLButtonElement
  button.click()
  await flushPromises()
}

describe('ChannelTestModal', () => {
  it('lists every channel model with idle status', () => {
    render()

    expect(bodyText()).toContain('glm-5-turbo')
    expect(bodyText()).toContain('qwen3.7-max')
    expect(bodyText()).toContain('glm-5.2')
    expect(bodyText()).toContain('测试全部 3 个模型')
    expect(bodyText()).toContain('未测试')
  })

  it('filters models locally', async () => {
    render()

    const search = document.body.querySelector(
      'input[name="channel-test-model-filter"]'
    ) as HTMLInputElement
    search.value = 'qwen'
    search.dispatchEvent(new Event('input'))
    await flushPromises()

    expect(bodyText()).toContain('qwen3.7-max')
    expect(bodyText()).not.toContain('glm-5-turbo')
    expect(bodyText()).toContain('测试全部 1 个模型')
  })

  it('paginates the model list with a default size of five', async () => {
    const models = Array.from(
      { length: 12 },
      (_, index) => `model-${String(index + 1).padStart(2, '0')}`
    )
    render({ models: models.join(',') })

    expect(visibleModels()).toEqual(models.slice(0, 5))
    expect(bodyText()).not.toContain('共 12 项')

    const footer = document.body.querySelector(
      '[data-pagination-variant="modal-footer"]'
    ) as HTMLElement
    const pageSize = footer.querySelector(
      '[data-pagination-page-size]'
    ) as HTMLElement
    const controls = footer.querySelector(
      '[data-pagination-controls]'
    ) as HTMLElement
    const actions = footer.querySelector(
      '[data-pagination-actions]'
    ) as HTMLElement
    expect(
      pageSize.compareDocumentPosition(controls) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      controls.compareDocumentPosition(actions) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()

    const nextPage = footer.querySelector(
      'button[aria-label="下一页"]'
    ) as HTMLButtonElement
    nextPage.click()
    await flushPromises()
    expect(visibleModels()).toEqual(models.slice(5, 10))

    const pageSizeSelect = footer.querySelector(
      '[data-pagination-page-size] [role="combobox"]'
    ) as HTMLButtonElement
    pageSizeSelect.click()
    await flushPromises()
    const option = Array.from(
      document.body.querySelectorAll<HTMLElement>('[role="option"]')
    ).find((item) => item.textContent?.trim() === '显示 10')
    expect(
      Array.from(document.body.querySelectorAll<HTMLElement>('[role="option"]'))
        .map((item) => item.textContent?.trim())
        .filter(Boolean)
    ).toEqual(['显示 5', '显示 10', '显示 30', '显示 50'])
    expect(option).toBeTruthy()
    option?.click()
    await flushPromises()

    expect(visibleModels()).toEqual(models.slice(0, 10))
  })

  it('returns to a valid page after filtering or deleting models', async () => {
    const models = Array.from(
      { length: 12 },
      (_, index) => `model-${String(index + 1).padStart(2, '0')}`
    )
    render({
      models: models.join(','),
      testModel: async (_channel, model) =>
        Number(model.slice(-2)) > 5
          ? { ok: false, message: 'unavailable' }
          : { ok: true, timeMs: 100 },
    })

    await goToNextPage()
    await goToNextPage()
    expect(visibleModels()).toEqual(models.slice(10))

    const search = document.body.querySelector(
      'input[name="channel-test-model-filter"]'
    ) as HTMLInputElement
    search.value = 'model-01'
    search.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(visibleModels()).toEqual(['model-01'])

    search.value = ''
    search.dispatchEvent(new Event('input'))
    await flushPromises()
    batchTestButton().click()
    await flushPromises()
    await goToNextPage()
    await goToNextPage()
    expect(visibleModels()).toEqual(models.slice(10))

    const removeButton = Array.from(
      document.body.querySelectorAll('button')
    ).find((button) =>
      button.textContent?.includes('删除失败模型')
    ) as HTMLButtonElement
    removeButton.click()
    await flushPromises()
    removeButton.click()
    await flushPromises()

    expect(visibleModels()).toEqual(models.slice(0, 5))
  })

  it('defaults to one active request and keeps batch progress visible', async () => {
    let resolveTest: (result: ChannelModelTestResult) => void = () => {}
    const pendingTest = new Promise<ChannelModelTestResult>((resolve) => {
      resolveTest = resolve
    })
    render({ testModel: () => pendingTest })

    const button = batchTestButton()
    button.click()
    await flushPromises()

    expect(button.textContent).toContain('0/3')
    expect(
      document.body.querySelector('[data-channel-model-test-spinner]')
    ).toBeTruthy()
    expect(
      document.body.querySelectorAll('[data-channel-model-row-spinner]')
    ).toHaveLength(1)

    resolveTest({ ok: true, timeMs: 100 })
    await flushPromises()
  })

  it('tests all models and renders per-model outcomes', async () => {
    const { testModel } = render({
      testModel: async (_channel, model) =>
        model === 'glm-5.2'
          ? { ok: false, message: 'bad response status code 523' }
          : { ok: true, timeMs: 261 },
    })

    batchTestButton().click()
    await flushPromises()

    expect(testModel).toHaveBeenCalledTimes(3)
    expect(rowFor('qwen3.7-max').textContent).toContain('261 毫秒')
    expect(rowFor('glm-5.2').textContent).toContain(
      'bad response status code 523'
    )
    expect(rowFor('glm-5.2').textContent).toContain('失败')
  })

  it('excludes unsupported probes from failed-model removal even alongside failed models', async () => {
    const { removeModels } = render({
      models: 'image,broken,healthy',
      testModel: async (_channel, model) => {
        if (model === 'image')
          return { ok: false, skipped: true, message: 'unsupported' }
        if (model === 'broken')
          return { ok: false, message: 'bad response status code 500' }
        return { ok: true, timeMs: 120 }
      },
    })
    batchTestButton().click()
    await flushPromises()
    expect(rowFor('image').textContent).toContain('已跳过')
    expect(rowFor('image').textContent).toContain('unsupported')
    const removeButton = [...document.body.querySelectorAll('button')].find(
      (button) => button.textContent?.includes('删除失败模型')
    ) as HTMLButtonElement
    expect(removeButton.disabled).toBe(false)
    expect(removeButton.textContent).toContain('删除失败模型（1）')

    removeButton.click()
    await flushPromises()
    removeButton.click()
    await flushPromises()

    expect(removeModels).toHaveBeenCalledWith(
      expect.objectContaining({ id: 7 }),
      ['broken']
    )
    expect(bodyText()).toContain('image')
    expect(bodyText()).toContain('healthy')
    expect(bodyText()).not.toContain('broken')
  })

  it('disables failed-model removal when all probed models are skipped', async () => {
    render({
      models: 'image',
      testModel: async () => ({
        ok: false,
        skipped: true,
        message: 'unsupported',
      }),
    })
    batchTestButton().click()
    await flushPromises()
    expect(rowFor('image').textContent).toContain('已跳过')
    expect(
      [...document.body.querySelectorAll('button')].find((button) =>
        button.textContent?.includes('删除失败模型')
      )?.disabled
    ).toBe(true)
  })

  it('merges manual image generation endpoint for plugin channels matching models or model_mapping', async () => {
    const pluginOptions: TaskPluginOption[] = [
      {
        key: 'mixed-plugin',
        name: 'Mixed Plugin',
        provider: true,
        task: true,
        models: ['gpt-5', 'Flux-Pro'],
        relayPaths: ['/v1/chat/completions', '/v1/responses'],
        imageGenerationModels: ['  Flux-Pro '],
        relayRoutes: [
          {
            key: '/v1/chat/completions',
            incoming_path: '/v1/chat/completions',
            upstream_path: '/chat',
            default_enabled: true,
          },
          {
            key: '/v1/responses',
            incoming_path: '/v1/responses',
            upstream_path: '/responses',
            default_enabled: false,
          },
        ],
      },
    ]
    const spy = vi
      .spyOn(taskPluginApi, 'getTaskPluginOptions')
      .mockResolvedValue(pluginOptions)

    // Matches via model_mapping target (case-insensitive, trimmed) while honoring relay route toggles
    const { wrapper } = render({
      models: 'gpt-5,my-image-alias',
      channelOverrides: {
        type: 61,
        setting: JSON.stringify({ task_plugin_key: 'mixed-plugin' }),
        settings: JSON.stringify({ plugin_routes: {} }),
        model_mapping: JSON.stringify({ 'my-image-alias': '  flux-pro  ' }),
      },
    })
    await flushPromises()
    expect(spy).toHaveBeenCalledOnce()
    expect(await openEndpointOptionLabels()).toEqual([
      '自动检测（默认）',
      'OpenAI (/v1/chat/completions)',
      'Image Generation (/v1/images/generations)',
    ])
    wrapper.unmount()

    // Redacted settings falls back to all relayPaths + image generation endpoint
    const redacted = render({
      models: ' FLUX-PRO ',
      channelOverrides: {
        type: 61,
        setting: JSON.stringify({ task_plugin_key: 'mixed-plugin' }),
        redacted_fields: ['settings'],
      },
    })
    await flushPromises()
    expect(await openEndpointOptionLabels()).toEqual([
      '自动检测（默认）',
      'OpenAI (/v1/chat/completions)',
      'OpenAI Responses (/v1/responses)',
      'Image Generation (/v1/images/generations)',
    ])
    redacted.wrapper.unmount()

    // Channel without any matching image model keeps only enabled relay paths
    render({
      models: 'gpt-5',
      channelOverrides: {
        type: 61,
        setting: JSON.stringify({ task_plugin_key: 'mixed-plugin' }),
        settings: JSON.stringify({
          plugin_routes: { '/v1/responses': true },
        }),
      },
    })
    await flushPromises()
    expect(await openEndpointOptionLabels()).toEqual([
      '自动检测（默认）',
      'OpenAI (/v1/chat/completions)',
      'OpenAI Responses (/v1/responses)',
    ])
  })
  it('removes failed models through the two-step confirm', async () => {
    const { removeModels } = render({
      testModel: async (_channel, model) =>
        model.startsWith('glm')
          ? { ok: false, message: 'error code: 523' }
          : { ok: true, timeMs: 100 },
    })

    batchTestButton().click()
    await flushPromises()

    const removeButton = Array.from(
      document.body.querySelectorAll('button')
    ).find((button) =>
      button.textContent?.includes('删除失败模型')
    ) as HTMLButtonElement
    removeButton.click()
    await flushPromises()
    expect(removeModels).not.toHaveBeenCalled()
    expect(removeButton.textContent).toContain('确认删除 2 个失败模型')

    removeButton.click()
    await flushPromises()
    expect(removeModels).toHaveBeenCalledWith(
      expect.objectContaining({ id: 7 }),
      ['glm-5-turbo', 'glm-5.2']
    )
    expect(bodyText()).not.toContain('glm-5-turbo')
    expect(bodyText()).toContain('qwen3.7-max')
  })

  it('passes endpoint and stream overrides to the test request', async () => {
    const { testModel } = render({ models: 'gpt-oss-20b' })

    const streamSwitch = document.body.querySelector(
      'button[role="switch"]'
    ) as HTMLButtonElement
    streamSwitch.click()
    await flushPromises()

    const rowTest = rowFor('gpt-oss-20b').querySelector(
      'td:last-child button'
    ) as HTMLButtonElement
    rowTest.click()
    await flushPromises()

    expect(testModel).toHaveBeenCalledWith(
      expect.objectContaining({ id: 7 }),
      'gpt-oss-20b',
      expect.objectContaining({ stream: true }),
      expect.anything()
    )
  })

  it('isolates batch tests, options, and late removals across close/reopen and channel switches', async () => {
    const resolvers = new Map<
      string,
      (result: ChannelModelTestResult) => void
    >()
    const calls: Array<{
      channelId: number
      model: string
      options: ChannelModelTestOptions
      signal?: AbortSignal
    }> = []
    const { wrapper } = render({
      models: 'a-1,a-2',
      channelOverrides: { id: 10, name: 'Channel A' },
      testModel: (channel, model, options, signal) => {
        calls.push({ channelId: channel.id, model, options, signal })
        return new Promise<ChannelModelTestResult>((resolve) => {
          resolvers.set(`${channel.id}:${model}`, resolve)
        })
      },
    })

    // Enable stream before starting batch on Channel A
    const streamSwitch = document.body.querySelector(
      'button[role="switch"]'
    ) as HTMLButtonElement
    streamSwitch.click()
    await flushPromises()

    batchTestButton().click()
    await flushPromises()
    expect(calls).toHaveLength(1)
    expect(calls[0]).toMatchObject({
      channelId: 10,
      model: 'a-1',
      options: { stream: true },
    })
    expect(calls[0]?.signal?.aborted).toBe(false)

    // Close and reopen on Channel B while Channel A's first request is still pending
    await wrapper.setProps({ open: false })
    expect(calls[0]?.signal?.aborted).toBe(true)
    await wrapper.setProps({
      open: true,
      channel: makeChannel('b-1,b-2', { id: 20, name: 'Channel B' }),
    })
    await flushPromises()

    // Start batch on Channel B
    batchTestButton().click()
    await flushPromises()
    expect(calls).toHaveLength(2)
    expect(calls[1]).toMatchObject({ channelId: 20, model: 'b-1' })
    expect(batchTestButton().textContent).toContain('0/2')

    // Resolving Channel A's stale request must not dispatch a-2 to Channel B or reset B's batch state
    resolvers.get('10:a-1')?.({ ok: true, timeMs: 50 })
    await flushPromises()
    expect(calls).toHaveLength(2)
    expect(batchTestButton().textContent).toContain('0/2')
    expect(
      document.body.querySelector('[data-channel-model-test-spinner]')
    ).toBeTruthy()

    // Completing Channel B's batch finishes cleanly
    resolvers.get('20:b-1')?.({ ok: true, timeMs: 80 })
    await flushPromises()
    expect(calls).toHaveLength(3)
    expect(calls[2]).toMatchObject({ channelId: 20, model: 'b-2' })
    resolvers.get('20:b-2')?.({ ok: true, timeMs: 90 })
    await flushPromises()
    expect(rowFor('b-1').textContent).toContain('80 毫秒')
    expect(rowFor('b-2').textContent).toContain('90 毫秒')
  })

  it('keeps batch target denominator and options fixed while a batch is running', async () => {
    const resolvers = new Map<
      string,
      (result: ChannelModelTestResult) => void
    >()
    const optionsSeen: ChannelModelTestOptions[] = []
    render({
      models: 'm-1,m-2',
      testModel: (_channel, model, options) => {
        optionsSeen.push({ ...options })
        return new Promise<ChannelModelTestResult>((resolve) => {
          resolvers.set(model, resolve)
        })
      },
    })

    batchTestButton().click()
    await flushPromises()
    expect(batchTestButton().textContent).toContain('0/2')

    // Changing filter and stream mid-batch must not change batch denominator or second model's options
    const search = document.body.querySelector(
      'input[name="channel-test-model-filter"]'
    ) as HTMLInputElement
    search.value = 'm-1'
    search.dispatchEvent(new Event('input'))
    const streamSwitch = document.body.querySelector(
      'button[role="switch"]'
    ) as HTMLButtonElement
    streamSwitch.click()
    await flushPromises()

    expect(batchTestButton().textContent).toContain('0/2')
    resolvers.get('m-1')?.({ ok: true, timeMs: 40 })
    await flushPromises()
    expect(batchTestButton().textContent).toContain('1/2')
    resolvers.get('m-2')?.({ ok: true, timeMs: 45 })
    await flushPromises()
    expect(optionsSeen).toEqual([{ stream: false }, { stream: false }])
  })

  it('ignores stale removeModels completion after reopening with a same-named model', async () => {
    let resolveRemove: (ok: boolean) => void = () => {}
    const { wrapper } = render({
      models: 'shared-model,keep-model',
      channelOverrides: { id: 10, name: 'Channel A' },
      testModel: async (_channel, model) =>
        model === 'shared-model'
          ? { ok: false, message: 'down' }
          : { ok: true, timeMs: 50 },
      removeModels: () =>
        new Promise<boolean>((resolve) => {
          resolveRemove = resolve
        }),
    })

    batchTestButton().click()
    await flushPromises()

    const removeButton = [...document.body.querySelectorAll('button')].find(
      (button) => button.textContent?.includes('删除失败模型')
    ) as HTMLButtonElement
    removeButton.click()
    await flushPromises()
    removeButton.click()
    await flushPromises()

    // Switch to Channel B that also has shared-model before A's remove resolves
    await wrapper.setProps({
      channel: makeChannel('shared-model,other-model', {
        id: 20,
        name: 'Channel B',
      }),
    })
    await flushPromises()

    resolveRemove(true)
    await flushPromises()
    expect(visibleModels()).toEqual(['shared-model', 'other-model'])
  })

  it('skips already-running row models in batch, disarms remove confirm on retest, and snapshots models across consecutive removals', async () => {
    const resolvers = new Map<
      string,
      (result: ChannelModelTestResult) => void
    >()
    const calls: string[] = []
    const removedChannelModels: string[] = []
    render({
      models: 'm-1,m-2,m-3',
      testModel: (_channel, model) => {
        calls.push(model)
        return new Promise<ChannelModelTestResult>((resolve) => {
          resolvers.set(`${model}#${calls.length}`, resolve)
        })
      },
      removeModels: async (channel) => {
        removedChannelModels.push(channel.models)
        return true
      },
    })

    // Start single-row test on m-1, then start batch: m-1 must not be submitted twice
    const rowTest1 = rowFor('m-1').querySelector(
      'td:last-child button'
    ) as HTMLButtonElement
    rowTest1.click()
    await flushPromises()
    expect(calls).toEqual(['m-1'])

    batchTestButton().click()
    await flushPromises()
    // Batch targets only m-2 and m-3 (denominator 2), running m-2 first
    expect(calls).toEqual(['m-1', 'm-2'])
    expect(batchTestButton().textContent).toContain('0/2')

    // Finish m-1 (failed), m-2 (failed), m-3 (success)
    resolvers.get('m-1#1')?.({ ok: false, message: 'err-1' })
    resolvers.get('m-2#2')?.({ ok: false, message: 'err-2' })
    await flushPromises()
    expect(calls).toEqual(['m-1', 'm-2', 'm-3'])
    resolvers.get('m-3#3')?.({ ok: true, timeMs: 60 })
    await flushPromises()

    // Arm remove confirm, then retest m-1: confirm must be disarmed
    const findRemoveButton = () =>
      [...document.body.querySelectorAll('button')].find((button) =>
        button.textContent?.includes('失败模型')
      ) as HTMLButtonElement
    findRemoveButton().click()
    await flushPromises()
    expect(findRemoveButton().textContent).toContain('确认删除 2 个失败模型')

    ;(
      rowFor('m-1').querySelector('td:last-child button') as HTMLButtonElement
    ).click()
    await flushPromises()
    expect(findRemoveButton().textContent).toContain('删除失败模型（1）')
    expect(findRemoveButton().textContent).not.toContain('确认删除')

    // Resolve m-1 as success -> only m-2 is failed now; remove m-2
    resolvers.get('m-1#4')?.({ ok: true, timeMs: 55 })
    await flushPromises()
    findRemoveButton().click()
    await flushPromises()
    findRemoveButton().click()
    await flushPromises()
    expect(removedChannelModels).toEqual(['m-1,m-2,m-3'])
    expect(visibleModels()).toEqual(['m-1', 'm-3'])

    // Now fail m-1 and remove again: second removeModels must receive snapshot without m-2
    ;(
      rowFor('m-1').querySelector('td:last-child button') as HTMLButtonElement
    ).click()
    await flushPromises()
    resolvers.get('m-1#5')?.({ ok: false, message: 'err-again' })
    await flushPromises()
    findRemoveButton().click()
    await flushPromises()
    findRemoveButton().click()
    await flushPromises()
    expect(removedChannelModels).toEqual(['m-1,m-2,m-3', 'm-1,m-3'])
    expect(visibleModels()).toEqual(['m-3'])
  })

  it('keeps model removal and testing mutually exclusive while allowing distinct rows to run in parallel', async () => {
    const testResolvers = new Map<
      string,
      (result: ChannelModelTestResult) => void
    >()
    const testCalls: string[] = []
    let resolveRemove: (ok: boolean) => void = () => {}
    const removeCalls: string[][] = []

    render({
      models: 'm-1,m-2,m-3',
      testModel: (_channel, model) => {
        testCalls.push(model)
        return new Promise<ChannelModelTestResult>((resolve) => {
          testResolvers.set(`${model}#${testCalls.length}`, resolve)
        })
      },
      removeModels: (_channel, modelsToRemove) => {
        removeCalls.push(modelsToRemove)
        return new Promise<boolean>((resolve) => {
          resolveRemove = resolve
        })
      },
    })

    const rowButton = (model: string) =>
      rowFor(model).querySelector('td:last-child button') as HTMLButtonElement
    const removeButton = () =>
      [...document.body.querySelectorAll('button')].find((button) =>
        button.textContent?.includes('失败模型')
      ) as HTMLButtonElement

    // Distinct rows can run in parallel
    rowButton('m-1').click()
    rowButton('m-2').click()
    await flushPromises()
    expect(testCalls).toEqual(['m-1', 'm-2'])
    expect(removeButton().disabled).toBe(true)

    // Fail m-1 while m-2 is still running: remove button stays disabled until m-2 finishes
    testResolvers.get('m-1#1')?.({ ok: false, message: 'err-1' })
    await flushPromises()
    expect(removeButton().disabled).toBe(true)

    testResolvers.get('m-2#2')?.({ ok: true, timeMs: 60 })
    await flushPromises()
    expect(removeButton().disabled).toBe(false)

    // Start removing m-1: row test and batch test buttons must be disabled while removal is pending
    removeButton().click()
    await flushPromises()
    removeButton().click()
    await flushPromises()
    expect(removeCalls).toEqual([['m-1']])
    expect(batchTestButton().disabled).toBe(true)
    expect(rowButton('m-2').disabled).toBe(true)
    expect(rowButton('m-3').disabled).toBe(true)

    rowButton('m-3').click()
    batchTestButton().click()
    await flushPromises()
    expect(testCalls).toEqual(['m-1', 'm-2'])

    // Finish removal -> test buttons re-enable
    resolveRemove(true)
    await flushPromises()
    expect(visibleModels()).toEqual(['m-2', 'm-3'])
    expect(batchTestButton().disabled).toBe(false)
    expect(rowButton('m-3').disabled).toBe(false)
  })
})
