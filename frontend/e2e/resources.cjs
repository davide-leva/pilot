// Exercise resource ownership and each creation form without contacting a provider.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function run() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    const fixture = ['external', 'managed', 'static'].map((type, i) => {
      const item = {
        key: String(i),
        domain: type + '.example.org',
        upstream: 'http://app:8080',
        name: type + '.example.org',
        value: '192.0.2.1',
        ttl: 1,
        record_type: 'A',
      }
      return {
        ...item,
        type,
        dns01: type === 'static',
        desired: type === 'static' ? item : null,
        service_id: type === 'managed' ? 2 : null,
        revision: 'one',
      }
    })
    const adopted = new Set()
    let last,
      confirmed = 0,
      stale = false,
      cachedReads = 0,
      manualReads = 0
    await page.route('**/api/**', (route) => {
      const req = route.request(),
        path = new URL(req.url()).pathname
      let json = []
      if (path === '/api/setup')
        json = {
          step: 7,
          hosts: [],
          settings: {},
        }
      if (path === '/api/monitor') json = { rules: [], targets: [], runs: [] }
      if (path === '/api/providers')
        json = ['cloudflare', 'npm'].map((kind) => ({
          kind,
          revision: 'one',
          secret_id: kind,
          status: stale ? 'unknown' : 'ready',
          checked_at: '2026-01-01T10:00:00Z',
          counts: {
            records: 3,
          },
          writable: true,
          dns01: kind === 'npm',
          zone: 'example.org',
        }))
      if (path.endsWith('/sync')) manualReads++
      if (path.startsWith('/api/resources/')) {
        if (new URL(req.url()).searchParams.get('cached') === 'true')
          cachedReads++
        const kind = path.split('/')[3]
        if (path.endsWith('/adopt')) {
          assert.equal(req.method(), 'POST')
          assert.deepEqual(req.postDataJSON(), {
            key: '0',
            revision: 'one',
          })
          adopted.add(kind)
          json = {
            id: '0',
          }
        } else {
          json = fixture.map((row) =>
            row.type === 'external' && adopted.has(kind)
              ? {
                  ...row,
                  type: 'static',
                  desired: {
                    ...row,
                  },
                }
              : row,
          )
        }
      }
      if (path.endsWith('/resources/plan')) {
        last = req.postDataJSON()
        json = {
          id: 'review',
          item: last.item,
        }
        if (last.action === 'migrate')
          json.migration = {
            routes: ['1/app.example.org'],
            skipped: ['2/deep.app.example.org'],
          }
      }
      if (path.endsWith('/resources/confirm')) {
        confirmed++
        json = {
          id: 'review',
        }
      }
      return route.fulfill({
        json,
      })
    })
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    const dialog = page.getByRole('dialog')
    const root = process.env.PILOT_URL || 'http://127.0.0.1:5173'
    await page.goto(root + '/#/providers')
    await page
      .locator('.setup-provider-head')
      .filter({ hasText: 'Cloudflare' })
      .click()
    assert.equal(new URL(page.url()).hash, '#/settings')
    await button('Verifica').click()
    await page.getByText('Inventario aggiornato.').waitFor()
    assert.equal(manualReads, 1)
    manualReads = 0
    await button('Scollega').click()
    await dialog.getByRole('button', { name: 'Annulla' }).click()
    await page.setViewportSize({
      width: 1280,
      height: 720,
    })
    await page.goto(root + '/#/resources/redirects?q=external')
    const tabs = page.getByRole('tablist', {
      name: 'Risorse proxy',
    })
    const tab = (name) =>
      tabs.getByRole('tab', {
        name,
        exact: true,
      })
    await tab('Redirect').waitFor()
    assert.equal(await tabs.getByRole('tab').count(), 4)
    assert.equal(await tab('Redirect').getAttribute('aria-selected'), 'true')
    await button('Dettagli external.example.org').waitFor()
    assert.equal(await button('Dettagli static.example.org').count(), 0)
    await button('Risorse').click()
    const menu = page.locator('.pilot-header')
    assert.equal(
      await menu
        .getByRole('link', {
          name: 'Proxy',
          exact: true,
        })
        .getAttribute('aria-current'),
      'page',
    )
    assert.equal(
      await menu
        .getByRole('link', {
          name: /Percorsi|Redirect|Stream TCP/,
        })
        .count(),
      0,
    )
    await page.keyboard.press('Escape')
    await tab('Record proxy').click()
    await button('Nuovo proxy').waitFor()
    await tab('Record proxy').press('ArrowRight')
    await button('Nuovo percorso').waitFor()
    assert.equal(
      await tab('Percorsi').evaluate((el) => document.activeElement === el),
      true,
    )
    await tab('Stream TCP/UDP').click()
    await button('Nuovo stream').waitFor()
    await page.setViewportSize({
      width: 375,
      height: 760,
    })
    assert.equal(
      await tabs.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    )
    await page.setViewportSize({
      width: 1280,
      height: 800,
    })
    await page.goBack()
    await button('Nuovo percorso').waitFor()
    console.log('Menu, schede proxy e navigazione OK')
    for (const [kind, label] of Object.entries({
      records: 'Nuovo record DNS',
      routes: 'Nuovo proxy',
      streams: 'Nuovo stream',
      locations: 'Nuovo percorso',
      redirects: 'Nuovo redirect',
      certs: 'Nuovo certificato',
    })) {
      await page.goto(root + '/#/resources/' + kind)
      await button(label).click()
      await dialog.waitFor()
      for (const [k, v] of Object.entries({
        domain: 'new.example.org',
        name: 'new.example.org',
        value: '192.0.2.2',
        listen: '0.0.0.0:18080',
        upstream: kind === 'streams' ? 'app:88' : 'http://example.org',
        path: '/path',
      })) {
        const input = dialog.locator('input[name="' + k + '"]')
        if (await input.count()) await input.fill(v)
      }
      if (kind === 'certs') await dialog.getByRole('checkbox').check()
      await button('Prepara piano').click()
      await button('Conferma sul provider').waitFor()
      assert.equal(last.kind, kind)
      assert.equal(last.action, 'create')
      if (kind === 'certs') await dialog.getByRole('checkbox').check()
      await button('Conferma sul provider').click()
      await dialog.waitFor({
        state: 'hidden',
      })
      for (const type of ['managed', 'external', 'static']) {
        await button('Dettagli ' + type + '.example.org').click()
        await dialog.waitFor()
        assert.equal(await dialog.getByRole('combobox').count(), 0)
        assert.equal(
          await button('Prendi in gestione').count(),
          type === 'external' ? 1 : 0,
        )
        assert.equal(
          await button('Elimina sul provider').count(),
          type === 'static' ? 1 : 0,
        )
        assert.equal(
          await button(
            kind === 'certs' ? 'Rinnova certificato' : 'Modifica',
          ).count(),
          type === 'static' ? 1 : 0,
        )
        await button('Chiudi').first().click()
        await dialog.waitFor({
          state: 'hidden',
        })
      }
      await button('Dettagli external.example.org').click()
      await button('Prendi in gestione').click()
      await button('Annulla').click()
      assert.equal(adopted.has(kind), false)
      await button('Dettagli external.example.org').click()
      await button('Prendi in gestione').click()
      await button('Conferma presa in gestione').click()
      await page.getByText(/Risorsa presa in gestione come statica/).waitFor()
      await button('Dettagli external.example.org').click()
      await button('Elimina sul provider').waitFor()
      assert.equal(await button('Prendi in gestione').count(), 0)
      if (kind === 'certs') {
        await button('Migra a DNS-01').click()
        await dialog.getByRole('checkbox').check()
        await button('Prepara piano').click()
        await dialog.getByText('1/app.example.org').waitFor()
        await dialog.getByText('2/deep.app.example.org').waitFor()
        await button('Annulla').click()
      } else await button('Chiudi').first().click()
      console.log(kind, 'OK')
    }
    assert.equal(confirmed, 6)
    assert.equal(adopted.size, 6)
    adopted.clear()
    stale = true
    await page.clock.install()
    await page.goto(root + '/#/resources/records')
    const warning = page.getByText(/Ultimi dati disponibili/)
    await warning.waitFor()
    assert.equal(cachedReads, 1)
    assert.equal(await button('Nuovo record DNS').isDisabled(), true)
    await button('Dettagli external.example.org').click()
    await dialog.waitFor()
    assert.equal(await button('Prendi in gestione').count(), 0)
    await button('Chiudi').first().click()
    await button('Dettagli static.example.org').click()
    await dialog.waitFor()
    assert.equal(await button('Elimina sul provider').count(), 0)
    await button('Chiudi').first().click()
    stale = false
    await page.clock.fastForward(11000)
    await warning.waitFor({
      state: 'hidden',
    })
    assert.equal(await button('Nuovo record DNS').isEnabled(), true)
    assert.equal(manualReads, 0)
    console.log('Inventario in sola lettura e recupero automatico OK')
  } finally {
    await browser.close()
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
