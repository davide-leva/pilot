// Run with Playwright installed and Pilot running locally.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    await page.route('**/api/**', (route) => {
      const fixture = {
        '/api/setup': {
          step: 7,
          hosts: [],
          settings: {},
        },
        '/api/providers': [
          {
            kind: 'cloudflare',
            revision: 'one',
            status: 'ready',
            writable: true,
            zone: 'example.org',
            secret_id: 'test',
          },
        ],
      }
      return route.fulfill({
        json: fixture[new URL(route.request().url()).pathname] ?? [],
      })
    })
    await page.goto(
      (process.env.PILOT_URL || 'http://127.0.0.1:8090') +
        '/#/resources/records',
    )
    const open = page.getByRole('button', {
      name: 'Nuovo record DNS',
    })
    const dialog = page.getByRole('dialog')
    const picker = dialog.getByRole('combobox').first()
    for (const nested of [false, true, true, false]) {
      await open.click()
      await dialog.waitFor()
      if (nested) {
        await picker.click()
        const menu = page.getByRole('listbox')
        await menu.waitFor()
        await page.keyboard.press('Escape')
        await menu.waitFor({
          state: 'hidden',
        })
        assert.ok(await dialog.isVisible(), 'Esc should close only the listbox')
        await page.waitForFunction(
          () => document.activeElement?.role === 'combobox',
        )
      }
      await page.keyboard.press('Escape')
      await dialog.waitFor({
        state: 'hidden',
      })
      await open.click({
        trial: true,
      })
    }
  } finally {
    await browser.close()
  }
}
check().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
