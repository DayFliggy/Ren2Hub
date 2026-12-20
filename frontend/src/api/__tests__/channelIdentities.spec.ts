import { beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/api/client'
import {
  channelIdentitiesApi,
  parseChannelIdentityList,
} from '@/api/channelIdentities'
import { ApiError } from '@/api/types'
import {
  ANIMAL_SPECIES,
  defaultChannelAnimal,
  localizedAnimalName,
} from '@/constants/animalIdentities'
import fixture from '../../../tests/fixtures/native/channel-identities.get.json'

vi.mock('@/api/client', () => ({
  api: { get: vi.fn(), put: vi.fn(), delete: vi.fn() },
}))

beforeEach(() => vi.resetAllMocks())

describe('channel animal identities contract', () => {
  it('parses the Go-generated channel-identities fixture', async () => {
    vi.mocked(api.get).mockResolvedValueOnce(structuredClone(fixture.data))
    const list = await channelIdentitiesApi.list()
    expect(list.species).toHaveLength(ANIMAL_SPECIES.length)
    expect(list.items).toHaveLength(2)
    expect(list.items[0]).toMatchObject({
      channel_id: 9,
      channel_name: 'Claude 生产专线',
      animal_key: 'snow_leopard',
      display_name: '雪豹专线',
      display_name_en: 'Snow Leopard Prime',
      customized: true,
      upstream_account_id: 4,
    })
    expect(list.items[1]).toMatchObject({
      channel_id: 12,
      customized: false,
    })
  })

  it('rejects malformed list payloads', () => {
    expect(() =>
      parseChannelIdentityList({ species: [], items: [{ channel_id: 0 }] })
    ).toThrow(ApiError)
  })

  it('updates and resets a channel identity via PUT / DELETE', async () => {
    const resolved = {
      channel_id: 12,
      animal_key: 'red_fox',
      display_name: '赤狐专线',
      display_name_en: 'Red Fox Line',
      customized: true,
      updated_at: 1800000200,
    }
    vi.mocked(api.put).mockResolvedValueOnce(resolved)
    const saved = await channelIdentitiesApi.update(12, {
      animal_key: 'red_fox',
      display_name: '赤狐专线',
      display_name_en: 'Red Fox Line',
    })
    expect(api.put).toHaveBeenCalledWith(
      '/api/admin/channel-identities/12',
      {
        animal_key: 'red_fox',
        display_name: '赤狐专线',
        display_name_en: 'Red Fox Line',
      },
      { signal: undefined }
    )
    expect(saved).toEqual(resolved)

    vi.mocked(api.delete).mockResolvedValueOnce({
      ...resolved,
      customized: false,
      updated_at: 0,
    })
    const reset = await channelIdentitiesApi.reset(12)
    expect(api.delete).toHaveBeenCalledWith(
      '/api/admin/channel-identities/12',
      undefined,
      { signal: undefined }
    )
    expect(reset.customized).toBe(false)
  })

  it('keeps frontend deterministic fallback aligned with backend species catalog', () => {
    const first = defaultChannelAnimal(1)
    const cycle2 = defaultChannelAnimal(1 + ANIMAL_SPECIES.length)
    expect(cycle2.animalKey).toBe(first.animalKey)
    expect(cycle2.displayName).toBe(`${first.displayName} 2`)
    expect(
      localizedAnimalName(
        { name: '雪豹专线', displayNameEn: 'Snow Leopard Prime' },
        'en'
      )
    ).toBe('Snow Leopard Prime')
    expect(
      localizedAnimalName(
        { name: '雪豹专线', displayNameEn: 'Snow Leopard Prime' },
        'zh-CN'
      )
    ).toBe('雪豹专线')
  })
})
