import type { ChannelModelTestResult } from '@/composables/useAdminChannels'
import {
  adminChannelResponseText,
  adminChannelResponseTone,
} from '@/constants/adminChannels'
import type { AdminChannel } from '@/types/console'
import { relativeTime } from '@/utils/format'

export interface ChannelResponseDisplay {
  tone: 'neutral' | 'success' | 'warning' | 'danger'
  text: string
  title: string
  running: boolean
}

export type ChannelGroupTestOverride = ChannelModelTestResult | 'running'

/**
 * Resolves the response chip for both desktop table rows and mobile cards.
 * Uses the active batch-test override first, then falls back to persisted
 * response_time + test_time (so a measured 0ms renders as "<1ms" instead of
 * "Not tested").
 */
export function resolveChannelResponseDisplay(
  channel: Pick<AdminChannel, 'response_time' | 'test_time'>,
  override: ChannelGroupTestOverride | undefined,
  t: (key: string, params?: Record<string, unknown>) => string,
  locale: string
): ChannelResponseDisplay {
  if (override === 'running') {
    return {
      tone: 'warning',
      text: t('channels.testStatusRunning'),
      title: t('channels.testStatusRunning'),
      running: true,
    }
  }
  if (override && !override.skipped) {
    if (override.ok) {
      const timeMs = override.timeMs ?? 0
      return {
        tone: adminChannelResponseTone(timeMs, true),
        text: adminChannelResponseText(timeMs, t('channels.notTested'), true),
        title: t('channels.testStatusSuccess'),
        running: false,
      }
    }
    return {
      tone: 'danger',
      text: t('channels.testStatusFailed'),
      title: override.message ?? t('channels.testStatusFailed'),
      running: false,
    }
  }
  const tested = channel.test_time > 0
  return {
    tone: adminChannelResponseTone(channel.response_time, tested),
    text: adminChannelResponseText(
      channel.response_time,
      t('channels.notTested'),
      tested
    ),
    title: tested
      ? t('channels.testedAt', {
          time: relativeTime(channel.test_time, locale),
        })
      : t('channels.notTested'),
    running: false,
  }
}

/**
 * Applies a single channel's batch-test result to the in-memory override map.
 * Skipped results clear the running state without overwriting persisted values.
 */
export function applyGroupTestOverride(
  current: Record<number, ChannelGroupTestOverride>,
  channelId: number,
  result: ChannelModelTestResult
): Record<number, ChannelGroupTestOverride> {
  if (result.skipped) {
    if (!(channelId in current)) return current
    const next = { ...current }
    delete next[channelId]
    return next
  }
  return {
    ...current,
    [channelId]: result,
  }
}
