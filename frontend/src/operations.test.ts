import test from 'node:test'
import assert from 'node:assert/strict'
import {
  audit,
  certificateFor,
  groupStacks,
  targets,
  serviceTarget,
  serviceDependencies,
  validity,
} from './operations.ts'
import { merge } from './resources.ts'
import { hosts as inventoryHosts, services } from './inventory.fixture.ts'

const service = {
  id: 1,
  name: 'App',
  domain: 'app.example.org',
  upstream: 'http://10.0.0.2:3000',
  tls: true,
  enabled: true,
}
const ingress = '192.0.2.1'
const dns = {
  type: 'managed',
  name: service.domain,
  record_type: 'A',
  value: ingress,
  ttl: 300,
}
const proxy = {
  type: 'managed',
  domain: service.domain,
  upstream: service.upstream + '/',
  tls: true,
}
const wildcard = {
  type: 'managed',
  domain: '*.example.org',
  expires_at: '2099-12-01',
}
const source = {
  services: [service],
  records: [dns],
  routes: [proxy],
  certs: [wildcard],
  ingress,
}
test('A complete service chain matches canonical URLs and single-level wildcard certificates', () => {
  assert.deepEqual(
    audit(source).map((r) => r.state),
    ['ok', 'ok', 'ok'],
  )
  assert.equal(certificateFor('app.eu.example.org', [wildcard]), undefined)
  assert.equal(certificateFor('example.org', [wildcard]), undefined)
  assert.equal(
    certificateFor(service.domain, [
      { domain: service.domain, expires_at: '2000-01-01' },
      wildcard,
    ]),
    wildcard,
  )
  assert.equal(
    audit({
      ...source,
      routes: [{ ...proxy, certificate_id: 9 }],
      certs: [{ ...wildcard, key: '7/*.example.org' }],
    }).find((row) => row.kind === 'certs').state,
    'missing',
  )
  assert.equal(validity({ expires_at: '2000-01-01' }), 'expired')
})
test('Missing provider data is not reported as deletion, external names cannot be claimed', () => {
  const rows = audit({
    ...source,
    routes: undefined,
    records: [{ ...dns, type: 'external' }],
    certs: [],
  })
  assert.deepEqual(
    rows.map((r) => r.state),
    ['conflict', 'unknown', 'missing'],
  )
  assert.equal(audit({ ...source, services: undefined })[0].state, 'unknown')
  assert.equal(audit({ ...source, services: [] })[0].state, 'orphan')
})
test('Static proxy differences survive the inventory merge', () => {
  const routes = merge(
    'routes',
    [{ ...proxy, type: 'static', upstream: 'http://old' }],
    [{ ...proxy, type: 'static', id: 10 }],
  )
  const row = audit({ ...source, services: [], records: [], routes })[0]
  assert.equal(row.state, 'changed')
  assert.match(row.actual, /old/)
  assert.match(row.desired, /10\.0\.0\.2/)
})
test('Detect a changed destination, a missing DNS record and missing TLS separately', () => {
  const plan = audit({
    ...source,
    records: [],
    certs: [],
    routes: [{ ...proxy, upstream: 'http://other:8080' }],
  })
  assert.deepEqual(
    Object.fromEntries(
      plan.filter((r) => r.service).map((r) => [r.kind, r.state]),
    ),
    { routes: 'changed', records: 'missing', certs: 'missing' },
  )
})
test('A stack is scoped to an environment and actions only select eligible containers', () => {
  const [harbor, atlas] = inventoryHosts()
  const media = (h) => groupStacks(h.containers).find((s) => s.name === 'media')
  assert.equal(media(harbor).containers.length, 1)
  assert.equal(media(atlas).containers.length, 1)
  const stack = {
    containers: [
      { state: 'running', image_update: { available: true } },
      { state: 'paused' },
      { state: 'exited' },
      { state: 'running', image_update: { available: true, stale: true } },
    ],
  }
  assert.equal(targets(stack, 'update').length, 1)
  assert.equal(targets(stack, 'start').length, 1)
  assert.equal(targets(stack, 'stop').length, 2)
  assert.equal(targets(stack, 'restart').length, 2)
  assert.equal(targets(stack, 'delete').length, 0)
})
test('Resolve an explicit container first and never assume an ambiguous port binding', () => {
  const hosts = inventoryHosts()
  const s = services[0]
  assert.equal(serviceTarget(s, hosts).container.id, s.docker_container_id)
  const byPort = { upstream: s.upstream }
  assert.equal(serviceTarget(byPort, hosts).container.id, s.docker_container_id)
  hosts[0].containers.push({ ...hosts[0].containers[0], id: 'another' })
  assert.equal(serviceTarget(byPort, hosts).container, undefined)
})

test('Live chain uses the saved DNS target, assigned certificate and inventory freshness', () => {
  const data = {
    records: [{ ...dns, service_id: 1 }],
    routes: [{ ...proxy, service_id: 1, certificate_id: 7 }],
    providers: [
      { kind: 'cloudflare', status: 'ready' },
      { kind: 'npm', status: 'ready' },
    ],
    certs: [{ ...wildcard, key: '8/*.example.org' }],
  }
  const check = () =>
    serviceDependencies(
      { ...service, dns_target: ingress },
      data,
      '192.0.2.15',
    ).map((row) => row.state)
  assert.deepEqual(check(), ['ok', 'ok', 'missing'])
  data.providers[0].kind = 'technitium'
  assert.deepEqual(check(), ['ok', 'ok', 'missing'])
  data.certs[0].key = '7/*.example.org'
  data.routes[0].upstream = 'https://other.example.org'
  assert.deepEqual(check(), ['ok', 'changed', 'ok'])
  data.providers[1].status = 'unknown'
  data.records = []
  assert.deepEqual(check(), ['missing', 'unknown', 'unknown'])
  data.records = undefined
  assert.deepEqual(check(), ['unknown', 'unknown', 'unknown'])
})

test('Domain checks separate duplicate names and exclude ACME-only records', () => {
  const states = (domain_scope) => serviceDependencies(service, {
    providers: [
      { kind: 'cloudflare', domain_scope, status: 'ready' },
      { kind: 'technitium', domain_scope: true, status: 'ready' },
    ],
    records: [
      { ...dns, provider: 'cloudflare', value: '192.0.2.111', service_id: service.id },
      { ...dns, provider: 'technitium', service_id: service.id },
    ],
  }, ingress).filter((row) => row.kind === 'records').map((row) => row.state)
  assert.deepEqual(states(false), ['ok'])
  assert.deepEqual(states(true), ['changed', 'ok'])
})
