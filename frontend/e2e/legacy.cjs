// Run against a 0.1 build. No real credentials or writes.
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
    const page = await browser.newPage()
    page.setDefaultTimeout(5000)
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    let step = 2
    const saved = []
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const key = new URL(req.url()).pathname
      const state = { step, revision: 1, settings: {}, hosts: [] }
      if (req.method() === 'POST') saved.push([key, req.postDataJSON()])
      const json = key.startsWith('/api/setup')
        ? state
        : key === '/api/monitor'
          ? { rules: [], services: [] }
          : key === '/api/docker-envs'
            ? [{ id: 9, name: 'node', stats: { reachable: true } }]
            : key === '/api/docker-envs/9/containers'
              ? [{ id: 'abc', names: ['/demo'] }]
              : key === '/api/services/import'
                ? { id: 42 }
                : []
      return route.fulfill({ json })
    })
    await page.goto(server.resolvedUrls.local[0] + '#/settings')
    const upload = (name, text) =>
      page.locator('input[type=file]').setInputFiles({
        name,
        mimeType: 'text/yaml',
        buffer: Buffer.from(text),
      })
    await upload(
      'config.yml',
      `dns: {type: cloudflare, zone: example.org, api_token: 00123}
proxy: {type: npm, host: 10.1.2.3, url: 'http://localhost:81', identity: a@example.org, secret: test}`,
    )
    assert.equal(await page.locator('[name=token]').inputValue(), '00123')
    assert.equal(saved.length, 0)
    await page.getByRole('button', { name: 'Verify and connect' }).click()
    await page.getByRole('button', { name: /Nginx Proxy Manager/ }).click()
    assert.equal(
      await page.locator('[name=url]').inputValue(),
      'http://10.1.2.3:81',
    )
    assert.equal(await page.locator('[name=password]').inputValue(), 'test')
    assert.equal(saved[0][1].zone, 'example.org')
    step = 7
    await page.reload()
    await page.getByRole('button', { name: /Monitoring/ }).click()
    await upload(
      'services.yml',
      `services:
  demo: {domain: demo.example.org, upstream: {host: app, port: 80, scheme: http}, tls: true, websocket: true}
  docs: {domain: docs.example.org, upstream: {host: docs, port: 443, scheme: https}}`,
    )
    const demo = page.getByLabel('Container · demo')
    await page.getByLabel('demo', { exact: true }).click()
    assert.equal(await demo.isDisabled(), true)
    await page.getByLabel('demo', { exact: true }).click()
    await demo.click()
    await page.getByRole('option', { name: 'node · demo' }).click()
    await page.getByRole('button', { name: 'Import (2)' }).click()
    await page.getByText('Imported', { exact: true }).nth(1).waitFor()
    assert.equal(saved[1][0], '/api/services/import')
    assert.equal(saved[1][1].docker_container_id, 'abc')
    assert.equal(saved[1][1].upstream, 'http://app:80')
    assert.equal(saved[2][1].docker_env_id, undefined)
    assert.equal(saved.length, 3)
  } finally {
    await browser?.close()
    await server.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
