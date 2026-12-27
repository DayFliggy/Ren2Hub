import { beforeAll, describe, expect, it } from 'vitest'

import type { ChannelUpstreamRatio } from '@/api/channelUpstreamRatio'
import type { UpstreamAccount, UpstreamRemoteKey } from '@/api/upstreams'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import { fromDateTimeLocal } from '@/utils/format'
import {
  buildKeyInput,
  defaultKeyForm,
  effectiveChannelBaseUrl,
  groupOptions,
  normalizeBoundedPositiveRatio,
  presetExpiryDateTimeLocal,
  previewNewapiQuotaAmount,
  previewUpstreamRatio,
  resolveKeyGroup,
  roundDecimalHalfUp,
} from '../upstreamKeyForm'
import fixture from '../../../../../tests/fixtures/native/upstreams.get.json'

const t = (key: string, values?: Record<string, unknown>) =>
  i18n.global.t(key, values ?? {})

function makeAccount(patch: Partial<UpstreamAccount> = {}): UpstreamAccount {
  const base = structuredClone(
    fixture.list.data[0]
  ) as unknown as UpstreamAccount
  return { ...base, ...patch }
}

function makeKey(patch: Partial<UpstreamRemoteKey> = {}): UpstreamRemoteKey {
  const base = structuredClone(
    fixture.newapi_keys.data[0]
  ) as unknown as UpstreamRemoteKey
  return { ...base, ...patch }
}

function makeChannelRatio(
  patch: Partial<ChannelUpstreamRatio> = {}
): ChannelUpstreamRatio {
  return {
    channel_id: 9,
    kind: 'sub2api',
    source: 'sub2api',
    mode: 'auto',
    status: 'ok',
    ratio: '1.5',
    effective_ratio: '4.5',
    group_name: 'Team',
    mapping: 'account',
    token_name: 'plus',
    stale: false,
    received_at: 1800000000,
    next_probe_at: 1800001800,
    last_error: '',
    version: 1,
    sub2api: null,
    groups: [],
    ...patch,
  }
}

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

describe('upstreamKeyForm helpers', () => {
  it('formats group options with default name, ratio, and Sub2API platform', () => {
    const subAccount = makeAccount({
      platform: 'sub2api',
      site_meta: {
        ...makeAccount().site_meta,
        upstream_group: 'default-sub',
      },
      upstream_groups: [
        { id: 10, name: 'GPTPlus', platform: 'openai', ratio: '0.8' },
        { id: 11, name: 'Anti', platform: 'antigravity', ratio: 'auto' },
      ],
    })
    const options = groupOptions(subAccount, false, t)
    expect(options).toEqual([
      { value: '', label: '站点默认分组（default-sub）' },
      { value: '10', label: 'GPTPlus · 0.8× (openai)' },
      { value: '11', label: 'Anti · 自动 (antigravity)' },
    ])
  })

  it('matches backend 8-decimal half-up rounding and boundary checks', () => {
    expect(roundDecimalHalfUp('0.000000001', 8)).toBe('0')
    expect(roundDecimalHalfUp('1000.000000002', 8)).toBe('1000')
    expect(roundDecimalHalfUp('1.000000005', 8)).toBe('1.00000001')

    const one = { id: 1, name: 'One', platform: 'openai', ratio: '1' }
    const two = { id: 2, name: 'Two', platform: 'openai', ratio: '2' }
    expect(previewUpstreamRatio(one, '0.000000001')).toEqual({
      kind: 'out_of_range',
      source: 'group_estimate',
      upstream: '1',
      factor: '0.000000001',
    })
    expect(previewUpstreamRatio(two, '500.000000001')).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '2',
      factor: '500.000000001',
      target: '1000',
    })
    expect(previewUpstreamRatio(two, '600')).toEqual({
      kind: 'out_of_range',
      source: 'group_estimate',
      upstream: '2',
      factor: '600',
    })
  })

  it('handles platform-specific live channel ratio precedence and missing effective_ratio safely', () => {
    const group = { id: 7, name: 'Team', platform: 'openai', ratio: '1.5' }
    // Sub2API peak-adjusted effective_ratio beats snapshot 1.5
    expect(
      previewUpstreamRatio(group, '2', {
        platform: 'sub2api',
        channelRatio: makeChannelRatio({ effective_ratio: '4.5' }),
      })
    ).toEqual({
      kind: 'computed',
      source: 'channel_effective',
      upstream: '4.5',
      factor: '2',
      target: '9',
    })
    // Sub2API empty effective_ratio must NOT treat base ratio as channel_effective
    expect(
      previewUpstreamRatio(group, '2', {
        platform: 'sub2api',
        channelRatio: makeChannelRatio({ ratio: '1.5', effective_ratio: '' }),
      })
    ).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '1.5',
      factor: '2',
      target: '3',
    })
    // Manual override applies on both Sub2API and NewAPI
    expect(
      previewUpstreamRatio(group, '1.5', {
        platform: 'newapi',
        channelRatio: makeChannelRatio({
          source: 'newapi',
          mode: 'manual',
          status: 'failed',
          ratio: '2',
          effective_ratio: '2',
        }),
      })
    ).toEqual({
      kind: 'computed',
      source: 'channel_manual',
      upstream: '2',
      factor: '1.5',
      target: '3',
    })
    // NewAPI pre-bind auto ratio is replaced on bind -> must use key group (including auto)
    expect(
      previewUpstreamRatio(
        { id: null, name: 'auto', platform: '', ratio: '1' },
        '2',
        {
          platform: 'newapi',
          channelRatio: makeChannelRatio({
            source: 'newapi',
            mode: 'auto',
            status: 'ok',
            ratio: '1',
            effective_ratio: '1',
          }),
        }
      )
    ).toEqual({ kind: 'auto' })
    expect(
      previewUpstreamRatio(
        { id: null, name: 'vip', platform: '', ratio: '3' },
        '2',
        {
          platform: 'newapi',
          channelRatio: makeChannelRatio({
            source: 'newapi',
            mode: 'auto',
            status: 'ok',
            ratio: '1',
            effective_ratio: '1',
          }),
        }
      )
    ).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '3',
      factor: '2',
      target: '6',
    })
    // Stale channel ratio falls back to group snapshot estimate
    expect(
      previewUpstreamRatio(group, '2', {
        platform: 'sub2api',
        channelRatio: makeChannelRatio({ stale: true }),
      })
    ).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '1.5',
      factor: '2',
      target: '3',
    })
  })

  it('treats Sub2API group named auto as numeric instead of auto ratio', () => {
    const subAutoGroup = {
      id: 15,
      name: 'auto',
      platform: 'openai',
      ratio: '2',
    }
    expect(
      previewUpstreamRatio(subAutoGroup, '1.5', { platform: 'sub2api' })
    ).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '2',
      factor: '1.5',
      target: '3',
    })
    expect(
      previewUpstreamRatio(subAutoGroup, '600', { platform: 'sub2api' })
    ).toEqual({
      kind: 'out_of_range',
      source: 'group_estimate',
      upstream: '2',
      factor: '600',
    })
    // Explicit ratio "auto" still yields kind: 'auto' regardless of platform
    expect(
      previewUpstreamRatio(
        { id: 16, name: 'auto', platform: 'openai', ratio: 'auto' },
        '600',
        { platform: 'sub2api' }
      )
    ).toEqual({ kind: 'auto' })
  })

  it('normalizes scientific-notation and bounded decimal ratios matching backend ParseBoundedRatio', () => {
    expect(normalizeBoundedPositiveRatio('1e-9')).toBe('0.000000001')
    expect(normalizeBoundedPositiveRatio('2e0')).toBe('2')
    expect(normalizeBoundedPositiveRatio('1.5E+2')).toBe('150')
    expect(normalizeBoundedPositiveRatio('001.2500')).toBe('1.25')
    expect(normalizeBoundedPositiveRatio('1e-18')).toBe('0.000000000000000001')
    expect(normalizeBoundedPositiveRatio('1e18')).toBe('1000000000000000000')
    // High-precision mantissa preserved without binary floating-point rounding
    expect(normalizeBoundedPositiveRatio('1.00000000000000005e0')).toBe(
      '1.00000000000000005'
    )
    // Rejects out-of-bounds exponents, non-positive values, and len > 64
    expect(normalizeBoundedPositiveRatio('1e-19')).toBeNull()
    expect(normalizeBoundedPositiveRatio('1e19')).toBeNull()
    expect(normalizeBoundedPositiveRatio('1e10000000')).toBeNull()
    expect(normalizeBoundedPositiveRatio('0')).toBeNull()
    expect(normalizeBoundedPositiveRatio('-2e0')).toBeNull()
    expect(normalizeBoundedPositiveRatio('1' + '0'.repeat(64))).toBeNull()

    // Parity between scientific notation and plain decimals in previewUpstreamRatio
    const sciTiny = { id: 1, name: 'Tiny', platform: 'openai', ratio: '1e-9' }
    const plainTiny = {
      id: 1,
      name: 'Tiny',
      platform: 'openai',
      ratio: '0.000000001',
    }
    expect(previewUpstreamRatio(sciTiny, '1', { platform: 'sub2api' })).toEqual(
      previewUpstreamRatio(plainTiny, '1', { platform: 'sub2api' })
    )
    expect(previewUpstreamRatio(sciTiny, '1', { platform: 'sub2api' })).toEqual(
      {
        kind: 'out_of_range',
        source: 'group_estimate',
        upstream: '0.000000001',
        factor: '1',
      }
    )

    const sciTwo = { id: 2, name: 'Two', platform: 'openai', ratio: '2e0' }
    const plainTwo = { id: 2, name: 'Two', platform: 'openai', ratio: '2' }
    expect(
      previewUpstreamRatio(sciTwo, '600', { platform: 'sub2api' })
    ).toEqual(previewUpstreamRatio(plainTwo, '600', { platform: 'sub2api' }))
    expect(
      previewUpstreamRatio(sciTwo, '600', { platform: 'sub2api' })
    ).toEqual({
      kind: 'out_of_range',
      source: 'group_estimate',
      upstream: '2',
      factor: '600',
    })
    expect(
      previewUpstreamRatio(sciTwo, '1.5', { platform: 'sub2api' })
    ).toEqual({
      kind: 'computed',
      source: 'group_estimate',
      upstream: '2',
      factor: '1.5',
      target: '3',
    })
    // Live channel effective_ratio in scientific notation is also normalized & bounded
    expect(
      previewUpstreamRatio(plainTwo, '1', {
        platform: 'sub2api',
        channelRatio: makeChannelRatio({ effective_ratio: '1e-9' }),
      })
    ).toEqual({
      kind: 'out_of_range',
      source: 'channel_effective',
      upstream: '0.000000001',
      factor: '1',
    })
    // Exponent beyond backend [-18, 18] falls back to unknown
    expect(
      previewUpstreamRatio(
        { id: 3, name: 'HugeExp', platform: 'openai', ratio: '1e19' },
        '1',
        { platform: 'sub2api' }
      )
    ).toEqual({ kind: 'unknown' })
  })

  it('never falls back to same-name different-ID or default group for Sub2API missing group IDs', () => {
    const acc = makeAccount({
      platform: 'sub2api',
      site_meta: { ...makeAccount().site_meta, upstream_group: 'SharedName' },
      upstream_groups: [
        { id: 1, name: 'SharedName', platform: 'antigravity', ratio: '0.8' },
      ],
    })
    expect(
      resolveKeyGroup(
        acc,
        makeKey({ upstream_group_id: 99, upstream_group: 'SharedName' })
      )
    ).toBeNull()
    expect(resolveKeyGroup(acc, null, '99')).toBeNull()
    expect(resolveKeyGroup(acc, makeKey({ upstream_group_id: 1 }))).toEqual(
      acc.upstream_groups[0]
    )
  })

  it('converts NewAPI raw quota units with single half-up rounding and handles leading zeros', () => {
    const meta = {
      ...makeAccount().site_meta,
      quota_per_unit: 500_000,
      quota_display_type: 'CNY',
      usd_exchange_rate: 7.13,
    }
    expect(previewNewapiQuotaAmount('22791', meta)).toBe('¥0.32')
    expect(previewNewapiQuotaAmount('0', meta)).toBe('¥0.00')
    expect(previewNewapiQuotaAmount('00', meta)).toBe('¥0.00')
    expect(previewNewapiQuotaAmount('0123', meta)).toBe('¥0.00')
    expect(previewNewapiQuotaAmount('0022791', meta)).toBe('¥0.32')
    expect(
      previewNewapiQuotaAmount('5000000', {
        ...meta,
        quota_display_type: 'USD',
      })
    ).toBe('$10.00')
    expect(previewNewapiQuotaAmount('not-a-number', meta)).toBeNull()
  })

  it('computes effective base URL for Sub2API known, antigravity, unknown, and NewAPI', () => {
    const sub = makeAccount({
      platform: 'sub2api',
      base_url: 'https://api.example.com/',
    })
    expect(effectiveChannelBaseUrl(sub, 'openai', '')).toBe(
      'https://api.example.com/'
    )
    expect(effectiveChannelBaseUrl(sub, 'antigravity', '')).toBe(
      'https://api.example.com/antigravity'
    )
    expect(effectiveChannelBaseUrl(sub, null, '')).toBe('')
    expect(effectiveChannelBaseUrl(sub, 'custom_vendor', '')).toBe('')
    expect(
      effectiveChannelBaseUrl(sub, null, 'https://api.example.com/v2')
    ).toBe('https://api.example.com/v2')

    const newapi = makeAccount({
      platform: 'newapi',
      base_url: 'https://new.example.com',
    })
    expect(effectiveChannelBaseUrl(newapi, null, '')).toBe(
      'https://new.example.com'
    )
  })

  it('builds exact +N days datetime-local value for expiry presets', () => {
    const nowMs = Date.UTC(2026, 11, 27, 4, 30, 0)
    const result = presetExpiryDateTimeLocal(7, nowMs)
    const parsedSec = fromDateTimeLocal(result)
    expect(parsedSec).toBe(Math.floor(nowMs / 1000) + 7 * 86_400)
  })

  it('builds platform-specific key inputs for Sub2API and NewAPI', () => {
    const subForm = {
      ...defaultKeyForm('sub2api', null),
      name: 'sub-key',
      group: '10',
      expiryMode: 'days' as const,
      days: '30',
      quotaMode: 'limited' as const,
      quota: '25.5',
    }
    expect(buildKeyInput('sub2api', subForm, null)).toEqual({
      input: {
        name: 'sub-key',
        upstream_group_id: 10,
        expires_in_days: 30,
        quota: 25.5,
      },
    })

    const newapiForm = {
      ...defaultKeyForm('newapi', null),
      name: 'newapi-key',
      group: 'vip',
      expiryMode: 'never' as const,
      quotaMode: 'limited' as const,
      quota: '500000',
    }
    expect(buildKeyInput('newapi', newapiForm, null)).toEqual({
      input: {
        name: 'newapi-key',
        upstream_group: 'vip',
        expired_time: -1,
        unlimited_quota: false,
        remain_quota: 500000,
      },
    })

    const overBytes = {
      ...defaultKeyForm('newapi', null),
      name: '中'.repeat(17),
    }
    expect(buildKeyInput('newapi', overBytes, null)).toEqual({
      error: 'upstreams.keyForm.nameTooLong',
      values: { bytes: 51 },
    })
  })
})
