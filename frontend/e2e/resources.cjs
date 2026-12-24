// Exercise resource ownership and each creation form without contacting a provider.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function run() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
      sessionStorage.setItem('pilot.mode', 'real')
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
        desired: type === 'static' ? item : null,
        service_id: type === 'managed' ? 2 : null,
        revision: 'one',
      }
    })
    let last,
      confirmed = 0
    await page.route('**/api/**', (route) => {
      const req = route.request(),
        path = new URL(req.url()).pathname
      let json = []
      if (path === '/api/setup') json = { step: 7, hosts: [], settings: {} }
      if (path === '/api/providers')
        json = ['cloudflare', 'npm'].map((kind) => ({
          kind,
          revision: 'one',
          status: 'ready',
          writable: true,
          zone: 'example.org',
        }))
      if (path.startsWith('/api/resources/')) json = fixture
      if (path.endsWith('/resources/plan')) {
        last = req.postDataJSON()
        json = { id: 'review', item: last.item }
      }
      if (path.endsWith('/resources/confirm')) {
        confirmed++
        json = { id: 'review' }
      }
      return route.fulfill({ json })
    })
    const button = (name) => page.getByRole('button', { name, exact: true })
    const dialog = page.getByRole('dialog')
    const root = process.env.PILOT_URL || 'http://127.0.0.1:5173'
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
      await dialog.waitFor({ state: 'hidden' })
      for (const type of ['managed', 'external', 'static']) {
        await button('Dettagli ' + type + '.example.org').click()
        await dialog.waitFor()
        assert.equal(await dialog.getByRole('combobox').count(), 0)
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
        await dialog.waitFor({ state: 'hidden' })
      }
      console.log(kind, 'OK')
    }
    assert.equal(confirmed, 6)
  } finally {
    await browser.close()
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
