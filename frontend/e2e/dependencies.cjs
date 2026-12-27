const { chromium } = require('playwright')
const assert = require('node:assert/strict')
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage({
      viewport: { width: 1440, height: 950 },
    })
    page.setDefaultTimeout(5000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    const service = {
      id: 8,
      monitor_revision: 1,
      maintenance_managed: true,
      maintenance_manual: false,
      maintenance_page: 'off',
      name: 'Studio',
      domain: 'studio.example.org',
      upstream: 'https://10.0.1.2:8006',
      tls: true,
      websocket: true,
      docker_env_id: 5,
      host_id: 10,
      docker_container_id: 'a'.repeat(64),
      docker_name: '/studio',
      dns_target: '10.0.5.100',
      health_revision: 'v1',
      health_config: {
        path: '/',
        codes: '200-399',
        interval: 15,
        public_interval: 30,
        timeout: 3,
        failures: 3,
      },
      status: {
        code: 'degraded',
        message: 'Applicazione · HTTP 502',
        checks: {
          public: { code: 'up', detail: 'HTTP 200', ms: 14 },
          origin: { code: 'error', detail: 'HTTP 502', ms: 6 },
        },
      },
    }
    const fixture = {
      monitor: {
        revision: 1,
        rules: [],
        services: [service],
        resources: { service: [] },
        history: {},
      },
      setup: { step: 7, settings: {}, hosts: [] },
      session: {
        username: 'admin',
        expires_at: new Date(Date.now() + 3600000).toISOString(),
      },
      providers: ['npm', 'cloudflare'].map((kind) => ({
        kind,
        status: 'ready',
      })),
      services: [service],
      'resources/records': [
        {
          service_id: 8,
          record_type: 'A',
          value: '10.0.5.100',
          name: service.domain,
          ttl: 300,
        },
      ],
      'resources/routes': [
        {
          service_id: 8,
          domain: service.domain,
          upstream: service.upstream,
          tls: true,
          websocket: true,
          certificate_id: 42,
        },
      ],
      'resources/certs': [
        {
          key: '42/*.example.org',
          domain: '*.example.org',
          expires_at: '2099-12-01T00:00:00Z',
        },
        {
          key: '5/studio.example.org',
          domain: service.domain,
          expires_at: '2020-01-01T00:00:00Z',
        },
      ],
      'docker-envs': [
        {
          id: 5,
          name: 'server01',
          ipAddr: '10.0.1.2',
          stats: { reachable: true, num_containers: 2 },
        },
      ],
      'docker-envs/5/containers': [
        {
          id: service.docker_container_id,
          names: ['/studio'],
          image: 'studio:1.0',
          state: 'running',
          labels: { 'com.docker.compose.project': 'staging' },
        },
      ],
    }
    const changes = []
    await page.route('**/api/**', (route) => {
      if (
        route.request().method() === 'PUT' &&
        route.request().url().endsWith('/api/services/8/health')
      ) {
        const data = route.request().postDataJSON()
        assert.deepEqual(data, {
          health_revision: 'v1',
          health_config: {
            ...service.health_config,
            path: '/ready',
            skip_origin_tls_verify: true,
          },
        })
        service.health_config = data.health_config
        service.health_revision = 'v2'
        return route.fulfill({ json: { id: 8 } })
      }
      if (
        route.request().method() === 'PUT' &&
        route.request().url().endsWith('/api/monitor')
      ) {
        const data = route.request().postDataJSON()
        changes.push(data)
        service.monitor_revision++
        service.maintenance = service.maintenance_manual = !!data.minutes
        service.maintenance_page = data.minutes ? 'on' : 'off'
        service.maintenance_until = new Date(
          Date.now() + data.minutes * 60000,
        ).toISOString()
        return route.fulfill({ json: { revision: service.monitor_revision } })
      }
      return route.fulfill({
        json: fixture[new URL(route.request().url()).pathname.slice(5)] || [],
      })
    })
    await page.goto(
      (process.env.PILOT_URL || 'http://127.0.0.1:8090') + '/#/services/8',
    )
    await page.locator('.health-grid').getByText('HTTP 200').waitFor()
    await page.locator('.health-grid').getByText('HTTP 502').waitFor()
    await page.getByRole('button', { name: 'Configura controlli' }).click()
    const skipTLS = page.getByRole('switch', {
      name: /Ignora il certificato TLS/,
    })
    assert.equal(await skipTLS.isChecked(), false)
    await skipTLS.check()
    await page.locator('[name=health_path]').fill('/ready')
    await page.getByRole('button', { name: 'Salva controlli' }).click()
    await page.getByText('GET /ready', { exact: false }).waitFor()
    assert.equal(service.health_revision, 'v2')
    await page
      .getByText('Verifica del certificato TLS dell’origine disattivata')
      .waitFor()
    await page.getByRole('button', { name: 'Configura controlli' }).click()
    assert.equal(await skipTLS.isChecked(), true)
    await page.keyboard.press('Escape')
    const nodes = page.locator('.dependency-flow button')
    await page.locator('.dependencies + .health-panel').waitFor()
    assert.equal(
      await page
        .locator(
          '.catalog .panel h2:not(:has(svg)), .health-check strong:not(:has(svg)), .service-resources summary:not(:has(svg))',
        )
        .count(),
      0,
    )
    await nodes.nth(4).waitFor()
    assert.equal(await nodes.count(), 5)
    assert.match(await nodes.nth(0).innerText(), /10\.0\.5\.100/)
    assert.match(await nodes.nth(2).innerText(), /\*\.example\.org/)
    await nodes.nth(2).click()
    const open = page.getByRole('link', { name: 'Apri', exact: true })
    assert.equal(
      await open.getAttribute('href'),
      '#/resources/certs?q=*.example.org',
    )
    if (process.env.CHAIN_SCREENSHOT)
      await page.screenshot({ path: process.env.CHAIN_SCREENSHOT })
    await nodes.nth(3).click()
    assert.equal(await open.getAttribute('href'), '#/docker/host/5')
    await page.setViewportSize({ width: 390, height: 850 })
    await nodes.nth(4).click()
    await page.getByText('studio:1.0', { exact: true }).waitFor()
    assert.equal(
      await open.getAttribute('href'),
      '#/docker/container/5/' + service.docker_container_id,
    )
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    const start = page.getByRole('button', { name: 'Attiva manutenzione' })
    await start.click()
    const dialog = page.getByRole('dialog')
    assert.equal(
      await dialog
        .getByRole('link', { name: 'pagina di manutenzione' })
        .getAttribute('href'),
      '/api/maintenance/preview',
    )
    await dialog.getByRole('button', { name: 'Avvia manutenzione' }).click()
    await page.getByText(/Pagina di manutenzione attiva/).waitFor()
    const monitor = async () => {
      await page.goto(
        (process.env.PILOT_URL || 'http://127.0.0.1:8090') + '/#/monitor',
      )
      const row = page.locator('.service-sample')
      await row.waitFor()
      assert.equal(await row.getByRole('button').count(), 0)
      return row
    }
    const active = await monitor()
    await active.getByText('Manutenzione', { exact: true }).waitFor()
    await active.getByText(/Fino al/).waitFor()
    await active.getByRole('link', { name: /Studio/ }).click()
    await page.getByRole('button', { name: 'Termina manutenzione' }).click()
    await dialog.getByRole('button', { name: 'Termina manutenzione' }).click()
    await start.waitFor()
    await monitor()
    assert.deepEqual(changes, [
      { service_id: 8, minutes: 30, maintenance_countdown: 10, revision: 1 },
      { service_id: 8, minutes: 0, revision: 2 },
    ])
    console.log('Manutenzione manuale verificata')
    console.log(
      'Dipendenze DNS, proxy, certificato, host e container verificate',
    )
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
