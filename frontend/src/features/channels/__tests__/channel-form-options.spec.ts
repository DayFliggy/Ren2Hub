import { describe, expect, it } from 'vitest'

import {
  formatIgnoredModelsCsv,
  normalizeHttp2ConnectionShards,
  normalizeHttpProtocol,
  normalizeToolLossPolicy,
  parseIgnoredModelsCsv,
} from '@/features/channels/lib/channel-options'
import {
  getHeaderPassthroughState,
  HEADER_PASSTHROUGH_ALL_KEY,
  setHeaderPassthrough,
} from '@/features/channels/lib/header-passthrough'
import {
  collectDisallowedStatusCodeRedirects,
  collectNewDisallowedStatusCodeRedirects,
} from '@/features/channels/lib/status-code-risk-guard'

describe('channel-options helpers', () => {
  it('normalizes http protocol and shards within 1..8', () => {
    expect(normalizeHttpProtocol('http1')).toBe('http1')
    expect(normalizeHttpProtocol(' HTTP1 ')).toBe('http1')
    expect(normalizeHttpProtocol('auto')).toBe('auto')
    expect(normalizeHttpProtocol(undefined)).toBe('auto')

    expect(normalizeHttp2ConnectionShards(0)).toBe(1)
    expect(normalizeHttp2ConnectionShards(-2)).toBe(1)
    expect(normalizeHttp2ConnectionShards('4')).toBe(4)
    expect(normalizeHttp2ConnectionShards(99)).toBe(8)
    expect(normalizeHttp2ConnectionShards('bad')).toBe(1)
  })

  it('normalizes tool loss policy and ignored models csv', () => {
    expect(normalizeToolLossPolicy('safe')).toBe('safe')
    expect(normalizeToolLossPolicy(' STRICT ')).toBe('strict')
    expect(normalizeToolLossPolicy('allow')).toBe('')
    expect(normalizeToolLossPolicy(null)).toBe('')

    expect(parseIgnoredModelsCsv('gpt-4o, , gpt-4o, claude-3.5 ')).toEqual([
      'gpt-4o',
      'claude-3.5',
    ])
    expect(formatIgnoredModelsCsv(['gpt-4o', 'gpt-4o', 'o3'])).toBe(
      'gpt-4o, o3'
    )
    expect(formatIgnoredModelsCsv('not-array')).toBe('')
  })
})

describe('header-passthrough helpers', () => {
  it('detects enabled, disabled, and invalid json states', () => {
    expect(getHeaderPassthroughState('')).toBe('disabled')
    expect(getHeaderPassthroughState('{"X-Foo":"bar"}')).toBe('disabled')
    expect(getHeaderPassthroughState('{"*":true}')).toBe('enabled')
    expect(getHeaderPassthroughState('{" * ":true}')).toBe('enabled')
    expect(getHeaderPassthroughState('{bad')).toBe('invalid')
  })

  it('toggles wildcard key while preserving other headers', () => {
    const enabled = setHeaderPassthrough('{"X-Trace":"1"}', true)
    expect(JSON.parse(enabled)).toEqual({
      [HEADER_PASSTHROUGH_ALL_KEY]: true,
      'X-Trace': '1',
    })

    const disabled = setHeaderPassthrough(enabled, false)
    expect(JSON.parse(disabled)).toEqual({ 'X-Trace': '1' })

    expect(setHeaderPassthrough('{"*":true}', false)).toBe('')
    expect(setHeaderPassthrough('{bad', true)).toBe('{bad')
  })
})

describe('status-code-risk-guard helpers', () => {
  it('collects non-self 504/524 redirects and diffs against original', () => {
    expect(
      collectDisallowedStatusCodeRedirects(
        JSON.stringify({
          '504': '500',
          '524': 503,
          '504 ': '504',
          '429': '500',
        })
      )
    ).toEqual(['504 -> 500', '524 -> 503'])

    expect(
      collectNewDisallowedStatusCodeRedirects(
        JSON.stringify({ '504': '500' }),
        JSON.stringify({ '504': '500', '524': '502' })
      )
    ).toEqual(['524 -> 502'])

    expect(
      collectNewDisallowedStatusCodeRedirects(
        JSON.stringify({ '504': '500' }),
        JSON.stringify({ '504': '500' })
      )
    ).toEqual([])
  })
})
