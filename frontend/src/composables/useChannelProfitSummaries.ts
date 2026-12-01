import { ref, watch, type Ref } from 'vue'
import {
  profitControlApi,
  type ProfitChannelVerdict,
} from '@/api/profitControl'
import { useLatestRequest } from '@/composables/useLatestRequest'
import type { AdminChannel } from '@/types/console'

const BATCH_LIMIT = 500

export function useChannelProfitSummaries(
  rows: Ref<AdminChannel[]>,
  enabled: Ref<boolean>
) {
  const summaries = ref<Record<number, ProfitChannelVerdict>>({})
  const request = useLatestRequest()
  let loadSequence = 0

  async function refresh() {
    const sequence = ++loadSequence
    const ids = [...new Set(rows.value.map((ch) => ch.id))].slice(
      0,
      BATCH_LIMIT
    )
    if (!enabled.value || !ids.length) {
      request.cancel()
      summaries.value = {}
      return
    }
    // Preserve entries updated individually while this batch fetch is in flight.
    const before = summaries.value
    const run = await request.run((signal) =>
      profitControlApi.listChannelSummaries(ids, signal)
    )
    if (run.stale || sequence !== loadSequence || !run.ok) return
    const current = summaries.value
    summaries.value = Object.fromEntries(
      run.value.map((item) => {
        const saved = current[item.channel_id]
        const updatedDuringRequest =
          saved !== undefined && saved !== before[item.channel_id]
        return [item.channel_id, updatedDuringRequest ? saved : item]
      })
    )
  }

  watch(
    () => [rows.value, enabled.value] as const,
    () => void refresh(),
    { immediate: true }
  )

  function update(verdict: ProfitChannelVerdict) {
    summaries.value = { ...summaries.value, [verdict.channel_id]: verdict }
  }

  return { summaries, refresh, update }
}
