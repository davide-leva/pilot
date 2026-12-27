const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function run() {
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4500)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    page.on('pageerror', console.error)
    let fresh = true
    await page.route('https://pilot.test/**', (route) => {
      const url = new URL(route.request().url())
      if (!url.pathname.startsWith('/api/'))
        return route.fulfill({
          path: path.join(
            __dirname,
            '../dist',
            url.pathname === '/' ? 'index.html' : url.pathname,
          ),
        })
      const responses = {
        '/api/setup': {
          step: 7,
          hosts: [],
          settings: {},
        },
        '/api/network/nodes': [
          {
            id: 1,
            name: 'server',
            kind: 'host',
            online: true,
            fresh,
          },
          {
            id: 4,
            name: 'thinkpad',
            kind: 'host',
            online: fresh,
            fresh,
          },
        ],
        '/api/agents/metrics': [
          {
            node_id: 4,
            collected_at: new Date().toISOString(),
            metrics: {
              network: {
                listeners_available: true,
                listeners: [22, 8080, 8084].map((port) => ({
                  ip: '::',
                  protocol: 'tcp',
                  port,
                })),
              },
            },
          },
        ],
        '/api/docker-envs': [
          {
            id: 3,
            name: 'thinkpad',
            hostNodeId: 4,
            stats: {
              reachable: fresh,
            },
          },
        ],
        '/api/docker-envs/3/containers': [
          {
            id: 'abc',
            names: ['/avel-search-homepage-1'],
            ports: [
              {
                ip: '::',
                type: 'tcp',
                published: true,
                public_port: 8080,
                private_port: 80,
              },
            ],
            labels: {
              'com.docker.compose.project': 'avel-search',
              'com.docker.compose.service': 'homepage',
            },
          },
        ],
      }
      return route.fulfill({
        json: responses[url.pathname] || [],
      })
    })
    await page.goto('https://pilot.test/#/network/ports/4')
    const panel = page.locator('.network-ports')
    await panel.getByText('avel-search-homepage-1').waitFor()
    assert.deepEqual(await panel.locator('tbody th').allTextContents(), [
      '1–21',
      '22',
      '23–8079',
      '8080',
      '8081',
      '8082',
      '8083',
      '8084',
      '8085–65535',
    ])
    if (process.env.PORTS_SCREENSHOT)
      await page.screenshot({
        path: '/tmp/pilot-ports.png',
      })
    await page.setViewportSize({
      width: 390,
      height: 844,
    })
    assert(
      await panel.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth &&
          el.getBoundingClientRect().right <= innerWidth,
      ),
    )
    await panel.getByRole('searchbox').fill('8085')
    await panel
      .getByText('8085', {
        exact: true,
      })
      .waitFor()
    fresh = false
    await page
      .getByRole('button', {
        name: 'Aggiorna',
        exact: true,
      })
      .click()
    await panel.getByText('Disponibilità da verificare').waitFor()
    assert.equal(await panel.locator('tr.free').count(), 0)
  } finally {
    await browser.close()
  }
}
run().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
