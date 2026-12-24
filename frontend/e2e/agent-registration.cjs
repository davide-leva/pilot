// Run against Pilot with Playwright. All API traffic stays inside the test.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage({
      viewport: { width: 390, height: 844 },
    })
    page.setDefaultTimeout(7500)
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.mode', 'real')
      sessionStorage.setItem('pilot.session', 'test')
    })
    let count = 0,
      lastId
    const state = {
      step: 3,
      revision: 1,
      settings: {},
      hosts: [],
    }
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/api/setup/options') {
        state.settings.address = req.postDataJSON().address
        state.revision++
      }
      if (path.endsWith('/invitations')) {
        lastId = req.postDataJSON().id
        count++
        return route.fulfill({
          json: {
            id: lastId || 'invite' + count,
            code: 'pin.token' + count,
            expires_at: new Date(Date.now() + 600000).toISOString(),
          },
        })
      }
      if (path === '/api/monitor') return route.fulfill({ json: { rules: [] } })
      return route.fulfill({ json: path.startsWith('/api/setup') ? state : [] })
    })
    await page.goto(process.env.PILOT_URL || 'http://127.0.0.1:5173/')
    const address = page.getByLabel('Indirizzo gRPC di Pilot')
    const button = (name) => page.getByRole('button', { name, exact: true })
    const command = page.locator('.agent-command')
    assert.equal(await address.inputValue(), '')
    await address.fill('pilot.example.org')
    await button('Genera comando').click()
    assert.equal(
      await command.innerText(),
      "pilot-agent --server pilot.example.org:8091 --register <<< 'pin.token1'",
    )
    await button('Console Linux').click()
    assert.match(await command.innerText(), / --console /)
    await button('Console Linux').click()
    assert.doesNotMatch(await command.innerText(), / --console /)
    await button('Shell AI').click()
    await page.getByPlaceholder('pilot-ai').fill('bad;command')
    assert.equal(await command.count(), 0)
    await page.getByPlaceholder('pilot-ai').fill('pilot-ai')
    assert.match(await command.innerText(), / --assistant-shell pilot-ai /)
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    state.hosts.push({ id: 'invite1', agent_id: 'a', hostname: 'node-a' })
    await page.getByText('Registrato', { exact: true }).waitFor()
    assert.equal(await address.count(), 0)
    assert.equal(await command.count(), 0)
    Object.assign(state.hosts[0], {
      online: true,
      ip: '10.0.0.12',
      docker: true,
    })
    await page.getByText('Connesso', { exact: true }).waitFor()
    await page.getByText('10.0.0.12 · Docker disponibile').waitFor()
    await button('Aggiungi host').click()
    await button('Genera comando').click()
    assert.match(await command.innerText(), /pin.token2/)
    assert.doesNotMatch(await command.innerText(), /assistant-shell/)
    state.hosts.push({
      id: 'invite2',
      agent_id: 'b',
      hostname: 'node-b',
      online: true,
      ip: '10.0.0.13',
      docker: false,
    })
    await page.getByText('10.0.0.13 · Docker non disponibile').waitFor()
    assert.equal(await command.count(), 0)
    assert.equal(await page.locator('.agent-badge.connected').count(), 2)
    state.step = 7
    state.settings.address = '127.0.0.1:8091'
    state.hosts = [
      { id: 'AVAV3R-test', label: 'Invito AVAV3R', expired: false },
    ]
    await page.goto(new URL('/#/settings', page.url()).href)
    await page.reload()
    await page.locator('ol button').filter({ hasText: 'Agent' }).click()
    assert.equal(await address.inputValue(), '127.0.0.1:8091')
    await button('Rigenera comando').click()
    assert.match(
      await command.innerText(),
      /127\.0\.0\.1:8091 --register <<< 'pin.token3'/,
    )
    assert.equal(lastId, 'AVAV3R-test')
    console.log('Due host e recupero invito dalle impostazioni verificati')
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
