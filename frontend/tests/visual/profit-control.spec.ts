import { expect, test, type Page } from '@playwright/test'
import {
  configureStablePage,
  waitForStablePage,
  type VisualTheme,
} from './fixtures'

test.setTimeout(90_000)

type Locale = 'zh-CN' | 'en'

const sampleSettings = {
  version: 2,
  created_at: 1800000000,
  created_by: 1,
  config: {
    schema_version: 1,
    enabled: true,
    payment_fee_percent: '1.8',
    bonus_mode: 'auto_cap',
    manual_bonus_percent: '0',
    affiliate_cost_percent: '2',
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
  effective_bonus_percent: '4',
  bonus_source: 'auto_cap',
  net_revenue_factor: '6.6494',
}

const sampleMatrix = {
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
  summary: { total: 2, ok: 1, fail: 1, unknown: 0, exempt: 0 },
  channels: [
    {
      channel_id: 11,
      channel_name: 'sub2api-prime',
      channel_status: 1,
      channel_type: 59,
      channel_ratio: '1',
      ratio_sync_enabled: true,
      ratio_sync_factor: '1.6',
      exempt: false,
      target_margin_percent: '30',
      buffer_percent: '5',
      enforce_mode: 'exclude',
      all_fail_policy: 'allow_cheapest',
      cost_share: '0.65',
      net_revenue_cny: '6.6494',
      cost_cap_cny: '4.32211',
      worst_cost_cny: '2.4',
      worst_margin_percent: '63.91',
      min_safe_factor: '0.2314',
      status: 'ok',
      basis: {
        known: true,
        upstream_ratio: '0.4',
        upstream_ratio_source: 'auto',
        upstream_ratio_stale: false,
        peak_applied: false,
        recharge_price_cny: '6',
        recharge_price_source: 'account',
        base_cost_cny: '2.4',
      },
      failing_models: [],
      model_verdicts: [],
    },
    {
      channel_id: 12,
      channel_name: 'newapi-expensive',
      channel_status: 1,
      channel_type: 60,
      channel_ratio: '1',
      ratio_sync_enabled: false,
      exempt: false,
      target_margin_percent: '30',
      buffer_percent: '5',
      enforce_mode: 'exclude',
      all_fail_policy: 'allow_cheapest',
      cost_share: '0.65',
      net_revenue_cny: '6.6494',
      cost_cap_cny: '4.32211',
      worst_cost_cny: '5.4',
      worst_margin_percent: '18.79',
      min_safe_factor: '0.2314',
      status: 'fail',
      basis: {
        known: true,
        upstream_ratio: '0.9',
        upstream_ratio_source: 'auto',
        upstream_ratio_stale: false,
        peak_applied: true,
        recharge_price_cny: '6',
        recharge_price_source: 'channel',
        base_cost_cny: '5.4',
      },
      failing_models: ['claude-opus-4-6'],
      model_verdicts: [
        {
          model: 'claude-opus-4-6',
          price_ratio: '1',
          cost_cny: '5.4',
          margin_percent: '18.79',
          status: 'fail',
        },
      ],
    },
  ],
}

async function openProfitPage(
  page: Page,
  {
    theme,
    locale,
    role = 100,
    width = 1440,
    settings = sampleSettings,
    matrix = sampleMatrix,
  }: {
    theme: VisualTheme
    locale: Locale
    role?: number
    width?: number
    settings?: Record<string, unknown>
    matrix?: Record<string, unknown>
  }
) {
  await page.setViewportSize({ width, height: 900 })
  await configureStablePage(page, {
    theme,
    locale,
    user: { role },
  })
  await page.addInitScript(
    (value) => localStorage.setItem('ren2hub_locale', value),
    locale
  )
  await page.route('**/api/option/profit-control*', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        message: '',
        data: settings,
      }),
    })
  })
  await page.route('**/api/admin/profit/matrix*', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, message: '', data: matrix }),
    })
  })
}

for (const [screen, width, theme] of [
  ['desktop', 1440, 'light'],
  ['desktop-dark', 1440, 'dark'],
  ['mobile', 390, 'dark'],
] as const) {
  for (const locale of ['zh-CN', 'en'] as const) {
    test(`profit control page renders ${screen} ${theme} ${locale}`, async ({
      page,
    }) => {
      await openProfitPage(page, { theme, locale, width, role: 100 })
      await page.goto('/system-settings/billing/profit-control')
      await waitForStablePage(page)

      const panel = page.locator('[data-profit-control-panel]')
      await expect(panel).toBeVisible()
      await expect(page.locator('[data-profit-native-basis]')).toContainText(
        '7.2'
      )
      await expect(page.locator('[data-profit-matrix-card]')).toContainText(
        'sub2api-prime'
      )
      await expect(page.locator('[data-profit-matrix-card]')).toContainText(
        'newapi-expensive'
      )

      const overflow = await page
        .locator('[data-console-scroll-zone]')
        .evaluate((zone) => zone.scrollWidth - zone.clientWidth)
      expect(overflow).toBeLessThanOrEqual(1)
    })
  }
}

const invalidRateSettings = {
  ...sampleSettings,
  site_charge_price_cny: '',
  site_charge_price_source: '',
  exchange_rate_valid: false,
  net_revenue_factor: '0',
}

const invalidRateMatrix = {
  ...sampleMatrix,
  site_charge_price_cny: '',
  site_charge_price_source: '',
  exchange_rate_valid: false,
  net_revenue_factor: '0',
  summary: { total: 3, ok: 0, fail: 0, unknown: 2, exempt: 1 },
  channels: [
    {
      ...sampleMatrix.channels[0],
      channel_id: 21,
      channel_name: 'bypassed-channel',
      net_revenue_cny: '',
      cost_cap_cny: '',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[0].basis,
        known: false,
        unknown_reason: 'exchange_rate_unavailable',
      },
    },
    {
      ...sampleMatrix.channels[1],
      channel_id: 22,
      channel_name: 'invalid-ratio-channel',
      net_revenue_cny: '',
      cost_cap_cny: '',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[1].basis,
        known: false,
        unknown_reason: 'invalid_model_price_ratios',
      },
    },
    {
      ...sampleMatrix.channels[1],
      channel_id: 23,
      channel_name: 'exempt-channel',
      exempt: true,
      net_revenue_cny: '',
      cost_cap_cny: '',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[1].basis,
        known: false,
        unknown_reason: 'exchange_rate_unavailable',
      },
    },
  ],
}

for (const [screen, width, theme] of [
  ['desktop', 1440, 'light'],
  ['mobile', 390, 'dark'],
] as const) {
  for (const locale of ['zh-CN', 'en'] as const) {
    test(`profit control invalid exchange rate banner renders ${screen} ${theme} ${locale}`, async ({
      page,
    }) => {
      await openProfitPage(page, {
        theme,
        locale,
        width,
        role: 100,
        settings: invalidRateSettings,
        matrix: invalidRateMatrix,
      })
      await page.goto('/system-settings/billing/profit-control')
      await waitForStablePage(page)

      await expect(
        page.locator('[data-profit-exchange-rate-alert]')
      ).toBeVisible()
      await expect(
        page.locator('[data-profit-matrix-rate-alert]')
      ).toBeVisible()
      await expect(page.locator('[data-profit-runtime-status]')).toContainText(
        locale === 'zh-CN'
          ? '汇率无效 · 判决未生效'
          : 'Invalid rate · Verdicts inactive'
      )
      await expect(page.locator('[data-profit-matrix-card]')).toContainText(
        locale === 'zh-CN'
          ? '单模型标牌价差配置无效'
          : 'Invalid per-model price ratios'
      )
      await expect(page.locator('[data-profit-matrix-card]')).toContainText(
        locale === 'zh-CN' ? '豁免放行 · 永不拦截' : 'Exempt · Never blocked'
      )

      const overflow = await page
        .locator('[data-console-scroll-zone]')
        .evaluate((zone) => zone.scrollWidth - zone.clientWidth)
      expect(overflow).toBeLessThanOrEqual(1)
    })
  }
}

for (const role of [10, 1]) {
  test(`role ${role} cannot access root profit control settings`, async ({
    page,
  }) => {
    await openProfitPage(page, { theme: 'light', locale: 'zh-CN', role })
    await page.goto('/system-settings/billing/profit-control')
    await waitForStablePage(page)
    await expect(page.locator('[data-profit-control-panel]')).toHaveCount(0)
  })
}

const corruptedRawRatios = '{"claude-opus-4-6":"1.2","claude-opus-4-6":"1.5"}'
const repairedRatiosJson = '{"claude-opus-4-6":"1.5"}'

const corruptedAndSignalsMatrix = {
  ...sampleMatrix,
  summary: { total: 4, ok: 1, fail: 0, unknown: 3, exempt: 0 },
  channels: [
    {
      ...sampleMatrix.channels[0],
      channel_id: 31,
      channel_name: 'corrupted-ratios-ch',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[0].basis,
        known: false,
        upstream_ratio_stale: true,
        unknown_reason: 'invalid_model_price_ratios',
      },
      failing_models: [],
      model_verdicts: [],
    },
    {
      ...sampleMatrix.channels[0],
      channel_id: 32,
      channel_name: 'bad-sub2api-detail-ch',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[0].basis,
        known: false,
        unknown_reason: 'invalid_sub2api_detail',
      },
      failing_models: [],
      model_verdicts: [],
    },
    {
      ...sampleMatrix.channels[0],
      channel_id: 33,
      channel_name: 'bad-peak-config-ch',
      worst_cost_cny: '',
      worst_margin_percent: '',
      min_safe_factor: undefined,
      status: 'unknown',
      basis: {
        ...sampleMatrix.channels[0].basis,
        known: false,
        unknown_reason: 'invalid_peak_config',
      },
      failing_models: [],
      model_verdicts: [],
    },
    {
      ...sampleMatrix.channels[0],
      channel_id: 34,
      channel_name: 'fallback-source-ch',
      status: 'ok',
      basis: {
        ...sampleMatrix.channels[0].basis,
        known: true,
        upstream_ratio: '0.5',
        upstream_ratio_source: 'fallback',
        upstream_ratio_stale: true,
        peak_applied: false,
      },
    },
  ],
}

function makeChannelDetailFixture(
  channelId: number,
  version: number,
  valid: boolean,
  modelPriceRatios: string
) {
  return {
    model_price_ratios_valid: valid,
    config: {
      channel_id: channelId,
      version,
      recharge_price_cny: '6',
      fallback_upstream_ratio: '0.5',
      model_price_ratios: modelPriceRatios,
      exempt: false,
      target_margin_percent: '30',
      buffer_percent: '5',
      enforce_mode: 'exclude',
      all_fail_policy: 'allow_cheapest',
      updated_at: 1800000000,
      updated_by: 1,
    },
    configured: true,
    account_default_recharge_price_cny: '6',
    global_default_recharge_price_cny: '1',
    site_charge_price_cny: '7.2',
    site_charge_price_source: 'usd_exchange_rate',
    effective_bonus_percent: '4',
    net_revenue_factor: '6.6494',
    verdict: valid
      ? { ...sampleMatrix.channels[0], channel_id: channelId }
      : {
          ...corruptedAndSignalsMatrix.channels[0],
          channel_id: channelId,
        },
  }
}

for (const [screen, width, theme] of [
  ['desktop', 1440, 'light'],
  ['mobile', 390, 'dark'],
] as const) {
  for (const locale of ['zh-CN', 'en'] as const) {
    test(`profit control corrupted ratios repair and reset flow ${screen}${theme} ${locale}`, async ({
      page,
    }) => {
      const repairPayloads: Array<Record<string, unknown>> = []
      const details = new Map<number, Record<string, unknown>>([
        [31, makeChannelDetailFixture(31, 3, false, corruptedRawRatios)],
        [32, makeChannelDetailFixture(32, 4, false, '{broken')],
      ])

      await openProfitPage(page, {
        theme,
        locale,
        width,
        role: 100,
        matrix: corruptedAndSignalsMatrix,
      })

      await page.route(
        /\/api\/admin\/channels\/(31|32)\/profit(?:\?.*)?$/,
        async (route) => {
          const req = route.request()
          const match = /\/api\/admin\/channels\/(\d+)\/profit/.exec(req.url())
          const channelId = Number(match?.[1] ?? 0)
          if (req.method() === 'GET') {
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({
                success: true,
                message: '',
                data: details.get(channelId),
              }),
            })
            return
          }
          const body = req.postDataJSON() as Record<string, unknown>
          repairPayloads.push({ channelId, ...body })
          const next = makeChannelDetailFixture(
            channelId,
            Number(body.expected_version ?? 0) + 1,
            true,
            String(body.model_price_ratios ?? '{}')
          )
          details.set(channelId, next)
          await route.fulfill({
            status: 200,
            contentType: 'application/json',
            body: JSON.stringify({ success: true, message: '', data: next }),
          })
        }
      )

      await page.goto('/system-settings/billing/profit-control')
      await waitForStablePage(page)

      const matrixCard = page.locator('[data-profit-matrix-card]')
      await expect(matrixCard).toContainText(
        locale === 'zh-CN'
          ? 'Sub2API 倍率详情无效'
          : 'Invalid Sub2API rate detail'
      )
      await expect(matrixCard).toContainText(
        locale === 'zh-CN'
          ? 'Sub2API 高峰倍率配置无效'
          : 'Invalid Sub2API peak configuration'
      )
      await expect(matrixCard).toContainText(
        locale === 'zh-CN' ? '已过期' : 'Stale'
      )
      await expect(matrixCard).toContainText(
        locale === 'zh-CN' ? '备用' : 'Fallback'
      )
      await expect(matrixCard).toContainText(
        locale === 'zh-CN'
          ? '未知成本 · 放行并告警'
          : 'Unknown cost · Pass with warning'
      )

      const configureLabel = locale === 'zh-CN' ? '配置成本' : 'Configure'

      // 1. Open corrupted channel #31, verify raw text & disabled normal save, then explicitly repair.
      const row31 = matrixCard.locator('tbody tr', {
        hasText: 'corrupted-ratios-ch',
      })
      await row31.getByRole('button', { name: configureLabel }).click()

      await expect(
        page.locator('[data-channel-profit-corrupted]')
      ).toBeVisible()
      await expect(page.locator('[data-channel-profit-raw-ratios]')).toHaveText(
        corruptedRawRatios
      )
      await expect(page.locator('[data-channel-profit-save]')).toBeDisabled()

      await page
        .locator('[data-channel-profit-repair-input]')
        .fill(repairedRatiosJson)
      await page.locator('[data-channel-profit-repair]').click()

      await expect(page.locator('[data-channel-profit-corrupted]')).toHaveCount(
        0
      )
      await expect(
        page.locator('[data-channel-profit-model-ratios]')
      ).toBeVisible()
      expect(repairPayloads[0]).toMatchObject({
        channelId: 31,
        expected_version: 3,
        model_price_ratios: repairedRatiosJson,
        repair_model_price_ratios: true,
      })

      await page.locator('[data-modal-close]').first().click()
      await expect(page.locator('[data-channel-profit-card]')).toHaveCount(0)

      // 2. Open corrupted channel #32, confirm reset to {} with expected_version & repair flag.
      const row32 = matrixCard.locator('tbody tr', {
        hasText: 'bad-sub2api-detail-ch',
      })
      await row32.getByRole('button', { name: configureLabel }).click()

      await expect(
        page.locator('[data-channel-profit-corrupted]')
      ).toBeVisible()
      await expect(page.locator('[data-channel-profit-raw-ratios]')).toHaveText(
        '{broken'
      )
      await page.locator('[data-channel-profit-reset]').click()

      const confirmResetLabel =
        locale === 'zh-CN' ? '确认重置' : 'Confirm reset'
      await page.getByRole('button', { name: confirmResetLabel }).click()

      await expect(page.locator('[data-channel-profit-corrupted]')).toHaveCount(
        0
      )
      expect(repairPayloads[1]).toMatchObject({
        channelId: 32,
        expected_version: 4,
        model_price_ratios: '{}',
        repair_model_price_ratios: true,
      })

      await page.locator('[data-modal-close]').first().click()

      const overflow = await page
        .locator('[data-console-scroll-zone]')
        .evaluate((zone) => zone.scrollWidth - zone.clientWidth)
      expect(overflow).toBeLessThanOrEqual(1)
    })
  }
}
