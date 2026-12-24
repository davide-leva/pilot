// Exercise the real UI with all API calls intercepted. No external writes.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(5000)
    let creates = 0,
      previews = 0,
      confirms = 0
    const preview = {
      domain: 'app.example.com',
      upstream: 'http://10.0.1.1:8080',
      target: '10.0.0.2',
      type: 'A',
      endpoint: 'http://10.0.0.2:81',
    }
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      let json = []
      if (path === '/api/setup') json = { step: 7, settings: {}, hosts: [] }
      if (path === '/api/session')
        json = {
          username: 'admin',
          expires_at: new Date(Date.now() + 3600000).toISOString(),
        }
      if (path === '/api/services' && req.method() === 'POST') {
        creates++
        json = { id: 123 }
      }
      if (path === '/api/services/123/publish') {
        if (req.postDataJSON().plan === 'preview') {
          confirms++
          json = { published: true, preview }
        } else {
          previews++
          json = { published: false, plan: 'preview', preview }
        }
      }
      return route.fulfill({ json })
    })
    await page.goto(
      (process.env.PILOT_URL || 'http://127.0.0.1:8090') + '/#/services',
    )
    const button = (name) => page.getByRole('button', { name, exact: true })
    await button('Nuovo servizio').click()
    const form = page.getByRole('dialog')
    await form.locator('[name=name]').fill('Example')
    await form.locator('[name=domain]').fill(preview.domain)
    await form.locator('[name=upstream]').fill(preview.upstream)
    await button('Salva e prepara DNS e proxy').click()
    await button('Conferma DNS e proxy').waitFor()
    assert.deepEqual([creates, previews, confirms], [1, 1, 0])
    await button('Conferma DNS e proxy').click()
    await page.getByText('DNS e proxy verificati', { exact: true }).waitFor()
    assert.deepEqual([creates, previews, confirms], [1, 1, 1])
    await page.keyboard.press('Escape')
    await button('Nuovo servizio').click()
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
