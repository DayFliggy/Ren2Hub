import { expect, test } from '@playwright/test'

import {
  assertNoHorizontalOverflow,
  configureStablePage,
  waitForStablePage,
  captureEvidence,
} from './fixtures'

const sizes = [
  { width: 1440, height: 900 },
  { width: 1920, height: 1080 },
  { width: 2560, height: 1080 },
  { width: 2560, height: 1264 },
  { width: 2560, height: 1440 },
  { width: 3440, height: 1440 },
  { width: 3840, height: 2160 },
]

for (const theme of ['light', 'dark'] as const) {
  test(`${theme} sign-up keeps the primary action visible and focuses optional fields`, async ({
    page,
  }, testInfo) => {
    await configureStablePage(page, { theme, authenticated: false })
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 })
      await page.goto('/sign-up')
      await waitForStablePage(page)
      const card = page.locator('.auth-card')
      await expect(card.locator('input')).toHaveCount(3)
      const submit = card.getByRole('button', { name: '注册', exact: true })
      await expect(submit).toBeInViewport({ ratio: 1 })
      await expect(card.getByRole('link', { name: '登录' })).toHaveAttribute(
        'href',
        '/sign-in'
      )
      await captureEvidence(page, {
        path: testInfo.outputPath(`signup-${width}-${theme}.png`),
      })
      const password = card.getByLabel('密码', { exact: true })
      const toggle = card.getByRole('button', { name: '显示密码' }).first()
      const inputBox = (await password.boundingBox())!
      const toggleBox = (await toggle.boundingBox())!
      expect(toggleBox.x + toggleBox.width).toBeLessThanOrEqual(
        inputBox.x + inputBox.width
      )
      expect(
        Math.min(toggleBox.width, toggleBox.height)
      ).toBeGreaterThanOrEqual(44)
      await toggle.click()
      await expect(password).toHaveAttribute('type', 'text')
      await card.getByRole('button', { name: '隐藏密码' }).click()
      await expect(password).toHaveAttribute('type', 'password')
      await card.getByRole('button', { name: '添加邀请码' }).click()
      await expect(card.getByPlaceholder('输入邀请码')).toBeFocused()
      await submit.click()
      await expect(card.locator('[autocomplete="username"]')).toBeFocused()
      await assertNoHorizontalOverflow(page)
    }
  })

  test(`${theme} sign-up verification and prefilled invite fit a narrow phone`, async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width: 360, height: 780 })
    await configureStablePage(page, {
      theme,
      authenticated: false,
      status: { email_verification: true },
    })
    await page.goto('/sign-up?aff=INVITE')
    await waitForStablePage(page)
    const card = page.locator('.auth-card')
    await expect(card.getByPlaceholder('输入邀请码')).toHaveValue('INVITE')
    await expect(card.getByRole('checkbox')).not.toBeChecked()
    await expect(card.locator('[autocomplete="email"]')).toHaveAttribute(
      'placeholder',
      'name@example.com'
    )
    const code = card.getByLabel('邮箱验证码')
    const send = card.getByRole('button', { name: '发送验证码' })
    const inputBox = (await code.boundingBox())!
    const sendBox = (await send.boundingBox())!
    expect(inputBox.width).toBeGreaterThan(100)
    expect(inputBox.x + inputBox.width).toBeLessThan(sendBox.x)
    expect(Math.abs(inputBox.y - sendBox.y)).toBeLessThan(5)
    await assertNoHorizontalOverflow(page)
    await captureEvidence(page, {
      fullPage: true,
      path: testInfo.outputPath(`signup-email-${theme}.png`),
    })
  })

  for (const locale of ['zh-CN', 'en']) {
    test(`${theme} ${locale} authentication grows with wide displays`, async ({
      page,
    }, testInfo) => {
      await configureStablePage(page, { theme, authenticated: false })
      await page.addInitScript(
        (value) => localStorage.setItem('ren2hub_locale', value),
        locale
      )
      await page.goto('/sign-in')
      await waitForStablePage(page)

      for (const size of sizes) {
        await page.setViewportSize(size)
        await page.evaluate(() => document.fonts.ready)
        const layout = await page.evaluate(() => {
          const rect = (selector: string) =>
            document.querySelector(selector)!.getBoundingClientRect().toJSON()
          return {
            header: rect('.auth-header'),
            body: rect('.auth-body'),
            card: rect('.auth-card'),
            copy: rect('.panel-measure'),
            titleSize: parseFloat(
              getComputedStyle(document.querySelector('.auth-panel h2 span')!)
                .fontSize
            ),
            input: rect('.auth-card input[autocomplete="username"]'),
            pageHeight: document.documentElement.scrollHeight,
          }
        })

        await assertNoHorizontalOverflow(page)
        expect(layout.header.width).toBeCloseTo(layout.body.width, 0)
        expect(layout.copy.right).toBeLessThan(layout.card.left)
        expect(layout.input.left).toBeGreaterThan(layout.card.left)
        expect(layout.input.right).toBeLessThan(layout.card.right)
        expect(layout.card.bottom).toBeLessThanOrEqual(size.height)
        expect(layout.pageHeight).toBeLessThanOrEqual(size.height + 1)
        if (size.width === 1440) {
          expect(layout.card.width).toBe(448)
          expect(layout.titleSize).toBe(60)
          const lines = page.locator('.auth-panel h2 span')
          await expect(lines).toHaveCount(2)
          for (const line of await lines.all()) {
            await expect(line).toHaveCSS('font-family', /^["']?Ren2AuthHuiwen/)
            await expect(line).toHaveCSS('font-weight', '400')
            await expect(line).toHaveCSS('letter-spacing', 'normal')
          }
          const title = page.locator('.auth-card h1')
          await expect(title).toHaveCSS(
            'font-family',
            theme === 'light' ? /Ren2AuthHuiwen/ : /Ren2Inter/
          )
          const hint = page.locator('.auth-card h1 + p')
          await expect(hint).toHaveCSS('font-size', '14px')
          await expect(hint).toHaveCSS('font-style', 'normal')
        } else {
          expect(layout.body.width).toBeGreaterThan(1440)
          expect(layout.body.width).toBeLessThanOrEqual(2560)
          expect(layout.card.width).toBeGreaterThan(500)
          expect(layout.titleSize).toBeGreaterThan(60)
          if (size.width <= 2560) {
            expect(layout.body.width / size.width).toBeGreaterThan(0.85)
          }
          if (size.width === 2560) {
            expect(layout.card.width).toBeGreaterThan(600)
            expect(layout.input.height).toBeGreaterThan(48)
          }
          if (locale === 'en') {
            const endingSharesLine = await page.evaluate(() => {
              const title = document.querySelector('.auth-panel h2 span')!
              const text = title.firstChild!
              const content = text.textContent!.trimEnd()
              const dashIndex = content.lastIndexOf('—')
              const precedingWordIndex = content
                .slice(0, dashIndex)
                .trimEnd()
                .lastIndexOf(' ')
              const range = document.createRange()
              range.setStart(text, precedingWordIndex + 1)
              range.setEnd(text, dashIndex + 1)
              return range.getClientRects().length === 1
            })
            expect(endingSharesLine).toBe(true)
          }
        }
        if (
          (size.width === 2560 && size.height === 1264) ||
          size.width === 3840
        ) {
          await captureEvidence(page, {
            path: testInfo.outputPath(
              `auth-${size.width}-${locale}-${theme}.png`
            ),
          })
        }
      }

      // Enlarged fields retain their ordinary keyboard interaction.
      const username = page.locator('input[autocomplete="username"]')
      await username.focus()
      await page.keyboard.type('wide-layout-check')
      await page.keyboard.press('Tab')
      await expect(
        page.locator('input[autocomplete="current-password"]')
      ).toBeFocused()
      await expect(username).toHaveValue('wide-layout-check')
    })
  }

  test(`${theme} shared authentication forms remain reachable on short wide and mobile screens`, async ({
    page,
  }) => {
    await configureStablePage(page, { theme, authenticated: false })
    await page.addInitScript(() => localStorage.setItem('ren2hub_locale', 'en'))
    for (const path of ['/sign-up', '/forgot-password']) {
      for (const size of [
        { width: 390, height: 844 },
        { width: 1440, height: 900 },
        { width: 2560, height: 1080 },
      ]) {
        await page.setViewportSize(size)
        await page.goto(path)
        await waitForStablePage(page)
        await assertNoHorizontalOverflow(page)
        const submit = page.locator('.auth-card button[type="submit"]')
        await submit.scrollIntoViewIfNeeded()
        await expect(submit).toBeInViewport()
        if (size.width === 390)
          await expect(page.locator('.auth-panel')).toBeHidden()
      }
    }
  })
}
