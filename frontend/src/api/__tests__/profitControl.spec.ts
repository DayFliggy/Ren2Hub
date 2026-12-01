import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../client'
import { ApiError } from '../types'
import {
  extractMarginFloorWarnings,
  formatMarginWarningSummary,
  isProfitControlConflict,
  MARGIN_BELOW_FLOOR_CODE,
  parseChannelProfitDetail,
  parseProfitControlSettings,
  parseProfitMatrix,
  PROFIT_CONTROL_CONFLICT,
  profitControlApi,
} from '../profitControl'

vi.mock('../client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
  },
}))

const sampleConfig = {
  schema_version: 1,
  enabled: true,
  payment_fee_percent: '1.8',
  bonus_mode: 'auto_cap' as const,
  manual_bonus_percent: '0',
  affiliate_cost_percent: '2',
  default_recharge_price_cny: '0.6',
  target_margin_percent: '35',
  buffer_percent: '5',
  margin_compose: 'additive' as const,
  enforce_mode: 'exclude' as const,
  all_fail_policy: 'allow_cheapest' as const,
  unknown_cost_policy: 'pass_warn' as const,
  sub2api_peak_policy: 'effective' as const,
}

const sampleSettings = {
  version: 2,
  created_at: 1800000000,
  created_by: 1,
  config: sampleConfig,
  site_charge_price_cny: '7.2',
  site_charge_price_source: 'usd_exchange_rate',
  exchange_rate_valid: true,
  effective_bonus_percent: '4',
  bonus_source: 'auto_cap',
  net_revenue_factor: '6.6494',
}

const sampleVerdict = {
  channel_id: 10,
  channel_name: 'ch-10',
  channel_status: 1,
  channel_type: 1,
  channel_ratio: '1',
  ratio_sync_enabled: true,
  ratio_sync_factor: '1.5',
  exempt: false,
  target_margin_percent: '35',
  buffer_percent: '5',
  enforce_mode: 'exclude',
  all_fail_policy: 'allow_cheapest',
  cost_share: '0.6',
  net_revenue_cny: '6.6494',
  cost_cap_cny: '3.98964',
  worst_cost_cny: '4.5',
  worst_margin_percent: '32.32',
  min_safe_factor: '0.2507',
  status: 'fail',
  basis: {
    known: true,
    upstream_ratio: '0.5',
    upstream_ratio_source: 'auto',
    upstream_ratio_stale: false,
    peak_applied: true,
    recharge_price_cny: '0.6',
    recharge_price_source: 'account',
    base_cost_cny: '0.3',
  },
  failing_models: ['claude-opus'],
  model_verdicts: [
    {
      model: 'claude-opus',
      price_ratio: '15',
      cost_cny: '4.5',
      margin_percent: '32.32',
      status: 'fail',
    },
  ],
}

describe('profitControlApi', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('parses settings, matrix, and channel detail contracts', () => {
    const settings = parseProfitControlSettings(sampleSettings)
    expect(settings.version).toBe(2)
    expect(settings.site_charge_price_source).toBe('usd_exchange_rate')

    const matrix = parseProfitMatrix({
      enabled: true,
      config_version: 2,
      generated_at: 1800000100,
      site_charge_price_cny: '7.2',
      site_charge_price_source: 'usd_exchange_rate',
      exchange_rate_valid: true,
      payment_fee_percent: '1.8',
      effective_bonus_percent: '4',
      bonus_source: 'auto_cap',
      affiliate_cost_percent: '2',
      net_revenue_factor: '6.6494',
      margin_compose: 'additive',
      default_enforce_mode: 'exclude',
      default_all_fail_policy: 'allow_cheapest',
      unknown_cost_policy: 'pass_warn',
      sub2api_peak_policy: 'effective',
      channels: [sampleVerdict],
      summary: { total: 1, ok: 0, fail: 1, unknown: 0, exempt: 0 },
    })
    expect(matrix.channels[0]?.basis.peak_applied).toBe(true)
    expect(matrix.summary.fail).toBe(1)

    const detail = parseChannelProfitDetail(
      {
        config: {
          channel_id: 10,
          version: 1,
          recharge_price_cny: '',
          fallback_upstream_ratio: '0.5',
          model_price_ratios: '{"claude-opus":"15"}',
          exempt: false,
          target_margin_percent: '',
          buffer_percent: '',
          enforce_mode: '',
          all_fail_policy: '',
          updated_at: 1800000000,
          updated_by: 1,
        },
        configured: true,
        account_default_recharge_price_cny: '0.6',
        global_default_recharge_price_cny: '1',
        site_charge_price_cny: '7.2',
        site_charge_price_source: 'usd_exchange_rate',
        effective_bonus_percent: '4',
        net_revenue_factor: '6.6494',
        verdict: sampleVerdict,
      },
      '/api/admin/channels/10/profit'
    )
    expect(detail.configured).toBe(true)
    expect(detail.account_default_recharge_price_cny).toBe('0.6')
  })

  it('extracts MARGIN_BELOW_FLOOR warnings and identifies CAS conflicts', () => {
    const err = new ApiError('margin below floor', {
      status: 409,
      code: MARGIN_BELOW_FLOOR_CODE,
      data: [
        {
          channel_id: 10,
          channel_name: 'ch-10',
          channel_ratio: '1',
          cost_cap_cny: '3.98964',
          worst_cost_cny: '4.5',
          worst_margin_percent: '32.32',
          enforce_mode: 'exclude',
          failing_models: ['claude-opus'],
        },
      ],
    })
    const warnings = extractMarginFloorWarnings(err)
    expect(warnings).toHaveLength(1)
    expect(formatMarginWarningSummary(warnings!)).toContain(
      'ch-10 [claude-opus] (4.5 / 3.98964)'
    )
    expect(isProfitControlConflict(err)).toBe(false)

    const conflict = new ApiError('conflict', {
      status: 409,
      code: PROFIT_CONTROL_CONFLICT,
    })
    expect(isProfitControlConflict(conflict)).toBe(true)
  })

  it('sends force=1 only when forcing saves', async () => {
    vi.mocked(api.patch).mockResolvedValue(sampleSettings)
    await profitControlApi.saveConfig(2, sampleConfig, false)
    expect(api.patch).toHaveBeenLastCalledWith('/api/option/profit-control', {
      expected_version: 2,
      config: sampleConfig,
    })

    await profitControlApi.saveConfig(2, sampleConfig, true)
    expect(api.patch).toHaveBeenLastCalledWith(
      '/api/option/profit-control?force=1',
      {
        expected_version: 2,
        config: sampleConfig,
      }
    )
  })
})
