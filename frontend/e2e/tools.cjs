const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function check() {
  const { preview } = await import('vite')
  const server = await preview({
    root: path.resolve(__dirname, '..'),
    preview: {
      host: '127.0.0.1',
      port: 0,
    },
  })
  let browser
  try {
    browser = await chromium.launch()
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    const fixture = {
      setup: {
        step: 7,
        settings: {},
        hosts: [],
      },
      notifications: [
        {
          id: 2,
          kind: 'alert',
          unread: true,
          message: 'Test evento',
        },
      ],
      'docker-envs': [
        {
          id: 1,
          name: 'Node',
          online: true,
          can_volumes: true,
          stats: {
            reachable: true,
          },
        },
      ],
      'docker-envs/1/volumes': [
        {
          id: 'test',
          name: 'postgres',
          mounts: [
            {
              Type: 'volume',
              Name: 'dbdata',
              Destination: '/data',
              RW: true,
            },
            {
              Type: 'bind',
              Source: '/docker/postgres/config',
              Destination: '/etc/postgres',
              RW: false,
            },
          ],
        },
      ],
    }
    let volumes = []
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const key = new URL(req.url()).pathname.slice(5)
      if (key === 'notifications' && req.method() === 'PUT') {
        assert.equal(req.postDataJSON().through, 2)
        fixture.notifications[0].unread = false
      }
      if (key === 'docker-envs/1/volumes' && req.method() === 'POST') {
        const { action, name, confirm } = req.postDataJSON()
        if (action !== 'list') assert.equal(name, confirm)
        if (action === 'create')
          volumes.push({
            name,
            driver: 'local',
            removable: true,
            created: 'test',
            references: 0,
            size: 0,
          })
        if (action === 'delete') volumes = []
        return route.fulfill({
          json: volumes,
        })
      }
      return route.fulfill({
        json: fixture[key] || [],
      })
    })
    await page.goto(server.resolvedUrls.local[0] + '#/network/shared')
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    await button('Dipendenze di rete').waitFor()
    assert.ok(page.url().endsWith('#/docker/shared'))
    const settings = page.locator('.pilot-header .account a[href="#/settings"]')
    assert.equal(await settings.count(), 1)
    const chip = page.locator('.pilot-version')
    assert.equal(
      await page
        .locator('.pilot-version + [aria-label="Ricerca globale"]')
        .count(),
      1,
    )
    assert.match((await chip.innerText()).trim(), /^(DEV|v\d+\.\d+\.\d+)$/)
    for (const width of [1920, 1301, 1211, 1141, 1031, 768, 411, 410, 390, 320]) {
      await page.setViewportSize({ width, height: 800 })
      assert.ok(
        await page.locator('.pilot-header .wrap').evaluate((header) => {
          const version = header
            .querySelector('.pilot-version')
            .getBoundingClientRect()
          const bounds = header.getBoundingClientRect()
          const compact = header.closest('.pilot-header').clientWidth <= 410
          const versionFits = compact
            ? version.width === 0
            : version.width > 0 &&
              version.top >= bounds.top &&
              version.bottom <= bounds.bottom
          return versionFits && header.scrollWidth <= header.clientWidth + 1
        }),
        'Header at ' + width,
      )
    }
    await page.setViewportSize({ width: 1280, height: 720 })
    await page.keyboard.press('Control+k')
    async function checkCard(name) {
      const finder = page.getByRole('dialog', {
        name,
      })
      await finder.waitFor()
      for (const width of [1280, 375, 320]) {
        await page.setViewportSize({
          width,
          height: 720,
        })
        assert.ok(
          await finder.evaluate((el) => {
            const box = el.getBoundingClientRect()
            return (
              Math.abs(box.left + box.width / 2 - innerWidth / 2) < 1 &&
              Math.abs(box.top + box.height / 2 - innerHeight / 2) < 1 &&
              box.left >= 10 &&
              box.top >= 10 &&
              el.scrollWidth <= el.clientWidth &&
              getComputedStyle(
                document.querySelector('.avel-dialog-overlay'),
              ).backdropFilter.includes('blur')
            )
          }),
          name + ' centrata con blur ' + width,
        )
      }
    }
    await checkCard('Ricerca globale')
    {
      await page.getByLabel('Cerca in Pilot').fill('Impostazioni')
      await page.locator('.pilot-finder a[href="#/settings"]').waitFor()
    }
    await page.getByLabel('Cerca in Pilot').fill('volumi')
    await page.keyboard.press('Enter')
    await button('Crea volume').waitFor()
    await page.getByText('dbdata').waitFor()
    for (const width of [1280, 1040, 375, 320]) {
      await page.setViewportSize({
        width,
        height: 800,
      })
      const panel = page.locator('.pilot-tools')
      const inset = width <= 760 ? 14 : 20
      assert.ok(
        await panel.evaluate((el, inset) => {
          const box = el.getBoundingClientRect()
          return [...el.children].every((child) => {
            const rect = child.getBoundingClientRect()
            return (
              rect.left >= box.left + inset &&
              rect.right <= box.right - inset &&
              rect.top >= box.top + inset &&
              rect.bottom <= box.bottom - inset &&
              child.scrollWidth <= child.clientWidth
            )
          })
        }, inset),
        'Spaziatura Volumi ' + width,
      )
      if (process.env.PILOT_VOLUME_PREVIEW && [1280, 375].includes(width))
        await panel.screenshot({
          path: `/tmp/pilot-volumes-${width}.png`,
        })
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        'overflow ' + width,
      )
    }
    await button('Crea volume').click()
    await page.getByLabel('Nome volume').fill('dati_test')
    await button('Conferma creazione').click()
    await page
      .getByText('dati_test', {
        exact: true,
      })
      .waitFor()
    await button('Elimina').click()
    assert.ok(await button('Conferma eliminazione').isDisabled())
    await page.getByRole('dialog').getByRole('textbox').fill('dati_test')
    await button('Conferma eliminazione').click()
    await page
      .getByText('dati_test', {
        exact: true,
      })
      .waitFor({
        state: 'hidden',
      })
    await page
      .getByRole('button', {
        name: /Centro notifiche/,
      })
      .click()
    await checkCard('Centro notifiche')
    await button('Ripristini').click()
    await page.getByText('Nessun evento in questa sezione.').waitFor()
    await button('Avvisi').click()
    {
      await page.getByText('Test evento').waitFor()
      await button('Segna tutti come letti').click()
      await page.getByText(/0 non letti/).waitFor()
    }
    await page.keyboard.press('Escape')
    {
      await settings.click()
      await page.locator('.pilot-settings[aria-current="page"]').waitFor()
    }
    assert.deepEqual(errors, [])
    await page.close()
  } finally {
    await browser?.close()
    await server.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
