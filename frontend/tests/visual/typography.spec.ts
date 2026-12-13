import { expect, test } from '@playwright/test'

import { chineseCopy } from '../../scripts/ui-font-copy'
import {
  assertNoHorizontalOverflow,
  configureStablePage,
  waitForStablePage,
} from './fixtures'

test('both Chinese web fonts draw the interface and server messages without system fallback', async ({
  page,
}) => {
  await configureStablePage(page, { theme: 'light', authenticated: false })
  await page.goto('/sign-in')
  await waitForStablePage(page)
  const text = chineseCopy()
  for (const char of '筛耗缓审额异状渠吃饭戳废') expect(text).toContain(char)
  // document.fonts.check also succeeds when a unicode-range omits the glyph.
  // Inspect the faces actually used to paint the text in Chromium instead.
  const session = await page.context().newCDPSession(page)
  await session.send('DOM.enable')
  await session.send('CSS.enable')
  const { root } = await session.send('DOM.getDocument')
  for (const family of ['Ren2NotoSansSC', 'Ren2NotoSerifSC']) {
    await page.evaluate(
      async ({ family, text }) => {
        const sample = document.createElement('div')
        sample.id = family
        sample.style.font = '600 16px ' + family
        sample.textContent = text
        document.body.prepend(sample)
        await document.fonts.load(sample.style.font, text)
      },
      { family, text }
    )
    const { nodeId } = await session.send('DOM.querySelector', {
      nodeId: root.nodeId,
      selector: '#' + family,
    })
    const { fonts } = await session.send('CSS.getPlatformFontsForNode', {
      nodeId,
    })
    const drawn = fonts
      .filter((face) => face.isCustomFont)
      .reduce((sum, face) => sum + face.glyphCount, 0)
    expect.soft(drawn, family).toBe([...text].length)
  }
})

test('numbers and model names have a genuine intermediate mono weight', async ({
  page,
}) => {
  await configureStablePage(page, { theme: 'light', authenticated: false })
  await page.goto('/sign-in')
  await waitForStablePage(page)
  const samples = await page.evaluate(async () => {
    const canvas = document.createElement('canvas')
    const ctx = canvas.getContext('2d')!
    const samples = []
    for (const weight of [500, 600, 700]) {
      const font = weight + ' 32px Ren2JetBrainsMono'
      await document.fonts.load(font, '123.45')
      ctx.clearRect(0, 0, canvas.width, canvas.height)
      ctx.font = font
      ctx.fillText('123.45', 0, 40)
      samples.push(canvas.toDataURL())
    }
    return new Set(samples).size
  })
  expect(samples).toBe(3)
})

for (const theme of ['light', 'dark'] as const) {
  test(`${theme} dashboard separates the greeting and figures at both sizes`, async ({
    page,
  }) => {
    await configureStablePage(page, { theme })
    await page.goto('/dashboard')
    await waitForStablePage(page)
    const greeting = page.locator('[data-handdrawn="page-hero"] h1')
    const figure = page.locator('[data-overview-kpi] .display-number').first()
    await expect(greeting).toHaveCSS(
      'font-family',
      theme === 'light' ? /Ren2NotoSerifSC/ : /Ren2Inter/
    )
    for (const { width, size } of [
      { width: 1440, size: theme === 'light' ? 32 : 28 },
      { width: 390, size: theme === 'light' ? 28 : 26 },
    ]) {
      await page.setViewportSize({ width, height: 900 })
      await expect(greeting).toHaveCSS('font-size', size + 'px')
      await expect(figure).toHaveCSS(
        'font-size',
        width === 1440 ? '28px' : '20px'
      )
      await expect(figure).toHaveCSS(
        'font-weight',
        theme === 'light' ? '700' : '500'
      )
      await assertNoHorizontalOverflow(page)
    }
  })
}
