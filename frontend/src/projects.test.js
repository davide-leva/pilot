import test from 'node:test'
import assert from 'node:assert/strict'
import { demoHosts, initial } from './demo.js'
import { stackList } from './management.js'
import {
  deploy,
  receive,
  makeProject,
  projectsOf,
  references,
  manifests,
  validProject,
  releasePlan,
  buildIssue,
} from './projects.js'

function setup() {
  const hosts = demoHosts()
  const stacks = stackList(hosts),
    services = initial().services
  const data = { rules: [], vault: { items: [] } }
  const project = makeProject({
    id: 'test',
    name: 'Test',
    repo: 'https://git.example.org/dev/test.git',
    host: 1,
    stack: 'test',
    health: 'https://test.example.org/health',
  })
  return { hosts, stacks, services, data, project }
}
test('Only a matching authenticated completed workflow with an immutable digest may deploy', () => {
  const ctx = setup()
  for (const scenario of ['failure', 'missing', 'unsigned']) {
    const p = receive(ctx.project, scenario)
    assert.throws(() => deploy(p, p.builds[0], ctx))
  }
  const p = receive(ctx.project, 'success', 'abc')
  assert.equal(receive(p, 'success', 'abc'), p)
  const [b] = p.builds
  for (const patch of [
    { repo: 'elsewhere' },
    { workflow: 'other' },
    { branch: 'dev' },
    { complete: false },
    { digest: 'latest' },
    { sha: 'bad' },
  ])
    assert.ok(buildIssue(p, { ...b, ...patch }))
  assert.throws(() => deploy({ ...p, allowed: false }, b, ctx))
  assert.throws(() => deploy({ ...p, resources: false }, b, ctx))
  assert.equal(deploy(p, b, ctx).live.sha, b.sha)
})
test('Studio manifest binds only project secrets or explicitly linked values, never ciphertext', () => {
  const ctx = setup(),
    [studio] = projectsOf(ctx.data, ctx.stacks, ctx.services)
  const [build] = studio.builds
  const items = ctx.data.vault.items
  items.push({
    id: 'outside',
    name: 'API_KEY',
    scope: 'project/other',
    version: 1,
  })
  assert.equal(releasePlan(studio, build, ctx).missing.length, 2)
  assert.throws(() => deploy(studio, build, ctx))
  items.push(
    {
      id: 'db',
      name: 'DATABASE_URL',
      scope: 'project/studio',
      version: 1,
      data: 'ciphertext',
    },
    { id: 'key', name: 'TOKEN', scope: '1/vpn', version: 1 },
  )
  const p = { ...studio, links: { API_KEY: 'key' } }
  const saved = deploy(p, build, ctx)
  assert.ok(!JSON.stringify(saved.history).includes('ciphertext'))
  assert.equal(releasePlan(saved, build, ctx).unchanged, true)
  items[1].version++
  assert.equal(releasePlan(saved, build, ctx).unchanged, false)
  const files = manifests(studio, ctx.hosts[0], build, [])
  assert.match(files['pilot.yml'], /DATABASE_URL: secret:\/\/studio\/database/)
  assert.match(files['proxy.yml'], /prstudio.avel.space/)
  assert.ok(files['compose.yml'].includes(build.digest))
  items.pop()
  assert.throws(() => deploy(saved, build, ctx))
})
test('Project plan protects external routes, avoids conflicts and checks network dependencies', () => {
  const ctx = setup()
  const p = receive(ctx.project)
  ctx.data.rules.push({
    domain: 'test.example.org',
    path: '/',
    external: true,
    name: 'Other',
  })
  assert.throws(() => deploy(p, p.builds[0], ctx), /altro servizio/)
  ctx.data.rules[0].name = 'Test'
  assert.equal(
    releasePlan(p, p.builds[0], ctx).routes[0].action,
    'Esterna · sola lettura',
  )
  ctx.hosts[0].containers.find((c) => c.id === 'gluetun').state = 'exited'
  assert.throws(
    () => deploy({ ...p, stack: 'vpn' }, p.builds[0], ctx),
    /Rete condivisa/,
  )
})
test('Manual approval, automatic ordering and health recovery retain the last healthy revision', () => {
  const ctx = setup()
  let p = receive(ctx.project)
  const [old] = p.builds
  assert.equal(deploy(p, old, ctx, 'healthy', 'auto'), p)
  assert.equal(
    deploy(p, old, ctx, 'failure').history[0].status,
    'Intervento richiesto',
  )
  p = receive({ ...p, auto: true })
  assert.equal(deploy(p, old, ctx, 'healthy', 'auto'), p)
  p = deploy(p, old, ctx)
  const failed = deploy(p, p.builds[0], ctx, 'failure')
  assert.equal(failed.history[0].restored, old.sha)
  assert.equal(failed.live.sha, old.sha)
  assert.equal(
    deploy(p, p.builds[0], ctx, 'irreversible').history[0].status,
    'Intervento richiesto',
  )
  const auto = deploy(p, p.builds[0], ctx, 'healthy', 'auto')
  assert.equal(auto.history.length, 2)
  assert.equal(deploy(auto, p.builds[0], ctx, 'healthy', 'auto'), auto)
})
test('Migration retains old manual history as unverified and previously scoped secrets', () => {
  const ctx = setup()
  const source = {
    id: '1/vpn',
    repo: ctx.project.repo,
    branch: 'dev',
    history: [],
    revision: 'abc1234',
  }
  ctx.data.sources = [source]
  ctx.data.vault.items.push({
    id: 'x',
    scope: '1/vpn',
    name: 'VPN_TOKEN',
    version: 1,
  })
  const [, p] = projectsOf(ctx.data, ctx.stacks, ctx.services)
  assert.equal(p.legacy, source)
  assert.equal(p.builds.length, 0)
  assert.equal(references(p, ctx.data.vault)[0].item.id, 'x')
  assert.ok(
    validProject(
      { ...ctx.project, repo: 'https://user:pass@git.example.org/dev/test' },
      [],
    ),
  )
  assert.ok(validProject(ctx.project, [ctx.project]))
  assert.equal(validProject(ctx.project, []), undefined)
})
