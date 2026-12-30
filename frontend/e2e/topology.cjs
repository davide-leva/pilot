const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function check() {
  const { preview } = await import('vite')
  const server = process.env.PILOT_URL
    ? null
    : await preview({
        root: path.resolve(__dirname, '..'),
        preview: { host: '127.0.0.1', port: 0 },
      })
  let browser
  try {
    browser = await chromium.launch()
    const page = await browser.newPage({
      viewport: {
        width: 1360,
        height: 960,
      },
    })
    page.setDefaultTimeout(4000)
    const errors = []
    page.on('pageerror', (e) => {
      errors.push(e.message)
      console.error(e.message)
    })
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    let inventory = []
    let saved = {
      revision: 0,
      devices: [],
      links: [],
      positions: {},
      editable: true,
    }
    const fixture = {
      setup: {
        step: 7,
        hosts: [],
        settings: {},
      },
      'network/nodes': [
        {
          id: 1,
          kind: 'host',
          name: 'Node',
          online: true,
        },
      ],
      'network/router': {
        router: {
          url: 'http://192.168.1.1',
          model: 'tplink-archer-nx200',
        },
      },
    }
    await page.route('**/api/**', (route) => {
      const req = route.request(),
        key = new URL(req.url()).pathname.slice(5)
      if (key === 'network/topology' && req.method() === 'PUT')
        saved = {
          ...req.postDataJSON(),
          revision: saved.revision + 1,
        }
      return route.fulfill({
        json:
          key === 'network/topology'
            ? { ...saved, pve: inventory }
            : (fixture[key] ?? []),
      })
    })
    await page.goto(
      (process.env.PILOT_URL || server.resolvedUrls.local[0]) + '#/network',
    )
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    const dialog = page.getByRole('dialog')
    const node = (name) =>
      page.locator('.avel-graph-node').filter({
        hasText: name,
      })
    const add = async (name, kind, guestId) => {
      await button('Aggiungi apparato').click()
      await dialog.locator('[name=kind]').selectOption(kind)
      if (guestId) await dialog.locator('[name=guest_id]').fill(guestId)
      await dialog.locator('[name=name]').fill(name)
      await dialog
        .getByRole('button', {
          name: 'Aggiungi',
          exact: true,
        })
        .click()
      await node(name).waitFor()
    }
    const drag = async (a, b) => {
      await a.scrollIntoViewIfNeeded()
      const start = await a.boundingBox()
      await page.mouse.move(
        start.x + start.width / 2,
        start.y + start.height / 2,
      )
      await page.mouse.down()
      await page.mouse.move(b.x, b.y, {
        steps: 12,
      })
      await page.mouse.up()
    }
    await button('Modifica topologia').waitFor()
    const actions = page.locator('.subnet-toolbar > .line')
    const edit = actions.getByRole('button', {
      name: 'Modifica topologia',
    })
    const row = (await edit.boundingBox()).y
    assert.equal((await button('Nuova rete').boundingBox()).y, row)
    assert.equal((await button('Filtri').boundingBox()).y, row)
    await edit.click()
    {
      await node('Node').locator('.avel-graph-node-handle').click()
      await button('Modifica tipo').click()
      await dialog.locator('[name=kind]').selectOption('vm')
      await dialog.getByLabel('ID VM (facoltativo)').fill('203')
      await button('Applica').click()
      await node('Node').locator('.device.vm').waitFor()
    }
    await add('Switch studio', 'switch')
    await button('Collega').click()
    await dialog.locator('[name=target]').selectOption('1')
    await dialog.locator('[name=label]').fill('Porta 8')
    await button('Crea collegamento').click()
    await page
      .getByText('Porta 8', {
        exact: true,
      })
      .waitFor()
    await add('WiFi studio', 'ap')
    {
      const wifi = node('WiFi studio')
      const bounds = await wifi.boundingBox()
      await drag(wifi.locator('.avel-graph-node-handle'), {
        x: bounds.x + bounds.width / 2 + 40,
        y: bounds.y + bounds.height / 2 + 70,
      })
      const input = await wifi.locator('.avel-graph-port--input').boundingBox()
      await drag(node('Switch studio').locator('.avel-graph-port--output'), {
        x: input.x + input.width / 2,
        y: input.y + input.height / 2,
      })
      await page.getByText('4 nodi · 2 collegamenti').waitFor()
      if (process.env.DASHBOARD_PREVIEW)
        await page.screenshot({
          path: '/tmp/pilot-topology.png',
          fullPage: true,
        })
    }
    await button('Salva topologia').click()
    await button('Modifica topologia').waitFor()
    {
      assert.equal(saved.host_kinds['1'], 'vm')
      assert.equal(saved.guest_ids['1'], 203)
      const [position] = Object.values(saved.positions)
      assert.ok(position.x % 20 === 0 && position.y % 20 === 0)
      assert.equal(saved.links.length, 2)
      assert.equal(Object.keys(saved.positions).length, 1)
    }
    await page.reload()
    await node('Node').getByText('VM 203').waitFor()
    await node('Switch studio').locator('.avel-graph-node-handle').click()
    await page
      .getByText('Porta 8', {
        exact: true,
      })
      .waitFor()
    await button('Modifica topologia').click()
    await page
      .getByRole('button', {
        name: /Scollega (Node|Harbor)/,
      })
      .click()
    assert.equal(
      await page
        .getByText('Porta 8', {
          exact: true,
        })
        .count(),
      0,
    )
    await button('Annulla').click()
    await page
      .getByText('Porta 8', {
        exact: true,
      })
      .waitFor()
    await page.setViewportSize({
      width: 375,
      height: 760,
    })
    assert.ok(
      await actions.evaluate(
        (el) => el.getBoundingClientRect().right <= innerWidth,
      ),
    )
    await button('Modifica topologia').click()
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    await button('Rimuovi').click()
    await dialog
      .getByRole('button', {
        name: 'Rimuovi',
        exact: true,
      })
      .click()
    await button('Salva topologia').click()
    await button('Modifica topologia').waitFor()
    assert.equal(await node('Switch studio').count(), 0)
    {
      assert.equal(saved.links.length, 0)
      await button('Modifica topologia').click()
      await node('Node').locator('.avel-graph-node-handle').click()
      await button('Modifica tipo').click()
      assert.equal(await dialog.locator('[name=guest_id]').inputValue(), '203')
      await dialog.locator('[name=kind]').selectOption('')
      assert.equal(await dialog.locator('[name=guest_id]').count(), 0)
      await button('Applica').click()
      await node('Node').locator('.device.host').waitFor()
      await button('Salva topologia').click()
      await button('Modifica topologia').waitFor()
      assert.deepEqual(saved.host_kinds, {})
      assert.deepEqual(saved.guest_ids, {})
      fixture['network/nodes'] = []
      fixture['network/router'] = {
        router: null,
      }
      saved = {
        revision: 3,
        devices: [],
        links: [],
        positions: {},
        editable: true,
      }
      await page.reload()
      await button('Modifica topologia').click()
      await add('Nuovo firewall', 'firewall')
      await add('Container studio', 'lxc', '235')
      await button('Salva topologia').click()
      await button('Modifica topologia').waitFor()
      await page.reload()
      await node('Nuovo firewall').waitFor()
      await node('Container studio').getByText('LXC 235').waitFor()
    }
    fixture['network/nodes'] = [
      { id: 1, name: 'Studio', kind: 'host', online: true },
    ]
    inventory = [
      { id: 'pve-a', origin: 'Datacenter', kind: 'pve', name: 'Alpha', node: 'Alpha' },
      {
        id: 'pve-b',
        origin: 'Ufficio',
        kind: 'pve',
        name: 'Beta',
        node: 'Beta',
      },
      {
        id: 'vm-a',
        origin: 'Datacenter',
        kind: 'vm',
        vmid: 101,
        name: 'Studio',
        parent: 'pve-a',
        node: 'Alpha',
      },
      {
        id: 'vm-b',
        origin: 'Ufficio',
        kind: 'vm',
        vmid: 101,
        name: 'Studio',
        parent: 'pve-b',
        node: 'Beta',
      },
    ]
    const complete = inventory
    inventory = complete.slice(0, 1)
    await page.reload()
    const warning = page.getByText(/Nessuna VM o LXC/)
    await warning.waitFor()
    inventory = complete
    await page.reload()
    await page.getByText('Da associare', { exact: true }).waitFor()
    await button('Modifica topologia').click()
    assert.equal(await warning.count(), 0)
    await page.getByLabel('Risorsa PVE').selectOption('vm-a')
    await page.getByText('Associazione confermata').waitFor()
    await button('Salva topologia').click()
    await button('Modifica topologia').waitFor()
    assert.deepEqual(saved.pve_bindings, { 1: 'vm-a' })
    assert.equal(saved.pve, undefined)
    assert.equal(saved.links.length, 0)
    await page.reload()
    await page.getByText('Datacenter · Alpha', { exact: true }).waitFor()
    assert.equal(
      await page
        .locator('.avel-graph-node .guest-id')
        .getByText('VM 101', { exact: true })
        .count(),
      2,
    )
    inventory[2] = {
      ...inventory[2],
      node: 'Gamma',
      parent: 'pve-c',
      stale: true,
    }
    inventory.push({
      id: 'pve-c',
      origin: 'Datacenter',
      kind: 'pve',
      name: 'Gamma',
      node: 'Gamma',
    })
    await page.reload()
    await page.getByText('Datacenter · Gamma', { exact: true }).waitFor()
    await page
      .locator('.host-info')
      .getByText(/Dati obsoleti/)
      .waitFor()
    await page.locator('.neighbor').filter({ hasText: 'Gamma' }).click()
    await page.getByLabel('Dettaglio Proxmox VE').waitFor()
    inventory.push({
      id: 'dc1-bridge',
      origin: 'Datacenter',
      kind: 'pvenet',
      name: 'vmbr0',
      node: 'Gamma',
      interface: { kind: 'bridge', address: '10.0.0.2/24' },
      links: { 'vm-a': 'net0 · VLAN 20' },
    })
    inventory.push({
      ...inventory.at(-1),
      id: 'dc1-second',
      name: 'vmbr1',
      interface: { kind: 'bridge' },
      links: { 'vm-b': 'net1' },
    })
    await page.reload()
    await node('vmbr0').click()
    await page.getByText('net0 · VLAN 20', { exact: true }).waitFor()
    await page.getByText(/bridge · 10.0.0.2/).waitFor()
    const network = (name) =>
      page.locator('.subnet-list button').filter({ hasText: name })
    await node('Beta').waitFor({ state: 'hidden' })
    assert.equal(await node('vmbr1').count(), 0)
    await network('vmbr1').click()
    await node('vmbr1').waitFor()
    await page.getByText('net1', { exact: true }).waitFor()
    assert.equal(await node('vmbr0').count(), 0)
    await button('Modifica topologia').click()
    await add('Switch DMZ', 'switch')
    await button('Salva topologia').click()
    await button('Modifica topologia').waitFor()
    await network('vmbr0').click()
    await node('vmbr0').waitFor()
    assert.equal(await node('Switch DMZ').count(), 0)
    await network('vmbr1').click()
    await node('Switch DMZ').waitFor()
    await network('Infrastruttura').click()
    await node('Beta').waitFor()
    assert.equal(await node('vmbr0').count(), 0)
    assert.equal(await node('vmbr1').count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
  } finally {
    await browser?.close()
    await server?.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
