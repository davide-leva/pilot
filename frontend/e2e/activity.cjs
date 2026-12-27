// Intercept API and terminal traffic. No commands reach a real host.
const { chromium } = require('playwright')
const assert = require('node:assert/strict')
const root = process.env.PILOT_URL || 'http://127.0.0.1:8090'
async function check() {
  const b = await chromium.launch()
  try {
    const page = await b.newPage({
      viewport: {
        width: 1440,
        height: 1080,
      },
    })
    page.setDefaultTimeout(4000)
    const errors = [],
      actions = []
    page.on('pageerror', (err) => {
      errors.push(err.message)
      console.error(err.stack)
    })
    await page.addInitScript(() => localStorage.setItem('pilot.language', 'it'))
    await page.addInitScript(() =>
      sessionStorage.setItem('pilot.session', 'test'),
    )
    const plan = {
      id: 'docker-plan',
      hostname: 'thinkpad',
      action: 'docker.restart',
      state: 'planned',
      version: 'v1',
      docker: {
        steps: [
          {
            name: 'api',
            id: 'abc123',
            state: 'running',
          },
        ],
      },
    }
    const dns = process.env.PILOT_TEST_DNS === '1'
    const proxy = process.env.PILOT_TEST_PROXY === '1'
    const chatPlan = proxy
      ? {
          id: 'proxy-create',
          scope: 'proxy:plan',
          client: 'chat',
          state: 'planned',
          resource: 'site.test',
          expires_at: new Date(Date.now() + 300000).toISOString(),
          preview: {
            kind: 'routes',
            action: 'create',
            item: {
              domain: 'site.test',
              upstream: 'http://app:8080',
              tls: false,
              websocket: true,
            },
          },
        }
      : dns
        ? {
            id: 'dns-create',
            scope: 'dns:plan',
            client: 'chat',
            state: 'planned',
            resource: 'thu.avel.space',
            expires_at: new Date(Date.now() + 300000).toISOString(),
            preview: {
              action: 'create',
              item: {
                record_type: 'A',
                value: '10.0.5.101',
                ttl: 1,
              },
            },
          }
        : plan
    const fixture = {
      setup: {
        step: 7,
        settings: {},
        hosts: [],
      },
      session: {
        username: 'admin',
        model: 'guided',
        copilot: true,
        expires_at: new Date(Date.now() + 3600000).toISOString(),
      },
      'network/nodes': [
        {
          id: 1,
          name: 'thinkpad',
          agent_id: 'abcd',
          kind: 'host',
          online: true,
          fresh: true,
          address: '10.0.0.5',
        },
      ],
      operations: [
        plan,
        {
          ...plan,
          id: 'job-1',
          message: 'web · Stop and removal verified',
          state: 'completed',
          job_id: 19,
          created_at: new Date(),
          results: ['completed'],
        },
      ],
      'operations/history': [
        {
          id: 'dep',
          kind: 'deploy',
          resource: 'search',
          message: 'Compose confirmed service startup.',
          state: 'healthy',
          created_at: new Date(),
        },
      ],
      'assistant/conversations': [
        {
          id: 'chat1',
          title: 'Prima chat',
        },
        {
          id: 'chat2',
          title: 'Seconda chat',
        },
      ],
      'assistant/messages': {
        conversation_id: 'chat1',
        answer: 'Verifica',
        title: 'Gestione dei servizi',
        model: 'guided',
        sources: [
          {
            plan_id: chatPlan.id,
            tool: proxy
              ? 'proxy_create_plan'
              : dns
                ? 'dns_create_plan'
                : 'stack_plan',
          },
        ],
      },
    }
    await page.addInitScript((plan) => {
      const original = window.fetch
      window.fetch = (url, options) => {
        if (
          String(url).endsWith('/tasks/run1') &&
          options.headers?.Accept === 'text/event-stream'
        ) {
          const body = new ReadableStream({
            start(controller) {
              const start = Date.now() - 4000
              const status = {
                partial: 'Verifica già iniziata',
                title: 'Gestione dei servizi',
                actions: [
                  { step: 'docker_status', state: 'done', at: start },
                  {
                    step: 'service_create',
                    state: 'running',
                    at: start + 2000,
                  },
                ],
                started_at: start,
              }
              const data = new TextEncoder().encode(
                'data: ' + JSON.stringify(status) + '\n\n',
              )
              const offset = data.indexOf(195) + 1
              controller.enqueue(data.slice(0, offset))
              controller.enqueue(data.slice(offset))
              window.disconnectChat = () => controller.close()
            },
          })
          return Promise.resolve(
            new Response(body, {
              headers: {
                'Content-Type': 'text/event-stream',
              },
            }),
          )
        }
        if (!String(url).endsWith('/plans')) return original(url, options)
        const body = new ReadableStream({
          start(controller) {
            controller.enqueue(
              new TextEncoder().encode(
                'data: ' +
                  JSON.stringify([
                    {
                      ...plan,
                      review: plan,
                    },
                  ]) +
                  '\n\n',
              ),
            )
            options.signal.addEventListener('abort', () => controller.close())
          },
        })
        return Promise.resolve(
          new Response(body, {
            headers: {
              'Content-Type': 'text/event-stream',
            },
          }),
        )
      }
    }, chatPlan)
    const attachments = []
    let typed = ''
    await page.routeWebSocket('**/api/console/*', (ws) => {
      let sent = false
      ws.onMessage((msg) => {
        if (!sent) {
          sent = true
          const hello = JSON.parse(msg)
          if (hello.terminal) attachments.push(hello)
          ws.send(
            JSON.stringify({
              ready: true,
              account: 'tester',
            }),
          )
          if (hello.terminal)
            ws.send(
              Buffer.from('tester@thinkpad:/$ pwd\r\n/\r\ntester@thinkpad:/$ '),
            )
        } else if (Buffer.isBuffer(msg)) {
          typed += msg.toString()
        }
      })
    })
    let shellIdle = false
    let polls = 0
    await page.route('**/api/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname.slice(5)
      if (
        path.startsWith('assistant/conversations/') &&
        ['PUT', 'DELETE'].includes(req.method())
      ) {
        const rows = fixture['assistant/conversations']
        const index = rows.findIndex((t) => t.id === path.split('/').pop())
        assert.ok(index >= 0)
        if (req.method() === 'DELETE') rows.splice(index, 1)
        else rows[index].archived = req.postDataJSON().archived
        return route.fulfill({ json: { ok: true } })
      }
      if (req.method() === 'POST') {
        actions.push(path)
        if (path === 'assistant/mentions') {
          const { query, kind } = req.postDataJSON()
          const items = [
            {
              token: '@service:aaa.avel.space#6',
              name: 'aaa.avel.space',
              kind: 'service',
              detail: 'Dashboard · ID 6',
            },
            {
              token: '@host:thinkpad#7',
              name: 'thinkpad',
              kind: 'host',
              detail: '10.0.0.5 · ID 7',
            },
            {
              token: '@dns:aaa.avel.space#abc',
              name: 'aaa.avel.space',
              kind: 'dns',
              detail: 'cloudflare · A',
            },
          ]
          return route.fulfill({
            json: items.filter(
              (x) => (!kind || x.kind === kind) && x.name.includes(query),
            ),
          })
        }
        if (path === 'assistant/tools')
          return route.fulfill({
            json: {
              tools: [
                {
                  name: 'docker_health',
                  description: 'Salute dei container',
                },
                {
                  name: 'dns_records',
                  description: 'Record DNS',
                },
              ],
            },
          })
        if (path === 'assistant/messages')
          assert.equal(req.headers()['x-pilot-language'], 'it')
        if (path === 'assistant/messages' && req.postDataJSON().async)
          return route.fulfill({
            json: {
              task_id: 'run1',
            },
          })
        if (path === 'assistant/tasks/run1')
          return route.fulfill({
            json: {
              step: 'Correggo il comando',
              started_at: 1000,
              actions: [{ step: 'docker_status', state: 'done', at: 1100 }],
              calls: 1,
              retries: 1,
              tokens: 300,
              microcents: 10000,
              ...(++polls > 1 && {
                done: true,
                reply: fixture['assistant/messages'],
              }),
            },
          })
        if (path.endsWith('/console'))
          return route.fulfill({
            json: {
              id: 'test-grant',
              conversation_id: 'chat1',
              terminals: shellIdle
                ? []
                : [
                    {
                      host: 1,
                      name: 'thinkpad',
                      id: 'shell1',
                    },
                  ],
            },
          })
        if (path === 'operations')
          return route.fulfill({
            json: {
              id: 'check',
              version: 'v1',
            },
          })
      }
      return route.fulfill({
        json: fixture[path] ?? [],
      })
    })
    const button = (name) =>
      page.getByRole('button', {
        name,
        exact: true,
      })
    await page.goto(root + '/#/network/host/1')
    // A previous release fetched the terminal chunk only on click.
    await page.route('**/assets/HostConsole-*.js', (route) =>
      route.fulfill({
        status: 404,
      }),
    )
    await button('Console').click()
    await page.locator('.host-console [data-state="open"]').waitFor()
    for (const [width, height, expectedHeight] of [
      [1440, 1080, 690],
      [1366, 768, 553],
      [390, 844, 608],
    ]) {
      await page.setViewportSize({
        width,
        height,
      })
      const rect = await page.locator('.host-console').boundingBox()
      console.log(width, height, rect)
      assert.equal(Math.round(rect.height), expectedHeight)
      await button('Espandi').click()
      assert.equal(
        (await page.locator('.host-console').boundingBox()).height,
        height,
      )
      if (width === 1440) await page.keyboard.press('Escape')
      else await button('Riduci').click()
      await button('Espandi').waitFor()
    }
    await page.setViewportSize({
      width: 1440,
      height: 1080,
    })
    await button('Dettagli host').click()
    await button('Verifica inventario').click()
    await page
      .getByRole('dialog')
      .getByText('Conferma', {
        exact: true,
      })
      .click()
    assert.equal(actions.at(-1), 'operations/check/confirm')
    await page.goto(root + '/#/operations')
    await page
      .getByText('search', {
        exact: true,
      })
      .waitFor()
    assert.equal(await page.locator('.activity-entry').count(), 2)
    await page.getByText('web · Arresto e rimozione verificati').waitFor()
    await page.getByLabel('Cerca attività').fill('ha confermato')
    await page
      .getByText('Compose ha confermato l’avvio del servizio.')
      .waitFor()
    await page.locator('.activity-entry').nth(1).waitFor({
      state: 'detached',
    })
    assert.equal(await page.locator('.activity-entry').count(), 1)
    await button('Assistente AI').click()
    const composer = page.getByLabel('Messaggio', {
      exact: true,
    })
    const dialog = await page.locator('.ai-drawer').boundingBox()
    const wrap = await page.locator('main.wrap').first().boundingBox()
    assert.ok(Math.abs(dialog.width - wrap.width) < 2)
    assert.equal((await page.locator('.ai-history').boundingBox()).width, 405)
    await composer.fill('/')
    const commandMenu = page.getByRole('listbox', {
      name: 'Comandi',
    })
    await commandMenu.waitFor()
    if (process.env.PILOT_COMMAND_PREVIEW)
      await page.locator('.ai-drawer').screenshot({
        path: '/tmp/pilot-commands.png',
      })
    assert.equal(await commandMenu.getByRole('option').count(), 6)
    await composer.press('Escape')
    await commandMenu.waitFor({
      state: 'hidden',
    })
    await composer.fill('/di')
    await composer.press('Tab')
    assert.equal(await composer.inputValue(), '/diagnose ')
    await composer.fill('/')
    await page
      .getByRole('option', {
        name: /\/tools/,
      })
      .click()
    await page
      .getByRole('listbox', {
        name: 'Strumenti disponibili',
      })
      .waitFor()
    await composer.fill('/tools dock')
    await composer.press('ArrowDown')
    await composer.press('Enter')
    assert.equal(await composer.inputValue(), '/tools docker_health')
    assert.ok(!actions.includes('assistant/messages'))
    await composer.fill('Controlla @')
    const mentionMenu = page.getByRole('listbox', {
      name: 'Menziona una risorsa',
    })
    await mentionMenu
      .getByRole('option', {
        name: /thinkpad/,
      })
      .waitFor()
    if (process.env.PILOT_COMMAND_PREVIEW)
      await page.locator('.ai-drawer').screenshot({
        path: '/tmp/pilot-mentions.png',
      })
    await mentionMenu
      .getByRole('option', {
        name: /Servizio/,
      })
      .click()
    assert.equal(
      await composer.inputValue(),
      'Controlla @service:aaa.avel.space#6 ',
    )
    await composer.pressSequentially('su @thi')
    await mentionMenu
      .getByRole('option', {
        name: /thinkpad/,
      })
      .waitFor()
    await composer.press('Enter')
    assert.equal(
      await composer.inputValue(),
      'Controlla @service:aaa.avel.space#6 su @host:thinkpad#7 ',
    )
    await composer.fill('/diagnose @')
    await mentionMenu
      .getByRole('option', {
        name: /Servizio/,
      })
      .waitFor()
    assert.equal(await mentionMenu.getByRole('option').count(), 1)
    await composer.press('Tab')
    assert.equal(
      await composer.inputValue(),
      '/diagnose @service:aaa.avel.space#6 ',
    )
    await composer.fill('test@example.com')
    await mentionMenu.waitFor({
      state: 'hidden',
    })
    assert.ok(!actions.includes('assistant/messages'))
    await composer.fill('')
    const mascot = page.locator('.ai-intro .pilot-bot')
    await mascot.waitFor()
    await page.emulateMedia({
      reducedMotion: 'no-preference',
    })
    assert.ok(
      await mascot.evaluate(
        (el) =>
          el.getAnimations({
            subtree: true,
          }).length > 0,
      ),
    )
    await page.emulateMedia({
      reducedMotion: 'reduce',
    })
    assert.equal(
      await mascot.evaluate(
        (el) =>
          el.getAnimations({
            subtree: true,
          }).length,
      ),
      0,
    )
    if (process.env.PILOT_PERMISSION_PREVIEW) {
      for (const width of [1440, 375]) {
        await page.setViewportSize({
          width,
          height: 900,
        })
        await page.locator('.ai-intro').screenshot({
          path: '/tmp/pilot-bot-' + width + '.png',
        })
      }
      await page.setViewportSize({
        width: 1440,
        height: 1080,
      })
    }
    await page.emulateMedia({
      reducedMotion: 'no-preference',
    })
    await page.getByLabel('Permesso della chat').click()
    await page
      .getByRole('option', {
        name: 'Operazioni',
      })
      .waitFor()
    assert.equal(await page.locator('.permission-symbol svg').count(), 3)
    if (process.env.PILOT_PERMISSION_PREVIEW) {
      await page.locator('.permission-menu').screenshot({
        path: '/tmp/pilot-perm.png',
      })
    }
    await page
      .getByRole('option', {
        name: 'Operazioni',
      })
      .click()
    await page
      .locator('textarea')
      .fill(
        proxy
          ? 'Crea il proxy site.test verso http://app:8080'
          : dns
            ? 'Crea thu.avel.space su 10.0.5.101'
            : '/stack 1 restart api',
      )
    await page.locator('textarea').press('Enter')
    await button('Interrompi').waitFor()
    await page.getByText('Verifica già iniziata').waitFor()
    await page
      .locator('.ai-threads')
      .getByText('Gestione dei servizi')
      .first()
      .waitFor()
    const toggleProgress = page.locator('.ai-progress .ai-work-toggle')
    await toggleProgress.click()
    await page
      .locator('.ai-progress ol')
      .getByText('Creo il servizio Pilot')
      .waitFor()
    assert.equal(await page.locator('.ai-progress li').count(), 2)
    await page.keyboard.press('Escape')
    await page.locator('.ai-work-floating .ai-work-toggle').click()
    await page.locator('.ai-progress ol').waitFor()
    await page.setViewportSize({ width: 375, height: 760 })
    assert.ok(
      await page
        .locator('.ai-progress')
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    )
    if (process.env.PILOT_PROGRESS_PREVIEW)
      await page
        .locator('.ai-drawer')
        .screenshot({ path: '/tmp/pilot-activity-preview.png' })
    await toggleProgress.click()
    await page.setViewportSize({ width: 1440, height: 1080 })
    await page.evaluate(() => window.disconnectChat())
    await page.getByText('Correggo il comando').waitFor()
    await page.locator('.ai-top .pilot-bot').waitFor()
    if (proxy) {
      const review = page.locator('.ai-plan')
      await review
        .getByText('http://app:8080', {
          exact: true,
        })
        .waitFor()
      await review.getByText(/HTTP · WebSocket attivo/).waitFor()
      await review
        .getByRole('button', {
          name: 'Crea proxy',
        })
        .click()
      assert.equal(actions.at(-1), 'reconcile/resources/confirm')
    } else if (dns) {
      const review = page.locator('.ai-plan')
      await review
        .getByText('10.0.5.101', {
          exact: true,
        })
        .waitFor()
      await review.getByText(/TTL automatico · Solo DNS/).waitFor()
      await review
        .getByRole('button', {
          name: 'Crea record',
        })
        .click()
      assert.equal(actions.at(-1), 'reconcile/resources/confirm')
    } else {
      await page
        .locator('.ai-plan')
        .getByText('Conferma', {
          exact: true,
        })
        .click()
      assert.equal(actions.at(-1), 'operations/docker-plan/confirm')
    }
    assert.equal(await page.locator('.ai-streaming').count(), 0)
    await page
      .locator('.ai-threads')
      .getByText('Gestione dei servizi')
      .first()
      .waitFor()
    await page.getByText('Analisi della risposta').click()
    await page.locator('.ai-analysis .ai-steps').getByText('Docker').waitFor()
    await page.getByText('300 token').waitFor()
    if (process.env.PILOT_PERMISSION_PREVIEW)
      await page.locator('.ai-analysis').screenshot({
        path: '/tmp/pilot-analysis.png',
      })
    await page.getByLabel('Permesso della chat').click()
    await page
      .getByRole('option', {
        name: /Full Access/,
      })
      .click()
    await button('Autorizza Full Access').click()
    await page
      .locator('.permission-trigger[data-level="full"] svg.lucide-shield-alert')
      .waitFor()
    const live = page.locator('.ai-live')
    await live.locator('[data-state="open"]').waitFor()
    await live
      .getByText('tester@thinkpad:/$ pwd', {
        exact: false,
      })
      .first()
      .waitFor()
    assert.equal(attachments[0].grant, 'test-grant')
    assert.equal(attachments[0].conversation, 'chat1')
    assert.equal(attachments[0].view.length, 32)
    assert.equal(attachments[0].terminal, 'shell1')
    const main = await page.locator('.ai-main').boundingBox()
    assert.ok((await live.boundingBox()).x >= main.x + main.width - 1)
    if (process.env.PILOT_PROGRESS_PREVIEW)
      await page.screenshot({ path: '/tmp/pilot-right.png' })
    await live.locator('.console-screen').click()
    await page.keyboard.type('whoami')
    await page.keyboard.press('Enter')
    await button('Nascondi console').click()
    assert.ok(typed.includes('whoami'))
    await page.setViewportSize({
      width: 375,
      height: 780,
    })
    await button('Console agente').click()
    await live.locator('[data-state="open"]').waitFor()
    assert.equal(attachments[1].terminal, 'shell1')
    shellIdle = true
    await live.waitFor({ state: 'hidden' })
    await page.locator('.permission-trigger[data-level="full"]').waitFor()
    await page.evaluate(() => {
      document.documentElement.dataset.theme = 'dark'
    })
    await page.getByLabel('Permesso della chat').click()
    const menu = page.locator('.permission-menu')
    await menu.waitFor()
    if (process.env.PILOT_PERMISSION_PREVIEW)
      await menu.screenshot({
        path: '/tmp/pilot-perm-dark.png',
      })
    assert.ok(
      await menu.evaluate((el) => {
        const r = el.getBoundingClientRect()
        return (
          r.left >= 0 &&
          r.right <= innerWidth &&
          el.scrollWidth <= el.clientWidth
        )
      }),
    )
    await page.keyboard.press('Escape')
    const expectLevel = (level) =>
      page.locator('.permission-trigger[data-level="' + level + '"]').waitFor()
    const reopen = async () => {
      await page.keyboard.press('Escape')
      await page.locator('.ai-drawer').waitFor({
        state: 'hidden',
      })
      await button('Assistente AI').click()
    }
    const switchChat = async (name) => {
      await button('Mostra cronologia').click()
      await button(name).click()
    }
    assert.equal(
      await page.locator('.ai-compose input[type=checkbox]').count(),
      0,
    )
    await reopen()
    await expectLevel('full')
    await switchChat('Seconda chat')
    await expectLevel('observer')
    await page.getByLabel('Permesso della chat').click()
    await page
      .getByRole('option', {
        name: 'Operazioni',
      })
      .click()
    await reopen()
    await expectLevel('copilot')
    await switchChat('Prima chat')
    await expectLevel('full')
    await button('Revoca').click()
    await reopen()
    await expectLevel('observer')
    await switchChat('Seconda chat')
    await expectLevel('copilot')
    await button('Nuova chat').click()
    await expectLevel('observer')
    await page
      .getByLabel('Permesso della chat')
      .getByText('Lettura')
      .first()
      .waitFor()
    await page.waitForFunction(
      () => !document.querySelector('[aria-label="Console agente"]'),
    )
    await page.setViewportSize({ width: 1440, height: 940 })
    await button('Archivia Seconda chat').click()
    await button('Seconda chat').waitFor({ state: 'hidden' })
    await button('Archiviate').click()
    await button('Ripristina Seconda chat').click()
    await button('Ripristina Seconda chat').waitFor({ state: 'hidden' })
    await button('Recenti').click()
    await button('Elimina Seconda chat').click()
    await button('Annulla').click()
    await button('Elimina Seconda chat').click()
    await button('Elimina chat').click()
    await button('Seconda chat').waitFor({ state: 'hidden' })
    assert.equal(fixture['assistant/conversations'].length, 1)
    assert.deepEqual(errors, [])
    console.log('OK')
  } finally {
    await b.close()
  }
}
check().catch((err) => {
  console.error(err)
  process.exitCode = 1
})
