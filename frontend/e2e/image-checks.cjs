const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(6000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    let scanning = false
    const saved = {
      current_version: 'installed',
      latest_version: 'remote',
      checked_at: new Date().toISOString(),
      available: true,
    }
    await page.route('**/api/**', (route) => {
      const key = new URL(route.request().url()).pathname.slice(5)
      if (key === 'docker-envs/scan') {
        scanning = true
        return route.fulfill({
          json: {
            hosts: 1,
          },
        })
      }
      const fixture = {
        setup: {
          step: 7,
          hosts: [],
          settings: {},
        },
        'docker-envs': [1, 2].map((id) => ({
          id,
          name: 'Docker ' + id,
          stats: {
            reachable: id === 1,
          },
          can_scan: true,
          scanning: id === 1 && scanning,
        })),
        'docker-envs/1/containers': [
          {
            id: 'a',
            names: ['/web'],
            image: 'web:latest',
            state: 'running',
            image_update: saved,
          },
        ],
        'docker-envs/2/containers': [
          {
            id: 'b',
            names: ['/db'],
            image: 'db:latest',
            state: 'running',
            last_image_update: saved,
          },
        ],
      }
      return route.fulfill({
        json: fixture[key] ?? [],
      })
    })
    await page.goto(process.env.PILOT_URL + '/#/updates')
    await page.locator('.fleet .fleet-tools').waitFor()
    assert.equal(await page.locator('.fleet .log-meta').count(), 0)
    assert.equal(await page.locator('.fleet a[href="#/operations"]').count(), 0)
    const rows = page.locator('.fleet tbody tr')
    await rows.nth(1).getByText('Host offline').waitFor()
    assert.equal(
      await rows
        .getByText('remote', {
          exact: true,
        })
        .count(),
      2,
    )
    assert.equal(await rows.locator('time').count(), 2)
    await page
      .getByRole('button', {
        name: 'Verifica di nuovo',
      })
      .click()
    await page
      .getByRole('button', {
        name: 'Verifica in corso…',
      })
      .waitFor()
    assert.equal(
      await rows
        .getByText('remote', {
          exact: true,
        })
        .count(),
      2,
    )
    assert.ok(
      await rows
        .first()
        .getByRole('button', {
          name: 'Aggiorna',
        })
        .isDisabled(),
    )
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
