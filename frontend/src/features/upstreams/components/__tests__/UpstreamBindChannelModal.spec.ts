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

import { api } from '@/api/client'
import {
  channelUpstreamRatioApi,
  type ChannelUpstreamRatio,
} from '@/api/channelUpstreamRatio'
import { ApiError } from '@/api/types'
import {
  upstreamsApi,
  type UpstreamAccount,
  type UpstreamBinding,
  type UpstreamRemoteKey,
} from '@/api/upstreams'
import { useToast } from '@/composables/useToast'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import UpstreamBindChannelModal from '../UpstreamBindChannelModal.vue'
import fixture from '../../../../../tests/fixtures/native/upstreams.get.json'

function makeAccount(patch: Partial<UpstreamAccount> = {}): UpstreamAccount {
  const base = structuredClone(
    fixture.list.data[0]
  ) as unknown as UpstreamAccount
  return {
    ...base,
    platform: 'sub2api',
    upstream_groups: [
      { id: 10, name: 'GPTPlus', platform: 'openai', ratio: '1.5' },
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

function makeBinding(patch: Partial<UpstreamBinding> = {}): UpstreamBinding {
  return {
    id: 1,
    account_id: 4,
    remote_key_id: 42,
    channel_id: 12,
    channel_created_time: 1800000000,
    stale: false,
    remote_status: 'active',
    ratio_sync_enabled: true,
    ratio_sync_factor: '1',
    ratio_sync_error: '',
    ...patch,
  }
}

let wrapper: VueWrapper | null = null

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

beforeEach(() => {
  const pinia = createPinia()
  setActivePinia(pinia)
  useAuthStore().persist({
    id: 1,
    username: 'root',
    display_name: 'Root',
    email: 'root@example.com',
    role: 100,
    status: 1,
    quota: 0,
    used_quota: 0,
    request_count: 0,
  })
  useToast().toasts.splice(0)
  vi.spyOn(api, 'get').mockResolvedValue({
    items: [
      {
        id: 12,
        name: 'Channel 12',
        type: 59,
        channel_ratio: '1',
        max_concurrency: 0,
        in_flight: 0,
        lab: { id: 'sub2api', name: 'Sub2API', source: 'vendor' },
        status: 1,
        priority: 0,
        weight: 1,
        used_quota: 0,
        balance: 0,
        response_time: 0,
        test_time: 0,
        base_url: '',
        models: 'gpt-5',
        model_mapping: '',
      },
    ],
    total: 1,
    type_counts: { '59': 1 },
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

describe('UpstreamBindChannelModal', () => {
  it('loads selected channel live effective ratio, survives same-ID refresh, and verifies uncertain PATCH state on finish', async () => {
    const ratioSpy = vi
      .spyOn(channelUpstreamRatioApi, 'list')
      .mockResolvedValue([
        {
          channel_id: 12,
          kind: 'sub2api',
          source: 'sub2api',
          mode: 'auto',
          status: 'ok',
          ratio: '1.5',
          effective_ratio: '4.5',
          group_name: 'GPTPlus',
          mapping: 'account',
          token_name: 'plus',
          stale: false,
          received_at: 1800000000,
          next_probe_at: 1800001800,
          last_error: '',
          version: 1,
          sub2api: null,
          groups: [],
        },
      ])
    const bindSpy = vi.spyOn(upstreamsApi, 'bindChannel').mockResolvedValue()
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockRejectedValueOnce(new ApiError('Network timeout', { status: 504 }))
    const bindingsSpy = vi
      .spyOn(upstreamsApi, 'bindings')
      .mockResolvedValue([
        makeBinding({ ratio_sync_enabled: true, ratio_sync_factor: '1' }),
      ])

    wrapper = mount(UpstreamBindChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount(),
        remoteKey: makeKey(),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const manualToggle = [...document.body.querySelectorAll('button')].find(
      (btn) => btn.textContent?.includes('手动输入渠道 ID')
    )!
    manualToggle.click()
    await flushPromises()

    const idInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-bind-channel-id"]'
    )!
    idInput.value = '12'
    idInput.dispatchEvent(new Event('input'))
    await flushPromises()

    expect(ratioSpy).toHaveBeenCalledWith([12], expect.any(AbortSignal))

    // Enable ratio sync -> shows live effective 4.5x (not snapshot 1.5x)
    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-bind-ratio-sync"]'
      )!
      .click()
    await flushPromises()
    expect(
      document.body.querySelector('[data-upstream-bind-ratio-preview]')
        ?.textContent
    ).toContain('当前渠道有效倍率 4.5× × 系数 1 = 目标倍率 4.5×')

    // Submit -> bind succeeds, PATCH fails -> enters follow-up mode with bind-specific copy
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-bind-submit]')!
      .click()
    await flushPromises()

    expect(bindSpy).toHaveBeenCalledTimes(1)
    expect(updateSpy).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('partial')).toHaveLength(1)
    expect(wrapper.emitted('bound')).toBeUndefined()

    // Parent refreshes account list with a new object reference for the same ID -> must NOT reset follow-up mode
    await wrapper.setProps({ account: makeAccount(), remoteKey: makeKey() })
    await flushPromises()
    const banner = document.body.querySelector(
      '[data-upstream-bind-followup-banner]'
    )
    expect(banner?.textContent).toContain('已关联渠道 #12')
    expect(banner?.textContent).toContain('待核对')
    expect(banner?.textContent).not.toContain('已创建')
    expect(banner?.textContent).not.toContain('未生效')
    expect(
      useToast().toasts.some((item) => item.message.includes('未生效'))
    ).toBe(false)
    expect(
      useToast().toasts.some((item) => item.message.includes('待核对'))
    ).toBe(true)

    // Clicking finish on an uncertain failure verifies actual server state instead of falsely saying kept off
    const finishBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-bind-finish-without-ratio]'
    )!
    expect(finishBtn.textContent).toContain('核对状态并关闭')
    finishBtn.click()
    await flushPromises()

    expect(bindingsSpy).toHaveBeenCalledWith(4)
    expect(wrapper.emitted('bound')).toEqual([[12]])
    expect(
      useToast().toasts.some((item) =>
        item.message.includes('服务端已开启倍率同步')
      )
    ).toBe(true)
    expect(
      useToast().toasts.some((item) =>
        item.message.includes('倍率同步保持关闭')
      )
    ).toBe(false)
  })

  it('blocks submit while channel ratio lookup is in flight and prevents bind->PATCH race when manual ratio exceeds 1000', async () => {
    let resolveRatio!: (rows: ChannelUpstreamRatio[]) => void
    const pendingRatio = new Promise<ChannelUpstreamRatio[]>((resolve) => {
      resolveRatio = resolve
    })
    vi.spyOn(channelUpstreamRatioApi, 'list').mockReturnValue(pendingRatio)
    const bindSpy = vi.spyOn(upstreamsApi, 'bindChannel').mockResolvedValue()
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockResolvedValue()

    wrapper = mount(UpstreamBindChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount(),
        remoteKey: makeKey(),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const manualToggle = [...document.body.querySelectorAll('button')].find(
      (btn) => btn.textContent?.includes('手动输入渠道 ID')
    )!
    manualToggle.click()
    await flushPromises()

    const idInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-bind-channel-id"]'
    )!
    idInput.value = '12'
    idInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-bind-ratio-sync"]'
      )!
      .click()
    await flushPromises()

    const factorInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-bind-factor"]'
    )!
    factorInput.value = '300'
    factorInput.dispatchEvent(new Event('input'))
    await flushPromises()

    // While ratio lookup is pending, submit button is disabled and form submit is blocked
    const submitBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-bind-submit]'
    )!
    expect(submitBtn.disabled).toBe(true)
    expect(
      document.body.querySelector('[data-upstream-bind-ratio-loading]')
    ).not.toBeNull()
    document.body.querySelector('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(bindSpy).not.toHaveBeenCalled()

    // Now lookup resolves with manual ratio 4.5 -> 4.5 * 300 = 1350 (out of range)
    resolveRatio([
      {
        channel_id: 12,
        kind: 'sub2api',
        source: 'sub2api',
        mode: 'manual',
        status: 'ok',
        ratio: '4.5',
        effective_ratio: '4.5',
        group_name: 'GPTPlus',
        mapping: 'manual',
        token_name: 'plus',
        stale: false,
        received_at: 1800000000,
        next_probe_at: 1800001800,
        last_error: '',
        version: 1,
        sub2api: null,
        groups: [],
      },
    ])
    await flushPromises()

    expect(submitBtn.disabled).toBe(true)
    expect(
      document.body.querySelector('[data-upstream-bind-ratio-preview]')
        ?.textContent
    ).toContain('超出 (0, 1000]')
    document.body.querySelector('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(bindSpy).not.toHaveBeenCalled()
    expect(updateSpy).not.toHaveBeenCalled()
  })

  it('blocks PATCH and enters known_off follow-up if account snapshot refresh makes ratio out of range during in-flight bind', async () => {
    vi.spyOn(channelUpstreamRatioApi, 'list').mockResolvedValue([])
    let resolveBind!: () => void
    const pendingBind = new Promise<void>((resolve) => {
      resolveBind = resolve
    })
    const bindSpy = vi
      .spyOn(upstreamsApi, 'bindChannel')
      .mockReturnValue(pendingBind)
    const updateSpy = vi
      .spyOn(upstreamsApi, 'updateBinding')
      .mockResolvedValue()
    const bindingsSpy = vi.spyOn(upstreamsApi, 'bindings')

    wrapper = mount(UpstreamBindChannelModal, {
      attachTo: document.body,
      props: {
        account: makeAccount({
          upstream_groups: [
            { id: 10, name: 'GPTPlus', platform: 'openai', ratio: '1.5' },
          ],
        }),
        remoteKey: makeKey(),
      },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const manualToggle = [...document.body.querySelectorAll('button')].find(
      (btn) => btn.textContent?.includes('手动输入渠道 ID')
    )!
    manualToggle.click()
    await flushPromises()

    const idInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-bind-channel-id"]'
    )!
    idInput.value = '12'
    idInput.dispatchEvent(new Event('input'))
    await flushPromises()

    document.body
      .querySelector<HTMLButtonElement>(
        'button[name="upstream-bind-ratio-sync"]'
      )!
      .click()
    await flushPromises()

    const factorInput = document.body.querySelector<HTMLInputElement>(
      'input[name="upstream-bind-factor"]'
    )!
    factorInput.value = '400'
    factorInput.dispatchEvent(new Event('input'))
    await flushPromises()

    // 1.5 * 400 = 600 -> valid at click time
    document.body
      .querySelector<HTMLButtonElement>('[data-upstream-bind-submit]')!
      .click()
    await flushPromises()
    expect(bindSpy).toHaveBeenCalledTimes(1)

    // While bindChannel is in flight, parent refreshes account snapshot -> group ratio becomes 3 (3 * 400 = 1200 > 1000)
    await wrapper.setProps({
      account: makeAccount({
        upstream_groups: [
          { id: 10, name: 'GPTPlus', platform: 'openai', ratio: '3' },
        ],
      }),
      remoteKey: makeKey(),
    })
    resolveBind()
    await flushPromises()

    // Post-bind validation blocks PATCH and enters known_off follow-up mode
    expect(updateSpy).not.toHaveBeenCalled()
    expect(wrapper.emitted('partial')).toHaveLength(1)
    expect(wrapper.emitted('bound')).toBeUndefined()
    const banner = document.body.querySelector(
      '[data-upstream-bind-followup-banner]'
    )
    expect(banner?.textContent).toContain('超出 (0, 1000]')

    // In known_off mode, finish button shows "保持关闭并完成" and does not need to query bindings()
    const finishBtn = document.body.querySelector<HTMLButtonElement>(
      '[data-upstream-bind-finish-without-ratio]'
    )!
    expect(finishBtn.textContent).toContain('保持关闭并完成')
    finishBtn.click()
    await flushPromises()

    expect(bindingsSpy).not.toHaveBeenCalled()
    expect(wrapper.emitted('bound')).toEqual([[12]])
    expect(
      useToast().toasts.some((item) =>
        item.message.includes('倍率同步保持关闭')
      )
    ).toBe(true)
  })
})
