const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
const { readFileSync } = require('node:fs')
const { zipSync, unzipSync, strToU8 } = require('fflate')
async function check() {
  const { preview } = await import('vite')
  const server = await preview({
    root: path.resolve(__dirname, '..'),
    preview: {
      host: '127.0.0.1',
      port: 0,
    },
  })
  let browser
  try {
    browser = await chromium.launch()
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.setDefaultTimeout(4500)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    const nodes = [1, 2].map((id) => ({
      id,
      name: 'Host ' + id,
      kind: 'host',
      online: true,
      capabilities: ['files.v1'],
    }))
    const file = {
      name: 'note-1.txt',
      size: 10,
      version: 'abc',
    }
    const fixture = {
      setup: {
        step: 7,
        settings: {},
        hosts: [],
      },
      'network/nodes': nodes,
    }
    const files = {
      '1/.': [
        file,
        {
          name: 'Archivio',
          directory: true,
        },
      ],
      '1/Archivio': [],
      '2/.': [
        {
          name: 'note-2.txt',
          size: 10,
          version: 'xyz',
        },
      ],
    }
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const key = new URL(req.url()).pathname.slice(5)
      if (key === 'files/zip') {
        const { files: refs } = req.postDataJSON()
        assert.deepEqual(
          refs.map((f) => f.host),
          [1, 2],
        )
        const body = zipSync(
          Object.fromEntries(
            refs.map((f) => ['host-' + f.host + '/' + f.path, strToU8(f.path)]),
          ),
        )
        return route.fulfill({
          contentType: 'application/zip',
          body: Buffer.from(body),
        })
      }
      if (key !== 'files')
        return route.fulfill({
          json: fixture[key] || [],
        })
      const input = req.postDataJSON()
      const { host, action, target, destination, path: p } = input
      if (action === 'list')
        return route.fulfill({
          json: {
            entries: files[host + '/' + p],
            root: '/',
          },
        })
      if (action === 'mkdir') {
        files[host + '/.'].push({
          name: p,
          directory: true,
        })
        files[host + '/' + p] = []
      } else {
        assert.equal(input.confirm, true)
        assert.equal(input.version, file.version)
        assert.equal(p, file.name)
        files[target + '/' + destination].push(file)
        if (action === 'move')
          files['1/.'] = files['1/.'].filter((f) => f !== file)
      }
      return route.fulfill({
        json: {},
      })
    })
    await page.goto(server.resolvedUrls.local[0] + '#/network/host/1')
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    await button('Console').waitFor()
    await button('Files').click()
    const left = page.getByRole('region', {
        name: 'Esplora risorse',
      }),
      right = page.getByRole('region', {
        name: 'Area di lavoro',
      })
    const check = left.getByRole('checkbox', {
      name: file.name,
    })
    const stage = button('Aggiungi all’area di lavoro')
    await check.check()
    await stage.click()
    await right.getByText(file.name).waitFor()
    await check.check()
    await stage.click()
    assert.equal(await right.locator('.workspace-row').count(), 1)
    assert.ok(await button('Copia qui').isDisabled())
    await left
      .getByRole('button', {
        name: /Archivio/,
      })
      .click()
    await left.getByText('Cartella vuota').waitFor()
    await button('Copia qui').click()
    await button('Conferma copia').click()
    await left.getByText(file.name).waitFor()
    await right.getByText(file.name).waitFor()
    const picker = page.getByLabel('Host da esplorare')
    await picker.selectOption('2')
    const second = left.getByRole('checkbox', {
      name: 'note-2.txt',
    })
    await second.check()
    await stage.click()
    await page.reload()
    await right.getByText('note-2.txt').waitFor()
    await right.getByText(file.name).waitFor()
    const download = page.waitForEvent('download')
    await button('Scarica ZIP').click()
    const archive = await download
    assert.equal(archive.suggestedFilename(), 'Pilot-Files.zip')
    assert.deepEqual(
      Object.keys(unzipSync(readFileSync(await archive.path()))),
      ['host-1/note-1.txt', 'host-2/note-2.txt'],
    )
    await right
      .getByRole('checkbox', {
        name: /note-2/,
      })
      .uncheck()
    await page.reload()
    await right.getByText('note-2.txt').waitFor()
    assert.equal(
      await right
        .getByRole('checkbox', {
          name: /note-2/,
        })
        .isChecked(),
      false,
    )
    await button('Nuova cartella').click()
    await page.getByLabel('Nome cartella').fill('Scambio')
    await button('Crea cartella').click()
    await left
      .getByRole('button', {
        name: /Scambio/,
      })
      .click()
    await button('Sposta qui').click()
    await button('Conferma spostamento').click()
    await left.getByText(file.name).waitFor()
    await right.getByText(file.name).waitFor({
      state: 'hidden',
    })
    await right.getByText('note-2.txt').waitFor()
    await button('Svuota').click()
    await right.getByText('Area di lavoro vuota').waitFor()
    await left
      .getByRole('button', {
        name: '/',
        exact: true,
      })
      .click()
    await second.waitFor()
    await picker.selectOption('1')
    await left
      .getByRole('button', {
        name: /Archivio/,
      })
      .waitFor()
    assert.equal(await check.count(), 0)
    for (const width of [1280, 900, 390, 320]) {
      await page.setViewportSize({
        width,
        height: 900,
      })
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        'overflow ' + width,
      )
    }
    await button('Dettagli host').click()
    await button('Files').waitFor()
    assert.deepEqual(errors, [])
    await page.close()
  } finally {
    await browser?.close()
    await server.close()
  }
}
check().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
