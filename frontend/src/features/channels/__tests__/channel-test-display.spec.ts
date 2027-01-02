import { describe, expect, it } from 'vitest'

import {
  applyGroupTestOverride,
  resolveChannelResponseDisplay,
} from '@/features/channels/lib/channel-test-display'

const t = (key: string, params?: Record<string, unknown>) =>
  params ? `${key}:${JSON.stringify(params)}` : key

describe('resolveChannelResponseDisplay', () => {
  it('renders measured 0ms as <1ms when test_time > 0', () => {
    const result = resolveChannelResponseDisplay(
      { response_time: 0, test_time: 1_786_742_400 },
      undefined,
      t,
      'en'
    )
    expect(result.text).toBe('<1ms')
    expect(result.tone).toBe('success')
    expect(result.title).toContain('channels.testedAt')
    expect(result.running).toBe(false)
  })

  it('renders untested when test_time is 0 and response_time is 0', () => {
    const result = resolveChannelResponseDisplay(
      { response_time: 0, test_time: 0 },
      undefined,
      t,
      'en'
    )
    expect(result.text).toBe('channels.notTested')
    expect(result.tone).toBe('neutral')
    expect(result.title).toBe('channels.notTested')
  })

  it('renders <1ms for an active ok override with timeMs = 0', () => {
    const result = resolveChannelResponseDisplay(
      { response_time: 0, test_time: 0 },
      { ok: true, timeMs: 0 },
      t,
      'en'
    )
    expect(result.text).toBe('<1ms')
    expect(result.tone).toBe('success')
    expect(result.title).toBe('channels.testStatusSuccess')
  })

  it('does not overwrite persisted response when skipped', () => {
    const next = applyGroupTestOverride(
      { 1: 'running', 2: { ok: true, timeMs: 120 } },
      1,
      { ok: false, skipped: true, message: 'unsupported' }
    )
    expect(next[1]).toBeUndefined()
    expect(next[2]).toEqual({ ok: true, timeMs: 120 })

    const display = resolveChannelResponseDisplay(
      { response_time: 245, test_time: 1_786_742_400 },
      { ok: false, skipped: true, message: 'unsupported' },
      t,
      'en'
    )
    expect(display.text).toBe('245ms')
    expect(display.tone).toBe('success')
  })
})
