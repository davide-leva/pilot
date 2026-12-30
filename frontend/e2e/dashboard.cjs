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
        width: 1280,
        height: 900,
      },
    })
    page.setDefaultTimeout(4500)
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    let rejectSave = false
    let cards = [],
      columns = {},
      widths = {},
      settings = {}
    const fixture = {
      pve: [
        {
          id: 'dc1',
          name: 'Datacenter',
          stale: true,
          checked_at: new Date().toISOString(),
          resources: [
            {
              type: 'node',
              node: 'alpha',
              cpu: 0.125,
              maxcpu: 4,
              mem: 2 ** 30,
              maxmem: 2 ** 33,
              status: 'online',
            },
            { type: 'node', node: 'beta', status: 'offline' },
            {
              type: 'qemu',
              node: 'alpha',
              name: 'Test VM',
              vmid: 100,
              cpu: 0.25,
              mem: 2 ** 29,
              maxcpu: 2,
              maxmem: 2 ** 31,
              maxdisk: 2 ** 34,
              status: 'running',
            },
            {
              type: 'lxc',
              node: 'beta',
              name: 'Test LXC',
              vmid: 101,
              status: 'stopped',
            },
            {
              type: 'storage',
              node: 'alpha',
              id: 'local',
              storage: 'local',
              disk: 2 ** 32,
              maxdisk: 2 ** 36,
              status: 'available',
            },
          ],
        },
      ],
      setup: {
        step: 7,
        settings: {},
        hosts: [],
      },
      monitor: {
        rules: [],
        history: {
          2: [1, 0.5, 0].map((state, index) => {
            const start = Date.now() - (2.5 - index) * 1800000
            return {
              start,
              end: start,
              count: 10,
              state,
            }
          }),
        },
      },
      agents: [
        {
          id: 'a',
          host_id: 1,
          hostname: 'thinkpad',
          version: '0.8.0',
          online: true,
        },
        {
          id: 'b',
          host_id: 2,
          hostname: 'vm-harbor',
          version: '1.0.2',
          last_seen: new Date().toISOString(),
          online: false,
        },
      ],
      services: [
        {
          id: 3,
          name: 'Archivio',
          domain: 'files.test',
          status: {
            code: 'up',
          },
        },
        {
          id: 2,
          name: 'Studio',
          tls: true,
          status: {
            code: 'down',
            response_ms: 125,
          },
        },
      ],
      providers: [
        {
          kind: 'npm',
          status: 'ready',
          counts: {
            certs: 1,
          },
        },
      ],
      'resources/certs': [
        {
          domain: 'example.org',
          expires_at: '2030-01-01T00:00:00Z',
        },
      ],
      'docker-envs': [
        {
          id: 1,
          name: 'Node',
          stats: {
            reachable: true,
            cpu_usage: 43,
            ram_usage: 25,
            ram_total: 100,
            disk_usage: 22,
            disk_total: 110,
            num_containers: 2,
          },
        },
      ],
      'network/nodes/1/metrics/history': [
        {
          node_id: 1,
          collected_at: new Date().toISOString(),
          metrics: {
            cpu: {
              usage_percent: 25,
            },
          },
        },
      ],
      'network/router': {
        router: {
          model: 'avm-fritzbox',
          hardware: 'FRITZ!Box 7590',
        },
        snapshot: {
          checked_at: new Date().toISOString(),
          data: {
            network: {
              devices: [],
            },
          },
        },
      },
    }
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const key = new URL(req.url()).pathname.slice(5)
      if (key === 'dashboard/layout' && req.method() === 'PUT') {
        if (rejectSave)
          return route.fulfill({
            status: 400,
            json: { message: 'Colonna non valida' },
          })
        ;({ cards, settings, widths, columns } = req.postDataJSON())
      }
      return route.fulfill({
        json:
          key === 'dashboard/layout'
            ? {
                cards,
                settings,
                widths,
                columns,
              }
            : (fixture[key] ?? []),
      })
    })
    await page.goto(
      (process.env.PILOT_URL || server.resolvedUrls.local[0]) + '#/dashboard',
    )
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    const open = async () => {
      await button('Personalizza').click()
      await sidebar
        .getByRole('button', {
          name: /Indicatori/,
        })
        .click()
      assert.ok(
        await sidebar.evaluate((el) => {
          const rect = el.getBoundingClientRect()
          return (
            rect.top === 0 &&
            rect.bottom === innerHeight &&
            Math.abs(rect.right - document.documentElement.clientWidth) < 1
          )
        }),
      )
    }
    const sidebar = page.getByRole('complementary', {
      name: 'Personalizza Panoramica',
    })
    const box = (name) =>
      sidebar.getByRole('checkbox', {
        name,
        exact: true,
      })
    const save = async () => {
      await button('Salva').click()
      await sidebar.waitFor({
        state: 'hidden',
      })
    }
    const fits = async () =>
      assert.ok(
        await page.evaluate(
          () =>
            document.documentElement.scrollWidth <= innerWidth &&
            [
              ...document.querySelectorAll(
                '.dashboard-editor,.dashboard-options',
              ),
            ].every((e) => e.scrollWidth <= e.clientWidth + 1),
        ),
      )
    const hostPanel = page.locator('.host-status')
    await hostPanel.locator('.host-strip').first().waitFor()
    for (const width of [1280, 950, 740, 390, 320]) {
      await page.setViewportSize({
        width,
        height: 900,
      })
      assert.ok(
        await hostPanel.evaluate(
          (el) =>
            Math.abs(
              el.clientWidth - el.closest('.dashboard-panels').clientWidth,
            ) < 4 && el.scrollWidth <= el.clientWidth + 1,
        ),
        'host panel ' + width,
      )
      if (process.env.DASHBOARD_PREVIEW && width === 1280)
        await hostPanel.screenshot({
          path: '/tmp/pilot-hosts-' + 'server.png',
        })
    }
    await page.setViewportSize({
      width: 1280,
      height: 900,
    })
    {
      const panel = page.locator('.agent-summary')
      await panel.getByText('v0.8.0').waitFor()
      assert.equal(await panel.locator('.summary-line').count(), 2)
      assert.equal(
        await panel
          .getByRole('link', {
            name: /thinkpad/,
          })
          .getAttribute('href'),
        '#/network/host/1',
      )
      assert.equal(await panel.getByRole('button').count(), 0)
      if (process.env.DASHBOARD_PREVIEW)
        await page.locator('.dashboard-panels').screenshot({
          path: '/tmp/pilot-compact-panels.png',
        })
      await page.setViewportSize({
        width: 390,
        height: 844,
      })
      await fits()
      if (process.env.DASHBOARD_PREVIEW)
        await panel.screenshot({
          path: '/tmp/pilot-compact-mobile.png',
        })
      await panel.getByText('Gestisci').click()
      await page
        .getByRole('heading', {
          name: 'Aggiornamenti agent',
        })
        .waitFor()
      await page.setViewportSize({
        width: 1280,
        height: 900,
      })
      await page.goBack()
      await panel.waitFor()
    }
    await page.setViewportSize({
      width: 1920,
      height: 1080,
    })
    await button('Personalizza').click()
    assert.equal(
      await page
        .getByRole('button', {
          name: /^(Anticipa |Posticipa |[34] posti)/,
        })
        .count(),
      0,
    )
    assert.equal(
      await sidebar.locator('.dashboard-option :is(button,select)').count(),
      0,
    )
    await page.mouse.move(0, 0)
    assert.ok(
      await page
        .locator('.dashboard-handle')
        .evaluateAll(
          (bars) =>
            bars.length &&
            bars.every(
              (bar) =>
                getComputedStyle(bar).opacity === '1' &&
                bar.getBoundingClientRect().bottom <=
                  bar.nextElementSibling.getBoundingClientRect().top + 1,
            ),
        ),
    )
    const metric = page.locator('.dashboard-metrics .dashboard-movable').first()
    const metricEdge = metric.locator('.dashboard-resize.right')
    await metricEdge.dblclick()
    const full = (el) =>
      Math.abs(el.clientWidth - el.parentElement.clientWidth) <= 3
    assert.ok(await metric.evaluate(full))
    const small = page.locator('.dashboard-slot:not(.wide)').first()
    await small.locator('.dashboard-resize.left').dblclick()
    assert.ok(await small.evaluate(full))
    await small.locator('.dashboard-resize.right').dblclick()
    assert.ok(!(await small.evaluate(full)))
    const grip = page.locator('[data-id="hostStatus"] .dashboard-resize.right')
    await grip.scrollIntoViewIfNeeded()
    const handle = await grip.boundingBox()
    await page.mouse.move(
      handle.x + handle.width / 2,
      handle.y + handle.height / 2,
    )
    await page.mouse.down()
    await page.mouse.move(handle.x - 320, handle.y + handle.height / 2, {
      steps: 10,
    })
    await page.mouse.up()
    const checkColumn = async () => {
      await fits()
      assert.ok(
        await page.locator('.dashboard-panels').evaluate((grid) => {
          const [host, next] = grid.children
          const a = host.getBoundingClientRect()
          const b = next.getBoundingClientRect()
          return (
            a.width > grid.getBoundingClientRect().width * 0.73 &&
            a.right < b.left &&
            Math.abs(a.top - b.top) < 1
          )
        }),
      )
    }
    await checkColumn()
    const slots = page.locator('.dashboard-slot:not(.wide)')
    const moved = await slots.first().getAttribute('data-id')
    await slots
      .first()
      .locator('.dashboard-movable')
      .dragTo(page.locator('.dashboard-drop').nth(1))
    await save()
    assert.equal(columns[moved], 2)
    await page.reload()
    await hostPanel.waitFor()
    assert.ok(
      await page.locator('.dashboard-metrics > a').first().evaluate(full),
    )
    assert.equal(
      await page
        .locator('[data-id="' + moved + '"]')
        .getAttribute('data-column'),
      '2',
    )
    await checkColumn()
    await button('Personalizza').click()
    await grip.dblclick()
    await grip.dblclick()
    await box('Monitoraggio').check()
    await page.locator('[data-id="uptime"] .dashboard-resize.right').dblclick()
    await save()
    await page.reload()
    await hostPanel.waitFor()
    await page.locator('.uptime-row').first().waitFor()
    for (const width of [1920, 1360]) {
      await page.setViewportSize({
        width,
        height: 900,
      })
      await fits()
      assert.ok(
        await page.locator('.dashboard-panels').evaluate((grid) => {
          const [a, b] = grid.querySelectorAll('.dashboard-slot.wide')
          return (
            a.offsetTop === b.offsetTop &&
            a.offsetLeft < b.offsetLeft &&
            [a, b].every(
              (card) =>
                Math.abs(card.clientWidth * 2 + 16 - grid.clientWidth) <= 1 &&
                card.scrollWidth <= card.clientWidth + 1,
            )
          )
        }),
      )
    }
    await page.setViewportSize({
      width: 390,
      height: 844,
    })
    await fits()
    assert.ok(
      await hostPanel.evaluate(
        (el) =>
          Math.abs(
            el.clientWidth - el.closest('.dashboard-panels').clientWidth,
          ) < 4,
      ),
    )
    await page.setViewportSize({
      width: 1280,
      height: 900,
    })
    await button('Personalizza').click()
    await button('Ripristina disposizione predefinita').click()
    await save()
    assert.deepEqual(widths, {})
    await button('Personalizza').click()
    const addRule = button('Aggiungi separatore')
    await addRule.click()
    await addRule.click()
    const panelRule = page.locator('[data-card="separator-panels-1"]')
    await panelRule.dragTo(page.locator('[data-card="activity"]'), {
      targetPosition: {
        x: 45,
        y: 10,
      },
    })
    await sidebar
      .getByRole('button', {
        name: /Indicatori/,
      })
      .click()
    await addRule.click()
    await page
      .locator('[data-card="separator-metrics-1"]')
      .dragTo(page.locator('[data-card="dns"]'))
    await save()
    await page.reload()
    await hostPanel.waitFor()
    assert.equal(await page.locator('hr.dashboard-rule').count(), 3)
    assert.ok(
      await page.locator('.dashboard-panels').evaluate((grid) => {
        const rule = grid.querySelector('[data-id="separator-panels-1"]')
        const next = rule.nextElementSibling
        return (
          next.dataset.id === 'activity' &&
          rule.clientWidth === grid.clientWidth &&
          next.getBoundingClientRect().top > rule.getBoundingClientRect().bottom
        )
      }),
    )
    assert.ok(
      await page
        .locator('.dashboard-metrics hr')
        .evaluate((el) => el.clientWidth === el.parentElement.clientWidth),
    )
    await button('Personalizza').click()
    await panelRule.getByRole('button').click()
    await save()
    assert.equal(await page.locator('hr.dashboard-rule').count(), 2)
    await button('Personalizza').click()
    await button('Ripristina disposizione predefinita').click()
    await save()
    assert.equal(await page.locator('hr.dashboard-rule').count(), 0)
    const metricRatio = () =>
      page
        .locator('.dashboard-metrics a')
        .first()
        .evaluate((el) => {
          const rect = el.getBoundingClientRect()
          return rect.width / rect.height
        })
    const ratio = await metricRatio()
    await open()
    assert.ok(Math.abs((await metricRatio()) / ratio - 1) < 0.04)
    assert.equal(await button('Riorganizza').count(), 0)
    assert.ok(
      await button('Salva').evaluate(
        (el) => el.getBoundingClientRect().bottom <= innerHeight,
      ),
    )
    await box('CPU media').check()
    await page
      .locator('[data-card="cpu"]')
      .dragTo(page.locator('.dashboard-metrics .dashboard-movable').nth(3))
    await page.keyboard.press('Escape')
    await sidebar.waitFor({
      state: 'hidden',
    })
    await open()
    assert.equal(await box('CPU media').isChecked(), false)
    await box('CPU media').check()
    await page
      .locator('[data-card="cpu"]')
      .dragTo(page.locator('.dashboard-metrics .dashboard-movable').nth(3))
    await box('Servizi').uncheck()
    await sidebar
      .getByRole('button', {
        name: /Pannelli/,
      })
      .click()
    await box('Consumo per host').check()
    await box('Monitoraggio').check()
    await button('Configura Agent').click()
    await sidebar.getByRole('searchbox').fill('thinkpad')
    await sidebar.getByRole('checkbox', { name: /thinkpad/ }).uncheck()
    await button('Pannelli').click()
    assert.equal(await page.locator('.agent-summary .summary-line').count(), 1)
    await button('Configura Consumo per host').click()
    await box('Tutti gli host, anche quelli futuri').uncheck()
    await sidebar.getByRole('checkbox', { name: /Node/ }).check()
    await button('Pannelli').click()
    await button('Configura CPU media').click()
    await box('Tutti gli host, anche quelli futuri').uncheck()
    await sidebar.getByRole('checkbox', { name: /Node/ }).check()
    await button('Indicatori').click()
    await button('Configura Monitoraggio').click()
    const allServices = box('Tutti i servizi, anche quelli futuri')
    await allServices.uncheck()
    const target = 'Studio'
    await sidebar.getByRole('searchbox').fill(target)
    await sidebar
      .getByRole('checkbox', {
        name: new RegExp(target),
      })
      .check()
    await sidebar.getByRole('searchbox').fill('')
    if (process.env.DASHBOARD_PREVIEW)
      await sidebar.screenshot({
        path: '/tmp/pilot-settings-' + 'server.png',
      })
    await button('Pannelli').click()
    const checkUptime = async () => {
      const panel = page.locator('.dashboard-slot.wide:has(.uptime-row)')
      await panel.locator('.uptime-row').first().waitFor()
      assert.equal(await panel.locator('.uptime-row').count(), 1)
      assert.equal(
        await panel.locator('.uptime-row strong').textContent(),
        target,
      )
      assert.ok(
        await panel.evaluate(
          (el) => el.clientWidth === el.parentElement.clientWidth,
        ),
      )
      assert.equal(
        await panel.locator('.uptime-bars').first().locator('i').count(),
        48,
      )
      {
        await panel
          .locator('b')
          .getByText('50%', {
            exact: true,
          })
          .waitFor()
        for (const state of ['good', 'loss', 'down'])
          assert.equal(await panel.locator('.uptime-bars .' + state).count(), 1)
      }
    }
    await checkUptime()
    {
      await box('Router e dispositivi').check()
      await button('Configura Elenco servizi').click()
      await allServices.uncheck()
      await sidebar.getByRole('searchbox').fill('files.test')
      await sidebar
        .getByRole('checkbox', {
          name: /Archivio/,
        })
        .check()
      await button('Pannelli').click()
      await checkUptime()
    }
    if (process.env.DASHBOARD_PREVIEW)
      await page.screenshot({
        path: '/tmp/pilot-cards-preview.png',
      })
    await save()
    {
      await page.getByText('FRITZ!Box 7590').waitFor()
      await page.locator('.dashboard-stat.cpu').getByText('43%').waitFor()
    }
    assert.deepEqual(settings, {
      agents: ['b'],
      resources: [1],
      cpu: [1],
      uptime: [2],
      catalog: [3],
    })
    await page.reload()
    await page
      .locator('.agent-summary')
      .getByText('vm-harbor', { exact: false })
      .first()
      .waitFor()
    assert.equal(await page.locator('.agent-summary .summary-line').count(), 1)
    await page.locator('.dashboard-host').first().waitFor()
    await checkUptime()
    if (process.env.DASHBOARD_PREVIEW)
      await page.locator('.dashboard-slot.wide:has(.uptime-row)').screenshot({
        path: '/tmp/pilot-uptime-' + 'server.png',
      })
    assert.equal(
      await page
        .locator('.summary-cards > a')
        .nth(2)
        .locator('span')
        .first()
        .textContent(),
      'CPU media',
    )
    await page.setViewportSize({
      width: 375,
      height: 720,
    })
    await button('Personalizza').click()
    await button('Nascondi elenco').click()
    for (const width of [320, 375]) {
      await page.setViewportSize({
        width,
        height: 720,
      })
      await fits()
      assert.ok(
        await page
          .locator('.dashboard-handle')
          .evaluateAll((bars) =>
            bars.every((bar) => bar.scrollWidth <= bar.clientWidth + 1),
          ),
      )
    }
    await button('Configura Monitoraggio').click()
    await fits()
    await allServices.check()
    assert.ok((await page.locator('.uptime-row').count()) > 1)
    await button('Annulla').click()
    await checkUptime()
    await fits()
    await open()
    await fits()
    if (process.env.DASHBOARD_PREVIEW)
      await page.screenshot({
        path: '/tmp/pilot-cards-mobile.png',
      })
    assert.equal(await box('CPU media').isChecked(), true)
    for (const checkbox of await sidebar
      .getByRole('checkbox', {
        checked: true,
      })
      .all()
      .then((a) => a.reverse()))
      await checkbox.click()
    await save()
    assert.equal(await page.locator('.summary-cards').count(), 0)
    await open()
    await button('Ripristina disposizione predefinita').click()
    await save()
    assert.equal(await page.locator('.summary-cards > a').count(), 4)
    assert.deepEqual(cards, [])
    assert.deepEqual(settings, {})
    {
      await open()
      for (const tab of [/Indicatori/, /Pannelli/]) {
        await sidebar
          .getByRole('button', {
            name: tab,
          })
          .click()
        const available = sidebar.getByRole('checkbox', {
          checked: false,
        })
        while (await available.count()) await available.first().click()
      }
      await save()
      await page.getByText('FRITZ!Box 7590').waitFor()
      assert.equal(cards.length, 36)
      await page.locator('.dashboard-panels .chart.cpu .plot').waitFor()
      await page.getByLabel('Intervallo · Storico CPU').selectOption('15')
      assert.equal(await page.locator('.dashboard-metrics > a').count(), 11)
      assert.equal(await page.locator('.dashboard-panels .panel').count(), 25)
      await fits()
      await page.getByText('125 ms').first().waitFor()
      await page
        .getByText('example.org', {
          exact: true,
        })
        .waitFor()
      await page.setViewportSize({
        width: 1440,
        height: 900,
      })
      await button('Personalizza').click()
      await button('Nascondi elenco').click()
      await page
        .locator('[data-card="activity"] .dashboard-resize.right')
        .dblclick()
      await button('Mostra elenco').click()
      await fits()
      await button('Annulla').click()
      await page.setViewportSize({
        width: 1280,
        height: 900,
      })
      await button('Personalizza').click()
      await box('Spazio disco libero').uncheck()
      const tiles = page.locator('.dashboard-panels .dashboard-movable')
      const dragged = await page
        .locator('.dashboard-slot')
        .nth(1)
        .getAttribute('data-id')
      await tiles.nth(1).dragTo(tiles.first(), {
        targetPosition: {
          x: 40,
          y: 8,
        },
      })
      // Moving a single-column panel also saves the positions of its PVE neighbors.
      await page.locator('[data-card="activity"]').dragTo(
        page.locator('[data-card="providers"]'),
        { targetPosition: { x: 40, y: 8 } },
      )
      rejectSave = true
      await button('Salva').click()
      await sidebar.getByText(/Colonna non valida/).waitFor()
      assert.ok(cards.includes('freeDisk'))
      rejectSave = false
      await save()
      await button('Personalizza').waitFor()
      assert.equal(cards[0], dragged)
      for (const id of ['pveNodes', 'pveGuests', 'pveStorage'])
        assert.ok(columns[id] >= 1 && columns[id] <= 3, id)
      assert.ok(!cards.includes('freeDisk'))
      await page.reload()
      assert.equal(
        await page.locator('.dashboard-slot').first().getAttribute('data-id'),
        dragged,
      )
      await fits()
      if (process.env.DASHBOARD_PREVIEW)
        await page.screenshot({
          path: '/tmp/pilot-cards-all.png',
          fullPage: true,
        })
    }
    const metrics = page.locator('.pve-metrics')
    for (const text of [
      '12,5%',
      '1 GiB / 8 GiB',
      '4 GiB / 64 GiB',
      '25%',
      '512 MiB',
      'Test VM',
      'Test LXC',
      'Dati obsoleti',
    ])
      await metrics.getByText(text, { exact: true }).first().waitFor()
    await open()
    await button('Configura VM e LXC PVE').click()
    await box('Tutti i nodi, anche quelli futuri').uncheck()
    await sidebar.getByRole('checkbox', { name: /alpha/ }).check()
    await save()
    assert.deepEqual(settings.pveGuests, ['dc1:alpha'])
    await page.reload()
    await metrics.getByText('Test VM', { exact: true }).waitFor()
    assert.equal(await metrics.getByText('Test LXC').count(), 0)
    await metrics.getByText('Offline', { exact: true }).waitFor()
    const guest = metrics.locator('summary').filter({ hasText: 'Test VM' })
    await guest.click()
    const allocation = metrics.locator('.pve-allocation')
    for (const text of ['2 vCPU', '2 GiB RAM', '16 GiB disco'])
      await allocation.getByText(text, { exact: true }).waitFor()
    await guest.click()
    await allocation.waitFor({ state: 'hidden' })
    await page.setViewportSize({ width: 375, height: 812 })
    await fits()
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
