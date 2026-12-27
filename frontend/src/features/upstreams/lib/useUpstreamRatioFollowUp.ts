import { ref, type Ref } from 'vue'

import {
  extractMarginFloorWarnings,
  type ProfitMarginWarning,
} from '@/api/profitControl'
import { upstreamsApi } from '@/api/upstreams'
import { upstreamErrorText } from './upstreamText'

export interface MarginConfirmState {
  channelId: number
  factor: string
  warnings: ProfitMarginWarning[]
}

export type FollowUpStateKind = 'known_off' | 'uncertain'

export interface RatioFollowUpOptions {
  accountId: () => number
  t: (key: string, values?: Record<string, unknown>) => string
  te: (key: string) => boolean
  followUpFailedKey: string
  marginSkippedKey: string
  verifiedOnKey: string
  verifiedOnErrorKey: string
  unverifiedKey: string
  successKey: string
  onToastSuccess: (message: string) => void
  onToastInfo: (message: string) => void
  onToastError: (message: string) => void
  onComplete: (channelId: number) => void
}

export interface RatioFollowUpController {
  pendingChannelId: Ref<number | null>
  followUpError: Ref<string>
  followUpKind: Ref<FollowUpStateKind | null>
  marginConfirm: Ref<MarginConfirmState | null>
  syncingFollowUp: Ref<boolean>
  enterPending: (
    channelId: number,
    message: string,
    kind?: FollowUpStateKind
  ) => void
  applyRatioSync: (
    channelId: number,
    factor: string,
    force?: boolean
  ) => Promise<'ok' | 'margin' | 'error'>
  confirmMarginForceSync: () => Promise<void>
  cancelMarginForceSync: () => void
  finishFollowUp: () => Promise<void>
  resetFollowUp: () => void
}

function ratioErrorText(
  code: string,
  t: RatioFollowUpOptions['t'],
  te: RatioFollowUpOptions['te']
): string {
  for (const key of [
    `upstreams.bindings.ratioErrors.${code}`,
    `upstreams.errors.${code}`,
  ]) {
    if (te(key)) return t(key)
  }
  return code
}

/**
 * Shared Step-2 ratio-sync follow-up state machine for upstream channel creation
 * and existing-channel binding.
 * - Distinguishes confirmed rejection (margin gate 409 or local pre-PATCH block:
 *   ratio_sync_enabled is known to remain false) from uncertain write outcomes
 *   (network/5xx/probe error after UpdateUpstreamBinding may have persisted true).
 * - On uncertain finish, queries upstreamsApi.bindings() to report actual server
 *   state instead of falsely claiming ratio sync stayed off.
 */
export function useUpstreamRatioFollowUp(
  options: RatioFollowUpOptions
): RatioFollowUpController {
  const pendingChannelId = ref<number | null>(null)
  const followUpError = ref('')
  const followUpKind = ref<FollowUpStateKind | null>(null)
  const marginConfirm = ref<MarginConfirmState | null>(null)
  const syncingFollowUp = ref(false)

  function resetFollowUp() {
    pendingChannelId.value = null
    followUpError.value = ''
    followUpKind.value = null
    marginConfirm.value = null
    syncingFollowUp.value = false
  }

  function enterPending(
    channelId: number,
    message: string,
    kind: FollowUpStateKind = 'known_off'
  ) {
    pendingChannelId.value = channelId
    followUpError.value = message
    followUpKind.value = kind
    marginConfirm.value = null
  }

  async function applyRatioSync(
    channelId: number,
    factor: string,
    force = false
  ): Promise<'ok' | 'margin' | 'error'> {
    pendingChannelId.value = channelId
    followUpError.value = ''
    syncingFollowUp.value = true
    try {
      await upstreamsApi.updateBinding(
        options.accountId(),
        channelId,
        {
          ratio_sync_enabled: true,
          ratio_sync_factor: factor,
        },
        undefined,
        force
      )
      return 'ok'
    } catch (cause) {
      if (!force) {
        const warnings = extractMarginFloorWarnings(cause)
        if (warnings) {
          // Margin gate rejects before UpdateUpstreamBinding commits; if a prior
          // attempt was already uncertain, preserve 'uncertain'.
          if (followUpKind.value !== 'uncertain') {
            followUpKind.value = 'known_off'
          }
          marginConfirm.value = { channelId, factor, warnings }
          return 'margin'
        }
      }
      followUpKind.value = 'uncertain'
      const message = options.t(options.followUpFailedKey, {
        id: channelId,
        text: upstreamErrorText(cause, options.t, options.te),
      })
      followUpError.value = message
      options.onToastError(message)
      return 'error'
    } finally {
      syncingFollowUp.value = false
    }
  }

  async function confirmMarginForceSync() {
    const pending = marginConfirm.value
    if (!pending || syncingFollowUp.value) return
    marginConfirm.value = null
    const outcome = await applyRatioSync(
      pending.channelId,
      pending.factor,
      true
    )
    if (outcome === 'ok') {
      const id = pending.channelId
      resetFollowUp()
      options.onToastSuccess(options.t(options.successKey, { id }))
      options.onComplete(id)
    }
  }

  async function finishFollowUp() {
    if (syncingFollowUp.value) return
    const id = pendingChannelId.value
    const kind = followUpKind.value
    if (id === null) return

    if (kind === 'known_off') {
      resetFollowUp()
      options.onToastInfo(options.t(options.marginSkippedKey, { id }))
      options.onComplete(id)
      return
    }

    syncingFollowUp.value = true
    try {
      const rows = await upstreamsApi.bindings(options.accountId())
      const binding = rows.find((item) => item.channel_id === id)
      resetFollowUp()
      if (!binding) {
        options.onToastInfo(options.t(options.unverifiedKey, { id }))
      } else if (!binding.ratio_sync_enabled) {
        options.onToastInfo(options.t(options.marginSkippedKey, { id }))
      } else if (binding.ratio_sync_error) {
        options.onToastInfo(
          options.t(options.verifiedOnErrorKey, {
            id,
            text: ratioErrorText(
              binding.ratio_sync_error,
              options.t,
              options.te
            ),
          })
        )
      } else {
        options.onToastInfo(
          options.t(options.verifiedOnKey, {
            id,
            factor: binding.ratio_sync_factor,
          })
        )
      }
      options.onComplete(id)
    } catch {
      resetFollowUp()
      options.onToastInfo(options.t(options.unverifiedKey, { id }))
      options.onComplete(id)
    } finally {
      syncingFollowUp.value = false
    }
  }

  function cancelMarginForceSync() {
    const pending = marginConfirm.value
    marginConfirm.value = null
    if (!pending) return
    pendingChannelId.value = pending.channelId
    if (followUpKind.value !== 'uncertain') {
      followUpKind.value = 'known_off'
    }
    void finishFollowUp()
  }

  return {
    pendingChannelId,
    followUpError,
    followUpKind,
    marginConfirm,
    syncingFollowUp,
    enterPending,
    applyRatioSync,
    confirmMarginForceSync,
    cancelMarginForceSync,
    finishFollowUp,
    resetFollowUp,
  }
}
