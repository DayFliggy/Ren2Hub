import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'

import { metadataApi } from '@/api/adminManagement'
import { ApiError } from '@/api/types'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import { useToast } from '@/composables/useToast'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import UpstreamCreateChannelModal from '../UpstreamCreateChannelModal.vue'
import fixture from '../../../../../tests/fixtures/native/upstreams.get.json'

vi.mock('@/features/task-plugins/api', () => ({
  getTaskPluginOptions: vi.fn().mockResolvedValue([
    {
      key: 'kling',
      name: 'Kling',
      models: ['kling-v1'],
      upstreams: ['new_api'],
    },
  ]),
}))

function makeAccount(patch: Partial<UpstreamAccount> = {}): UpstreamAccount {
  const base = structuredClone(
    fixture.list.data[0]
  ) as unknown as UpstreamAccount
  return {
    ...base,
    platform: 'sub2api',
    base_url: 'https://api.example.invalid',
    upstream_groups: [
      { id: 10, name: 'GPTPlus', platform: 'openai', ratio: '0.8' },
      { id: 11, name: 'AntiGroup', platform: 'antigravity', ratio: '2' },
    ],
    ...patch,
  }
}

function makeKey(patch: Partial<UpstreamRemoteKey> = {}): UpstreamRemoteKey {
  const base = structuredClone(
    fixture.newapi_keys.data[0]
  ) as unknown as UpstreamRemoteKey
  return {
    ...base,
    id: 42,
    name: 'plus',
    remote_key_prefix: 'sk-8be****9ace',
    status: 'active',
    upstream_group: 'GPTPlus',
    upstream_group_id: 10,
    ...patch,
  }
}

function marginError(channelId: number) {
  return new ApiError('Margin below floor', {
    status: 409,
    code: 'MARGIN_BELOW_FLOOR',
    data: [
      {
        channel_id: channelId,
        channel_name: 'plus',
        channel_ratio: '0.8',
        cost_cap_cny: '7.0',
        worst_cost_cny: '8.4',
        worst_margin_percent: '-15',
        enforce_mode: 'exclude',
        failing_models: ['gpt-5'],
      },
    ],
  })
}

function setAuthRole(options: {
  role: number
  adminPermissions?: Record<string, Record<string, boolean>>
}) {
  useAuthStore().persist({
    id: 1,
    username: 'operator',
    display_name: 'Operator',
    email: 'operator@example.com',
    role: options.role,
    status: 1,
    quota: 0,
    used_quota: 0,
    request_count: 0,
    ...(options.adminPermissions
      ? { permissions: { admin_permissions: options.adminPermissions } }
      : {}),
  })
}

let wrapper: VueWrapper | null = null

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

beforeEach(() => {
  const pinia = createPinia()
  setActivePinia(pinia)
  setAuthRole({ role: 100 })
  useToast().toasts.splice(0)
  vi.spyOn(metadataApi, 'groups').mockResolvedValue([
    {
      id: 1,
      name: 'OpenAI Core',
      type: 'model',
      description: '',
      items: ['gpt-5', 'gpt-4o'],
    },
  ])
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

describe('UpstreamCreateChannelModal', () => {
  it('renders context strip, chip editor with selection paste and IME guard, prefill append, and estimated ratio preview', async () => {
    const createSpy = vi
      .spyOn(upstreamsApi, 'createChannelFromKey')
      .mockResolvedValue(88)
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockResolvedValue()

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount(),
        remoteKey: makeKey({ status: 'inactive' }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const context = document.body.querySelector(
      '[data-upstream-channel-context]'
    )
    expect(context?.textContent).toContain('plus · sk-8be****9ace')
    expect(context?.textContent).toContain('GPTPlus · 0.8×')
    expect(
      document.body.querySelector('[data-upstream-inactive-key-warning]')
    ).not.toBeNull()

    // Append prefill group models
    const select = document.body.querySelector<HTMLSelectElement>(
      '[data-channel-models-prefill] select'
    )!
    select.value = '1'
    select.dispatchEvent(new Event('change'))
    await flushPromises()
    document.body
      .querySelector<HTMLButtonElement>('[data-channel-models-prefill-append]')!
      .click()
    await flushPromises()

    // IME composition Enter must not commit chip prematurely
    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'stale-model'
    modelInput.dispatchEvent(new Event('input'))
    modelInput.dispatchEvent(
      new KeyboardEvent('keydown', {
        key: 'Enter',
        isComposing: true,
        bubbles: true,
      })
    )
    await flushPromises()
    expect(
      document.body.querySelectorAll('[data-channel-model-chip]')
    ).toHaveLength(2)

    // Selection-aware paste replaces the selected text instead of keeping stale-model
    modelInput.setSelectionRange(0, modelInput.value.length)
    const paste = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(paste, 'clipboardData', {
      value: { getData: () => 'claude-sonnet-4-5,o3-mini' },
    })
    modelInput.dispatchEvent(paste)
    await flushPromises()
    const chipTexts = [
      ...document.body.querySelectorAll('[data-channel-model-chip] > span'),
    ].map((el) => el.textContent?.trim())
    expect(chipTexts).toEqual([
      'gpt-5',
      'gpt-4o',
      'claude-sonnet-4-5',
      'o3-mini',
    ])
    expect(chipTexts).not.toContain('stale-model')

    // Toggle ratio sync -> shows estimated ratio and inactive key note
    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-channel-ratio-sync"]'
      )!
      .click()
    await flushPromises()
    expect(
      document.body.querySelector('[data-upstream-ratio-inactive-note]')
    ).not.toBeNull()
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-factor-preset="1.5"]')!
      .click()
    await flushPromises()
    expect(
      document.body.querySelector('[data-upstream-ratio-preview]')?.textContent
    ).toContain('按分组快照估算：0.8× × 系数 1.5，约 1.2×')

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()

    expect(createSpy).toHaveBeenCalledTimes(1)
    expect(createSpy).toHaveBeenCalledWith(4, 42, {
      name: 'plus',
      models: 'gpt-5,gpt-4o,claude-sonnet-4-5,o3-mini',
    })
    expect(updateSpy).toHaveBeenCalledWith(
      4,
      88,
      { ratio_sync_enabled: true, ratio_sync_factor: '1.5' },
      undefined,
      false
    )
    expect(wrapper.emitted('created')).toEqual([[88]])
  })

  it('blocks submission when rounded target ratio is out of range', async () => {
    const createSpy = vi
      .spyOn(upstreamsApi, 'createChannelFromKey')
      .mockResolvedValue(77)

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount(),
        remoteKey: makeKey({
          upstream_group_id: 11,
          upstream_group: 'AntiGroup',
        }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-channel-ratio-sync"]'
      )!
      .click()
    await flushPromises()

    const factorInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-factor"]'
    )!
    factorInput.value = '600'
    factorInput.dispatchEvent(new Event('input'))
    await flushPromises()

    const submitBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-channel-submit]'
    )!
    expect(submitBtn.disabled).toBe(true)
    expect(
      document.body.querySelector('[data-upstream-ratio-preview]')?.textContent
    ).toContain('超出 (0, 1000]')
    // Even form submit event cannot bypass validation
    document.body.querySelector('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(createSpy).not.toHaveBeenCalled()
  })

  it('disables ratio sync when operator lacks upstream:write permission', async () => {
    setAuthRole({
      role: 10,
      adminPermissions: {
        upstream: { read: true, sensitive_write: true },
        channel: { sensitive_write: true },
      },
    })
    const createSpy = vi
      .spyOn(upstreamsApi, 'createKeyAndChannel')
      .mockResolvedValue(55)
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockResolvedValue()

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: { account: makeAccount({ platform: 'newapi' }), remoteKey: null },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const toggle = document.body.querySelector<HTMLButtonElement>(
      'button[name="upstream-channel-ratio-sync"]'
    )!
    expect(toggle.disabled).toBe(true)

    const keyName = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-new-key-name"]'
    )!
    keyName.value = 'ops-key'
    keyName.dispatchEvent(new Event('input'))
    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()
    expect(createSpy).toHaveBeenCalledTimes(1)
    expect(updateSpy).not.toHaveBeenCalled()
  })

  it('handles MARGIN_BELOW_FLOOR exclude confirmation, force failure retry, and cancel without re-creating channel', async () => {
    const createSpy = vi
      .spyOn(upstreamsApi, 'createChannelFromKey')
      .mockResolvedValue(99)
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockRejectedValueOnce(marginError(99))
      .mockRejectedValueOnce(new ApiError('Transient timeout', { status: 504 }))
      .mockResolvedValueOnce()

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount(),
        remoteKey: makeKey(),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-channel-ratio-sync"]'
      )!
      .click()
    await flushPromises()

    const submitBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-channel-submit]'
    )!
    submitBtn.click()
    submitBtn.click()
    await flushPromises()

    // Step 1 called strictly once; modal emits partial and opens margin confirm
    expect(createSpy).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('partial')).toHaveLength(1)
    expect(wrapper.emitted('created')).toBeUndefined()

    // Parent refreshes account object with same ID after partial emit -> margin confirm must persist
    await wrapper.setProps({ account: makeAccount(), remoteKey: makeKey() })
    await flushPromises()

    // Force confirm fails -> modal stays open in follow-up mode, no success toast
    const dialogs = document.body.querySelectorAll('[role="dialog"]')
    expect(dialogs.length).toBe(2)
    const confirmButtons =
      dialogs[1]!.querySelectorAll<HTMLButtonElement>('footer button')
    confirmButtons[1]!.click()
    await flushPromises()

    expect(updateSpy).toHaveBeenCalledTimes(2)
    expect(updateSpy).toHaveBeenNthCalledWith(
      2,
      4,
      99,
      { ratio_sync_enabled: true, ratio_sync_factor: '1' },
      undefined,
      true
    )
    expect(wrapper.emitted('created')).toBeUndefined()
    expect(
      document.body.querySelector('[data-upstream-ratio-followup-banner]')
    ).not.toBeNull()
    expect(useToast().toasts.some((item) => item.type === 'success')).toBe(
      false
    )

    // Retry only Step 2 -> succeeds without calling Step 1 again
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-retry-ratio-sync]')!
      .click()
    await flushPromises()

    expect(createSpy).toHaveBeenCalledTimes(1)
    expect(updateSpy).toHaveBeenCalledTimes(3)
    expect(wrapper.emitted('created')).toEqual([[99]])
  })

  it('cancels MARGIN_BELOW_FLOOR confirmation cleanly and emits created without retrying sync', async () => {
    vi.spyOn(upstreamsApi, 'createChannelFromKey').mockResolvedValue(101)
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockRejectedValueOnce(marginError(101))

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: { account: makeAccount(), remoteKey: makeKey() },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-channel-ratio-sync"]'
      )!
      .click()
    await flushPromises()
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()

    const dialogs = document.body.querySelectorAll('[role="dialog"]')
    const buttons =
      dialogs[1]!.querySelectorAll<HTMLButtonElement>('footer button')
    buttons[0]!.click()
    await flushPromises()

    expect(updateSpy).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('created')).toEqual([[101]])
    expect(
      useToast().toasts.some((item) =>
        item.message.includes('倍率同步保持关闭')
      )
    ).toBe(true)
  })

  it('locks composite creation after partial failure so operators cannot duplicate remote keys', async () => {
    const createSpy = vi
      .spyOn(upstreamsApi, 'createKeyAndChannel')
      .mockRejectedValue(new ApiError('upstream_timeout', { status: 502 }))

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: { account: makeAccount({ platform: 'newapi' }), remoteKey: null },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const keyName = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-new-key-name"]'
    )!
    keyName.value = 'composite-key'
    keyName.dispatchEvent(new Event('input'))
    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()

    expect(createSpy).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('partial')).toHaveLength(1)
    // Parent refreshes account list with a new object for the same ID -> lock & error must NOT reset
    await wrapper.setProps({ account: makeAccount({ platform: 'newapi' }) })
    await flushPromises()
    expect(
      document.body.querySelector('[data-upstream-channel-submit]')
    ).toBeNull()
    const closeBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-close-review-keys]'
    )
    expect(closeBtn).not.toBeNull()
    // Submitting the form again must be blocked
    document.body.querySelector('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(createSpy).toHaveBeenCalledTimes(1)

    closeBtn!.click()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('fetches upstream models from an existing key and appends selected models via picker', async () => {
    const fetchSpy = vi
      .spyOn(upstreamsApi, 'fetchModelsForKey')
      .mockResolvedValue({
        models: ['gpt-5', 'claude-4', 'o4-mini'],
        source: 'key',
        truncated: false,
      })

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({ platform: 'newapi' }),
        remoteKey: makeKey({ id: 42 }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    modelInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()

    const fetchBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-fetch-models]'
    )!
    expect(fetchBtn.disabled).toBe(false)
    fetchBtn.click()
    await flushPromises()

    expect(fetchSpy).toHaveBeenCalledWith(4, 42, {}, expect.any(AbortSignal))
    expect(
      document.body.querySelector('[data-fetched-models-notice]')
    ).toBeNull()
    expect(
      document.body.querySelector('[data-fetched-models-warning]')
    ).toBeNull()

    // Picker modal opens with all fetched models checked by default; uncheck o4-mini and apply
    const o4Label = [...document.body.querySelectorAll('label')].find((el) =>
      el.textContent?.includes('o4-mini')
    )
    const o4Checkbox = o4Label?.querySelector<HTMLInputElement>(
      'input[type="checkbox"]'
    )
    expect(o4Checkbox).not.toBeNull()
    o4Checkbox?.click()
    await flushPromises()
    const confirmBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-apply-fetched-models]'
    )!
    confirmBtn.click()
    await flushPromises()

    // Both gpt-5 and claude-4 are now selected without duplicating gpt-5 or adding o4-mini
    const chips = [
      ...document.body.querySelectorAll('[data-channel-model-chip]'),
    ].map((el) => el.textContent?.trim())
    expect(chips.some((c) => c?.includes('gpt-5'))).toBe(true)
    expect(chips.some((c) => c?.includes('claude-4'))).toBe(true)
    expect(chips.some((c) => c?.includes('o4-mini'))).toBe(false)
    expect(chips.filter((c) => c?.includes('gpt-5'))).toHaveLength(1)
  })

  it('fetches upstream models in keyless mode with selected group, shows catalog notice and truncation warning, and surfaces key_required error', async () => {
    const fetchSpy = vi
      .spyOn(upstreamsApi, 'fetchModels')
      .mockResolvedValueOnce({
        models: ['gemini-2.5-pro'],
        source: 'group_catalog',
        truncated: true,
      })
      .mockRejectedValueOnce(
        new ApiError('upstream_models_key_required', {
          status: 400,
          code: 'upstream_models_key_required',
        })
      )

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({
          platform: 'sub2api',
          upstream_groups: [
            { id: 10, name: 'OpenAI', platform: 'openai', ratio: '1' },
            { id: 11, name: 'AntiGroup', platform: 'antigravity', ratio: '2' },
          ],
        }),
        remoteKey: null,
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    // Select AntiGroup (id=11) through the FilterSelect dropdown
    const groupTrigger = [
      ...document.body.querySelectorAll<HTMLButtonElement>(
        'button[aria-haspopup="listbox"]'
      ),
    ].find((btn) => btn.textContent?.includes('默认分组'))!
    expect(groupTrigger).toBeDefined()
    groupTrigger.click()
    await flushPromises()
    const antiOption = [
      ...document.body.querySelectorAll('[role="option"]'),
    ].find((el) => el.textContent?.includes('AntiGroup')) as
      HTMLElement | undefined
    expect(antiOption).toBeDefined()
    antiOption!.click()
    await flushPromises()

    const fetchBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-fetch-models]'
    )!
    fetchBtn.click()
    await flushPromises()

    expect(fetchSpy).toHaveBeenNthCalledWith(
      1,
      4,
      { group_id: 11 },
      expect.any(AbortSignal)
    )
    expect(
      document.body.querySelector('[data-fetched-models-notice]')?.textContent
    ).toContain('上游分组目录')
    expect(
      document.body.querySelector('[data-fetched-models-warning]')?.textContent
    ).toContain('5000')

    // Close picker and trigger second fetch which returns upstream_models_key_required
    const cancelButtons = [...document.body.querySelectorAll('button')].filter(
      (btn) => btn.textContent?.trim() === '取消'
    )
    cancelButtons[cancelButtons.length - 1]?.click()
    await flushPromises()

    fetchBtn.click()
    await flushPromises()
    expect(fetchSpy).toHaveBeenNthCalledWith(
      2,
      4,
      { group_id: 11 },
      expect.any(AbortSignal)
    )
    expect(
      useToast().toasts.some((item) =>
        item.message.includes('未开放无 Key 模型列表')
      )
    ).toBe(true)
  })

  it('cancels in-flight model fetch and ignores stale results when base URL changes', async () => {
    let resolveFirst!: (v: {
      models: string[]
      source: 'key'
      truncated: boolean
    }) => void
    let abortedSignal: AbortSignal | undefined
    vi.spyOn(upstreamsApi, 'fetchModelsForKey').mockImplementationOnce(
      (_id, _keyId, _input, signal) => {
        abortedSignal = signal
        return new Promise((resolve) => {
          resolveFirst = resolve
        })
      }
    )

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({ platform: 'newapi' }),
        remoteKey: makeKey({ id: 42 }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const baseUrlInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-base-url"]'
    )!
    baseUrlInput.value = 'https://upstream.example.com/a'
    baseUrlInput.dispatchEvent(new Event('input'))
    await flushPromises()

    const fetchBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-fetch-models]'
    )!
    fetchBtn.click()
    await flushPromises()
    expect(abortedSignal?.aborted).toBe(false)

    baseUrlInput.value = 'https://upstream.example.com/b'
    baseUrlInput.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(abortedSignal?.aborted).toBe(true)

    resolveFirst({
      models: ['stale-model-from-a'],
      source: 'key',
      truncated: false,
    })
    await flushPromises()
    expect(
      document.body.querySelector('[data-apply-fetched-models]')
    ).toBeNull()
  })

  it('submits model mapping, appended missing aliases, advanced channel options, and NewAPI task plugins', async () => {
    const createSpy = vi
      .spyOn(upstreamsApi, 'createChannelFromKey')
      .mockResolvedValue(88)

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({ platform: 'newapi' }),
        remoteKey: makeKey({ id: 42 }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    // Enter one base model
    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    modelInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()

    // Switch mapping editor to JSON and add a missing alias
    const jsonTab = [...document.body.querySelectorAll('button')].find(
      (b) => b.textContent?.trim() === 'JSON'
    )!
    jsonTab.click()
    await flushPromises()
    const mappingArea = document.body.querySelector<HTMLTextAreaElement>(
      'textarea[name="upstream-channel-model-mapping"]'
    )!
    mappingArea.value = '{"alias-gpt":"gpt-5"}'
    mappingArea.dispatchEvent(new Event('input'))
    await flushPromises()

    // Expand advanced settings and fill options + bind NewAPI plugin
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-advanced-toggle]')!
      .click()
    await flushPromises()

    const setVal = (selector: string, val: string) => {
      const el = document.body.querySelector<
        HTMLInputElement | HTMLTextAreaElement
      >(selector)!
      el.value = val
      el.dispatchEvent(new Event('input'))
    }
    setVal('input[name="upstream-channel-priority"]', '10')
    setVal('input[name="upstream-channel-max-concurrency"]', '8')
    setVal('input[name="upstream-channel-tag"]', 'vip')
    setVal('textarea[name="upstream-channel-header-override"]', '{"X-A":"1"}')

    const pluginSelect = document.body.querySelector<HTMLSelectElement>(
      'select[name="upstream-channel-task-plugins"]'
    )!
    for (const opt of pluginSelect.options) {
      opt.selected = opt.value === 'kling'
    }
    pluginSelect.dispatchEvent(new Event('change'))
    await flushPromises()

    // Submit triggers missing alias confirmation
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()
    expect(createSpy).not.toHaveBeenCalled()

    const confirmAppend = [...document.body.querySelectorAll('button')].find(
      (b) => b.textContent?.trim() === '补全并保存'
    )!
    confirmAppend.click()
    await flushPromises()

    expect(createSpy).toHaveBeenCalledWith(4, 42, {
      name: 'plus',
      models: 'gpt-5,kling-v1,alias-gpt',
      model_mapping: '{"alias-gpt":"gpt-5"}',
      priority: 10,
      max_concurrency: 8,
      tag: 'vip',
      header_override: '{"X-A":"1"}',
      task_extend_plugin_keys: ['kling'],
    })
    expect(wrapper.emitted('created')).toEqual([[88]])
  })

  it('rejects invalid advanced numeric inputs instead of silently omitting them and cancels in-flight model fetch on submit', async () => {
    let resolveFetch!: (v: {
      models: string[]
      source: 'key'
      truncated: boolean
    }) => void
    vi.spyOn(upstreamsApi, 'fetchModelsForKey').mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFetch = resolve
        })
    )
    const createSpy = vi
      .spyOn(upstreamsApi, 'createChannelFromKey')
      .mockResolvedValue(99)

    wrapper = mount(UpstreamCreateChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({ platform: 'newapi' }),
        remoteKey: makeKey({ id: 42 }),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const modelInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-models"]'
    )!
    modelInput.value = 'gpt-5'
    modelInput.dispatchEvent(new Event('input'))
    modelInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()

    // Invalid maxConcurrency = -1 must block submission rather than omitting max_concurrency
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-advanced-toggle]')!
      .click()
    await flushPromises()
    const concInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-channel-max-concurrency"]'
    )!
    concInput.value = '-1'
    concInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()
    expect(createSpy).not.toHaveBeenCalled()

    // Fix concurrency back to 0, start a model fetch, and immediately submit
    concInput.value = '0'
    concInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-fetch-models]')!
      .click()
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-channel-submit]')!
      .click()
    await flushPromises()

    // Late model fetch resolves after submission started: picker must not open
    resolveFetch({
      models: ['late-model'],
      source: 'key',
      truncated: false,
    })
    await flushPromises()
    expect(
      document.body.querySelector('[data-apply-fetched-models]')
    ).toBeNull()
    expect(createSpy).toHaveBeenCalledTimes(1)
  })
})
