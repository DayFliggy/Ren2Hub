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
  price: string,
  overrides: {
    model_price_ratios_valid?: boolean
    model_price_ratios?: string
    verdict?: ProfitChannelVerdict
  } = {}
): ProfitChannelDetailView {
  return {
    config: {
      channel_id: id,
      version,
      recharge_price_cny: price,
      fallback_upstream_ratio: '',
      model_price_ratios: overrides.model_price_ratios ?? '{}',
      exempt: false,
      target_margin_percent: '',
      buffer_percent: '',
      enforce_mode: '',
      all_fail_policy: '',
      updated_at: 1800000000,
      updated_by: 1,
    },
    configured: version > 0,
    model_price_ratios_valid: overrides.model_price_ratios_valid ?? true,
    account_default_recharge_price_cny: '',
    global_default_recharge_price_cny: '1',
    site_charge_price_cny: '1',
    site_charge_price_source: 'epay_price',
    effective_bonus_percent: '0',
    net_revenue_factor: '1',
    verdict: overrides.verdict ?? makeVerdict(id, 'ok'),
  }
}

function makeUnknownVerdict(
  id: number,
  unknownReason: string
): ProfitChannelVerdict {
  return {
    ...makeVerdict(id, 'ok'),
    worst_cost_cny: '',
    worst_margin_percent: '',
    status: 'unknown',
    basis: {
      known: false,
      upstream_ratio: '0.5',
      upstream_ratio_source: 'auto',
      upstream_ratio_stale: false,
      peak_applied: false,
      recharge_price_cny: '1',
      recharge_price_source: 'global',
      base_cost_cny: '',
      unknown_reason: unknownReason,
    },
    failing_models: [],
    model_verdicts: [],
  }
}

function mountChannelProfitPanel(
  props: { channelId: number; canWrite: boolean },
  locale: 'zh-CN' | 'en' = 'zh-CN'
) {
  const i18n = createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: {
      'zh-CN': { common: { cancel: '取消', confirm: '确认' } },
      en: { common: { cancel: 'Cancel', confirm: 'Confirm' } },
    },
  })
  return mount(ChannelProfitConfigPanel, {
    props,
    global: { plugins: [i18n], stubs: { Teleport: true } },
  })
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

  it('shows raw corrupted model_price_ratios, disables normal save, and submits verbatim text with repair_model_price_ratios=true', async () => {
    const rawCorrupted = '{"claude-opus-4-6":"1.2","claude-opus-4-6":"1.5"}'
    const editedDuplicate = '{"gpt-5":"1.1","gpt-5":"1.4"}'
    const repairedJson = '{"claude-opus-4-6":"1.5"}'

    vi.mocked(profitControlApi.getChannelDetail).mockResolvedValueOnce(
      makeDetail(21, 3, '0.8', {
        model_price_ratios_valid: false,
        model_price_ratios: rawCorrupted,
        verdict: makeUnknownVerdict(21, 'invalid_model_price_ratios'),
      })
    )
    vi.mocked(profitControlApi.saveChannelConfig)
      .mockRejectedValueOnce(
        new ApiError('duplicate model name "gpt-5"', {
          status: 400,
          code: 'channel_profit_invalid',
        })
      )
      .mockResolvedValueOnce(
        makeDetail(21, 4, '0.8', {
          model_price_ratios_valid: true,
          model_price_ratios: repairedJson,
        })
      )

    const wrapper = mountChannelProfitPanel(
      { channelId: 21, canWrite: true },
      'zh-CN'
    )
    await flushPromises()

    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(true)
    expect(wrapper.find('[data-channel-profit-raw-ratios]').text()).toBe(
      rawCorrupted
    )
    expect(wrapper.find('[data-channel-profit-model-ratios]').exists()).toBe(
      false
    )
    const normalSave = wrapper.find('[data-channel-profit-save]')
    expect((normalSave.element as HTMLButtonElement).disabled).toBe(true)
    await normalSave.trigger('click')
    expect(profitControlApi.saveChannelConfig).not.toHaveBeenCalled()

    // Editing to another raw string with duplicate keys must submit verbatim
    // (no browser JSON.parse + JSON.stringify that would silently drop keys).
    const repairInput = wrapper.find('[data-channel-profit-repair-input]')
    await repairInput.setValue(editedDuplicate)
    await wrapper.find('[data-channel-profit-repair]').trigger('click')
    await flushPromises()

    expect(profitControlApi.saveChannelConfig).toHaveBeenNthCalledWith(
      1,
      21,
      expect.objectContaining({
        expected_version: 3,
        model_price_ratios: editedDuplicate,
        repair_model_price_ratios: true,
      }),
      false
    )
    expect(wrapper.find('[data-channel-profit-save-error]').text()).toContain(
      'duplicate model name'
    )
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(true)

    // Submitting valid JSON recovers the panel back to healthy form mode.
    await repairInput.setValue(repairedJson)
    await wrapper.find('[data-channel-profit-repair]').trigger('click')
    await flushPromises()

    expect(profitControlApi.saveChannelConfig).toHaveBeenNthCalledWith(
      2,
      21,
      expect.objectContaining({
        expected_version: 3,
        model_price_ratios: repairedJson,
        repair_model_price_ratios: true,
      }),
      false
    )
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(false)
    expect(wrapper.find('[data-channel-profit-model-ratios]').exists()).toBe(
      true
    )
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })

  it('requires explicit confirmation to reset corrupted ratios to {} while preserving expected_version and margin gate', async () => {
    const rawCorrupted = '{bad json'
    vi.mocked(profitControlApi.getChannelDetail).mockResolvedValueOnce(
      makeDetail(22, 5, '0.9', {
        model_price_ratios_valid: false,
        model_price_ratios: rawCorrupted,
        verdict: makeUnknownVerdict(22, 'invalid_model_price_ratios'),
      })
    )
    vi.mocked(profitControlApi.saveChannelConfig)
      .mockRejectedValueOnce(
        new ApiError('below floor', {
          status: 409,
          code: MARGIN_BELOW_FLOOR_CODE,
          data: [
            {
              channel_id: 22,
              channel_name: 'ch-22',
              channel_ratio: '1',
              cost_cap_cny: '0.65',
              worst_cost_cny: '0.9',
              worst_margin_percent: '10',
              enforce_mode: 'exclude',
              failing_models: ['gpt-5'],
            },
          ],
        })
      )
      .mockResolvedValueOnce(
        makeDetail(22, 6, '0.9', {
          model_price_ratios_valid: true,
          model_price_ratios: '{}',
        })
      )

    const wrapper = mountChannelProfitPanel(
      { channelId: 22, canWrite: true },
      'en'
    )
    await flushPromises()

    await wrapper.find('[data-channel-profit-reset]').trigger('click')
    await flushPromises()
    // Confirmation dialog opens before any API request is sent.
    expect(profitControlApi.saveChannelConfig).not.toHaveBeenCalled()

    const dialogs = wrapper.findAllComponents(ConfirmDialog)
    const resetDialog = dialogs[0]!
    expect(resetDialog.props('open')).toBe(true)
    resetDialog.vm.$emit('confirm')
    await flushPromises()

    expect(profitControlApi.saveChannelConfig).toHaveBeenNthCalledWith(
      1,
      22,
      expect.objectContaining({
        expected_version: 5,
        model_price_ratios: '{}',
        repair_model_price_ratios: true,
      }),
      false
    )

    // Margin floor gate still applies to reset; confirming retries with force=true.
    const marginDialog = dialogs[1]!
    expect(marginDialog.props('open')).toBe(true)
    marginDialog.vm.$emit('confirm')
    await flushPromises()

    expect(profitControlApi.saveChannelConfig).toHaveBeenNthCalledWith(
      2,
      22,
      expect.objectContaining({
        expected_version: 5,
        model_price_ratios: '{}',
        repair_model_price_ratios: true,
      }),
      true
    )
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(false)
  })

  it('shows conflict banner with reload action when repair hits 409 channel_profit_conflict', async () => {
    const rawCorrupted = '{"a":"1","a":"2"}'
    vi.mocked(profitControlApi.getChannelDetail)
      .mockResolvedValueOnce(
        makeDetail(23, 2, '0.8', {
          model_price_ratios_valid: false,
          model_price_ratios: rawCorrupted,
          verdict: makeUnknownVerdict(23, 'invalid_model_price_ratios'),
        })
      )
      .mockResolvedValueOnce(
        makeDetail(23, 3, '0.8', {
          model_price_ratios_valid: false,
          model_price_ratios: rawCorrupted,
          verdict: makeUnknownVerdict(23, 'invalid_model_price_ratios'),
        })
      )
      .mockResolvedValueOnce(
        makeDetail(23, 3, '0.8', {
          model_price_ratios_valid: true,
          model_price_ratios: '{"a":"2"}',
        })
      )
    vi.mocked(profitControlApi.saveChannelConfig).mockRejectedValueOnce(
      new ApiError('conflict', {
        status: 409,
        code: CHANNEL_PROFIT_CONFLICT,
      })
    )

    const wrapper = mountChannelProfitPanel(
      { channelId: 23, canWrite: true },
      'zh-CN'
    )
    await flushPromises()

    await wrapper
      .find('[data-channel-profit-repair-input]')
      .setValue('{"a":"1"}')
    await wrapper.find('[data-channel-profit-repair]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-channel-profit-conflict]').exists()).toBe(true)
    expect(wrapper.find('[data-channel-profit-conflict]').text()).toContain(
      'v3'
    )
    expect(
      (
        wrapper.find('[data-channel-profit-repair]')
          .element as HTMLButtonElement
      ).disabled
    ).toBe(true)
    expect(
      (wrapper.find('[data-channel-profit-reset]').element as HTMLButtonElement)
        .disabled
    ).toBe(true)

    await wrapper.find('[data-channel-profit-conflict-reload]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-channel-profit-conflict]').exists()).toBe(false)
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(false)
  })

  it.each(['{broken', '{"a":2}', '{"a":"1","a":"2"}'])(
    'protects inconsistent detail %s and requires confirmation for a typed reset',
    async (raw) => {
      vi.mocked(profitControlApi.getChannelDetail).mockResolvedValueOnce(
        makeDetail(24, 1, '0.8', {
          model_price_ratios_valid: true,
          model_price_ratios: raw,
        })
      )
      const wrapper = mountChannelProfitPanel(
        { channelId: 24, canWrite: true },
        'en'
      )
      await flushPromises()
      expect(wrapper.get('[data-channel-profit-raw-ratios]').text()).toBe(raw)
      await wrapper.get('[data-channel-profit-repair-input]').setValue('{  }')
      await wrapper.get('[data-channel-profit-repair]').trigger('click')
      expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(true)
      expect(profitControlApi.saveChannelConfig).not.toHaveBeenCalled()
    }
  )

  it('prevents duplicate model names and invalid numbers in healthy form mode', async () => {
    vi.mocked(profitControlApi.getChannelDetail).mockResolvedValueOnce(
      makeDetail(24, 1, '0.8', {
        model_price_ratios_valid: true,
        model_price_ratios: '{"claude-opus-4-6":"1.2"}',
      })
    )

    const wrapper = mountChannelProfitPanel(
      { channelId: 24, canWrite: true },
      'zh-CN'
    )
    await flushPromises()

    await wrapper.find('[data-channel-profit-add-model]').trigger('click')
    const modelInputs = wrapper.findAll('input[data-model-ratio-model]')
    const ratioInputs = wrapper.findAll('input[data-model-ratio-value]')
    await modelInputs[1]!.setValue(' claude-opus-4-6 ')
    await ratioInputs[1]!.setValue('1.5')

    expect(
      wrapper.find('[data-channel-profit-validation-error]').text()
    ).toContain('重复')
    expect(
      (wrapper.find('[data-channel-profit-save]').element as HTMLButtonElement)
        .disabled
    ).toBe(true)

    await modelInputs[1]!.setValue('gpt-5')
    await ratioInputs[1]!.setValue('-1')
    expect(
      wrapper.find('[data-channel-profit-validation-error]').exists()
    ).toBe(true)
    expect(
      (wrapper.find('[data-channel-profit-save]').element as HTMLButtonElement)
        .disabled
    ).toBe(true)

    await ratioInputs[1]!.setValue('1.5')
    expect(
      wrapper.find('[data-channel-profit-validation-error]').exists()
    ).toBe(false)
    expect(
      (wrapper.find('[data-channel-profit-save]').element as HTMLButtonElement)
        .disabled
    ).toBe(false)
  })

  it('hides repair/reset actions and cancels pending mutations when canWrite is revoked or channelId switches', async () => {
    let resolveRepair!: (detail: ProfitChannelDetailView) => void
    vi.mocked(profitControlApi.getChannelDetail)
      .mockResolvedValueOnce(
        makeDetail(25, 1, '0.8', {
          model_price_ratios_valid: false,
          model_price_ratios: '{corrupted',
          verdict: makeUnknownVerdict(25, 'invalid_model_price_ratios'),
        })
      )
      .mockResolvedValueOnce(makeDetail(26, 2, '0.7'))
    vi.mocked(profitControlApi.saveChannelConfig).mockImplementationOnce(
      () =>
        new Promise<ProfitChannelDetailView>((resolve) => {
          resolveRepair = resolve
        })
    )

    const wrapper = mountChannelProfitPanel(
      { channelId: 25, canWrite: true },
      'en'
    )
    await flushPromises()

    await wrapper
      .find('[data-channel-profit-repair-input]')
      .setValue('{"gpt-5":"1.2"}')
    await wrapper.find('[data-channel-profit-repair]').trigger('click')

    // Revoke write permission while repair is in flight.
    await wrapper.setProps({ canWrite: false })
    await flushPromises()

    expect(wrapper.find('[data-channel-profit-repair]').exists()).toBe(false)
    expect(wrapper.find('[data-channel-profit-reset]').exists()).toBe(false)
    expect(wrapper.find('[data-channel-profit-save]').exists()).toBe(false)
    expect(wrapper.find('[data-channel-profit-raw-ratios]').text()).toBe(
      '{corrupted'
    )

    // Late resolution from revoked mutation must be ignored.
    resolveRepair(
      makeDetail(25, 2, '0.8', {
        model_price_ratios_valid: true,
        model_price_ratios: '{"gpt-5":"1.2"}',
      })
    )
    await flushPromises()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(true)

    // Switching channelId loads fresh healthy detail for channel 26.
    await wrapper.setProps({ channelId: 26, canWrite: true })
    await flushPromises()
    expect(wrapper.find('[data-channel-profit-corrupted]').exists()).toBe(false)
  })
})
