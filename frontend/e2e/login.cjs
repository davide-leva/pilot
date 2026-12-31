// Run after npm run build. All API traffic stays inside the test.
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
    const page = await browser.newPage({
      viewport: { width: 390, height: 844 },
    })
    page.setDefaultTimeout(5000)
    let mfa = true
    let initial = false
    const requests = []
    const state = { step: 7, revision: 1, settings: {}, hosts: [] }
    const key = { seed: 'TEST', recovery: ['ABCD1234'] }
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      const data = req.postDataJSON()
      if (data) requests.push(data)
      if (path === '/api/setup/status')
        return route.fulfill({ json: { initial } })
      if (path === '/api/login' && mfa)
        return route.fulfill({ status: 202, json: { challenge: 'temporary' } })
      if (path === '/api/login/otp' && data.otp === '000000')
        return route.fulfill({
          status: 401,
          json: { message: 'Codice non valido' },
        })
      if (path === '/api/login/otp' && data.otp === '111111')
        return route.fulfill({
          status: 410,
          json: { message: 'Verifica scaduta' },
        })
      if (path.startsWith('/api/login') || path === '/api/setup/admin')
        return route.fulfill({ json: { token: 'session' } })
      if (path === '/api/setup/prepare' || data?.action === 'prepare')
        return route.fulfill({ json: key })
      if (path === '/api/setup/mfa') mfa = data.action === 'enable'
      if (path.startsWith('/api/setup'))
        return route.fulfill({ json: { ...state, mfa } })
      if (path === '/api/monitor') return route.fulfill({ json: { rules: [] } })
      return route.fulfill({ json: [] })
    })
    const button = (name) => page.getByRole('button', { name, exact: true })
    const password = 'testing-password'
    const otp = page.getByLabel('Codice a 6 cifre')
    async function login() {
      await page.getByLabel('Nome utente').fill('admin')
      assert.equal(await otp.count(), 0)
      await page.locator('[name=password]').fill(password)
      await button('Accedi').click()
    }
    await page.goto(server.resolvedUrls.local[0] + '#/settings')
    await page.getByRole('heading', { name: 'Sign in to Pilot' }).waitFor()
    assert.equal(await page.locator('html').getAttribute('lang'), 'en')
    assert.ok(page.url().endsWith('#/settings'))
    await page.reload()
    await page.getByLabel('Username').fill('admin')
    await page.locator('[name=password]').fill(password)
    await button('Sign in').click()
    await page.getByLabel('6-digit code').fill('000000')
    await button('Verify').click()
    await page.getByText('Invalid code').waitFor()
    assert.equal(await page.locator('.pilot-header select').count(), 0)
    await page.getByLabel('6-digit code').fill('123456')
    await button('Verify').click()
    const language = page.locator('.setup-language select')
    await language.waitFor()
    assert.equal(await language.locator('option').count(), 5)
    for (const [code, label, title] of [
      ['de', 'Sprache', 'Einstellungen'],
      ['fr', 'Langue', 'Paramètres'],
      ['es', 'Idioma', 'Configuración'],
      ['it', 'Lingua', 'Impostazioni'],
    ]) {
      await language.selectOption(code)
      await page.locator('html[lang="' + code + '"] .setup-title').waitFor()
      assert.equal(
        await page.getByLabel(label, { exact: true }).inputValue(),
        code,
      )
      assert.equal(await page.locator('.setup-title strong').innerText(), title)
      assert.ok(page.url().endsWith('#/settings'))
      assert.equal(await page.locator('.pilot-header select').count(), 0)
    }
    await page.evaluate(() => sessionStorage.clear())
    await page.reload()
    await page.getByRole('heading', { name: 'Accedi a Pilot' }).waitFor()
    assert.equal(await page.locator('html').getAttribute('lang'), 'it')
    requests.length = 0
    await login()
    await otp.waitFor()
    const cells = page.locator('.avel-otp-cell')
    assert.equal(await cells.count(), 6)
    for (const width of [1280, 320, 390]) {
      await page.setViewportSize({ width, height: 844 })
      const boxes = await cells.evaluateAll((nodes) =>
        nodes.map((n) => n.getBoundingClientRect().toJSON()),
      )
      assert.ok(
        boxes.every(
          (box) =>
            box.top === boxes[0].top && box.left >= 0 && box.right <= width,
        ),
      )
      assert.ok(
        boxes[3].left - boxes[2].right > 2 * (boxes[1].left - boxes[0].right),
      )
    }
    await otp.pressSequentially('012345')
    assert.deepEqual(await cells.allTextContents(), [...'012345'])
    const fourth = await cells.nth(3).boundingBox()
    await page.mouse.click(fourth.x + fourth.width / 2, fourth.y + 10)
    await page.keyboard.type('8')
    assert.equal(await otp.inputValue(), '012845')
    await page.keyboard.press('Backspace')
    assert.equal(await otp.inputValue(), '01245')
    await otp.evaluate((input) => {
      const clipboardData = new DataTransfer()
      clipboardData.setData('text/plain', '098 765')
      input.dispatchEvent(
        new ClipboardEvent('paste', {
          bubbles: true,
          cancelable: true,
          clipboardData,
        }),
      )
    })
    assert.deepEqual(await cells.allTextContents(), [...'098765'])
    if (process.env.PILOT_OTP_SCREENSHOT)
      await page
        .locator('.login')
        .screenshot({ path: process.env.PILOT_OTP_SCREENSHOT })
    assert.equal(await page.locator('[name=password]').count(), 0)
    assert.equal(
      await page.evaluate(() => sessionStorage.getItem('pilot.session')),
      null,
    )
    assert.deepEqual(requests.at(-1), { username: 'admin', password })
    await button('Torna al login').click()
    await login()
    await otp.fill('111111')
    await button('Verifica').click()
    await page.getByText('Verifica scaduta').waitFor()
    await login()
    await otp.fill('000 000')
    await button('Verifica').click()
    await page.getByText('Codice non valido').waitFor()
    assert.deepEqual(requests.at(-1), { challenge: 'temporary', otp: '000000' })
    await button('Usa un codice di recupero').click()
    await page.getByLabel('Codice di recupero').fill('ABCD1234')
    await button('Verifica').click()
    await page.getByRole('button', { name: /Amministratore/ }).waitFor()
    await page.getByLabel('Lingua', { exact: true }).selectOption('en')
    await page.getByRole('button', { name: /Administrator/ }).waitFor()
    for (const width of [320, 390, 1031, 1280]) {
      await page.setViewportSize({ width, height: 844 })
      const header = page.locator('.pilot-header')
      const overflow = await header.evaluate(
        (el) => el.scrollWidth - el.clientWidth,
      )
      assert.ok(overflow <= 1, 'header overflow at ' + width + ': ' + overflow)
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await page.getByLabel('Language', { exact: true }).selectOption('it')
    await page.getByRole('button', { name: /Amministratore/ }).click()
    await button('Disattiva OTP').click()
    await otp.fill('012 345')
    await page.getByLabel('Password attuale').fill(password)
    await button('Disattiva OTP').click()
    await button('Attiva OTP').waitFor()
    assert.deepEqual(requests.at(-1), {
      action: 'disable',
      otp: '012345',
      password,
    })
    await page.evaluate(() => sessionStorage.clear())
    await page.reload()
    await login()
    await page.getByRole('button', { name: /Amministratore/ }).click()
    await button('Attiva OTP').click()
    await otp.fill('123456')
    await page.getByLabel('Ho salvato').check()
    await page.getByLabel('Password attuale').fill(password)
    await button('Attiva OTP').click()
    await button('Disattiva OTP').waitFor()
    initial = true
    await page.evaluate(() => sessionStorage.clear())
    await page.reload()
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
    await button('Copia comando').click()
    await button('Copiato').waitFor()
    assert.equal(
      await page.evaluate(() => navigator.clipboard.readText()),
      'docker exec pilot /pilot-server setup-code',
    )
    await page.getByLabel('Codice di installazione').fill('install')
    await button('Verifica codice').click()
    await page.getByLabel('Richiedi un codice OTP').uncheck()
    await page.locator('[name=password]').fill(password)
    await page.locator('[name=repeat]').fill(password)
    await button('Crea amministratore').click()
    await page.getByRole('heading', { name: 'Provider' }).waitFor()
    assert.deepEqual(requests.at(-1), {
      code: 'install',
      password,
      skipOTP: true,
    })
    console.log('Optional OTP login and settings passed')
  } finally {
    await browser?.close()
    await server.close()
  }
}
check().catch((err) => {
  console.error(err)
  process.exitCode = 1
})
