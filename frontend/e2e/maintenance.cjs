const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const http = require('node:http')
const fs = require('node:fs')
const path = require('node:path')

async function check() {
  const script = fs.readFileSync(
    path.join(__dirname, '../../internal/catalog/maintenance.js'),
    'utf8',
  )
  const stylesheet = fs.readFileSync(
    path.join(__dirname, '../../internal/catalog/maintenance.css'),
    'utf8',
  )
  let active = false
  const streams = new Set()
  const server = http.createServer((req, res) => {
    if (req.url === '/.pilot/maintenance-events') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' })
      res.write('retry: 100\ndata: ' + (active ? 'on:2' : 'off') + '\n\n')
      streams.add(res)
      res.on('close', () => streams.delete(res))
      return
    }
    if (req.url === '/.pilot/maintenance.css')
      return res.writeHead(200, { 'Content-Type': 'text/css' }).end(stylesheet)
    if (req.url === '/.pilot/maintenance.js')
      return res
        .writeHead(200, { 'Content-Type': 'application/javascript' })
        .end(script)
    if (req.method === 'HEAD') return res.writeHead(501).end()
    res.setHeader('Content-Type', 'text/html')
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; style-src 'self'; script-src 'self'",
    )
    if (active)
      res
        .writeHead(503)
        .end(
          '<p>Attesa</p><a>Riprova</a><script data-maintenance="GET" src="/.pilot/maintenance.js"></script>',
        )
    else
      res.end('<h1>Online</h1><script src="/.pilot/maintenance.js"></script>')
  })
  const browser = await chromium.launch()
  try {
    await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve))
    const origin = 'http://127.0.0.1:' + server.address().port
    const context = await browser.newContext()
    const pages = await Promise.all(
      [1, 2, 3].map(async (id) => {
        const page = await context.newPage()
        page.setDefaultTimeout(6000)
        if (id === 1) await page.setViewportSize({ width: 320, height: 640 })
        const url = origin + '/app/' + id + '?q=pilot#tab'
        const connected = page.waitForResponse(
          (r) => r.request().resourceType() === 'eventsource',
        )
        await page.goto(url)
        await connected
        return { page, url }
      }),
    )
    assert.equal(streams.size, 3)
    active = true
    for (const stream of streams) stream.end()
    await Promise.all(
      pages.map(async ({ page }) => {
        const alert = page.getByRole('alert')
        await alert.waitFor()
        const logo = alert.locator('svg')
        assert.equal((await logo.boundingBox()).width, 76)
        const box = await alert.evaluate((el) =>
          el.parentElement.getBoundingClientRect().toJSON(),
        )
        assert.ok(
          box.width <= 436 &&
            box.height < 200 &&
            box.x >= 0 &&
            box.right <= page.viewportSize().width,
        )

        assert.equal(
          await logo.evaluate((el) => getComputedStyle(el).color),
          'rgb(255, 255, 255)',
        )
        const timer = page.getByRole('timer')
        assert.ok(await timer.isVisible())
        const ring = timer.locator('circle')
        const offsets = await ring.evaluate(async (el) => {
          const samples = []
          for (let i = 0; i < 4; i++) {
            await new Promise(requestAnimationFrame)
            samples.push(parseFloat(getComputedStyle(el).strokeDashoffset))
          }
          return samples
        })
        assert.ok(offsets[3] > offsets[0] && offsets[3] < 100)
        assert.equal(
          await alert.evaluate(
            (el) => getComputedStyle(el.parentElement).backgroundImage,
          ),
          'none',
        )
        assert.ok(
          await alert.evaluate(
            (el) => el.getBoundingClientRect().right <= innerWidth,
          ),
        )
        await page.getByText('Riprova').waitFor()
      }),
    )
    active = false
    for (const stream of streams) stream.end()
    await Promise.all(
      pages.map(async ({ page, url }) => {
        await page.getByText('Online', { exact: true }).waitFor()
        assert.equal(page.url(), url)
      }),
    )
    console.log('Manutenzione bidirezionale SSE verificata su tre schede')
  } finally {
    await browser.close()
    server.close()
  }
}
check().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
