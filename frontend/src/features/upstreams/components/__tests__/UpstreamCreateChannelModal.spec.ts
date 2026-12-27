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
})
