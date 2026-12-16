import test from 'node:test'
import assert from 'node:assert/strict'
import { demoHosts } from './demo.js'
import {
  checkRule,
  overlaps,
  checkSource,
  sharedNetworks,
  stackList,
  dependencies,
  salt,
  derive,
  seal,
  unseal,
} from './management.js'
import { published, endpoint } from './dockerData.js'
test('Compose and container references resolve to the same owner across stacks', () => {
  const hosts = demoHosts()
  const [group] = sharedNetworks(hosts[0])
  assert.equal(group.owner.id, 'gluetun')
  assert.deepEqual(
    group.members.map((c) => c.id),
    ['qbittorrent', 'prowlarr', 'sonarr'],
  )
  const media = stackList(hosts).find((s) => s.id === '1/media')
  assert.equal(dependencies(media)[0].owner.id, 'gluetun')
})
test('Stopping Gluetun suspends the dependent outside the stack and prevents an independent start', async () => {
  globalThis.__DEMO__ = true
  const store = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k) => store.get(k) ?? null,
      setItem: (k, v) => store.set(k, v),
    },
  })
  const { list, containerAction } = await import('./api.js')
  const host = (await list('docker'))[0]
  const [group] = sharedNetworks(host)
  await containerAction(host, group.owner, 'stop')
  const state = async () =>
    sharedNetworks((await list('docker'))[0])[0].members.at(-1).state
  assert.equal(await state(), 'exited')
  await assert.rejects(
    containerAction(host, group.members.at(-1), 'start'),
    /Rete condivisa/,
  )
  await containerAction(host, group.owner, 'start')
  assert.equal(await state(), 'running')
})
test('Docker keeps separate IP bindings on the same TCP port', () => {
  const host = { id: 1, ipAddr: '10.0.5.101' }
  const ports = ['10.0.5.101', '10.0.5.110'].map((ip) => ({
    ip,
    type: 'tcp',
    public_port: 3000,
    published: true,
  }))
  const [a, b] = published(host, { ports }, [
    { upstream: 'http://10.0.5.110:3000' },
  ])
  assert.equal(a.links.length, 0)
  assert.equal(b.links.length, 1)
  assert.equal(endpoint(host, b), 'http://10.0.5.110:3000')
})
test('A dedicated SSH IP only works without overlapping host or stream listeners', () => {
  const rule = {
    id: 'a',
    kind: 'TCP',
    name: 'Gitea',
    host: 1,
    ip: '10.0.20.101',
    port: '22',
    target: '10.0.5.102',
    toPort: '2222',
  }
  const ssh = { name: 'SSH', host: 1, ip: '10.0.5.101', port: 22, kind: 'TCP' }
  const check = (ip) => checkRule(rule, [], [{ ...ssh, ip }], [rule])
  assert.equal(check(ssh.ip), undefined)
  for (const ip of ['0.0.0.0', '::', rule.ip]) assert.match(check(ip), /SSH/)
  assert.equal(overlaps(rule, { ...rule, kind: 'UDP' }), false)
  assert.equal(overlaps(rule, { ...rule, ip: '::', v6only: true }), false)
  assert.match(checkRule(rule, [{ ...rule, id: 'b' }], [], [rule]), /occupata/)
})
test('Reject duplicate paths and redirect loops, preserve other routes', () => {
  const r = {
    id: '1',
    kind: 'Redirect',
    name: 'Studio',
    domain: 'studio.example',
    path: '/old',
    target: 'https://studio.example/new',
  }
  assert.equal(checkRule(r, []), undefined)
  assert.match(checkRule(r, [{ ...r, id: '2' }]), /già/)
  assert.match(
    checkRule(r, [
      { ...r, id: '2', path: '/new', target: 'https://studio.example/old' },
    ]),
    /ciclo/,
  )
})
test('Git source excludes embedded credentials and path traversal', () => {
  const s = {
    repo: 'https://git.example/team/repo.git',
    branch: 'main',
    path: 'vpn/compose.yaml',
    revision: '234abc1',
  }
  assert.equal(checkSource(s), undefined)
  assert.ok(checkSource({ ...s, path: '../compose.yml' }))
  assert.ok(checkSource({ ...s, repo: 'https://user:token@git.example/repo' }))
})
test('Secret values are authenticated and bound to the destination and version', async () => {
  const seed = salt(),
    key = await derive('test passphrase', seed)
  const a = await seal(key, 'private-value', 'vpn:1')
  const b = await seal(key, 'private-value', 'vpn:1')
  assert.notEqual(a.data, b.data)
  assert.equal(await unseal(key, a, 'vpn:1'), 'private-value')
  await assert.rejects(unseal(key, a, 'vpn:2'))
  await assert.rejects(unseal(await derive('wrong password', seed), a, 'vpn:1'))
})
import { previewRoute } from './management.js'
test('HTTP preview selects the longest prefix and applies rewrite or redirect query policy', () => {
  const base = {
    kind: 'Proxy',
    name: 'Studio',
    domain: 'studio.example',
    path: '/',
    target: 'http://app:3000',
  }
  const rules = [
    base,
    { ...base, path: '/mcp', target: 'http://app:3003', rewrite: '/api' },
    {
      ...base,
      kind: 'Redirect',
      path: '/old',
      status: '307',
      target: 'https://new.example/',
      query: false,
    },
  ]
  assert.match(
    previewRoute(rules, 'https://studio.example/mcp/status?q=test'),
    /app:3003\/api\/status\?q=test/,
  )
  assert.match(
    previewRoute(rules, 'https://studio.example/old?q=test'),
    /307 · https:\/\/new.example\/$/,
  )
})
