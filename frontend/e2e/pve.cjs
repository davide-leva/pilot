const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function run() {
  const { preview } = await import('vite')
  const server = process.env.PILOT_URL
    ? null
    : await preview({
        root: path.resolve(__dirname, '..'),
        preview: { host: '127.0.0.1', port: 0 },
      })
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    if (process.env.PVE_CAPTURE)
      await page.addInitScript(() =>
        localStorage.setItem('pilot.theme', 'dark'),
      )
    let sources = []
    const commands = []
    const fixture = {
      setup: { step: 7, hosts: [], settings: {}, deferred: [] },
      monitor: { rules: [] },
      session: {
        username: 'admin',
        expires_at: new Date(Date.now() + 3600000).toISOString(),
      },
    }
    await page.route('**/api/**', (route) => {
      const req = route.request(),
        key = new URL(req.url()).pathname.slice(5)
      if (key === 'pve' && req.method() === 'GET')
        return route.fulfill({ json: sources })
      if (key.startsWith('pve/test/guests/'))
        return route.fulfill({
          json: {
            privileges: Object.fromEntries(
              [
                'PowerMgmt',
                'Backup',
                'Snapshot',
                'Snapshot.Rollback',
                'Config.CPU',
                'Config.Memory',
                'Config.Options',
              ].map((k) => ['VM.' + k, true]),
            ),
            settings: {
              cores: 2,
              memory: 4096,
              order: '1',
              onboot: true,
              digest: 'abc',
            },
            stores: ['local'],
            backups: [{ storage: 'local', ctime: 1710000000, size: 2048 }],
            snapshots: [{ name: 'prima', snaptime: 1710000000 }],
            impact: {
              id: 5,
              host: 'server-test',
              online: true,
              confirmed: true,
              services: [{ id: 7, name: 'Web', domain: 'web.test' }],
            },
            samples: Array.from({ length: 15 }, (_, i) => ({
              time: 1710000000 + i * 300,
              cpu: 0.12,
              mem: 10,
              maxmem: 20,
            })),
          },
        })
      if (key === 'pve/test/power') {
        const source = sources[0]
        assert.equal(req.headers()['if-match'], source.revision)
        if (req.method() === 'PUT') {
          assert.deepEqual(req.postDataJSON(), { enabled: true })
          source.power_enabled = true
          source.revision = 'r2'
        } else if (req.method() === 'DELETE') {
          source.power_enabled = false
          source.revision = 'r3'
        } else {
          const command = req.postDataJSON()
          const row = source.resources.find((r) => r.vmid === command.vmid)
          assert.equal(command.type, row.type)
          assert.equal(command.name, row.name)
          assert.equal(command.node, row.node)
          assert.equal(command.checked_at, source.checked_at)
          assert.equal(command.confirm, true)
          if (command.action === 'maintenance')
            assert.deepEqual(command.service_ids, [7])
          if (command.action === 'configure')
            assert.equal(command.config.memory, 8192)
          commands.push(command.action)
          if (command.action === 'shutdown') row.status = 'stopped'
          if (command.action === 'start') row.status = 'running'
        }
        return route.fulfill({ status: 204 })
      }
      if (key === 'pve' || key === 'pve/test') {
        if (req.method() === 'DELETE') sources = []
        else {
          const { token, ...config } = req.postDataJSON()
          assert.equal(token, 'test-token')
          assert.equal(config.endpoint, 'https://pve.example.org:8006')
          sources = [
            {
              ...config,
              id: 'test',
              revision: 'r1',
              checked_at: new Date().toISOString(),
              resources: [
                {
                  type: 'node',
                  id: 'node/pve1',
                  node: 'pve1',
                  status: 'online',
                },
                {
                  type: 'qemu',
                  id: 'qemu/101',
                  name: 'VM Studio',
                  node: 'pve1',
                  vmid: 101,
                  status: 'running',
                  cpu: 0.13,
                  maxcpu: 4,
                  mem: 2 ** 30,
                  maxmem: 2 ** 32,
                  maxdisk: 2 ** 36,
                },
                {
                  type: 'lxc',
                  id: 'lxc/102',
                  name: 'Archivio',
                  node: 'pve1',
                  vmid: 102,
                  status: 'stopped',
                },
                {
                  type: 'storage',
                  id: 'storage/pve1/local',
                  storage: 'local',
                  node: 'pve1',
                  status: 'available',
                  disk: 2 ** 38,
                  maxdisk: 2 ** 40,
                },
              ],
            },
          ]
        }
      }
      if (key === 'pve/test/sync') {
        sources[0].stale = true
        sources[0].failure = 'Token scaduto'
      }
      return route.fulfill({ json: fixture[key] || [] })
    })
    const button = (name) => page.getByRole('button', { name, exact: true })
    const fits = async () =>
      assert.ok(
        await page.evaluate(
          () =>
            document.documentElement.scrollWidth <= innerWidth &&
            [
              ...document.querySelectorAll(
                '.pve .panel,.pve-list,[role=dialog]',
              ),
            ].every((e) => e.scrollWidth <= e.clientWidth + 1),
        ),
      )
    await page.goto(
      (process.env.PILOT_URL || server.resolvedUrls.local[0]) + '#/pve',
    )
    await button('Collega Proxmox VE').click()
    await page.getByLabel('Nome origine').fill('Ufficio')
    await page
      .getByLabel('Indirizzo HTTPS')
      .fill('https://pve.example.org:8006')
    assert.equal(await page.locator('[name=tls_name]').count(), 0)
    await page.getByLabel('ID token API').fill('pilot@pve!test')
    await page.getByLabel('Valore del token').fill('test-token')
    await button('Verifica e salva').click()
    await page.getByText('VM Studio').waitFor()
    const resources = sources[0].resources
    sources[0].resources = resources.slice(0, 1)
    await page.reload()
    const warning = page.getByText('Sono visibili solo i nodi PVE')
    await warning.waitFor()
    sources[0].resources = resources
    await page.reload()
    await page.getByText('VM Studio').waitFor()
    assert.equal(await warning.count(), 0)
    for (const width of [1920, 1280, 390, 320]) {
      await page.setViewportSize({ width, height: 800 })
      if (process.env.PVE_CAPTURE)
        await page.screenshot({
          path: '/tmp/pilot-pve-' + width + '.png',
          fullPage: true,
        })
      const cards = await page
        .locator('.pve-cards button')
        .evaluateAll((nodes) => nodes.map((node) => node.offsetTop))
      assert.equal(new Set(cards).size, width >= 1280 ? 1 : 2)
      await fits()
      if (width === 1280) {
        await button('CPU').click()
        assert.equal(
          await page.locator('.pve-row strong').first().innerText(),
          'VM Studio',
        )
        await page.locator('.pve-row').first().locator('td').last().click()
        await page.locator('.pilot-drawer.pve-drawer').waitFor()
        await page.keyboard.press('Escape')
        await button('Risorsa').click()
      }
    }
    await button('VM Studio').click()
    await page.getByText(/Abilita la gestione VM e LXC su/).waitFor()
    assert.equal(await button('Riavvia').count(), 0)
    await page.keyboard.press('Escape')
    await button('Origine').click()
    await button('Abilita gestione VM e LXC').click()
    await page.getByText(/VM.PowerMgmt.*pilot@pve!test/).waitFor()
    assert.equal(await page.locator('[role=dialog] input').count(), 0)
    await button('Verifica e abilita').click()
    await page.getByText('Gestione VM e LXC attiva').waitFor()
    assert.equal(await button('Archivio').count(), 1)
    for (const label of ['Riavvia', 'Spegni', 'Avvia']) {
      await button('VM Studio').click()
      await button(label).click()
      await page.getByText('Ufficio · Nodo pve1 · VMID 101').waitFor()
      await fits()
      if (label === 'Riavvia') {
        await button('Annulla').click()
        assert.deepEqual(commands, [])
        await button(label).click()
      }
      await button('Conferma · ' + label).click()
      await page.getByText(/Operazione completata da Proxmox/).waitFor()
    }
    assert.deepEqual(commands, ['reboot', 'shutdown', 'start'])
    for (const [label, tab] of [
      ['Crea snapshot', 'Protezione'],
      ['Avvia backup', 'Protezione'],
      ['Ripristina', 'Protezione'],
      ['Elimina snapshot', 'Protezione'],
      ['Applica modifiche', 'Risorse'],
      ['Avvia', 'Impatto'],
      ['Manutenzione', 'Impatto'],
    ]) {
      await button('Archivio').click()
      await button(tab).click()
      if (label === 'Crea snapshot')
        await page.getByLabel('Nome snapshot').fill('sicuro')
      if (label === 'Applica modifiche')
        await page.getByLabel('RAM (MiB)').fill('8192')
      await fits()
      await button(label).click()
      await page.getByText(/web.test/).waitFor()
      await button('Conferma · ' + label).click()
      await page.getByText(/Operazione completata da Proxmox/).waitFor()
    }
    assert.deepEqual(commands.slice(3), [
      'snapshot',
      'backup',
      'rollback',
      'delete-snapshot',
      'configure',
      'start',
      'maintenance',
    ])
    await button('Archivio').click()
    await button('Storico').click()
    await page.getByText(/Picco sotto/).waitFor()
    await fits()
    await page.keyboard.press('Escape')
    await button('Disabilita gestione').click()
    await button('Disabilita').click()
    await page.getByText('Sola lettura', { exact: true }).waitFor()
    await button('VM · 1').click()
    assert.equal(await page.locator('.pve-row strong').count(), 1)
    await button('Tutti · 4').click()
    await page.getByRole('searchbox').fill('102')
    assert.equal(await page.locator('.pve-row strong').innerText(), 'Archivio')
    await button('Sincronizza').click()
    await page.getByText('Dati obsoleti').waitFor()
    await button('Aggiorna accesso').click()
    assert.equal(await page.locator('[name=tls_name]').count(), 0)
    await fits()
    assert.equal(await page.getByLabel('Valore del token').inputValue(), '')
    await page.getByLabel('Valore del token').fill('test-token')
    await button('Verifica e salva').click()
    await page.getByText('Aggiornato', { exact: true }).waitFor()
    await button('Scollega').click()
    await button('Scollega origine').click()
    await page.getByText('Nessuna origine collegata').waitFor()
    const base = process.env.PILOT_URL || server.resolvedUrls.local[0]
    const openProvider = page
      .locator('.setup-provider-head')
      .filter({ hasText: 'Proxmox VE' })
    const fillConnection = async () => {
      await page.getByLabel('Nome origine').fill('Ufficio')
      await page
        .getByLabel('Indirizzo HTTPS')
        .fill('https://pve.example.org:8006')
      await page.getByLabel('ID token API').fill('pilot@pve!test')
      await page.getByLabel('Valore del token').fill('test-token')
      await button('Verifica e salva').click()
      await page.getByText('Origine Proxmox VE collegata.').waitFor()
      assert.equal(await page.locator('#pve-token').count(), 0)
      await fits()
    }
    fixture.setup.step = 2
    await page.goto(base + '?first-run#/dashboard')
    await openProvider.click()
    await fillConnection()
    assert.ok(await button('Continua').isEnabled())
    assert.equal(await page.getByText('Apri inventario').count(), 0)
    fixture.setup.step = 6
    await page.reload()
    await page.getByText('Ufficio', { exact: true }).waitFor()
    fixture.setup.step = 7
    await page.goto(base + '?edit#/settings/pve')
    await button('Aggiorna accesso').click()
    assert.equal(await page.getByLabel('Valore del token').inputValue(), '')
    await page.getByLabel('Valore del token').fill('test-token')
    await button('Verifica e salva').click()
    await page.getByText('Accesso Proxmox VE aggiornato.').waitFor()
    await button('Aggiungi origine').click()
    assert.equal(await page.getByLabel('ID token API').inputValue(), '')
    await button('Annulla').click()
    await page.getByText('Apri inventario').click()
    await page.getByText('VM Studio').waitFor()
    sources = []
    await page.goto(base + '?settings#/settings')
    await openProvider.click()
    await fillConnection()
    assert.deepEqual(errors, [])
    console.log('PVE OK')
  } finally {
    await browser.close()
    await server?.close()
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
