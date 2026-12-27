// Run against a local Pilot build. All API requests use fixtures.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const root = process.env.PILOT_URL || 'http://127.0.0.1:8090'
async function check() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4000)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    const fixture = {
      'network/nodes': [
        {
          id: 1,
          name: 'Node',
          kind: 'host',
          online: true,
          address: '10.0.5.1',
        },
      ],
      'network/topology': {
        devices: [],
        links: [],
        positions: {},
        revision: 0,
        editable: true,
      },
      'network/router': { router: null },
      'docker-envs': [
        {
          id: 1,
          name: 'Node',
          ipAddr: '10.0.5.1',
          online: true,
          stats: { reachable: true },
        },
      ],
      'docker-envs/1/containers': [
        {
          id: 'app',
          names: ['/app'],
          image: 'app:stable',
          state: 'running',
          ports: [],
        },
      ],
      monitor: {
        rules: [],
        resources: { service: [] },
        history: {},
        events: [],
        services: [],
      },

      'operations/recovery': {
        rules: [],
        targets: [],
        runs: [],
      },
      setup: {
        step: 7,
        settings: {},
        hosts: [],
      },
      session: {
        username: 'admin',
        expires_at: new Date(Date.now() + 3600000).toISOString(),
      },
      services: [
        {
          id: 1,
          name: 'Studio',
          domain: 'studio.example.org',
          upstream: 'http://web:80',
          tls: true,
          status: {
            code: 'running',
          },
        },
      ],
      providers: ['npm', 'cloudflare'].map((kind) => ({
        kind,
        status: 'ready',
        writable: true,
        secret_id: kind,
      })),
    }
    await page.route('**/api/**', (route) =>
      route.fulfill({
        json: fixture[new URL(route.request().url()).pathname.slice(5)] ?? [],
      }),
    )
    const paths = {
      dashboard: '.summary-cards',
      services: '.toolbar',
      'services/1': '.service-intro',
      'docker/host/1': '.facts',
      'docker/container/1/app': '.facts',
      docker: '.cards',
      monitor: '.p-tabs',
      logs: '.fleet',
      network: '.network-layout',
      'resources/records': '.toolbar',
      'resources/streams': '.avel-alert',
      reconcile: '.catalog-stack',
      'deployment/secrets': '.secret-page .heading',
      operations: '.plans > .plan',
    }
    for (const [path, ready] of Object.entries(paths)) {
      await page.goto(
        root + '/?check=' + encodeURIComponent(path) + '#/' + path,
      )
      await page.locator(ready).first().waitFor()
      for (const width of [2560, 1920, 1440, 820, 390, 320]) {
        await page.setViewportSize({
          width,
          height: 900,
        })
        await page.evaluate(() => document.fonts.ready)
        if (width >= 1920) {
          const main = await page.locator('main.wrap').boundingBox()
          const header = await page.locator('.pilot-header .wrap').boundingBox()
          assert.ok(main.width >= width * 0.85, path)
          assert.equal(main.width, header.width, path)
          assert.equal(main.x, header.x, path)
        }
        if (path === 'dashboard' && width >= 1440) {
          await page.locator('.dashboard-panels[data-count="4"]').waitFor()
          const grid = await page
            .locator('.dashboard-panels')
            .evaluate((el) => ({
              columns:
                getComputedStyle(el).gridTemplateColumns.split(' ').length,
              fullWidth:
                el.querySelector('.wide').clientWidth === el.clientWidth,
            }))
          assert.equal(grid.columns, 4)
          assert.ok(grid.fullWidth)
        }
        const measurements = await page
          .locator('main .heading:visible')
          .evaluateAll((headings) =>
            headings.map((h) => {
              const next = h.nextElementSibling
              const box = h.getBoundingClientRect()
              const badge = h.querySelector('.avel-badge')
              return {
                gap: next?.getBoundingClientRect().top - box.bottom,
                overflow: h.scrollWidth - h.clientWidth,
                badge: badge
                  ? badge.getBoundingClientRect().bottom <= box.bottom
                  : true,
              }
            }),
          )
        assert.ok(measurements.length, path)
        for (const row of measurements) {
          assert.ok(
            Math.abs(row.gap - (width <= 760 ? 18 : 24)) < 1 &&
              row.overflow <= 1 &&
              row.badge,
            path + ' ' + width + ' ' + JSON.stringify(row),
          )
        }
      }
      console.log(path, 'OK')
    }
    {
      for (const count of [1, 2, 6]) {
        fixture['docker-envs'] = Array.from(
          {
            length: count,
          },
          (_, i) => ({
            id: i + 1,
            name: 'thinkpad-' + (i + 1),
            ipAddr: '10.0.5.' + (i + 1),
            online: true,
            stats: {
              reachable: true,
              num_containers: 128,
              cpu_usage: 12,
              ram_usage: 8589934592,
              ram_total: 34359738368,
            },
          }),
        )
        await page.goto(root + '/?envs=' + count + '#/docker')
        const cards = page.locator('.cards.hosts > button')
        await cards.last().waitFor()
        assert.equal(await cards.count(), count)
        for (const width of [2560, 1920, 1440, 1360, 1280, 820, 390]) {
          await page.setViewportSize({
            width,
            height: 900,
          })
          const boxes = await cards.evaluateAll((els) =>
            els.map((el) => el.getBoundingClientRect().toJSON()),
          )
          assert.ok(
            boxes.every((box) => box.width <= 396.1),
            JSON.stringify({
              width,
              boxes,
            }),
          )
          if (width >= 1360) {
            assert.equal(boxes[0].width, 396)
            if (count > 1) assert.equal(boxes[1].left - boxes[0].right, 18)
          }
          if (width === 1920 && count === 1 && process.env.PILOT_DOCKER_PREVIEW)
            await cards.first().screenshot({
              path: '/tmp/pilot-docker-card.png',
            })
        }
      }
      console.log('Docker environment cards OK')
    }
    await page.close()
  } finally {
    await browser.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
