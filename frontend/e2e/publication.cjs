// Exercise the real UI with all API calls intercepted. No external writes.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(5000)
    const creates = [],
      plans = [],
      confirmations = []
    let removals = 0
    let activeOrigin = 'http://10.0.1.2:8006'
    const setup = { step: 7, revision: 1, settings: {}, hosts: [] }
    const preview = {
      domain: 'app.example.com',
      upstream: 'http://10.0.1.1:8080',
      target: '10.0.0.2',
      type: 'A',
      endpoint: 'http://admin.example.net:81',
    }
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      let json = []
      if (path === '/api/setup') json = setup
      if (path === '/api/providers')
        json = [
          {
            kind: 'cloudflare',
            revision: 'dns',
            writable: true,
            status: 'ready',
            zone: 'example.com',
          },
          {
            kind: 'npm',
            revision: 'npm',
            writable: true,
            endpoint: preview.endpoint,
            secret_id: 'npm',
            status: 'ready',
          },
        ]
      if (
        path === '/api/services' &&
        req.method() === 'GET' &&
        creates.length === 2
      )
        json = [
          {
            id: 124,
            name: 'Box',
            managed_resources: removals ? ['routes'] : ['records', 'routes'],
            domain: 'second.example.com',
            upstream: 'https://10.0.1.2:8006',
            tls: true,
            status: { code: 'unknown' },
          },
        ]
      if (path === '/api/resources/routes')
        json = [
          {
            service_id: 124,
            key: '6/second.example.com',
            domain: 'second.example.com',
            upstream: activeOrigin,
          },
        ]
      if (path === '/api/services/124' && req.method() === 'PUT') {
        const update = req.postDataJSON()
        assert.equal(update.upstream, 'https://10.0.1.2:8006')
        assert.equal(update.domain, 'second.example.com')
        activeOrigin = update.upstream + '/'
        json = { id: 124 }
      }
      if (path === '/api/services/124' && req.method() === 'DELETE') {
        removals++
        if (removals === 1)
          return route.fulfill({
            status: 409,
            json: { message: 'Rimozione non confermata su npm.' },
          })
        json = { id: 124 }
      }
      if (path === '/api/monitor') json = { rules: [] }
      if (path === '/api/setup/options') {
        assert.deepEqual(req.postDataJSON(), {
          section: 'proxy',
          address: preview.target,
          revision: 1,
        })
        setup.settings.PILOT_PROXY_IP = preview.target
        setup.revision++
        json = setup
      }
      if (path === '/api/session')
        json = {
          username: 'admin',
          expires_at: new Date(Date.now() + 3600000).toISOString(),
        }
      if (path === '/api/services' && req.method() === 'POST') {
        creates.push(req.postDataJSON())
        json =
          creates.length === 1
            ? { id: 123, published: true, preview }
            : {
                id: 124,
                published: false,
                publication_error: 'Proxy verificato. DNS non verificato.',
              }
      }
      if (path.endsWith('/resources/plan')) {
        const body = req.postDataJSON()
        plans.push(body)
        json = { id: 'plan-' + plans.length, item: body.item }
      }
      if (path.endsWith('/resources/confirm')) {
        confirmations.push(req.postDataJSON().id)
        json = { ok: true }
      }
      if (path.endsWith('/publish')) throw Error('Unexpected extra request')
      return route.fulfill({ json })
    })
    const url = process.env.PILOT_URL || 'http://127.0.0.1:8090'
    await page.goto(url + '/#/services')
    const button = (name) => page.getByRole('button', { name, exact: true })
    await button('Nuovo servizio').click()
    assert.equal(await button('Avanti').isDisabled(), true)
    await page.getByRole('link', { name: 'configura l’IP del proxy' }).click()
    await button('Salva IP del proxy').waitFor()
    const field = page.getByLabel('IP del proxy', { exact: true })
    assert.equal(await field.inputValue(), '')
    await field.fill(preview.target)
    await button('Salva IP del proxy').click()
    await page.getByText('IP del proxy salvato.').waitFor()
    await page.goto(url + '/#/services')
    const create = async (domain) => {
      await button('Nuovo servizio').click()
      const form = page.getByRole('dialog')
      await form.getByText(preview.target, { exact: true }).waitFor()
      await form.locator('[name=name]').fill('Example')
      await form.locator('[name=domain]').fill(domain)
      await form.locator('[name=upstream]').fill(preview.upstream)
      const next = button('Avanti')
      await next.click()
      await form.locator('[name=health_path]').fill('invalid')
      await next.click()
      await form
        .getByText('Usa un percorso di verifica come /health.')
        .waitFor()
      await form.locator('[name=health_path]').fill('/ready')
      await next.click()
      await button('Indietro').click()
      assert.equal(
        await form.locator('[name=health_path]').inputValue(),
        '/ready',
      )
      await next.click()
      if (domain === preview.domain) {
        await page.setViewportSize({ width: 375, height: 720 })
        await button('Aggiungi percorso').click()
        await form.locator('[name=paths_0_path]').fill('/api')
        await form
          .locator('[name=paths_0_upstream]')
          .fill('http://backend:9000')
        await button('Aggiungi nome').click()
        await form.locator('[name=routes_0_domain]').fill('alias.example.com')
        await button('Aggiungi redirect').click()
        await form.locator('[name=redirects_0_domain]').fill('old.example.com')
        await button('Aggiungi stream').click()
        await form.locator('[name=streams_0_port]').fill('2222')
        await form.locator('[name=streams_0_upstream]').fill('host:22')
        assert.equal(
          await form.evaluate((el) => el.scrollWidth <= el.clientWidth),
          true,
        )
        await button('Indietro').click()
        await next.click()
        assert.equal(
          await form.locator('[name=paths_0_path]').inputValue(),
          '/api',
        )
        await page.setViewportSize({ width: 1280, height: 800 })
      }
      await button('Crea e pubblica').click()
    }
    await create(preview.domain)
    await page.getByText('DNS e proxy verificati', { exact: true }).waitFor()
    await page.getByText('Cloudflare · A → 10.0.0.2 · Solo DNS').waitFor()
    assert.equal(creates.length, 1)
    assert.equal(
      plans.slice(0, 5).every((p) => p.check_only),
      true,
    )
    assert.deepEqual(creates[0].paths, [
      { path: '/api', upstream: 'http://backend:9000' },
    ])
    assert.deepEqual(
      plans.slice(5).map((p) => p.kind),
      ['routes', 'records', 'redirects', 'records', 'streams'],
    )
    assert.deepEqual(confirmations, [
      'plan-6',
      'plan-7',
      'plan-8',
      'plan-9',
      'plan-10',
    ])
    assert.deepEqual(creates[0].health_config, {
      path: '/ready',
      codes: '200-399',
      interval: 15,
      public_interval: 30,
      timeout: 3,
      failures: 3,
    })
    await page.keyboard.press('Escape')
    await create('second.example.com')
    await page.getByText('Pubblicazione incompleta', { exact: true }).waitFor()
    assert.equal(
      await page
        .getByRole('link', { name: 'Apri servizio per riprovare' })
        .getAttribute('href'),
      '#/services/124',
    )
    assert.equal(creates.length, 2)
    await page
      .getByRole('link', { name: 'Apri servizio per riprovare' })
      .click()
    const warning = page.getByText(/NPM inoltra ancora/)
    await warning.waitFor()
    assert.match(await warning.innerText(), /http:\/\/10\.0\.1\.2:8006/)
    await button('Modifica').click()
    await button('Salva e aggiorna proxy').click()
    await warning.waitFor({ state: 'hidden' })
    await button('Rimuovi servizio').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByText(/record DNS Cloudflare e il proxy NPM/).waitFor()
    await button('Annulla').click()
    assert.equal(removals, 0)
    await button('Rimuovi servizio').click()
    await button('Rimuovi').click()
    await dialog.getByText('Rimozione non confermata su npm.').waitFor()
    await dialog.getByText(/eliminerà anche il proxy NPM/).waitFor()
    await button('Rimuovi').click()
    await page.waitForURL('**/#/services')
    assert.equal(removals, 2)
    console.log('Pubblicazione, modifica e rimozione con ripresa verificate')
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
