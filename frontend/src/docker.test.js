import test from 'node:test'
import assert from 'node:assert/strict'
import { containerRow, endpoint, published } from './dockerData.js'
const host = { id: 1, ipAddr: '10.0.5.101' }
const port = {
  published: true,
  type: 'tcp',
  public_port: 443,
  private_port: 8443,
}
const container = {
  id: 'abcdefgh',
  ports: [
    port,
    { ...port, ip: '::' },
    { ...port, type: 'udp' },
    { ...port, published: false, public_port: 0 },
  ],
}
test('Published ports distinguish protocols, hosts and containers and merge dual stack bindings', () => {
  const direct = { upstream: 'https://10.0.5.101' }
  const linked = {
    upstream: 'https://alias',
    docker_env_id: 1,
    docker_container_id: 'abc',
  }
  const ports = published(host, container, [
    direct,
    linked,
    { ...linked, docker_env_id: 2 },
    { ...linked, docker_container_id: 'xyz' },
    { upstream: 'https://10.0.5.102' },
    { upstream: 'invalid' },
  ])
  assert.deepEqual(
    ports.map((p) => p.label),
    ['443', '443/udp'],
  )
  assert.deepEqual(ports[0].links, [direct, linked])
  assert.deepEqual(ports[1].links, [])
  assert.equal(published(host, container, undefined)[0].links, undefined)
  assert.equal(endpoint({ url: 'tcp://[::1]:2375' }, port), 'https://[::1]:443')
})
test('Container rows handle missing stats and Compose labels', () => {
  const row = containerRow(
    host,
    { ...container, names: ['/db'], state: 'paused' },
    [],
  )
  assert.equal(row.name, 'db')
  assert.equal(row.state, 'In pausa')
  assert.equal(row.stack, '—')
  assert.equal(row.usage, '— CPU · — RAM')
})

test('Stack shows only the Compose project, never the service', () => {
  const labels = { 'com.docker.compose.service': 'worker' }
  assert.equal(containerRow(host, { ...container, labels }, []).stack, '—')
  labels['com.docker.compose.project'] = 'media'
  assert.equal(containerRow(host, { ...container, labels }, []).stack, 'media')
})

test('An external catalog upstream does not claim a matching Docker port', () => {
  const host = { id: 1, ipAddr: '192.0.2.1' }
  const c = {
    id: 'abc',
    ports: [{ published: true, public_port: 8080, type: 'tcp', ip: '0.0.0.0' }],
  }
  const s = { docker_env_id: null, upstream: 'http://192.0.2.1:8080' }
  assert.deepEqual(published(host, c, [s])[0].links, [])
})
