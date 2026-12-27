// Only use with the disposable deployment from deploy/test_backup.py.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const address = process.argv[2]
assert.match(address, /^127\.0\.0\.1:\d+$/)
assert.match(process.env.COMPOSE_PROJECT_NAME, /^pilot-test-[a-f0-9]{12}$/)
const password = process.env.POSTGRES_PASSWORD
const phrase = 'isolated-browser-test'

async function test() {
  const browser = await chromium.launch()
  const page = await browser.newPage()
  page.setDefaultTimeout(12000)
  page.on('pageerror', (e) => console.error(e.message))
  const button = (name) => page.getByRole('button', { name, exact: true })
  const field = (name) => page.locator('form [name="' + name + '"]')
  const submit = () => page.locator('.setup-note button[type=submit]').click()
  async function login() {
    await page.getByLabel('Username').fill('admin')
    await field('password').fill(password)
    await button('Sign in').click()
    await page.getByRole('button', { name: /Backup and restore/ }).click()
  }
  try {
    await page.goto('http://' + address + '/#/settings')
    await login()
    await button('Create backup').click()
    await field('passphrase').fill(phrase)
    await field('repeat').fill(phrase)
    await field('password').fill(password)
    await submit()
    await page.getByText('Backup saved.').waitFor()
    const download = page.waitForEvent('download')
    await button('Download').click()
    const file = await download
    assert.match(file.suggestedFilename(), /\.pilot$/)
    await button('Delete').click()
    await field('password').fill(password)
    await submit()
    await page.getByText('No backups yet.').waitFor()
    await page.locator('input[type=file]').setInputFiles(await file.path())
    await field('passphrase').fill(phrase)
    await submit()
    await page.getByText(/Backup verified/).waitFor()
    await page.setViewportSize({ width: 390, height: 844 })
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    await button('Restore').click()
    await field('passphrase').fill(phrase)
    await field('password').fill(password)
    await field('confirm').fill('RIPRISTINA')
    await submit()
    await page.getByText(/Restore complete/).waitFor({ timeout: 60000 })
    await button('Sign in').click()
    await login()
    await page.getByText(/Automatic ·/).waitFor()
    assert.equal(await button('Restore').count(), 2)
  } catch (e) {
    console.error((await page.locator('body').innerText()).slice(-900))
    throw e
  } finally {
    await browser.close()
  }
}
test().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
