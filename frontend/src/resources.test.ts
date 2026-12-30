import test from 'node:test'
import assert from 'node:assert/strict'
import { merge, editable, certificates } from './resources.ts'
const dns = { name: 'nas.example.org', record_type: 'A', value: '192.0.2.1' }
const route = { domain: dns.name, type: 'static', tls: true }
test('An external record with the same value does not acquire a Pilot ID', () => {
  const rows = merge(
    'records',
    [
      { ...dns, type: 'unmanaged', provider_id: 'a' },
      { ...dns, type: 'static', provider_id: 'b' },
    ],
    [{ ...dns, id: 42 }],
  )
  assert.equal(rows.length, 2)
  assert.equal(rows[0].type, 'external')
  assert.equal(editable('records', rows[0]), false)
  assert.equal(rows[1].id, 42)
  assert.equal(rows[1].provider_id, 'b')
  assert.ok(editable('records', rows[1]))
})
test('Keep distinct values, disabled configurations and records awaiting sync', () => {
  const rows = merge(
    'records',
    [{ ...dns, type: 'static' }],
    [{ ...dns, id: 2, value: '192.0.2.2', enabled: false }],
  )
  assert.equal(rows.length, 2)
  assert.equal(rows[1].pending, true)
  assert.equal(rows[1].enabled, false)
  assert.ok(!editable('records', rows[0]))
})
test('Proxy matches by hostname and keeps the configured destination', () => {
  const [r] = merge(
    'routes',
    [{ ...route, upstream: 'http://old' }],
    [{ ...route, id: 22, upstream: 'http://new' }],
  )
  assert.equal(r.upstream, 'http://new')
  assert.ok(editable('routes', r))
  assert.ok(!editable('routes', { ...r, type: 'managed' }))
})
test('External certificates stay external even on a static proxy', () => {
  const result = certificates(
    [
      { domain: dns.name, type: 'unmanaged' },
      { domain: dns.name, type: 'managed' },
    ],
    [route],
  )
  assert.deepEqual(
    result.map((c) => c.type),
    ['external', 'managed'],
  )
  assert.ok(!editable('certs', { ...result[1], id: 5 }))
})
test('Shared wildcard remains managed when a service uses it', () => {
  const wildcard = [{ domain: '*.example.org', type: 'managed' }]
  const service = { ...route, domain: 'service.example.org', type: 'managed' }
  assert.equal(certificates(wildcard, [route])[0].type, 'managed')
  assert.equal(certificates(wildcard, [service, route])[0].type, 'managed')
  assert.equal(certificates(wildcard, [route, service])[0].type, 'managed')
  assert.equal(
    certificates(wildcard, [{ ...route, tls: false }])[0].type,
    'managed',
  )
})
