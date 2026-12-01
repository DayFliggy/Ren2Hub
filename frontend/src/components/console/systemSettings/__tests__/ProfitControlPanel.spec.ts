import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/types'
import {
  MARGIN_BELOW_FLOOR_CODE,
  type ProfitControlSettings,
  type ProfitMatrixView,
} from '@/api/profitControl'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ProfitControlPanel from '../ProfitControlPanel.vue'

const mocks = vi.hoisted(() => ({
  loadConfig: vi.fn(),
  saveConfig: vi.fn(),
  getMatrix: vi.fn(),
  getChannelDetail: vi.fn(),
  saveChannelConfig: vi.fn(),
}))

vi.mock('@/api/profitControl', async (original) => ({
  ...(await original<typeof import('@/api/profitControl')>()),
  profitControlApi: {
    loadConfig: mocks.loadConfig,
    saveConfig: mocks.saveConfig,
    getMatrix: mocks.getMatrix,
    getChannelDetail: mocks.getChannelDetail,
    saveChannelConfig: mocks.saveChannelConfig,
  },
}))

const settingsFixture: ProfitControlSettings = {
  version: 1,
  created_at: 1800000000,
  created_by: 1,
  config: {
    schema_version: 1,
    enabled: false,
    payment_fee_percent: '1.8',
    bonus_mode: 'auto_cap',
    manual_bonus_percent: '0',
    affiliate_cost_percent: '0',
    default_recharge_price_cny: '1',
    target_margin_percent: '30',
    buffer_percent: '5',
    margin_compose: 'additive',
    enforce_mode: 'exclude',
    all_fail_policy: 'allow_cheapest',
    unknown_cost_policy: 'pass_warn',
    sub2api_peak_policy: 'effective',
  },
  site_charge_price_cny: '7.2',
  site_charge_price_source: 'usd_exchange_rate',
  exchange_rate_valid: true,
  effective_bonus_percent: '3',
  bonus_source: 'auto_cap',
  net_revenue_factor: '6.8645',
}

const matrixFixture: ProfitMatrixView = {
  enabled: false,
  config_version: 1,
  generated_at: 1800000000,
  site_charge_price_cny: '7.2',
  site_charge_price_source: 'usd_exchange_rate',
  exchange_rate_valid: true,
  payment_fee_percent: '1.8',
  effective_bonus_percent: '3',
  bonus_source: 'auto_cap',
  affiliate_cost_percent: '0',
  net_revenue_factor: '6.8645',
  margin_compose: 'additive',
  default_enforce_mode: 'exclude',
  default_all_fail_policy: 'allow_cheapest',
  unknown_cost_policy: 'pass_warn',
  sub2api_peak_policy: 'effective',
  summary: { total: 2, ok: 1, fail: 1, unknown: 0, exempt: 0 },
  channels: [
    {
      channel_id: 1,
      channel_name: 'cheap-ok',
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
      net_revenue_cny: '6.8645',
      cost_cap_cny: '4.4619',
      worst_cost_cny: '2.0',
      worst_margin_percent: '70.86',
      min_safe_factor: '0.2242',
      status: 'ok',
      basis: {
        known: true,
        upstream_ratio: '2',
        upstream_ratio_source: 'auto',
        upstream_ratio_stale: false,
        peak_applied: false,
        recharge_price_cny: '1',
        recharge_price_source: 'global',
        base_cost_cny: '2',
      },
      failing_models: [],
      model_verdicts: [],
    },
    {
      channel_id: 2,
      channel_name: 'costly-fail',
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
      net_revenue_cny: '6.8645',
      cost_cap_cny: '4.4619',
      worst_cost_cny: '5.5',
      worst_margin_percent: '19.88',
      min_safe_factor: '0.2242',
      status: 'fail',
      basis: {
        known: true,
        upstream_ratio: '5.5',
        upstream_ratio_source: 'manual',
        upstream_ratio_stale: false,
        peak_applied: false,
        recharge_price_cny: '1',
        recharge_price_source: 'global',
        base_cost_cny: '5.5',
      },
      failing_models: ['gpt-5'],
      model_verdicts: [
        {
          model: 'gpt-5',
          price_ratio: '1',
          cost_cny: '5.5',
          margin_percent: '19.88',
          status: 'fail',
        },
      ],
    },
  ],
}

async function mountPanel() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/system-settings/billing/profit-control',
        component: ProfitControlPanel,
      },
    ],
  })
  await router.push('/system-settings/billing/profit-control')
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    fallbackLocale: 'en',
    messages: {
      'zh-CN': { common: { cancel: '取消', confirm: '确认' } },
      en: {},
    },
  })
  const wrapper = mount(ProfitControlPanel, {
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  return wrapper
}

describe('ProfitControlPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.loadConfig.mockResolvedValue(settingsFixture)
    mocks.getMatrix.mockResolvedValue(matrixFixture)
  })

  it('displays native charge price basis and filters matrix rows', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.find('[data-profit-native-basis]').text()).toContain('7.2')
    expect(wrapper.find('[data-profit-native-basis]').text()).toContain('3%')
    expect(wrapper.text()).toContain('cheap-ok')
    expect(wrapper.text()).toContain('costly-fail')

    const filterButtons = wrapper
      .find('[data-profit-matrix-card]')
      .findAll('[role="group"] button')
    await filterButtons[1]!.trigger('click')
    expect(wrapper.text()).toContain('costly-fail')
    expect(wrapper.text()).not.toContain('cheap-ok')
  })

  it('opens margin confirmation on 409 MARGIN_BELOW_FLOOR and retries with force=true', async () => {
    mocks.saveConfig
      .mockRejectedValueOnce(
        new ApiError('below floor', {
          status: 409,
          code: MARGIN_BELOW_FLOOR_CODE,
          data: [
            {
              channel_id: 2,
              channel_name: 'costly-fail',
              channel_ratio: '1',
              cost_cap_cny: '4.4619',
              worst_cost_cny: '5.5',
              worst_margin_percent: '19.88',
              enforce_mode: 'exclude',
              failing_models: ['gpt-5'],
            },
          ],
        })
      )
      .mockResolvedValueOnce({
        ...settingsFixture,
        version: 2,
        config: { ...settingsFixture.config, enabled: true },
      })

    const wrapper = await mountPanel()
    await wrapper.find('button[name="profit-control-enabled"]').trigger('click')
    await wrapper.find('[data-profit-control-save]').trigger('click')
    await flushPromises()

    expect(mocks.saveConfig).toHaveBeenCalledTimes(1)
    expect(mocks.saveConfig).toHaveBeenLastCalledWith(
      1,
      expect.objectContaining({ enabled: true }),
      false
    )

    const dialogs = wrapper.findAllComponents(ConfirmDialog)
    const openDialog = dialogs.find((d) => d.props('open'))
    expect(openDialog).toBeDefined()
    openDialog!.vm.$emit('confirm')
    await flushPromises()

    expect(mocks.saveConfig).toHaveBeenCalledTimes(2)
    expect(mocks.saveConfig).toHaveBeenLastCalledWith(
      1,
      expect.objectContaining({ enabled: true }),
      true
    )
    expect(wrapper.text()).toContain('v2')
  })
})
