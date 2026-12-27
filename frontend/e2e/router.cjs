const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')

async function check() {
  const { preview } = await import('vite')
  const server = await preview({
    root: path.resolve(__dirname, '..'),
    preview: { host: '127.0.0.1', port: 0 },
  })
  let browser
  try {
    browser = await chromium.launch()
    for (const step of [2, 7]) {
      const page = await browser.newPage({
        viewport: { width: step === 2 ? 375 : 1280, height: 900 },
      })
      page.setDefaultTimeout(5000)
      page.on('pageerror', (e) => console.error(e.message))
      const state = { step, revision: 1, settings: {}, hosts: [], deferred: [] }
      await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
      await page.addInitScript(() =>
        sessionStorage.setItem('pilot.session', 'test'),
      )
      let refreshes = 0
      let changes = []
      let rules = [
        {
          id: '1,0,0,0,0,0',
          name: 'Web',
          protocol: 'TCP',
          wan: 'MBB',
          enabled: true,
          external: '443',
          internal: '443',
          ip: '10.0.5.8',
        },
      ]
      await page.route('**/api/**', (route) => {
        const url = new URL(route.request().url()).pathname
        if (url === '/api/network/nodes')
          return route.fulfill({
            json: [
              { id: 1, name: 'Server', kind: 'host', address: '10.0.5.8' },
            ],
          })
        if (url === '/api/agents/metrics')
          return route.fulfill({
            json: [
              {
                node_id: 1,
                collected_at: new Date().toISOString(),
                metrics: {
                  network: {
                    interfaces: [
                      {
                        category: 'physical',
                        name: 'eth0',
                        link_up: true,
                        addrs: ['10.0.5.8/24'],
                      },
                    ],
                  },
                },
              },
            ],
          })
        if (url === '/api/network/topology')
          return route.fulfill({
            json: {
              revision: 0,
              devices: [],
              links: [],
              positions: {},
              editable: true,
            },
          })
        if (url === '/api/network/router/change') {
          const c = route.request().postDataJSON()
          assert.equal(c.confirm, true)
          changes.push(c)
          if (c.kind === 'nat')
            rules =
              c.action === 'delete'
                ? []
                : [{ ...rules[0], internal: c.internal }]
        }
        if (
          url === '/api/network/router' ||
          url === '/api/network/router/change'
        ) {
          if (
            url === '/api/network/router' &&
            route.request().method() === 'POST'
          )
            refreshes++
          const device = {
            name: 'Studio',
            ip: '10.0.5.8',
            mac: 'AA:BB:CC:DD:EE:FF',
            link: 'wired',
          }
          return route.fulfill({
            json: {
              router: state.router,
              error:
                refreshes && route.request().method() === 'POST'
                  ? 'offline'
                  : null,
              snapshot: state.router
                ? {
                    checked_at: new Date().toISOString(),
                    data:
                      state.router.model === 'avm-fritzbox'
                        ? {
                            network: {
                              lan: '192.168.178.1',
                              dhcp: '1',
                              first: '192.168.178.2',
                              last: '192.168.178.100',
                              devices: [device],
                            },
                            wan: { ip: '203.0.113.1', status: 'Connected' },
                            wifi: [{ ssid: 'Casa', channel: 6, enabled: true }],
                            nat: [],
                            mappingIP: '192.168.178.4',
                          }
                        : {
                            mobile: {
                              operator: 'Operatore',
                              technology: '5G NR',
                              rsrp: -75,
                              rsrq: -11,
                              total: 500000000,
                              download: 40000,
                              upload: 20000,
                            },
                            network: {
                              devices: [
                                device,
                                {
                                  name: 'NAS',
                                  ip: '10.0.5.15',
                                  mac: '02-11-22-33-44-66',
                                },
                              ],
                              wifi24: true,
                              wifi5: true,
                            },
                            ipv4: {
                              lan: '10.0.5.1',
                              mask: '255.255.255.0',
                              dhcp: true,
                            },
                            nat: rules,
                            reservations: [
                              { ...device, id: '1,1,0,0,0,0', enabled: true },
                            ],
                            leases: [
                              { ...device, lease: '1:23:00' },
                              {
                                name: 'NAS',
                                ip: '10.0.5.14',
                                mac: '02:11:22:33:44:66',
                              },
                              {
                                name: 'NAS',
                                ip: '10.0.5.16',
                                mac: '02:11:22:33:44:77',
                              },
                            ],
                          },
                  }
                : null,
            },
          })
        }
        if (url === '/api/setup/router') {
          const data = route.request().postDataJSON()
          assert.ok(
            ['tplink-archer-nx200', 'avm-fritzbox'].includes(data.model),
          )
          if (data.action === 'connect') {
            assert.equal(data.password, 'test-password')
            assert.equal(
              data.username,
              data.model === 'avm-fritzbox' ? 'pilot.local' : undefined,
            )
            state.router = {
              url: data.url,
              model: data.model,
              username: data.username,

              firmware: '1.3.0',
              checked_at: new Date().toISOString(),
            }
          } else assert.equal(data.password, undefined)
          if (data.action === 'disconnect') state.router = null
          state.revision++
        }
        return route.fulfill({
          json: url.startsWith('/api/setup')
            ? state
            : url === '/api/monitor'
              ? { rules: [] }
              : [],
        })
      })
      await page.goto(server.resolvedUrls.local[0] + '#/settings/router')
      const button = (name) => page.getByRole('button', { name, exact: true })
      if (step !== 7)
        await page
          .locator('.setup-provider-head')
          .filter({ hasText: 'Archer NX200' })
          .click()
      assert.equal(
        await page.getByRole('radio', { name: /Archer/ }).isChecked(),
        true,
      )
      const logos = await page
        .locator('.router-choice img')
        .evaluateAll(async (images) =>
          Promise.all(
            images.map(async (image) => {
              await image.decode()
              return image.currentSrc
            }),
          ),
        )
      assert.equal(logos.length, 2)
      assert.notEqual(logos[0], logos[1])
      for (const src of logos)
        assert.match(src, /^(data:image\/svg\+xml|.*\.svg$)/)
      assert.equal(await page.locator('[name=username]').count(), 0)
      const address = page.locator('#router-url')
      await address.fill('10.0.5.1')
      assert.equal(await address.inputValue(), '10.0.5.1')
      await page.locator('#router-password').fill('test-password')
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      )
      await button('Verifica e importa').click()
      await page.getByText('Firmware · 1.3.0').waitFor()
      assert.equal(state.router.url, '10.0.5.1')
      const modify = page
        .locator('.router-info')
        .getByRole('button', { name: 'Modifica' })
      await modify.click()
      await address.fill('10.0.5.2')
      await button('Annulla').click()
      await modify.click()
      assert.equal(await address.inputValue(), '10.0.5.1')
      await address.fill('https://192.168.10.1')
      await page.locator('#router-password').fill('test-password')
      await button('Verifica e salva').click()
      await page.getByText('https://192.168.10.1').waitFor()
      assert.equal(state.router.url, 'https://192.168.10.1')
      await button('Aggiorna dati').click()
      if (step === 7) {
        await page.goto(server.resolvedUrls.local[0] + '#/network')
        await page
          .locator('.avel-graph-node')
          .filter({ hasText: 'Archer NX200' })
          .locator('.avel-graph-node-handle')
          .click()
        await page.locator('.router-heading').getByText('10.0.5.1').waitFor()
        await page.getByText('2 nodi · 0 collegamenti').waitFor()
        await page.getByRole('link', { name: 'Dettaglio router' }).click()
        await page.getByText('5G NR').waitFor()
        await page.getByText('Studio').waitFor()
        await page.getByLabel('Cerca dispositivo').fill('absent')
        await page.getByText('Nessun risultato.').waitFor()
        await page.getByLabel('Cerca dispositivo').fill('10.0.5.8')
        await button('Lease DHCP · 3').click()
        await page.getByText('1:23:00').waitFor()
        await button('Prenotazioni · 1').click()
        await button('Modifica Web').click()
        await page.locator('#rule-internal').fill('8443')
        await button('Rivedi modifica').click()
        assert.equal(changes.length, 0)
        await button('Applica al router').click()
        await page.getByText('8443', { exact: true }).waitFor()
        await button('Elimina Web').click()
        await button('Conferma eliminazione').click()
        await page.getByText('Nessun inoltro configurato.').waitFor()
        await button('Prenota IP').click()
        await page.locator('#rule-mac').fill('02:11:22:33:44:55')
        await page.locator('#rule-ip').fill('10.0.5.12')
        const picker = page.getByRole('combobox', { name: 'Host', exact: true })
        assert.deepEqual(await picker.locator('option').allTextContents(), [
          'Inserimento manuale',
          'NAS · 10.0.5.15 · 02:11:22:33:44:66',
          'NAS · 10.0.5.16 · 02:11:22:33:44:77',
        ])
        await picker.selectOption('02:11:22:33:44:66')
        assert.equal(
          await page.locator('#rule-mac').inputValue(),
          '02:11:22:33:44:66',
        )
        assert.equal(await page.locator('#rule-ip').inputValue(), '10.0.5.15')
        await picker.selectOption('')
        assert.equal(
          await page.locator('#rule-mac').inputValue(),
          '02:11:22:33:44:55',
        )
        assert.equal(await page.locator('#rule-ip').inputValue(), '10.0.5.12')
        await picker.selectOption('02:11:22:33:44:77')
        await page.locator('#rule-ip').fill('10.0.5.20')
        await button('Rivedi modifica').click()
        await button('Applica al router').click()
        await page
          .getByText('Prenotazione DHCP verificata sul router.')
          .waitFor()
        assert.deepEqual(
          changes.map((c) => c.action),
          ['update', 'delete', 'add'],
        )
        assert.equal(changes.at(-1).mac, '02:11:22:33:44:77')
        assert.equal(changes.at(-1).ip, '10.0.5.20')
        await button('Aggiorna').click()
        await page.getByText(/Lettura del router non aggiornata/).waitFor()
        await page.getByText('Studio').waitFor()
        for (const width of [1280, 375]) {
          await page.setViewportSize({ width, height: 900 })
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          )
        }
        await page.getByRole('link', { name: 'Configura', exact: true }).click()
      }
      await button('Scollega').click()
      await button('Conferma scollegamento').click()
      await page.getByText('Router scollegato.').waitFor()
      assert.equal(state.router, null)
      if (step === 7) {
        await page.reload()
        await page.getByRole('radio', { name: /FRITZ/ }).check()
        assert.equal(await address.inputValue(), 'http://192.168.178.1:49000')
        await page.locator('#router-username').fill('pilot.local')
        await page.locator('#router-password').fill('test-password')
        await button('Verifica e importa').click()
        await page.getByText('Firmware · 1.3.0').waitFor()
        assert.equal(state.router.model, 'avm-fritzbox')
        await page.goto(server.resolvedUrls.local[0] + '#/network/router')
        await page.getByRole('heading', { name: 'FRITZ!Box' }).waitFor()
        await page.getByText('Studio').waitFor()
        await page.getByText(/Casa · Canale 6/).waitFor()
        await button('Aggiungi inoltro').click()
        assert.equal(
          await page.locator('#rule-ip').inputValue(),
          '192.168.178.4',
        )
        assert.equal(await page.locator('#rule-ip').isEditable(), false)
        await page.locator('#rule-external').fill('443')
        await page.locator('#rule-internal').fill('8443')
        await button('Rivedi modifica').click()
        await button('Applica al router').waitFor()
        await page.keyboard.press('Escape')
        assert.equal(await button('Prenota IP').count(), 0)
        assert.equal(await page.getByText('Rete mobile').count(), 0)
      }
      await page.close()
    }
  } finally {
    await browser?.close()
    await server.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
