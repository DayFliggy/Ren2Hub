import { expect, test, type Page } from '@playwright/test'
import type { ChannelIdentityList } from '../../src/api/channelIdentities'
import { nativeFixture } from '../contracts/native-core-fixture'

import {
  assertNoHorizontalOverflow,
  captureEvidence,
  configureStablePage,
  waitForStablePage,
  type VisualTheme,
} from './fixtures'

// The same contract fixture the Go controller test writes and verifies.
const fixture = nativeFixture<{
  list: { data: Array<Record<string, unknown> & { name: string }> }
  newapi_keys: { data: Array<{ name: string }> }
  bindings: { data: Array<{ channel_id: number; remote_key_id: number }> }
}>('upstreams.get.json')
const account = fixture.list.data[0]!
const { species } = nativeFixture<{ data: ChannelIdentityList }>(
  'channel-identities.get.json'
).data
const defaultIdentity = {
  account_id: 7,
  source: 'upstream',
  animal_key: 'orca',
  display_name: '虎鲸',
  display_name_en: 'Orca',
  custom_display_name: '',
  custom_display_name_en: '',
  customized: false,
  updated_at: 0,
}
const remoteKey = fixture.newapi_keys.data[0]!
const boundChannel = fixture.bindings.data[0]!.channel_id
const boundKeyId = fixture.bindings.data[0]!.remote_key_id
// A second site that needs attention, built here so the shared contract
// fixture stays the backend's exact output.
const brokenSite = {
  ...structuredClone(account),
  id: 7,
  identity: defaultIdentity,
  name: 'Sub2API 备用站',
  platform: 'sub2api',
  base_url: 'https://sub.example.invalid',
  has_proxy: false,
  status: 'reauth_required',
  last_error: 'upstream_unreachable',
  site_meta: { balance: '12.5', upstream_group: '', username: 'backup' },
  upstream_groups: [],
}

type Size = { width: number; height: number }
const SIZES = {
  desktop: { width: 1440, height: 900 },
  mobile: { width: 390, height: 844 },
  tablet: { width: 768, height: 1024 },
  laptop: { width: 1024, height: 768 },
  wide: { width: 1920, height: 1080 },
} satisfies Record<string, Size>

type Role = 'root' | 'admin' | 'read-only' | 'user'
const USERS: Record<Role, Record<string, unknown>> = {
  root: { role: 100 },
  // Backend defaults for Admin: every upstream action but sensitive_write.
  admin: {
    role: 10,
    permissions: {
      admin_permissions: {
        upstream: { read: true, operate: true, write: true },
        channel: { read: true },
      },
    },
  },
  'read-only': {
    role: 10,
    permissions: { admin_permissions: { upstream: { read: true } } },
  },
  user: { role: 1 },
}

async function open(
  page: Page,
  theme: VisualTheme,
  size: Size,
  role: Role,
  path = '/upstreams'
) {
  await page.setViewportSize(size)
  await configureStablePage(page, {
    theme,
    authenticated: true,
    user: USERS[role],
  })
  // Registered after the shared fixture, so these answers take precedence.
  const selected = { ...account }
  await page.route('**/api/admin/upstreams/4/identity', async (route) => {
    const request = route.request()
    if (request.method() === 'PUT') {
      const payload = request.postDataJSON()
      const animal = species.find((item) => item.key === payload.animal_key)!
      selected.identity = {
        animal_key: animal.key,
        custom_display_name: payload.display_name,
        custom_display_name_en: payload.display_name_en,
        display_name: payload.display_name || animal.name_zh,
        display_name_en:
          payload.display_name_en || payload.display_name || animal.name_en,
        account_id: 4,
        source: 'upstream',
        customized: true,
        updated_at: 1800000123,
      }
    } else if (request.method() === 'DELETE') {
      selected.identity = { ...defaultIdentity, account_id: 4 }
    }
    await route.fulfill({ json: { success: true, data: selected.identity } })
  })
  await page.route(/\/api\/admin\/upstreams(?:\?.*)?$/, (route) =>
    route.fulfill({
      json: { success: true, message: '', data: [selected, brokenSite] },
    })
  )
  // The contract fixture's key is unbound; bind a copy so the key → channel
  // link is exercised.
  await page.route(/\/api\/admin\/upstreams\/4\/keys(?:\?.*)?$/, (route) =>
    route.fulfill({
      json: {
        success: true,
        message: '',
        data: [{ ...remoteKey, id: boundKeyId }],
      },
    })
  )
  await page.route(/\/api\/admin\/upstreams\/7\/bindings(?:\?.*)?$/, (route) =>
    route.fulfill({ json: { success: true, message: '', data: [] } })
  )
  await page.route(/\/api\/admin\/upstreams\/4\/billing(?:\?.*)?$/, (route) =>
    route.fulfill({
      json: {
        success: true,
        message: '',
        data: {
          account_id: 4,
          currency: 'USD',
          syncing: false,
          last_sync_at: 1800000300,
          sync_error: '',
          balance: '128.4500',
          balance_at: 1800000300,
          days: [
            {
              day: '2026-12-25',
              actual_cost: '12.3456',
              expected_cost: '12.0000',
              difference: '0.3456',
              requests: 42,
              status: 'abnormal',
              billed: true,
              final: false,
              partial: true,
              reasons: ['unfinalized', 'price_ratio_mismatch'],
            },
            {
              day: '2026-12-24',
              actual_cost: '4.50',
              expected_cost: null,
              difference: null,
              requests: 12,
              status: 'unknown',
              billed: false,
              final: true,
              partial: false,
              reasons: [],
            },
          ],
        },
      },
    })
  )
  await page.route(
    /\/api\/admin\/upstreams\/4\/billing\/detail(?:\?.*)?$/,
    (route) =>
      route.fulfill({
        json: {
          success: true,
          message: '',
          data: {
            account_id: 4,
            day: '2026-12-25',
            currency: 'USD',
            final: false,
            partial: true,
            models: [
              {
                channel_id: 9,
                channel_name: 'NewAPI Relay',
                upstream_model: 'gpt-4o',
                site_model: 'gpt-4o-mini',
                upstream_requests: 42,
                site_requests: 40,
                actual_cost: '12.3456',
                expected_cost: '12.0000',
                difference: '0.3456',
                status: 'abnormal',
                reasons: ['request_count_mismatch'],
              },
            ],
          },
        },
      })
  )
  await page.goto(path, { waitUntil: 'domcontentloaded' })
  await waitForStablePage(page)
}

async function overflowOf(page: Page, selector: string) {
  return page
    .locator(selector)
    .evaluate((element) => element.scrollWidth - element.clientWidth)
}

/** Page, console zone and both split columns stay within their width. */
async function assertFits(page: Page) {
  await assertNoHorizontalOverflow(page)
  expect(
    await overflowOf(page, '[data-console-scroll-zone]')
  ).toBeLessThanOrEqual(1)
  for (const selector of [
    '[data-upstream-site-list]',
    '[data-upstream-workspace]',
  ]) {
    const zone = page.locator(selector)
    if (!(await zone.isVisible())) continue
    // Name the boxes that stick out so a failure points at its cause.
    const culprits = await zone.evaluate((root) => {
      const right = root.getBoundingClientRect().right
      return [...root.querySelectorAll<HTMLElement>('*')]
        .filter(
          (element) =>
            element.getBoundingClientRect().right > right + 1 &&
            // Tabs scroll inside their own strip.
            !element.closest('[role="tablist"]')
        )
        .map((element) => element.outerHTML.slice(0, 160))
        .slice(0, 5)
    })
    expect(
      await overflowOf(page, selector),
      culprits.join('\n')
    ).toBeLessThanOrEqual(1)
  }
}

async function assertTouchTarget(page: Page, selector: string) {
  const box = await page
    .locator(selector)
    .filter({ visible: true })
    .first()
    .boundingBox()
  expect(box, selector).not.toBeNull()
  expect(box!.width, selector).toBeGreaterThanOrEqual(44)
  expect(box!.height, selector).toBeGreaterThanOrEqual(44)
}

function site(page: Page, name: string) {
  return page.locator('[data-upstream-site]').filter({ hasText: name })
}

function tab(page: Page, name: string) {
  return page.getByRole('tab', { name: new RegExp(`^${name}`) })
}

/** Number of tracks in the first remote key row. */
async function keyRowColumns(page: Page) {
  return page
    .locator('[data-upstream-key-row]')
    .first()
    .evaluate(
      (row) => getComputedStyle(row).gridTemplateColumns.split(' ').length
    )
}

async function checkCopyToast(page: Page, mobile: boolean) {
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async () => undefined },
    })
  })
  await page.locator('[data-upstream-copy-url]').click()
  const toast = page.locator('[data-handdrawn="toast"][role="status"]')
  await expect(toast).toBeVisible()
  const box = await toast.boundingBox()
  const viewport = page.viewportSize()!
  expect(box).not.toBeNull()
  if (mobile) expect(box!.y).toBeGreaterThan(viewport.height / 2)
  else {
    // Desktop toasts sit centered below the topbar so they never cover topbar
    // controls, page top-right actions, or right-side drawer close buttons.
    expect(box!.y).toBeGreaterThanOrEqual(64)
    expect(box!.y).toBeLessThan(viewport.height / 2)
    expect(box!.x + box!.width / 2).toBeGreaterThan(viewport.width * 0.35)
    expect(box!.x + box!.width / 2).toBeLessThan(viewport.width * 0.65)
  }
  await toast.getByRole('button').click()
  await expect(toast).toHaveCount(0)
}

async function accountMenu(page: Page) {
  await page
    .getByRole('button', { name: `${account.name} 的操作` })
    .filter({ visible: true })
    .click()
  return page.getByRole('menu')
}

for (const theme of ['light', 'dark'] as const) {
  for (const device of ['desktop', 'mobile'] as const) {
    test(`${theme} ${device} probes legacy NewAPI before importing a key`, async ({
      page,
    }, info) => {
      await open(page, theme, SIZES[device], 'root')
      await page.route('**/api/admin/upstreams/probe', (route) =>
        route.fulfill({
          json: {
            success: true,
            data: {
              platform: 'newapi',
              version: 'v0.0.0',
              site_name: 'Legacy',
              captcha_enabled: false,
              turnstile_enabled: false,
              password_login_available: true,
              legacy_newapi: true,
            },
          },
        })
      )
      await page.locator('[data-upstream-add]').click()
      await page
        .locator('[name="upstream-base-url"]')
        .fill('https://legacy.example.invalid')
      await page.locator('[data-upstream-probe]').click()
      await expect(
        page.getByRole('radio', { name: '旧版密钥' })
      ).toHaveAttribute('aria-checked', 'true')
      await expect(page.locator('[name="upstream-user-id"]')).toBeVisible()
      await expect(page.locator('[name="upstream-token"]')).toHaveAttribute(
        'type',
        'password'
      )
      await assertNoHorizontalOverflow(page)
      await captureEvidence(page, {
        path: info.outputPath(`upstreams-legacy-${theme}-${device}.png`),
      })
      await page.locator('[data-upstream-lookup]').click()
      await expect(page.locator('[data-upstream-submit]')).toHaveText(
        '获取用户 ID'
      )
      await expect(page.locator('[name="upstream-password"]')).toBeVisible()
      await assertNoHorizontalOverflow(page)
    })
  }

  test(`${theme} desktop split selects the first site and switches in place`, async ({
    page,
  }, info) => {
    await open(page, theme, SIZES.desktop, 'root')
    await expect(page).toHaveURL(/[?&]account=4(?:&|$)/)
    await expect(site(page, account.name)).toHaveAttribute(
      'aria-current',
      'page'
    )
    await expect(site(page, account.name)).toContainText('300.00 额度')
    await expect(
      site(page, account.name).locator('[data-upstream-site-logo]')
    ).toBeVisible()
    await expect(page.locator('[data-upstream-metrics]')).toHaveCount(0)
    await expect(
      page.locator('[data-upstream-workspace] [data-upstream-site-logo]')
    ).toHaveCount(0)
    await expect(
      page.locator('[data-upstream-animal-edit] [data-animal-logo]')
    ).toBeVisible()
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    await expect(page.locator('[data-upstream-add]')).toBeEnabled()
    await expect(
      site(page, brokenSite.name).locator('[data-upstream-site-alert]')
    ).toBeVisible()
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-desktop.png`),
    })

    await checkCopyToast(page, false)
    await page.locator('[data-upstream-key-channel]').first().click()
    await expect(page).toHaveURL(/[?&]tab=bindings/)
    await expect(
      page.locator(`[data-upstream-binding="${boundChannel}"]`)
    ).toHaveAttribute('data-highlighted', 'true')
    // Verify bindings table header and first row grid column tracks stay aligned.
    const aligned = await page.evaluate(() => {
      const header = document.querySelector('[data-upstream-bindings-header]')
      const row = document.querySelector('[data-upstream-binding] > div')
      if (!header || !row) return false
      return (
        getComputedStyle(header).gridTemplateColumns ===
        getComputedStyle(row).gridTemplateColumns
      )
    })
    expect(aligned).toBe(true)
    await assertFits(page)

    await site(page, brokenSite.name).click()
    await expect(page).toHaveURL(
      /account=7&tab=bindings|tab=bindings&account=7/
    )
    await expect(page.locator('[data-upstream-animal-name]')).toHaveText('虎鲸')
    await expect(site(page, brokenSite.name)).toContainText('12.50 USD')
    const banner = page.locator('[data-upstream-banner]')
    await expect(banner).toContainText('上游凭据已失效，请重新授权')
    await expect(banner.locator('[data-upstream-alert-action]')).toBeEnabled()
    await tab(page, '远端 Key').click()
    await expect(page.locator('[data-upstream-keys-inactive]')).toBeVisible()
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-desktop-alert.png`),
    })

    await site(page, account.name).click()
    await tab(page, '分组与订阅').click()
    await expect(page.locator('[data-upstream-groups]')).toContainText(
      'standard'
    )
    await assertFits(page)

    await tab(page, '账单').click()
    await expect(page).toHaveURL(/[?&]tab=billing/)
    await expect(page.locator('[data-upstream-billing-balance]')).toHaveText(
      '$128.45'
    )
    await expect(page.locator('[data-upstream-billing-days]')).toContainText(
      '2026-12-25'
    )
    await page.locator('[data-upstream-billing-inspect="2026-12-25"]').click()
    await expect(page.locator('[data-upstream-billing-detail]')).toContainText(
      'NewAPI Relay'
    )
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-billing-desktop.png`),
    })

    const name = page.locator('[data-upstream-animal-name]')
    const edit = page.locator('[data-upstream-animal-edit]')
    await expect(page.locator('[data-upstream-animal-map]')).toHaveCount(0)
    await expect(name).toHaveText('雪豹专线')
    await edit.click()
    await expect(page.locator('[data-animal-account-hint]')).toContainText(
      '所有关联渠道共用'
    )
    await expect(page.locator('[data-animal-preview-name]')).toContainText(
      '雪豹专线'
    )
    const zh = page.locator('[name="animal-display-name-zh"]')
    const en = page.locator('[name="animal-display-name-en"]')
    await expect(zh).toHaveValue('雪豹专线')
    await expect(en).toHaveValue('Snow Leopard Prime')
    await page.locator('[data-animal-option="orca"]').click()
    await zh.clear()
    await en.clear()
    await page.locator('[data-animal-save]').click()
    await expect(name).toHaveText('虎鲸')
    await edit.click()
    await expect(zh).toHaveValue('')
    await expect(en).toHaveValue('')
    await page.locator('[data-animal-option="red_fox"]').click()
    await expect(page.locator('[data-animal-preview-name]')).toHaveText('赤狐')
    await page.locator('[data-animal-save]').click()
    await expect(name).toHaveText('赤狐')
    await edit.click()
    await zh.fill('赤狐专线')
    await assertNoHorizontalOverflow(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-animal-editor.png`),
    })
    await page.locator('[data-animal-save]').click()
    await expect(name).toHaveText('赤狐专线')
    await edit.click()
    await expect(zh).toHaveValue('赤狐专线')
    await expect(en).toHaveValue('')
    await page.locator('[data-animal-reset]').click()
    await expect(name).toHaveText('虎鲸')
    await page.locator('[data-upstream-create-key-channel]:visible').click()
    await expect(page.locator('[data-upstream-channel-context]')).toBeVisible()
    await expect(page.locator('[name="upstream-channel-models"]')).toBeVisible()
    await expect(
      page.locator('[name="upstream-channel-custom-animal"]')
    ).toHaveCount(0)
    await page.locator('button[name="upstream-channel-ratio-sync"]').click()
    await expect(page.locator('[data-upstream-ratio-preview]')).toBeVisible()
    await assertNoHorizontalOverflow(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-create-key-channel-drawer.png`),
    })
  })

  test(`${theme} mobile shows the list first and opens one site at a time`, async ({
    page,
  }, info) => {
    await open(page, theme, SIZES.mobile, 'root')
    await expect(page).not.toHaveURL(/account=/)
    await expect(page.locator('[data-upstream-workspace]')).toHaveCount(0)
    await assertTouchTarget(page, '[data-upstream-refresh]')
    await assertTouchTarget(page, '[data-upstream-add]')
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-mobile-list.png`),
    })

    await site(page, account.name).click()
    await expect(page).toHaveURL(/[?&]account=4/)
    await expect(page.locator('[data-upstream-site-list]')).toBeHidden()
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    expect(await keyRowColumns(page)).toBe(3)
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-mobile-workspace.png`),
    })

    await checkCopyToast(page, true)
    await tab(page, '账单').click()
    await expect(page.locator('[data-upstream-billing-balance]')).toHaveText(
      '$128.45'
    )
    await page.locator('[data-upstream-billing-inspect="2026-12-25"]').click()
    await expect(page.locator('[data-upstream-billing-detail]')).toContainText(
      'NewAPI Relay'
    )
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-billing-mobile.png`),
    })

    await page.locator('[data-upstream-back]').click()
    await expect(page).not.toHaveURL(/account=/)
    await expect(site(page, account.name)).toBeVisible()

    // Open create-key-and-channel drawer on mobile and check 44px touch targets & overflow
    await site(page, account.name).click()
    await expect(page.locator('[data-upstream-workspace]')).toBeVisible()
    await page.locator('[data-upstream-create-key-channel]:visible').click()
    await expect(page.locator('[data-upstream-channel-context]')).toBeVisible()
    await page.locator('button[name="upstream-channel-ratio-sync"]').click()
    await expect(page.locator('[data-upstream-ratio-preview]')).toBeVisible()
    await assertTouchTarget(page, '[data-upstream-factor-preset="1"]')
    await assertTouchTarget(page, '[data-channel-models-copy]')
    await assertNoHorizontalOverflow(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-create-key-channel-mobile.png`),
    })
  })

  test(`${theme} tablet keeps 44px touch targets`, async ({ page }, info) => {
    await open(page, theme, SIZES.tablet, 'root', '/upstreams?account=4')
    await expect(page.locator('[data-upstream-workspace]')).toBeVisible()
    for (const selector of [
      '[data-upstream-back]',
      '[data-upstream-sync]',
      '[data-upstream-actions] button[aria-haspopup="menu"]',
    ])
      await assertTouchTarget(page, selector)
    await tab(page, '已关联渠道').click()
    await expect(
      page.locator('[data-upstream-binding-animal-edit]')
    ).toHaveCount(0)
    await assertTouchTarget(page, '[data-upstream-animal-edit]')
    await tab(page, '远端 Key').click()
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-tablet.png`),
    })

    await page.locator('[data-upstream-back]').click()
    await assertTouchTarget(page, '[data-upstream-refresh]')
    await assertTouchTarget(page, '[data-upstream-add]')
    await assertFits(page)
  })

  test(`${theme} 1024 with the sidebar open lays keys out as cards`, async ({
    page,
  }, info) => {
    await open(page, theme, SIZES.laptop, 'root')
    await expect(
      page.locator('aside[data-handdrawn="navigation"]')
    ).toBeVisible()
    await expect(page.locator('[data-upstream-site-list]')).toBeVisible()
    await expect(page).not.toHaveURL(/account=/)
    await site(page, account.name).click()
    await expect(page.locator('[data-upstream-site-list]')).toBeHidden()
    await expect(page.locator('[data-upstream-back]')).toBeVisible()
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    expect(await keyRowColumns(page)).toBe(3)
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-1024.png`),
    })
  })

  test(`${theme} 1920 lays keys out as table rows`, async ({ page }, info) => {
    await open(page, theme, SIZES.wide, 'root')
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    expect(await keyRowColumns(page)).toBe(6)
    const header = page.locator('[data-upstream-keys-header]')
    await expect(header).toBeVisible()
    await expect(header.locator(':scope > span')).toHaveCount(6)
    const tracks = await header.evaluate(
      (el) => getComputedStyle(el).gridTemplateColumns
    )
    await expect(page.locator('[data-upstream-key-row]').first()).toHaveCSS(
      'grid-template-columns',
      tracks
    )
    await expect(
      page.locator('[data-upstream-key-limits]').first()
    ).toContainText('9000')
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-1920.png`),
    })
  })

  test(`${theme} desktop fits at 200% root font size`, async ({
    page,
  }, info) => {
    await open(page, theme, SIZES.desktop, 'root')
    await page.evaluate(() => {
      document.documentElement.style.fontSize = '200%'
    })
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    await assertFits(page)
    await captureEvidence(page, {
      path: info.outputPath(`upstreams-${theme}-font-200.png`),
    })
  })
}

for (const [theme, label, size] of [
  ['light', 'desktop', SIZES.desktop],
  ['dark', 'mobile', SIZES.mobile],
] as const) {
  test(`${theme} ${label} default admin cannot add accounts or keys`, async ({
    page,
  }) => {
    await open(page, theme, size, 'admin', '/upstreams?account=4')
    await expect(page.locator('[data-upstream-add]')).toBeDisabled()
    await expect(
      page.locator('[data-upstream-create-key-channel]')
    ).toBeDisabled()
    await expect(page.locator('[data-upstream-key-create]')).toBeDisabled()
    await expect(
      page.locator('[data-upstream-sync]').filter({ visible: true })
    ).toBeEnabled()
    await tab(page, '账单').click()
    await expect(page.locator('[data-upstream-billing-sync]')).toBeEnabled()
    await assertFits(page)
  })

  test(`${theme} ${label} read-only role sees data but no actions`, async ({
    page,
  }) => {
    await open(page, theme, size, 'read-only', '/upstreams?account=4')
    await expect(page.locator('[data-upstream-keys]')).toContainText(
      remoteKey.name
    )
    await expect(page.locator('[data-upstream-add]')).toBeDisabled()
    await expect(
      page.locator('[data-upstream-sync]').filter({ visible: true })
    ).toBeDisabled()
    await expect(page.locator('[data-upstream-animal-name]')).toHaveText(
      '雪豹专线'
    )
    await expect(page.locator('[data-upstream-animal-edit]')).toHaveCount(0)
    const menu = await accountMenu(page)
    for (const name of ['站点设置', '重新授权', '地址与代理', '删除站点'])
      await expect(menu.getByRole('menuitem', { name })).toBeDisabled()
    await expect(
      menu.getByRole('menuitem', { name: '分组与 Key' })
    ).toHaveCount(0)
    await page.keyboard.press('Escape')
    await tab(page, '账单').click()
    await expect(page.locator('[data-upstream-billing-balance]')).toHaveText(
      '$128.45'
    )
    await expect(page.locator('[data-upstream-billing-sync]')).toBeDisabled()
    await assertFits(page)
  })

  test(`${theme} ${label} ordinary user has no upstream page`, async ({
    page,
  }) => {
    await open(page, theme, size, 'user')
    await expect(page).not.toHaveURL(/\/upstreams/)
    await expect(
      page.locator('[data-console-nav-item="upstream-management"]')
    ).toHaveCount(0)
    await assertFits(page)
  })
}

test('root sees the upstream entry in the console navigation', async ({
  page,
}) => {
  await open(page, 'light', SIZES.desktop, 'root')
  await expect(
    page.locator('aside a[data-console-nav-item="upstream-management"]')
  ).toBeVisible()
})
