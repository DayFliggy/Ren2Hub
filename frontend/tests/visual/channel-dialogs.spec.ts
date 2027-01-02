import { expect, test, type Page } from '@playwright/test'

import {
  assertInteractiveCentersVisible,
  assertNoHorizontalOverflow,
  configureStablePage,
  waitForStablePage,
  type VisualTheme,
} from './fixtures'

const models = Array.from(
  { length: 12 },
  (_, index) => `model-${String(index + 1).padStart(2, '0')}`
)

const channels = [
  {
    id: 101,
    name: 'Anthropic Primary',
    type: 14,
    lab: { id: 'anthropic', name: 'Anthropic', source: 'vendor' },
    status: 1,
    priority: 10,
    weight: 100,
    in_flight: 24,
    max_concurrency: 100,
    channel_ratio: '1',

    used_quota: 245_000,
    balance: 92.5,
    response_time: 420,
    test_time: 1_786_742_400,
    base_url: 'https://api.anthropic.com',
    models: models.join(','),
    model_mapping: '',
  },
  {
    id: 102,
    name: 'Anthropic Reserve',
    type: 14,
    lab: { id: 'anthropic', name: 'Anthropic', source: 'vendor' },
    status: 1,
    priority: 5,
    weight: 50,
    in_flight: 10,
    max_concurrency: 100,
    channel_ratio: '1',

    used_quota: 120_000,
    balance: 48.25,
    response_time: 630,
    test_time: 1_786_742_400,
    base_url: 'https://api.anthropic.com',
    models: models.slice(0, 8).join(','),
    model_mapping: '',
  },
]

async function configureChannels(page: Page): Promise<() => void> {
  await page.route(/\/api\/channel\/(?:\?.*)?$/, (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        message: '',
        data: {
          items: channels,
          total: channels.length,
          page: 1,
          page_size: 20,
          type_counts: { '14': channels.length },
        },
      }),
    })
  )

  await page.route('**/api/channel/labs', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          total: 1,
          items: [
            {
              id: 'anthropic',
              name: 'Anthropic',
              source: 'vendor',
              count: channels.length,
            },
          ],
        },
      },
    })
  )

  let testGate = Promise.resolve()
  let releaseGate = () => {}
  const holdTests = () => {
    testGate = new Promise<void>((resolve) => {
      releaseGate = resolve
    })
  }

  await page.route('**/api/channel/test/*', async (route) => {
    await testGate
    if (new URL(route.request().url()).searchParams.get('model') === 'model-06')
      return route.fulfill({
        json: {
          success: false,
          error_code: 'channel_test_unsupported',
          message: 'unsupported',
        },
      })
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        message: '',
        time: 0.123,
      }),
    })
  })

  holdTests()
  return () => {
    releaseGate()
    holdTests()
  }
}

async function expectInsideViewport(
  page: Page,
  selector: string
): Promise<void> {
  const rect = await page.locator(selector).evaluate((element) => {
    const box = element.getBoundingClientRect()
    return {
      top: box.top,
      right: box.right,
      bottom: box.bottom,
      left: box.left,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
    }
  })
  expect(rect.left).toBeGreaterThanOrEqual(0)
  expect(rect.top).toBeGreaterThanOrEqual(0)
  expect(rect.right).toBeLessThanOrEqual(rect.viewportWidth)
  expect(rect.bottom).toBeLessThanOrEqual(rect.viewportHeight)
}

async function expectInsideStatusChip(
  page: Page,
  selector: string
): Promise<void> {
  const rects = await page
    .locator(selector)
    .first()
    .evaluate((element) => {
      const chip = element.closest('[data-handdrawn="chip"]')
      if (!chip) throw new Error('status chip missing')
      return {
        child: element.getBoundingClientRect(),
        parent: chip.getBoundingClientRect(),
      }
    })
  expect(rects.child.left).toBeGreaterThanOrEqual(rects.parent.left)
  expect(rects.child.top).toBeGreaterThanOrEqual(rects.parent.top)
  expect(rects.child.right).toBeLessThanOrEqual(rects.parent.right)
  expect(rects.child.bottom).toBeLessThanOrEqual(rects.parent.bottom)
}

for (const [theme, viewport] of [
  ['light', 'desktop'],
  ['dark', 'mobile'],
] as const satisfies readonly (readonly [VisualTheme, string])[]) {
  test(`${theme} ${viewport} channel test dialogs remain contained`, async ({
    page,
  }) => {
    await page.setViewportSize(
      viewport === 'desktop'
        ? { width: 1440, height: 900 }
        : { width: 390, height: 844 }
    )
    await configureStablePage(page, { theme, authenticated: true })
    const releaseTests = await configureChannels(page)
    await page.goto('/channels', { waitUntil: 'domcontentloaded' })
    await waitForStablePage(page)

    const menuTrigger = page.locator(
      '[aria-controls="console-mobile-navigation"]'
    )
    if (viewport === 'mobile') await menuTrigger.click()
    const navigation =
      viewport === 'desktop'
        ? page.locator('[data-handdrawn="navigation"]')
        : page.locator('[data-console-mobile-navigation]')
    await expect(navigation).toBeVisible()
    await expect(navigation).toHaveCSS('user-select', 'none')
    await expect(
      navigation.locator('[data-console-nav-item="subscription"]')
    ).toHaveCount(0)
    await expect(
      navigation.locator('[data-console-nav-item="plan-management"]')
    ).toHaveCount(0)
    if (viewport === 'mobile') {
      await page.keyboard.press('Escape')
      await expect(navigation).toHaveCount(0)
      await expect(menuTrigger).toBeFocused()
    }

    // Enable optional vendor grouping from the unified toolbar menu to reach
    // the group-level batch test action.
    await page.locator('[data-channel-toolbar-menu-trigger]').click()
    await page.locator('[data-channel-group-toggle]').click()
    await page.keyboard.press('Escape')

    await page
      .locator('[aria-label="测试 Anthropic 渠道的响应"]:visible')
      .click()
    const groupDialog = page.getByRole('dialog', {
      name: '批量测试渠道响应',
    })
    await expect(groupDialog).toBeVisible()
    await groupDialog.getByRole('combobox', { name: /^测试模型 / }).click()
    await page.getByRole('option', { name: 'model-01', exact: true }).click()
    await groupDialog
      .getByRole('combobox', { name: /^测试并发（1–32） / })
      .click()
    await page.getByRole('option', { name: '2', exact: true }).click()
    const groupStart = groupDialog.locator('[data-channel-test-start]')
    await groupStart.click()
    await expect(
      groupDialog.locator('[data-channel-test-spinner]')
    ).toBeVisible()
    await expect(groupStart).toContainText('0/2')
    await expect(
      groupDialog.locator('[data-channel-test-picker]')
    ).toHaveAttribute('inert', '')
    await expect(
      page.locator('[data-channel-response-spinner]:visible')
    ).toHaveCount(2)
    await expectInsideViewport(page, '[data-channel-test-spinner]')
    await expectInsideStatusChip(
      page,
      '[data-channel-response-spinner]:visible'
    )
    releaseTests()
    await expect(
      groupDialog.locator('[data-channel-test-spinner]')
    ).toHaveCount(0)
    await groupDialog.getByRole('button', { name: '取消' }).click()
    await expect(groupDialog).toHaveCount(0)

    await page.locator('[aria-label="测试响应"]:visible').first().click()
    const channelDialog = page.getByRole('dialog', {
      name: '测试渠道连接：Anthropic Primary',
    })
    await expect(channelDialog).toBeVisible()
    await expect(channelDialog.locator('tbody tr')).toHaveCount(5)
    await expect(channelDialog).not.toContainText('共 12 项')
    await expectInsideViewport(page, '[role="dialog"][aria-modal="true"]')

    const footer = channelDialog.locator(
      '[data-pagination-variant="modal-footer"]'
    )
    const footerOrder = await footer.evaluate((element) => {
      const pageSize = element.querySelector('[data-pagination-page-size]')
      const controls = element.querySelector('[data-pagination-controls]')
      const actions = element.querySelector('[data-pagination-actions]')
      if (!pageSize || !controls || !actions) return []
      return [pageSize, controls, actions].map((item) =>
        Array.from(element.querySelectorAll('*')).indexOf(item)
      )
    })
    expect(footerOrder[0]).toBeLessThan(footerOrder[1]!)
    expect(footerOrder[1]).toBeLessThan(footerOrder[2]!)

    await footer.getByRole('combobox').click()
    await expect(page.getByRole('option')).toHaveText([
      '显示 5',
      '显示 10',
      '显示 30',
      '显示 50',
    ])
    await page.getByRole('option', { name: '显示 5', exact: true }).click()
    await footer.getByRole('button', { name: '下一页' }).click()
    await expect(channelDialog.locator('tbody tr')).toHaveCount(5)
    await expect(channelDialog.locator('tbody')).toContainText('model-06')
    await expect(channelDialog.locator('tbody')).not.toContainText('model-01')

    await channelDialog
      .getByRole('button', { name: '测试模型 model-06' })
      .click()
    await expect(
      channelDialog.locator('[data-channel-model-row-spinner]')
    ).toBeVisible()
    await expectInsideViewport(page, '[data-channel-model-row-spinner]')
    releaseTests()
    await expect(
      channelDialog.locator('[data-channel-model-row-spinner]')
    ).toHaveCount(0)

    await expect(channelDialog.locator('tbody')).toContainText('已跳过')
    await expect(
      channelDialog.getByRole('button', { name: /删除失败模型/ })
    ).toBeDisabled()
    await assertNoHorizontalOverflow(page)
    await footer.getByRole('button', { name: '关闭' }).click()
    await expect(channelDialog).toHaveCount(0)
    // Check the resting page after transient test-result notifications leave.
    await expect(page.locator('[data-handdrawn="toast"]')).toHaveCount(0)
    await assertInteractiveCentersVisible(page)
  })
}

for (const scenario of [
  { theme: 'light' as VisualTheme, viewport: 'desktop', redacted: false },
  { theme: 'dark' as VisualTheme, viewport: 'mobile', redacted: true },
] as const) {
  test(`${scenario.theme} ${scenario.viewport} plugin channel test modal merges image endpoint${scenario.redacted ? ' with redacted settings' : ''}`, async ({
    page,
  }) => {
    await page.setViewportSize(
      scenario.viewport === 'desktop'
        ? { width: 1440, height: 900 }
        : { width: 390, height: 844 }
    )
    await configureStablePage(page, {
      theme: scenario.theme,
      authenticated: true,
      user: scenario.redacted
        ? {
            role: 10,
            permissions: {
              admin_permissions: {
                channel: { read: true, write: false, operate: true },
                task_plugin: { bind: true },
              },
            },
          }
        : { role: 100 },
    })
    const pluginChannel = {
      id: 201,
      name: 'Mixed Plugin Channel',
      type: 61,
      lab: { id: 'plugin', name: 'Plugin', source: 'vendor' },
      status: 1,
      priority: 0,
      weight: 10,
      in_flight: 0,
      max_concurrency: 0,
      channel_ratio: '1',
      used_quota: 0,
      balance: 0,
      response_time: 0,
      test_time: 0,
      base_url: 'https://plugin.example.invalid',
      models: 'gpt-5,image-alias',
      model_mapping: JSON.stringify({ 'image-alias': '  FLUX-PRO  ' }),
      setting: JSON.stringify({ task_plugin_key: 'mixed-plugin' }),
      ...(scenario.redacted
        ? {
            redacted_fields: ['settings'],
            settings: JSON.stringify({ __ren2hub_redacted__: true }),
          }
        : {
            settings: JSON.stringify({ plugin_routes: {} }),
          }),
    }
    await page.route(/\/api\/channel\/(?:\?.*)?$/, (route) =>
      route.fulfill({
        json: {
          success: true,
          message: '',
          data: {
            items: [pluginChannel],
            total: 1,
            page: 1,
            page_size: 20,
            type_counts: { '61': 1 },
          },
        },
      })
    )
    await page.route('**/api/channel/labs', (route) =>
      route.fulfill({
        json: {
          success: true,
          data: {
            total: 1,
            items: [
              { id: 'plugin', name: 'Plugin', source: 'vendor', count: 1 },
            ],
          },
        },
      })
    )
    await page.route('**/api/task_plugin_options', (route) =>
      route.fulfill({
        json: {
          success: true,
          data: [
            {
              key: 'mixed-plugin',
              name: 'Mixed Plugin',
              provider: true,
              task: true,
              models: ['gpt-5', 'Flux-Pro'],
              relayPaths: ['/v1/chat/completions', '/v1/responses'],
              imageGenerationModels: ['Flux-Pro'],
              relayRoutes: [
                {
                  key: '/v1/chat/completions',
                  incoming_path: '/v1/chat/completions',
                  upstream_path: '/chat',
                  default_enabled: true,
                },
                {
                  key: '/v1/responses',
                  incoming_path: '/v1/responses',
                  upstream_path: '/responses',
                  default_enabled: false,
                },
              ],
            },
          ],
        },
      })
    )
    await page.route('**/api/channel/test/*', (route) =>
      route.fulfill({
        json: {
          success: false,
          code: '',
          error_code: 'channel_test_unsupported',
          message:
            'Channel tests only support synchronous image generation for task endpoints',
          message_key:
            'Channel tests only support synchronous image generation for task endpoints',
        },
      })
    )

    await page.goto('/channels', { waitUntil: 'domcontentloaded' })
    await waitForStablePage(page)

    await page.locator('[aria-label="测试响应"]:visible').first().click()
    const channelDialog = page.getByRole('dialog', {
      name: '测试渠道连接：Mixed Plugin Channel',
    })
    await expect(channelDialog).toBeVisible()
    await expectInsideViewport(page, '[role="dialog"][aria-modal="true"]')

    await channelDialog.getByRole('combobox', { name: /^端点类型 / }).click()
    const expectedEndpoints = scenario.redacted
      ? [
          '自动检测（默认）',
          'OpenAI (/v1/chat/completions)',
          'OpenAI Responses (/v1/responses)',
          'Image Generation (/v1/images/generations)',
        ]
      : [
          '自动检测（默认）',
          'OpenAI (/v1/chat/completions)',
          'Image Generation (/v1/images/generations)',
        ]
    await expect(page.getByRole('option')).toHaveText(expectedEndpoints)
    await page
      .getByRole('option', {
        name: 'Image Generation (/v1/images/generations)',
        exact: true,
      })
      .click()

    const submission = page.waitForRequest('**/api/channel/test/201?*')
    await channelDialog
      .getByRole('button', { name: '测试模型 image-alias' })
      .click()
    const params = new URL((await submission).url()).searchParams
    expect(params.get('model')).toBe('image-alias')
    expect(params.get('endpoint_type')).toBe('image-generation')
    await expect(channelDialog.locator('tbody')).toContainText('已跳过')
    if (scenario.redacted) {
      await expect(
        channelDialog.getByRole('button', { name: /删除失败模型/ })
      ).toHaveCount(0)
    } else {
      await expect(
        channelDialog.getByRole('button', { name: /删除失败模型/ })
      ).toBeDisabled()
    }
    await assertNoHorizontalOverflow(page)
  })
}

for (const scenario of [
  { theme: 'light' as VisualTheme, viewport: 'desktop' },
  { theme: 'dark' as VisualTheme, viewport: 'mobile' },
] as const) {
  test(`${scenario.theme} ${scenario.viewport} channel priority order modal previews and saves`, async ({
    page,
  }) => {
    await page.setViewportSize(
      scenario.viewport === 'desktop'
        ? { width: 1440, height: 900 }
        : { width: 390, height: 844 }
    )
    await configureStablePage(page, {
      theme: scenario.theme,
      authenticated: true,
    })
    await configureChannels(page)
    await page.route('**/api/channel/priority/order', (route) =>
      route.fulfill({
        json: {
          success: true,
          data: {
            revision: 'rev-1',
            items: [
              { id: 101, priority: 10 },
              { id: 102, priority: 5 },
            ],
            changes: [],
          },
        },
      })
    )
    await page.route('**/api/channel/priority/reorder', async (route) => {
      const body = route.request().postDataJSON() as { preview?: boolean }
      await route.fulfill({
        json: {
          success: true,
          data: {
            revision: body.preview ? 'rev-1' : 'rev-2',
            items: [
              { id: 102, priority: 20 },
              { id: 101, priority: 10 },
            ],
            changes: [{ id: 102, previous: 5, priority: 20 }],
          },
        },
      })
    })

    await page.goto('/channels', { waitUntil: 'domcontentloaded' })
    await waitForStablePage(page)

    await page.locator('[data-channel-priority-order-trigger]').click()
    const dialog = page.locator('[role="dialog"][aria-modal="true"]')
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('[data-priority-item]')).toHaveCount(2)
    await expectInsideViewport(page, '[role="dialog"][aria-modal="true"]')

    await dialog.locator('[data-priority-up="102"]').click()
    await expect(dialog.locator('[data-priority-preview]')).toBeVisible()
    await assertNoHorizontalOverflow(page)
    await page.screenshot({
      path: `/home/work/RenAI-Workspace/Ren2Hub/.local-tests/channel-acceptance-visual/priority-order-${scenario.theme}-${scenario.viewport}.png`,
      fullPage: false,
    })

    await dialog.locator('[data-priority-preview-confirm]').click()
    await expect(dialog.locator('[data-priority-preview]')).toHaveCount(0)
    await expect(
      dialog.locator('[data-priority-item]').first()
    ).toHaveAttribute('data-priority-item', '102')
  })
}
