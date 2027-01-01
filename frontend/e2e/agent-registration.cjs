// Run against Pilot with Playwright. All API traffic stays inside the test.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage({
      viewport: {
        width: 390,
        height: 844,
      },
    })
    page.setDefaultTimeout(7500)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    let count = 0,
      lastId
    let token = 'pin.reusable'
    const removals = []
    const state = {
      step: 3,
      revision: 1,
      settings: {},
      hosts: [],
    }
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (req.method() === 'DELETE' && path.startsWith('/api/agents/')) {
        const id = path.split('/').at(-1)
        removals.push(id)
        if (removals.length === 1)
          return route.fulfill({
            status: 503,
            json: {
              message: 'Rimozione non riuscita',
            },
          })
        state.hosts = state.hosts.filter((h) => h.agent_id !== id)
        return route.fulfill({
          status: 204,
        })
      }
      if (path === '/api/agents/a/update') {
        assert.equal(req.method(), 'POST')
        assert.equal(
          req.postDataJSON().repo,
          'https://github.com/davide-leva/pilot',
        )
        state.hosts[0].update_status = 'queued'
        return route.fulfill({
          status: 202,
          json: {
            status: 'queued',
          },
        })
      }
      if (path === '/api/network/nodes/1/metrics/history')
        return route.fulfill({
          json: [
            {
              node_id: 1,
              collected_at: new Date().toISOString(),
              metrics: {},
            },
          ],
        })
      if (path === '/api/network/nodes')
        return route.fulfill({
          json: [
            {
              ...state.hosts[0],
              id: 1,
              name: 'node-a',
              kind: 'host',
            },
          ],
        })
      if (path === '/api/setup/options') {
        const data = req.postDataJSON()
        if (data.section === 'agent-updates') {
          state.settings.agent_upstream = data.url
          assert.equal(data.enabled, undefined)
        } else state.settings.address = data.address
        state.revision++
      }
      if (path === '/api/agents/registration-token') {
        if (req.method() === 'POST') token = 'pin.rotated'
        return route.fulfill({ json: { code: token } })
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
      if (path === '/api/monitor')
        return route.fulfill({
          json: {
            rules: [],
          },
        })
      return route.fulfill({
        json: path.startsWith('/api/setup') ? state : [],
      })
    })
    await page.goto(process.env.PILOT_URL || 'http://127.0.0.1:5173/')
    const address = page.getByLabel('Indirizzo gRPC di Pilot')
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    const command = page.locator('.agent-command')
    assert.equal(await address.inputValue(), '')
    await page.getByText('pin.reusable').waitFor()
    await address.fill('pilot.example.org')
    await button('Genera comando').click()
    assert.equal(
      await command.innerText(),
      "sudo /usr/bin/pilot-agent --systemd --server pilot.example.org:8091 --register <<< 'pin.token1'",
    )
    const expected = await command.textContent()
    // Simulate an HTTP origin where navigator.clipboard is unavailable.
    await page.evaluate(() => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: undefined,
      })
      document.addEventListener('copy', () => {
        window.copiedCommand = getSelection().toString()
      })
    })
    await button('Copia comando').click()
    await button('Copiato').waitFor()
    assert.equal(await page.evaluate(() => window.copiedCommand), expected)
    await button('Avvio automatico (systemd)').click()
    assert.match(await command.innerText(), /^pilot-agent --server /)
    await page.evaluate(() => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: {
          writeText: async (text) => {
            window.modernCopy = text
          },
        },
      })
    })
    await button('Copia comando').click()
    await button('Copiato').waitFor()
    assert.equal(
      await page.evaluate(() => window.modernCopy),
      await command.textContent(),
    )
    await button('Avvio automatico (systemd)').click()
    await button('Console Linux').click()
    const root = page.getByLabel('Cartella di deploy')
    assert.equal(await root.inputValue(), '/docker')
    await root.fill('/srv/stacks')
    assert.ok((await command.innerText()).includes('--deploy-root /srv/stacks'))
    await root.fill('/srv/../etc')
    assert.equal(await command.count(), 0)
    await root.fill('/docker')
    assert.match(await command.innerText(), / --console /)
    await button('Console Linux').click()
    assert.doesNotMatch(await command.innerText(), / --console /)
    const aiConsole = button('Console AI')
    assert.equal(await button('Console AI limitata').count(), 0)
    assert.ok(await aiConsole.isDisabled())
    await button('Console Linux').click()
    await aiConsole.click()
    await page.getByPlaceholder('pilot-ai').fill('bad;command')
    assert.equal(await command.count(), 0)
    await page.getByPlaceholder('pilot-ai').fill('pilot-ai')
    assert.match(
      await command.innerText(),
      / --console --assistant-shell pilot-ai /,
    )
    assert.doesNotMatch(await command.innerText(), /--assistant-console/)
    await button('Console Linux').click()
    assert.ok(await aiConsole.isDisabled())
    assert.equal(await aiConsole.getAttribute('aria-pressed'), 'false')
    assert.equal(await page.getByPlaceholder('pilot-ai').count(), 0)
    assert.doesNotMatch(
      await command.innerText(),
      /--console|--assistant-shell/,
    )
    await button('Console Linux').click()
    assert.doesNotMatch(await command.innerText(), /--assistant-shell/)
    await aiConsole.click()
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    state.hosts.push({
      id: 'invite1',
      agent_id: 'a',
      host_id: 1,
      hostname: 'node-a',
      version: null,
      agent_upstream: 'https://github.com/davide-leva/pilot',
    })
    await page
      .getByText('Registrato', {
        exact: true,
      })
      .waitFor()
    assert.equal(await address.count(), 0)
    await button('Copia token').click()
    await button('Token copiato').waitFor()
    assert.equal(await page.evaluate(() => window.modernCopy), 'pin.reusable')
    assert.equal(await command.count(), 0)
    await page
      .getByText('In attesa della prima connessione dell’agent')
      .waitFor()
    await page.getByText(/systemctl status pilot-agent/).waitFor()
    Object.assign(state.hosts[0], {
      version: '1.0.0',
      capabilities: ['agent.manual-update.v1'],
      online: true,
      ip: '10.0.0.12',
      docker: true,
    })
    await page
      .getByText('Connesso', {
        exact: true,
      })
      .waitFor()
    await page.getByText('10.0.0.12 · Docker disponibile').waitFor()
    await page.getByText('Agent v1.0.0').waitFor()
    await button('Aggiorna agent node-a').click()
    await button('Verifica e aggiorna').click()
    await page.getByText('Richiesta in attesa dell’agent').waitFor()
    assert.equal(state.hosts[0].update_status, 'queued')
    state.hosts[0].version = '1.1.0'
    state.hosts[0].update_status = 'updated'
    await page.getByText('Nuova versione confermata').waitFor()
    await button('Aggiungi host').click()
    await button('Genera comando').click()
    assert.match(await command.innerText(), /pin.token2/)
    assert.doesNotMatch(await command.innerText(), /assistant-shell/)
    state.hosts.push({
      id: 'invite2',
      agent_id: 'b',
      host_id: 2,
      hostname: 'node-b',
      online: true,
      ip: '10.0.0.13',
      docker: false,
    })
    await page.getByText('10.0.0.13 · Docker non disponibile').waitFor()
    assert.equal(await command.count(), 0)
    assert.equal(await page.locator('.agent-badge.connected').count(), 2)
    await button('Rimuovi agent node-a').click()
    await page.getByText('Host #1 · 10.0.0.12').waitFor()
    await button('Annulla').click()
    assert.deepEqual(removals, [])
    await button('Rimuovi agent node-b').click()
    await button('Rimuovi agent').click()
    await page.getByText('Rimozione non riuscita').waitFor()
    assert.equal(await page.locator('.agent-host').count(), 2)
    await button('Rimuovi agent').click()
    await button('Rimuovi agent node-b').waitFor({
      state: 'detached',
    })
    assert.equal(await page.locator('.agent-host').count(), 1)
    await button('Rimuovi agent node-a').click()
    await button('Rimuovi agent').click()
    await address.waitFor()
    assert.deepEqual(removals, ['b', 'b', 'a'])
    assert.equal(await button('Continua').isDisabled(), true)
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    state.step = 7
    state.settings.address = '127.0.0.1:8091'
    state.hosts = [
      {
        id: 'AVAV3R-test',
        label: 'Invito AVAV3R',
        expired: false,
      },
    ]
    await page.goto(new URL('/#/settings', page.url()).href)
    await page.reload()
    await page
      .locator('ol button')
      .filter({
        hasText: 'Agent',
      })
      .click()
    assert.equal(await address.inputValue(), '127.0.0.1:8091')
    await page.getByText('pin.reusable').waitFor()
    await button('Rigenera token').click()
    await button('Rigenera').click()
    await page.getByText('pin.rotated').waitFor()
    const repo = page.getByLabel('Repository GitHub pubblico')
    assert.equal(
      await repo.inputValue(),
      'https://github.com/davide-leva/pilot',
    )
    await repo.fill('https://github.com/example/pilot')
    assert.equal(
      await page.getByLabel('Aggiorna automaticamente gli agent').count(),
      0,
    )
    await page.getByText('Solo manuali').waitFor()
    if (process.env.PILOT_AGENT_PREVIEW)
      await page.locator('.agent-repository').screenshot({
        path: '/tmp/pilot-manual.png',
      })
    await button('Salva repository').click()
    await page.getByText('Repository salvato.').waitFor()
    assert.equal(
      state.settings.agent_upstream,
      'https://github.com/example/pilot',
    )
    await button('Rigenera comando').click()
    assert.match(
      await command.innerText(),
      /127\.0\.0\.1:8091 --register <<< 'pin.token3'/,
    )
    assert.equal(lastId, 'AVAV3R-test')
    state.hosts = [
      {
        agent_id: 'a',
        version: '1.1.0',
        online: true,
        capabilities: [],
      },
    ]
    await page.goto(new URL('/#/network/host/1', page.url()).href)
    await page.getByText('Agent v1.1.0').waitFor()
    assert(await button('Aggiorna agent node-a').isDisabled())
    const heading = page.locator('.history-heading')
    for (const width of [1366, 800, 600, 390]) {
      await page.setViewportSize({
        width,
        height: 844,
      })
      await heading
        .getByText('2 h', {
          exact: true,
        })
        .waitFor()
      const positions = await Promise.all(
        ['15 min', '1 h', '2 h'].map((label) =>
          heading
            .getByText(label, {
              exact: true,
            })
            .boundingBox(),
        ),
      )
      assert(
        positions.every(
          (b) => Math.abs(b.y - positions[0].y) < 2 && b.x + b.width <= width,
        ),
        JSON.stringify({
          width,
          positions,
        }),
      )
      if (process.env.PILOT_HOST_SCREENSHOT)
        await heading.screenshot({
          path: '/tmp/pilot-heading-' + width + '.png',
        })
    }
    for (const value of ['15', '60', '120']) {
      const radio = heading.locator(
        'input[type="radio"][value="' + value + '"]',
      )
      await radio.check()
      assert(await radio.isChecked())
    }
    console.log('Registrazione, rimozione e recupero invito verificati')
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
