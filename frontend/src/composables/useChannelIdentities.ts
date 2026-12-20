import { ref, watch, type Ref } from 'vue'

import {
  channelIdentitiesApi,
  type ChannelIdentityItem,
} from '@/api/channelIdentities'
import { useLatestRequest } from '@/composables/useLatestRequest'

const BATCH = 500

/**
 * Hydrates persisted/default animal identity mappings for a list of channel IDs.
 * Failures keep the calling table usable and fall back to deterministic defaults.
 */
export function useChannelIdentities(
  channelIds: Ref<number[]>,
  canRead: Ref<boolean>
) {
  const identities = ref<Record<number, ChannelIdentityItem>>({})
  const loading = ref(false)
  const request = useLatestRequest()

  async function reload() {
    const ids = [...new Set(channelIds.value.filter((id) => id > 0))]
    if (!canRead.value || !ids.length) {
      request.cancel()
      identities.value = {}
      loading.value = false
      return
    }
    loading.value = true
    const result = await request.run(async (signal) => {
      const batches: Promise<ChannelIdentityItem[]>[] = []
      for (let start = 0; start < ids.length; start += BATCH) {
        batches.push(
          channelIdentitiesApi
            .list(ids.slice(start, start + BATCH), signal)
            .then((res) => res.items)
        )
      }
      return (await Promise.all(batches)).flat()
    })
    if (result.stale) return
    loading.value = false
    if (!result.ok) {
      identities.value = {}
      return
    }
    identities.value = Object.fromEntries(
      result.value.map((item) => [item.channel_id, item])
    )
  }

  watch([channelIds, canRead], () => void reload(), { immediate: true })

  return { identities, loading, reload }
}
