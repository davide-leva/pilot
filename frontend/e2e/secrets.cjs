const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function run() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4500)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    page.on('pageerror', console.error)
    await page.route('https://pilot.test/**', (route) => {
      const url = new URL(route.request().url())
      if (!url.pathname.startsWith('/api/'))
        return route.fulfill({
          path: path.join(
            __dirname,
            '../dist',
            url.pathname === '/' ? 'index.html' : url.pathname,
          ),
        })
      const responses = {
        '/api/setup': {
          step: 7,
          hosts: [],
          settings: {},
        },
        '/api/operations/recovery': {
          rules: [],
          targets: [],
          runs: [],
        },
        '/api/secrets': [
          'pilot/cloudflare',
          'pilot/gitea',
          'pilot/npm',
          'studio/database',
          'studio/webhook',
          'pilot/openai',
          'pilot/pve',
        ].map((ref, i) => ({
          id: String(i),
          ref: 'secret://' + ref,
          version: i + 1,
          revision: 1,
          updated_at: '2026-12-01T10:00:00Z',
          bindings:
            i === 3
              ? [
                  {
                    env_id: 1,
                    hostname: 'thinkpad',
                    stack: 'studio',
                    service: 'web',
                    variable: 'DATABASE_URL',
                  },
                ]
              : [],
          providers: ref === 'pilot/pve' ? ['pve'] : i === 0 ? ['cloudflare'] : i === 2 ? ['npm'] : [],
          events: [
            {
              action: 'create',
              version: 1,
              username: 'admin',
              occurred_at: '2026-11-01T10:00:00Z',
            },
          ],
        })),
      }
      return route.fulfill({
        json: responses[url.pathname] || [],
      })
    })
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
    for (const [route, content] of [
      ['operations', '.plans'],
      ['settings', '.setup'],
      ['deployment/projects', '.management'],
      ['deployment/secrets', '.secret-list'],
    ]) {
      await page.goto('https://pilot.test/#/' + route)
      const block = page.locator(content).first()
      await block.waitFor()
      for (const width of [1440, 820, 390, 320]) {
        await page.setViewportSize({
          width,
          height: 900,
        })
        const [header, body] = await Promise.all([
          page.locator('.pilot-header .wrap').boundingBox(),
          block.boundingBox(),
        ])
        assert(
          Math.abs(header.x - body.x) < 1 &&
            Math.abs(header.width - body.width) < 1,
          JSON.stringify({
            route,
            width,
            header,
            body,
          }),
        )
        assert(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth,
          ),
          route + ' ' + width,
        )
        if (
          process.env.SECRETS_PREVIEW &&
          content === '.secret-list' &&
          [1440, 390].includes(width)
        )
          await page.screenshot({
            path: '/tmp/pilot-secrets-' + width + '.png',
          })
      }
    }
    for (const width of [1440, 390]) {
      await page.goto('https://pilot.test/#/deployment/secrets')
      await page.setViewportSize({
        width,
        height: 900,
      })
      if (width === 390)
        await page
          .getByRole('button', {
            name: 'Apri menu',
          })
          .click()
      const deployment = page.getByRole('link', {
        name: 'Deployment',
        exact: true,
      })
      await deployment.waitFor()
      assert.equal(await deployment.getAttribute('aria-current'), 'page')
      assert.equal(await deployment.getAttribute('aria-expanded'), null)
      await deployment.click()
      await page.waitForURL('**/#/deployment/projects')
      await page
        .getByRole('button', {
          name: 'Secrets',
          exact: true,
        })
        .click()
      await page.locator('.secret-list').waitFor()
    }
    await page.setViewportSize({
      width: 320,
      height: 900,
    })
    const search = page.getByRole('searchbox')
    await search.fill('Proxmox')
    await page.getByText('pilot/pve', { exact: true }).click()
    await page.getByRole('link', {name:'Proxmox VE · Apri impostazioni'}).waitFor()
    assert.equal(await page.getByRole('button',{name:'Associa pilot/pve'}).count(),0)
    await search.fill('thinkpad')
    assert.equal(await page.locator('.secret-list article').count(), 1)
    await page
      .getByText('studio/database', {
        exact: true,
      })
      .click()
    await page
      .getByText('DATABASE_URL', {
        exact: true,
      })
      .waitFor()
    await page
      .getByText('Cronologia', {
        exact: true,
      })
      .waitFor()
    await search.fill('')
    await page
      .getByRole('button', {
        name: 'Copia riferimento pilot/gitea',
      })
      .click()
    assert.equal(
      await page.evaluate(() => navigator.clipboard.readText()),
      'secret://pilot/gitea',
    )
    await page
      .getByRole('button', {
        name: 'Ruota pilot/gitea',
      })
      .click()
    await page.getByRole('dialog').waitFor()
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').waitFor({
      state: 'hidden',
    })
    await page
      .getByText('pilot/openai', {
        exact: true,
      })
      .click()
    assert.equal(
      await page
        .getByRole('button', {
          name: 'Associa pilot/openai',
        })
        .count(),
      0,
    )
    await page
      .getByRole('link', {
        name: 'OpenAI · Apri impostazioni',
      })
      .click()
    await page
      .getByRole('heading', {
        name: 'Assistente',
        exact: true,
      })
      .waitFor()
  } finally {
    await browser.close()
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
