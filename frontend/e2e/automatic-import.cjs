const { chromium } = require('playwright')
const assert = require('node:assert/strict')

async function check() {
  const browser = await chromium.launch()
  try {
    for (const automatic of [true, false]) {
      const page = await browser.newPage()
      page.setDefaultTimeout(5000)
      let posted
      const sha = 'a'.repeat(40)
      await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
      await page.addInitScript(() =>
        sessionStorage.setItem('pilot.session', 'test'),
      )
      await page.route('**/api/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        let json = []
        if (path === '/api/session')
          json = {
            username: 'admin',
            expires_at: new Date(Date.now() + 3600000).toISOString(),
          }
        if (path === '/api/setup')
          json = { step: 7, revision: 1, settings: {}, hosts: [] }
        if (path === '/api/repositories')
          json = {
            origin: 'https://git.example.test',
            items: [{ id: 21, full_name: 'team/site', default_branch: 'main' }],
          }
        if (path === '/api/repositories/inspect')
          json = req.postDataJSON().branch
            ? {
                sha,
                choices: [
                  {
                    Name: 'site',
                    Host: 'server',
                    Stack: 'site',
                    Workflow: 'build',
                    environment: 'prod',
                    services: { web: { volumes: ['./data:/data'] } },
                  },
                ],
              }
            : { branches: [{ name: 'main' }] }
        if (path === '/api/projects' && req.method() === 'POST') {
          posted = req.postDataJSON()
          json = { id: 'site' }
        }
        return route.fulfill({ json })
      })
      await page.goto(
        (process.env.PILOT_URL || 'http://127.0.0.1:8090') +
          '/#/deployment/repositories',
      )
      await page.getByRole('button', { name: 'Importa', exact: true }).click()
      const checkbox = page.getByRole('checkbox', {
        name: /Autorizza il deploy automatico su server/,
      })
      assert.equal(await checkbox.isChecked(), true)
      await page.getByText('./data:/data', { exact: true }).waitFor()
      if (!automatic) await checkbox.uncheck()
      await page
        .getByRole('button', {
          name: automatic ? 'Importa e autorizza' : 'Importa progetto',
          exact: true,
        })
        .click()
      await page.waitForURL('**/projects/site/**')
      assert.deepEqual(posted, {
        repo_id: 21,
        branch: 'main',
        environment: 'prod',
        sha,
        automatic,
      })
      await page.close()
    }
    console.log('Importazione automatica e manuale verificate')
  } finally {
    await browser.close()
  }
}
check().catch((err) => {
  console.error(err)
  process.exitCode = 1
})
