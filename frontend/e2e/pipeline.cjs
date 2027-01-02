const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
async function run(gitlab) {
  const provider = gitlab ? 'GitLab' : 'Gitea'
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(4500)
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() => {
      sessionStorage.setItem('pilot.session', 'test')
    })
    let saved = false
    let variableValues = {},
      revision = 1
    let deployment = null
    let registered = false
    let linked = true,
      writes = 0,
      checks = 0
    const origin = 'https://git.example.org'
    const image = 'git.example.org/releases/studio'
    await page.route('https://pilot.test/**', (route) => {
      const req = route.request()
      const url = new URL(req.url())
      if (!url.pathname.startsWith('/api/'))
        return route.fulfill({
          path: path.join(
            __dirname,
            '../dist',
            url.pathname === '/' ? 'index.html' : url.pathname,
          ),
        })
      let json = []
      switch (url.pathname) {
        case '/api/setup':
          json = {
            step: 7,
            hosts: [],
            settings: saved
              ? { PILOT_GIT_PROVIDER: 'gitlab', PILOT_GITLAB_URL: origin }
              : { PILOT_GITEA_URL: 'https://old.example.org' },
          }
          break
        case '/api/setup/options':
          assert.equal(req.postDataJSON().section, 'gitlab')
          assert.equal(req.postDataJSON().token, 'fixture')
          saved = true
          json = {
            step: 7,
            hosts: [],
            settings: {
              PILOT_GIT_PROVIDER: 'gitlab',
              PILOT_GITLAB_URL: origin,
            },
          }
          break
        case '/api/repositories/pipeline/preview':
          assert.equal(req.postDataJSON().GitLab, true)
          json = { image, workflow: 'build: {}' }
          break
        case '/api/repositories/pipeline':
          assert.equal(req.postDataJSON().Password, undefined)
          json = { pull: origin + '/team/studio/-/merge_requests/3' }
          break
        case '/api/projects/studio/webhook':
          assert.equal(req.method(), 'POST')
          registered = true
          json = {
            registered,
          }
          break
        case '/api/projects/studio/check-build':
          assert.equal(req.method(), 'POST')
          checks++
          json = {
            release: 'verified',
            sha: 'a'.repeat(40),
          }
          break
        case '/api/projects':
          json = [
            {
              repo_id: 7,
              repo: 'team/studio',
              origin,
              webhook_incomplete: !registered,
              webhook: {
                url:
                  'https://public.example.org/api/projects/studio/' +
                  provider.toLowerCase(),
                registered,
              },
              variable_values: variableValues,
              policy: {
                variables: { TZ: {}, LOG_LEVEL: { label: 'Livello di log' } },
                gitlab,
                Name: 'studio',
                Host: 'thinkpad',
                Stack: 'studio',
                Branch: 'main',
                Workflow: 'build',
                imported: true,
                services: {
                  api: {},
                },
              },
              builds: checks
                ? [
                    {
                      status: 'verified',
                      run_id: 32,
                      attempt: 1,
                      sha: 'a'.repeat(40),
                      compose: 'services: {}',
                      current_policy: true,
                      digests: {
                        api: 'digest',
                      },
                    },
                  ]
                : [],
              settings: {
                revision,
                allowed: true,
              },
              blockers: [],
              pins: {},
              versions: {},
              deployments: deployment ? [deployment] : [],
            },
          ]
          break
        case '/api/repositories':
          json = {
            origin,
            gitlab,
            projects: linked
              ? [
                  {
                    gitlab,
                    id: 'studio',
                    repo: origin + '/team/studio',
                    repo_id: 7,
                    branch: 'main',
                    environment: 'production',
                    scope: 'fixture-scope',
                  },
                ]
              : [],
            items: [
              {
                id: 7,
                full_name: 'team/studio',
                private: true,
                default_branch: 'main',
              },
            ],
          }
          break
        case '/api/repositories/inspect':
          assert.equal(req.postDataJSON().repo_id, 7)
          assert.equal(req.postDataJSON().gitlab, gitlab)
          json = req.postDataJSON().branch
            ? {
                sha: 'a'.repeat(40),
                choices: [
                  {
                    Name: 'studio',
                    Host: 'thinkpad',
                    Stack: 'studio',
                    Workflow: 'build',
                    environment: 'production',
                    services: {
                      api: {},
                      web: {},
                    },
                  },
                ],
              }
            : {
                branches: [
                  {
                    name: 'main',
                  },
                  {
                    name: 'staging',
                  },
                ],
              }
          break
        case '/api/projects/studio':
          if (req.method() === 'PUT') {
            const data = req.postDataJSON()
            assert.equal(data.revision, revision)
            assert.deepEqual(data.variables, {
              TZ: 'Europe/Rome',
              LOG_LEVEL: 'info',
            })
            variableValues = data.variables
            revision++
            json = { id: 'projects' }
            break
          }
          assert.equal(req.method(), 'DELETE')
          assert.equal(req.headers()['if-match'], 'fixture-scope')
          writes++
          linked = false
          json = {
            id: 'studio',
          }
          break
      }
      return route.fulfill({
        json,
      })
    })
    if (gitlab) {
      await page.goto('https://pilot.test/#/settings/gitea')
      await page.locator('#setup-token').fill('old-secret')
      await page.getByLabel('Provider Git').first().click()
      await page.getByRole('option', { name: 'GitLab' }).click()
      assert.equal(await page.locator('#setup-token').inputValue(), '')
      assert.equal(await page.locator('#setup-url').inputValue(), '')
      await page.locator('#setup-url').fill(origin)
      await page.locator('#setup-token').fill('fixture')
      await page.getByRole('button', { name: 'Verifica e collega' }).click()
      await page.locator('#setup-token').waitFor({ state: 'detached' })
      assert.ok(saved)
    }
    await page.goto('https://pilot.test/#/deployment/repositories')
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    await button('Scollega').waitFor()
    if (gitlab) {
      await button('Pipeline').click()
      await button('Anteprima workflow').click()
      await page.getByText('.gitlab-ci.yml', { exact: true }).waitFor()
      assert.equal(await page.locator('[name=Password]').count(), 0)
      await button('Crea merge request').click()
      await page.getByText('Apri la merge request su GitLab').waitFor()
      await button('Chiudi').click()
    }
    assert.equal(await button('Configura pipeline').count(), 0)
    assert.equal(await button('Importa').count(), 0)
    await button('Scollega').click()
    await page
      .getByRole('dialog')
      .getByText(/production/)
      .waitFor()
    await button('Annulla').click()
    assert.equal(writes, 0)
    await button('Scollega').click()
    await button('Scollega ed elimina').click()
    await button('Importa').click()
    const field = (name) => page.locator('[name="' + name + '"]')
    await page.getByText('Servizi · api, web').waitFor()
    assert.equal(await field('image').count(), 0)
    assert.equal(
      await page.getByLabel('Ambiente di deploy').inputValue(),
      'production',
    )
    await page
      .getByRole('combobox', {
        name: 'Ramo',
      })
      .selectOption('staging')
    await page.getByText('Servizi · api, web').waitFor()
    assert.equal(writes, 1)
    await page.goto('https://pilot.test/#/deployment/projects/studio/overview')
    await page.getByText('Nessuna build registrata').waitFor()
    const level = page.getByLabel('Livello di log', { exact: true })
    const tz = page.getByLabel('TZ', { exact: true })
    const saveVariables = button('Salva variabili')
    await level.fill('info')
    assert.ok(await saveVariables.isDisabled())
    await tz.fill('Europe/Rome')
    await saveVariables.click()
    await page.getByText('Variabili salvate.').waitFor()
    await page.reload()
    assert.equal(await level.inputValue(), 'info')
    assert.equal(await tz.inputValue(), 'Europe/Rome')
    await page
      .getByText(
        'https://public.example.org/api/projects/studio/' +
          provider.toLowerCase(),
      )
      .waitFor()
    await button('Registra webhook').click()
    await button('Sincronizza webhook').waitFor()
    await page.goto('https://pilot.test/#/deployment/projects/studio/secrets')
    await page.getByText(/Pilot usa il token del provider Git/).waitFor()
    assert.equal(await page.getByText(/secret:\/\/git-studio/).count(), 0)
    await page.goto('https://pilot.test/#/deployment/projects/studio/overview')
    await button('Verifica build su ' + provider).click()
    await page.getByText('Esecuzione #32').waitFor()
    await page.getByText(/Nessun deploy avviato/).waitFor()
    assert.equal(checks, 1)
    assert.equal(await level.inputValue(), 'info')
    const deploy = button('Verifica e distribuisci')
    assert.ok(await deploy.isEnabled())
    await level.fill('debug')
    assert.ok(await deploy.isDisabled())
    await button('Annulla').click()
    assert.equal(await level.inputValue(), 'info')
    const result = page.locator('.deployment-result')
    assert.equal(await result.count(), 0)
    deployment = {
      id: 'sample',
      state: 'running',
      run_id: 32,
      attempt: 1,
      sha: 'a'.repeat(40),
      confirmed_at: '2026-12-26T15:43:40Z',
    }
    await button('Aggiorna progetti').click()
    await result.getByText('Deploy in corso').waitFor()
    deployment.state = 'healthy'
    deployment.finished_at = '2026-12-26T15:43:54Z'
    deployment.message = 'Compose ha confermato l’avvio del servizio.'
    await result.getByText('Deploy riuscito').waitFor({
      timeout: 8000,
    })
    assert.match(await result.innerText(), /thinkpad.*studio.*#32.*aaaaaaaa/)
    await button('Ridistribuisci questa versione').waitFor()
    if (process.env.PILOT_RESULT_SCREEN)
      await result.screenshot({
        path: process.env.PILOT_RESULT_SCREEN,
      })
    await page.setViewportSize({
      width: 390,
      height: 844,
    })
    assert.ok(await result.evaluate((el) => el.scrollWidth <= el.clientWidth))
    await page.getByText('Tutti i progetti').click()
    await page.locator('.project-state').getByText('Deploy riuscito').waitFor()
    deployment.state = 'manual'
    deployment.message = 'Controlla lo stack.'
    await button('Aggiorna progetti').click()
    await page
      .locator('.project-state')
      .getByText('Deploy non confermato')
      .waitFor()
    console.log('Pipeline OK')
  } finally {
    await browser.close()
  }
}
run(false)
  .then(() => run(true))
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
