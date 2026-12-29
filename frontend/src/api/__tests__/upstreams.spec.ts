import { beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/api/client'
import { ApiError } from '@/api/types'
import {
  parseUpstreamAccount,
  parseUpstreamAccountIdentity,
  parseUpstreamBillingDetail,
  parseUpstreamBillingOverview,
  parseUpstreamBillingSyncResult,
  parseUpstreamBinding,
  parseUpstreamCapabilities,
  parseUpstreamRemoteKey,
  UpstreamRequestError,
  upstreamsApi,
} from '@/api/upstreams'
import fixture from '../../../tests/fixtures/native/upstreams.get.json'

vi.mock('@/api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
}))
beforeEach(() => vi.resetAllMocks())

const clone = <T>(value: T): T => structuredClone(value)

describe('upstream DTOs from the backend contract fixture', () => {
  it('parses the account list, detail, keys and bindings', async () => {
    vi.mocked(api.get).mockResolvedValueOnce(clone(fixture.list.data))
    const [account] = await upstreamsApi.list()
    expect(account).toMatchObject({
      id: 4,
      platform: 'newapi',
      has_proxy: true,
      upstream_groups: [{ id: null, name: 'standard', ratio: '1.25' }],
      site_meta: { balance: '300', username: 'demo', quota_per_unit: null },
      identity: {
        account_id: 4,
        source: 'upstream',
        animal_key: 'snow_leopard',
        display_name: '雪豹专线',
        display_name_en: 'Snow Leopard Prime',
        custom_display_name: '雪豹专线',
        custom_display_name_en: 'Snow Leopard Prime',
        customized: true,
        updated_at: 1800000100,
      },
    })
    expect(parseUpstreamAccount(clone(fixture.detail.data))).toEqual(account)
    expect(
      parseUpstreamAccountIdentity(clone(fixture.identity.data), 'identity', 4)
    ).toEqual(account.identity)

    const newapiKey = parseUpstreamRemoteKey(
      clone(fixture.newapi_keys.data[0]),
      'keys'
    )
    expect(newapiKey).toMatchObject({
      remain_quota: 9000,
      used_quota: 1000,
      unlimited_quota: false,
      expired_time: -1,
      quota: null,
      expires_at: null,
    })
    const sub2apiKey = parseUpstreamRemoteKey(
      clone(fixture.sub2api_keys.data[0]),
      'keys'
    )
    expect(sub2apiKey).toMatchObject({
      quota: 30.5,
      quota_used: 4.75,
      expires_at: '2099-01-01T00:00:00Z',
      upstream_group_id: 7,
      remain_quota: null,
    })
    expect(
      parseUpstreamBinding(clone(fixture.bindings.data[0]), 'bindings')
    ).toMatchObject({ channel_id: 9, ratio_sync_factor: '1.25', stale: false })
  })

  it('parses probe capabilities with the NewAPI display settings', () => {
    expect(
      parseUpstreamCapabilities(clone(fixture.newapi_probe.data), 'probe')
    ).toMatchObject({
      platform: 'newapi',
      password_login_available: false,
      legacy_newapi: false,
      quota_display_type: 'CNY',
      quota_per_unit: 1000,
      usd_exchange_rate: 7,
      totp_enabled: null,
    })
    expect(
      parseUpstreamCapabilities(clone(fixture.sub2api_probe.data), 'probe')
    ).toMatchObject({ platform: 'sub2api', totp_enabled: true })
  })

  it.each([
    ['unknown platform', { platform: 'axonhub' }],
    ['stringly id', { id: '4' }],
    ['negative sync time', { last_sync_at: -1 }],
    ['non-numeric balance', { site_meta: { balance: 'lots' } }],
    ['zero quota unit', { site_meta: { balance: '1', quota_per_unit: 0 } }],
    ['bad group ratio', { upstream_groups: [{ name: 'g', ratio: 'x' }] }],
    ['missing subscriptions', { subscriptions: undefined }],
    ['missing identity', { identity: undefined }],
    [
      'non-upstream identity source',
      { identity: { ...clone(fixture.identity.data), source: 'channel' } },
    ],
    [
      'mismatched identity account_id',
      { identity: { ...clone(fixture.identity.data), account_id: 5 } },
    ],
    [
      'missing identity custom_display_name',
      {
        identity: {
          ...clone(fixture.identity.data),
          custom_display_name: undefined,
        },
      },
    ],
    [
      'missing identity custom_display_name_en',
      {
        identity: {
          ...clone(fixture.identity.data),
          custom_display_name_en: undefined,
        },
      },
    ],
  ])('rejects an account with %s', (_, patch) => {
    const value = { ...clone(fixture.detail.data), ...patch }
    expect(() => parseUpstreamAccount(value)).toThrow(ApiError)
  })

  it('rejects a binding with a non-decimal factor', () => {
    const value = {
      ...clone(fixture.bindings.data[0]),
      ratio_sync_factor: '1e3',
    }
    expect(() => parseUpstreamBinding(value, 'bindings')).toThrow(
      'Invalid API response'
    )
  })

  it('never returns the raw secret fields of a key', () => {
    const value = { ...clone(fixture.newapi_keys.data[0]), key: 'sk-raw' }
    expect(parseUpstreamRemoteKey(value, 'keys')).not.toHaveProperty('key')
  })
})

describe('upstream requests', () => {
  it('sends batched channel ids and rejects oversized batches', async () => {
    vi.mocked(api.get).mockResolvedValueOnce(clone(fixture.bindings.data))
    const result = await upstreamsApi.bindingsForChannels([9, 9, 12])
    expect(api.get).toHaveBeenCalledWith(
      '/api/admin/upstreams/bindings',
      { channel_ids: '9,12' },
      { signal: undefined }
    )
    expect(result.map((binding) => binding.channel_id)).toEqual([9])
    await expect(
      upstreamsApi.bindingsForChannels(
        Array.from({ length: 501 }, (_, i) => i + 1)
      )
    ).rejects.toThrow(RangeError)
    expect(await upstreamsApi.bindingsForChannels([])).toEqual([])
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('returns a legacy ID separately from accounts and challenges', async () => {
    vi.mocked(api.post).mockResolvedValueOnce({ legacy_user_id: 42 })
    await expect(upstreamsApi.auth({ legacy_login: true })).resolves.toEqual({
      kind: 'legacy_user_id',
      legacy_user_id: 42,
    })
    for (const data of [
      { legacy_user_id: 0 },
      { legacy_user_id: '42' },
      { legacy_user_id: 42, account_id: 4 },
    ]) {
      vi.mocked(api.post).mockResolvedValueOnce(data)
      await expect(upstreamsApi.auth({})).rejects.toThrow(
        'Invalid API response'
      )
    }
  })

  it('distinguishes an account from a 2FA challenge', async () => {
    vi.mocked(api.post).mockResolvedValueOnce({ challenge: 'c1' })
    await expect(upstreamsApi.auth({ platform: 'sub2api' })).resolves.toEqual({
      kind: 'challenge',
      challenge: 'c1',
    })
    vi.mocked(api.post).mockResolvedValueOnce({ account_id: 4 })
    await expect(
      upstreamsApi.verify({ challenge: 'c1', code: '123456' })
    ).resolves.toEqual({ kind: 'account', account_id: 4 })
    vi.mocked(api.post).mockResolvedValueOnce({ account_id: 4, challenge: 'c' })
    await expect(upstreamsApi.auth({})).rejects.toThrow('Invalid API response')
  })

  it('requires null data from mutations', async () => {
    vi.mocked(api.patch).mockResolvedValueOnce({ ok: true })
    await expect(upstreamsApi.update(4, { name: 'x' })).rejects.toThrow(
      'Invalid API response'
    )
    vi.mocked(api.patch).mockResolvedValueOnce(null)
    await upstreamsApi.updateBinding(4, 9, { ratio_sync_enabled: true })
    expect(api.patch).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/bindings/9',
      { ratio_sync_enabled: true },
      { signal: undefined }
    )
    vi.mocked(api.post).mockResolvedValueOnce(null)
    await upstreamsApi.reverifyBinding(4, 9)
    expect(api.post).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/bindings/9/reverify',
      undefined,
      { signal: undefined, timeoutMs: 120_000 }
    )
  })

  it('keeps the business code and Retry-After of a 429 answer', async () => {
    const cause = { response: { headers: { 'retry-after': '30' } } }
    vi.mocked(api.post).mockRejectedValueOnce(
      new ApiError('slow down', {
        status: 429,
        code: 'upstream_rate_limited',
        cause,
      })
    )
    const error = await upstreamsApi.sync(4).catch((reason) => reason)
    expect(error).toBeInstanceOf(UpstreamRequestError)
    expect(error).toMatchObject({
      status: 429,
      code: 'upstream_rate_limited',
      retryAfter: 30,
    })
  })

  it('ignores Retry-After outside 429 and invalid ids before sending', async () => {
    vi.mocked(api.delete).mockRejectedValueOnce(
      new ApiError('busy', {
        status: 409,
        code: 'upstream_account_has_bindings',
        cause: { response: { headers: { 'retry-after': '5' } } },
      })
    )
    await expect(upstreamsApi.remove(4)).rejects.toMatchObject({
      code: 'upstream_account_has_bindings',
      retryAfter: null,
    })
    expect(() => upstreamsApi.remove(0)).toThrow(RangeError)
  })

  it('gets, updates and resets upstream account identity', async () => {
    const identity = clone(fixture.identity.data)
    vi.mocked(api.get).mockResolvedValueOnce(identity)
    await expect(upstreamsApi.getIdentity(4)).resolves.toEqual(identity)
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/identity',
      undefined,
      { signal: undefined }
    )

    const updateBody = {
      animal_key: 'red_fox',
      display_name: '赤狐专线',
      display_name_en: 'Red Fox Line',
    }
    const updated = {
      ...identity,
      ...updateBody,
      custom_display_name: '赤狐专线',
      custom_display_name_en: 'Red Fox Line',
      updated_at: 1800000200,
    }
    vi.mocked(api.put).mockResolvedValueOnce(updated)
    await expect(upstreamsApi.updateIdentity(4, updateBody)).resolves.toEqual(
      updated
    )
    expect(api.put).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/identity',
      updateBody,
      { signal: undefined }
    )

    const animalOnly = {
      ...identity,
      animal_key: 'red_fox',
      display_name: '赤狐',
      display_name_en: 'Red Fox',
      custom_display_name: '',
      custom_display_name_en: '',
      customized: true,
      updated_at: 1800000250,
    }
    vi.mocked(api.put).mockResolvedValueOnce(animalOnly)
    await expect(
      upstreamsApi.updateIdentity(4, {
        animal_key: 'red_fox',
        display_name: '',
        display_name_en: '',
      })
    ).resolves.toEqual(animalOnly)

    const reset = {
      ...animalOnly,
      customized: false,
      updated_at: 0,
    }
    vi.mocked(api.delete).mockResolvedValueOnce(reset)
    await expect(upstreamsApi.resetIdentity(4)).resolves.toEqual(reset)
    expect(api.delete).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/identity',
      undefined,
      { signal: undefined }
    )
  })

  it('rejects cross-account, wrong-source and invalid-id identity calls', async () => {
    const wrongAccount = { ...clone(fixture.identity.data), account_id: 5 }
    vi.mocked(api.get).mockResolvedValueOnce(wrongAccount)
    await expect(upstreamsApi.getIdentity(4)).rejects.toThrow(
      'Invalid API response'
    )
    vi.mocked(api.put).mockResolvedValueOnce(wrongAccount)
    await expect(
      upstreamsApi.updateIdentity(4, {
        animal_key: 'red_fox',
        display_name: '赤狐专线',
        display_name_en: 'Red Fox Line',
      })
    ).rejects.toThrow('Invalid API response')
    vi.mocked(api.delete).mockResolvedValueOnce({
      ...clone(fixture.identity.data),
      source: 'default',
    })
    await expect(upstreamsApi.resetIdentity(4)).rejects.toThrow(
      'Invalid API response'
    )

    await expect(upstreamsApi.getIdentity(0)).rejects.toThrow(RangeError)
    await expect(
      upstreamsApi.updateIdentity(0, {
        animal_key: 'red_fox',
        display_name: '赤狐专线',
        display_name_en: 'Red Fox Line',
      })
    ).rejects.toThrow(RangeError)
    await expect(upstreamsApi.resetIdentity(0)).rejects.toThrow(RangeError)
  })

  it('gets billing overview, daily detail, and triggers billing sync', async () => {
    const overviewPayload = {
      account_id: 4,
      currency: 'USD',
      syncing: false,
      last_sync_at: 1800000300,
      sync_error: '',
      balance: '9007199254740993.125',
      balance_at: 1800000300,
      days: [
        {
          day: '2026-12-25',
          actual_cost: '12.345678',
          expected_cost: '12.000000',
          difference: '0.345678',
          requests: 42,
          status: 'abnormal',
          billed: true,
          final: false,
          partial: true,
          reasons: ['unfinalized', 'price_ratio_mismatch'],
        },
        {
          day: '2026-12-24',
          actual_cost: '3.25',
          expected_cost: null,
          difference: null,
          requests: 10,
          status: 'unknown',
          billed: false,
          final: true,
          partial: false,
          reasons: [],
        },
      ],
    }
    vi.mocked(api.get).mockResolvedValueOnce(clone(overviewPayload))
    await expect(upstreamsApi.billing(4, 14)).resolves.toEqual(overviewPayload)
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/billing',
      { days: 14 },
      { signal: undefined }
    )

    const detailPayload = {
      account_id: 4,
      day: '2026-12-25',
      currency: 'USD',
      final: false,
      partial: true,
      models: [
        {
          channel_id: 9,
          channel_name: 'NewAPI Relay',
          upstream_model: 'gpt-4o',
          site_model: 'gpt-4o-mini',
          upstream_requests: 42,
          site_requests: 40,
          actual_cost: '12.345678',
          expected_cost: '12.000000',
          difference: '0.345678',
          status: 'abnormal',
          reasons: ['request_count_mismatch'],
        },
      ],
    }
    vi.mocked(api.get).mockResolvedValueOnce(clone(detailPayload))
    await expect(upstreamsApi.billingDetail(4, '2026-12-25')).resolves.toEqual(
      detailPayload
    )
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/billing/detail',
      { day: '2026-12-25' },
      { signal: undefined }
    )

    vi.mocked(api.post).mockResolvedValueOnce({
      task_id: 'bill_sync_4_1',
      created: true,
    })
    await expect(upstreamsApi.syncBilling(4)).resolves.toEqual({
      task_id: 'bill_sync_4_1',
      created: true,
    })
    expect(api.post).toHaveBeenLastCalledWith(
      '/api/admin/upstreams/4/billing/sync',
      undefined,
      { signal: undefined, timeoutMs: 120_000 }
    )
  })

  it('strictly validates billing payloads and rejects invalid arguments', async () => {
    const validOverview = {
      account_id: 4,
      currency: 'USD',
      syncing: false,
      last_sync_at: 0,
      sync_error: '',
      balance: null,
      balance_at: 0,
      days: [],
    }
    expect(parseUpstreamBillingOverview(validOverview, 'billing', 4)).toEqual(
      validOverview
    )
    expect(() =>
      parseUpstreamBillingOverview(
        { ...validOverview, account_id: 5 },
        'billing',
        4
      )
    ).toThrow(ApiError)
    expect(() =>
      parseUpstreamBillingOverview(
        { ...validOverview, balance: 12.5 },
        'billing',
        4
      )
    ).toThrow(ApiError)
    expect(() =>
      parseUpstreamBillingOverview(
        {
          ...validOverview,
          days: [
            {
              day: '2026-02-30',
              actual_cost: '1.00',
              expected_cost: null,
              difference: null,
              requests: 1,
              status: 'ok',
              billed: true,
              final: true,
              partial: false,
              reasons: [],
            },
          ],
        },
        'billing',
        4
      )
    ).toThrow(ApiError)
    expect(() =>
      parseUpstreamBillingOverview(
        {
          ...validOverview,
          days: [
            {
              day: '2026-12-25',
              actual_cost: '1e2',
              expected_cost: null,
              difference: null,
              requests: 1,
              status: 'ok',
              billed: true,
              final: true,
              partial: false,
              reasons: [],
            },
          ],
        },
        'billing',
        4
      )
    ).toThrow(ApiError)
    expect(() =>
      parseUpstreamBillingOverview(
        {
          ...validOverview,
          days: [
            {
              day: '2026-12-25',
              actual_cost: '1.00',
              expected_cost: null,
              difference: null,
              requests: 1,
              status: 'bad_status',
              billed: true,
              final: true,
              partial: false,
              reasons: [],
            },
          ],
        },
        'billing',
        4
      )
    ).toThrow(ApiError)

    const validDetail = {
      account_id: 4,
      day: '2026-12-25',
      currency: 'USD',
      final: true,
      partial: false,
      models: [],
    }
    expect(
      parseUpstreamBillingDetail(validDetail, 'detail', 4, '2026-12-25')
    ).toEqual(validDetail)
    expect(() =>
      parseUpstreamBillingDetail(validDetail, 'detail', 4, '2026-12-24')
    ).toThrow(ApiError)
    expect(() =>
      parseUpstreamBillingSyncResult({ task_id: '', created: true }, 'sync')
    ).toThrow(ApiError)

    await expect(upstreamsApi.billing(0, 7)).rejects.toThrow(RangeError)
    await expect(upstreamsApi.billing(4, 0)).rejects.toThrow(RangeError)
    await expect(upstreamsApi.billingDetail(4, '2026-13-01')).rejects.toThrow(
      RangeError
    )
    await expect(upstreamsApi.syncBilling(0)).rejects.toThrow(RangeError)
  })

  it('fetches upstream models via keyed and keyless endpoints and validates inputs', async () => {
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        models: ['gpt-5', 'claude-4'],
        source: 'key',
        truncated: false,
      })
      .mockResolvedValueOnce({
        models: ['gemini-2.5-pro'],
        source: 'group_catalog',
        truncated: true,
      })
      .mockResolvedValueOnce({
        models: ['bad'],
        source: 'unknown',
        truncated: false,
      })

    const fromKey = await upstreamsApi.fetchModelsForKey(4, 12, {
      base_url: 'https://api.example.invalid/custom',
    })
    expect(fromKey).toEqual({
      models: ['gpt-5', 'claude-4'],
      source: 'key',
      truncated: false,
    })
    expect(post).toHaveBeenNthCalledWith(
      1,
      '/api/admin/upstreams/4/keys/12/models',
      { base_url: 'https://api.example.invalid/custom' },
      expect.objectContaining({ timeoutMs: expect.any(Number) })
    )

    const fromGroup = await upstreamsApi.fetchModels(4, {
      group_id: 10,
      group: 'standard',
    })
    expect(fromGroup).toEqual({
      models: ['gemini-2.5-pro'],
      source: 'group_catalog',
      truncated: true,
    })
    expect(post).toHaveBeenNthCalledWith(
      2,
      '/api/admin/upstreams/4/models',
      { group_id: 10, group: 'standard' },
      expect.objectContaining({ timeoutMs: expect.any(Number) })
    )

    await expect(upstreamsApi.fetchModels(4)).rejects.toThrow(ApiError)
    await expect(upstreamsApi.fetchModels(0)).rejects.toThrow(RangeError)
    await expect(upstreamsApi.fetchModelsForKey(4, 0)).rejects.toThrow(
      RangeError
    )
  })
})
