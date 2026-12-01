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
  }: { theme: VisualTheme; locale: Locale; role?: number; width?: number }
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
        data: sampleSettings,
      }),
    })
  })
  await page.route('**/api/admin/profit/matrix*', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, message: '', data: sampleMatrix }),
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
