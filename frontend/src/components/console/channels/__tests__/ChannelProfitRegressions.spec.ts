import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/types'
import {
  CHANNEL_PROFIT_CONFLICT,
  MARGIN_BELOW_FLOOR_CODE,
  profitControlApi,
  type ProfitChannelDetailView,
  type ProfitChannelVerdict,
} from '@/api/profitControl'
import { channelUpstreamRatioApi } from '@/api/channelUpstreamRatio'
import { upstreamsApi, type UpstreamBinding } from '@/api/upstreams'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useChannelProfitSummaries } from '@/composables/useChannelProfitSummaries'
import type { AdminChannel } from '@/types/console'
import ChannelProfitConfigPanel from '../ChannelProfitConfigPanel.vue'
import ChannelUpstreamRatioDialog from '../ChannelUpstreamRatioDialog.vue'

vi.mock('@/api/profitControl', async (original) => {
  const actual = await original<typeof import('@/api/profitControl')>()
  return {
    ...actual,
    profitControlApi: {
      ...actual.profitControlApi,
      listChannelSummaries: vi.fn(),
      getChannelDetail: vi.fn(),
      saveChannelConfig: vi.fn(),
      evaluate: vi.fn(),
    },
  }
})

vi.mock('@/api/channelUpstreamRatio', async (original) => {
  const actual = await original<typeof import('@/api/channelUpstreamRatio')>()
  return {
    ...actual,
    channelUpstreamRatioApi: {
      ...actual.channelUpstreamRatioApi,
      get: vi.fn(),
    },
  }
})

vi.mock('@/api/upstreams', async (original) => {
  const actual = await original<typeof import('@/api/upstreams')>()
  return {
    ...actual,
    upstreamsApi: {
      ...actual.upstreamsApi,
      updateBinding: vi.fn(),
    },
  }
})

function makeChannel(id: number, name: string): AdminChannel {
  return {
    id,
    name,
    type: 1,
    status: 1,
    models: 'gpt-5',
    channel_ratio: '1',
    priority: 0,
    weight: 0,
    max_concurrency: 0,
  } as AdminChannel
}

function makeVerdict(id: number, status: 'ok' | 'fail'): ProfitChannelVerdict {
  return {
    channel_id: id,
    channel_name: `ch-${id}`,
    channel_status: 1,
    channel_type: 1,
    channel_ratio: '1',
    ratio_sync_enabled: false,
    exempt: false,
    target_margin_percent: '30',
    buffer_percent: '5',
    enforce_mode: 'exclude',
    all_fail_policy: 'allow_cheapest',
    cost_share: '0.65',
    net_revenue_cny: '1',
    cost_cap_cny: '0.65',
    worst_cost_cny: status === 'fail' ? '0.9' : '0.4',
    worst_margin_percent: status === 'fail' ? '10' : '60',
    status,
    basis: {
      known: true,
      upstream_ratio: status === 'fail' ? '0.9' : '0.4',
      upstream_ratio_source: 'manual',
      upstream_ratio_stale: false,
      peak_applied: false,
      recharge_price_cny: '1',
      recharge_price_source: 'global',
      base_cost_cny: status === 'fail' ? '0.9' : '0.4',
    },
    failing_models: status === 'fail' ? ['gpt-5'] : [],
    model_verdicts: [],
  }
}

function makeDetail(
  id: number,
  version: number,
  price: string
): ProfitChannelDetailView {
  return {
    config: {
      channel_id: id,
      version,
      recharge_price_cny: price,
      fallback_upstream_ratio: '',
      model_price_ratios: '{}',
      exempt: false,
      target_margin_percent: '',
      buffer_percent: '',
      enforce_mode: '',
      all_fail_policy: '',
      updated_at: 1800000000,
      updated_by: 1,
    },
    configured: version > 0,
    account_default_recharge_price_cny: '',
    global_default_recharge_price_cny: '1',
    site_charge_price_cny: '1',
    site_charge_price_source: 'epay_price',
    effective_bonus_percent: '0',
    net_revenue_factor: '1',
    verdict: makeVerdict(id, 'ok'),
  }
}

describe('profit control frontend regressions', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('keeps draft and shows conflict banner on 409 channel_profit_conflict', async () => {
    vi.mocked(profitControlApi.getChannelDetail)
      .mockResolvedValueOnce(makeDetail(10, 1, '0.8'))
      .mockResolvedValueOnce(makeDetail(10, 2, '0.9'))
    vi.mocked(profitControlApi.saveChannelConfig).mockRejectedValueOnce(
      new ApiError('conflict', {
        status: 409,
        code: CHANNEL_PROFIT_CONFLICT,
      })
    )

    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      fallbackLocale: 'en',
      messages: {
        'zh-CN': { common: { cancel: '取消', confirm: '确认' } },
        en: {},
      },
    })
    const wrapper = mount(ChannelProfitConfigPanel, {
      props: { channelId: 10, canWrite: true },
      global: { plugins: [i18n] },
    })
    await flushPromises()

    const priceInput = wrapper.find(
      'input[name="channel-profit-recharge-price"]'
    )
    await priceInput.setValue('0.75')
    await wrapper.find('[data-channel-profit-save]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-channel-profit-conflict]').exists()).toBe(true)
    expect(wrapper.find('[data-channel-profit-conflict]').text()).toContain(
      'v2'
    )
    // User draft must NOT be overwritten on 409 conflict.
    expect((priceInput.element as HTMLInputElement).value).toBe('0.75')
  })

  it('ignores late 409 MARGIN_BELOW_FLOOR from channel A after switching dialog to channel B', async () => {
    let rejectA!: (err: unknown) => void
    vi.mocked(upstreamsApi.updateBinding).mockImplementationOnce(
      () =>
        new Promise<void>((_, reject) => {
          rejectA = reject
        })
    )
    vi.mocked(channelUpstreamRatioApi.get).mockResolvedValue({
      channel_id: 1,
      kind: 'newapi',
      source: 'newapi',
      mode: 'manual',
      status: 'ok',
      ratio: '0.5',
      effective_ratio: '0.5',
      group_name: '',
      mapping: '',
      token_name: '',
      stale: false,
      received_at: 1800000000,
      next_probe_at: 1800001800,
      last_error: '',
      version: 1,
      sub2api: null,
      groups: [],
    })

    const bindingA: UpstreamBinding = {
      id: 1,
      account_id: 100,
      remote_key_id: 1,
      channel_id: 1,
      channel_created_time: 1000,
      stale: false,
      remote_status: 'active',
      ratio_sync_enabled: false,
      ratio_sync_factor: '1',
      ratio_sync_error: '',
    }
    const bindingB: UpstreamBinding = {
      ...bindingA,
      id: 2,
      channel_id: 2,
    }

    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      fallbackLocale: 'en',
      missingWarn: false,
      fallbackWarn: false,
      messages: { 'zh-CN': {}, en: {} },
    })
    const wrapper = mount(ChannelUpstreamRatioDialog, {
      props: {
        channel: makeChannel(1, 'ch-A'),
        binding: bindingA,
        canOperate: true,
        canWrite: true,
        canManageBinding: true,
      },
      global: { plugins: [i18n], stubs: { Teleport: true } },
    })
    await flushPromises()

    await wrapper.find('input[name="ratio-dialog-sync-factor"]').setValue('0.4')
    await wrapper.find('[data-upstream-ratio-save-sync]').trigger('click')

    // Switch dialog to channel B before channel A's 409 arrives.
    await wrapper.setProps({
      channel: makeChannel(2, 'ch-B'),
      binding: bindingB,
    })
    await flushPromises()

    rejectA(
      new ApiError('below floor', {
        status: 409,
        code: MARGIN_BELOW_FLOOR_CODE,
        data: [
          {
            channel_id: 1,
            channel_name: 'ch-A',
            channel_ratio: '0.2',
            cost_cap_cny: '0.5',
            worst_cost_cny: '0.9',
            worst_margin_percent: '10',
            enforce_mode: 'exclude',
            failing_models: ['gpt-5'],
          },
        ],
      })
    )
    await flushPromises()

    const confirmDialogs = wrapper.findAllComponents(ConfirmDialog)
    expect(confirmDialogs.some((d) => d.props('open'))).toBe(false)
    expect(upstreamsApi.updateBinding).toHaveBeenCalledTimes(1)
  })

  it('preserves newer individual verdict update when an older batch summary fetch resolves late', async () => {
    let resolveBatch!: (rows: ProfitChannelVerdict[]) => void
    vi.mocked(profitControlApi.listChannelSummaries).mockImplementationOnce(
      () =>
        new Promise<ProfitChannelVerdict[]>((resolve) => {
          resolveBatch = resolve
        })
    )

    const rows = ref<AdminChannel[]>([makeChannel(1, 'ch-1')])
    const enabled = ref(true)
    const { summaries, update } = useChannelProfitSummaries(rows, enabled)

    // Individual save finishes while batch request is still in flight.
    update(makeVerdict(1, 'ok'))
    expect(summaries.value[1]?.status).toBe('ok')

    // Stale batch response arrives afterwards with old 'fail' status.
    resolveBatch([makeVerdict(1, 'fail')])
    await flushPromises()

    expect(summaries.value[1]?.status).toBe('ok')
  })
})
