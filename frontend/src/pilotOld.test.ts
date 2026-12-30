import test from 'node:test'
import assert from 'node:assert/strict'
import { readProviders, readServices } from './pilotOld.ts'

test('Pilot Old imports supported credentials without changing numeric secrets', () => {
  assert.deepEqual(
    readProviders(`
dns: {type: cloudflare, zone: example.org, api_token: 001234}
proxy: {type: npm, host: 10.1.2.3, url: 'http://localhost:81', identity: admin@example.org, secret: 0012}
certificates: {}
`),
    {
      cloudflare: { zone: 'example.org', token: '001234' },
      npm: {
        url: 'http://10.1.2.3:81',
        proxyIP: '10.1.2.3',
        email: 'admin@example.org',
        password: '0012',
      },
    },
  )
  for (const invalid of [
    'dns: [',
    'dns: {type: unknown}',
    'proxy: {type: npm}',
    'dns: {}\ndns: {}',
    'services: {}',
  ]) {
    assert.throws(() => readProviders(invalid))
  }
})

test('Pilot Old preserves service settings and isolates invalid rows', () => {
  const rows = readServices(`
services:
  dash:
    domain: Dash.example.org.
    upstream: {host: '::1', port: 443, scheme: https}
    tls: false
    websocket: true
  bad:
    domain: example.org
    upstream: {host: host, port: 65536, scheme: http}
  broken: {}
`)
  assert.deepEqual(rows[0].data, {
    name: 'dash',
    domain: 'dash.example.org',
    upstream: 'https://[::1]:443',
    tls: false,
    websocket: true,
  })
  assert.equal(rows[1].data, null)
  assert.equal(rows[2].data, null)
  assert.throws(() => readServices('services: {x: &x {}, y: *x}'))
})
