import test from 'node:test'
import assert from 'node:assert/strict'
import { sharedNetworks, dependencies } from './management.js'
import { published, endpoint } from './dockerData.js'
test('Compose and container references resolve to the same owner across stacks', () => {
  const owner = {
    id: 'vpn',
    labels: {
      'com.docker.compose.service': 'vpn',
      'com.docker.compose.project': 'media',
    },
  }
  const app = {
    id: 'app',
    network_mode: 'service:vpn',
    labels: { 'com.docker.compose.project': 'media' },
  }
  const peer = { id: 'peer', network_mode: 'container:vpn' }
  const host = { containers: [owner, app, peer] }
  const [group] = sharedNetworks(host)
  assert.equal(group.owner, owner)
  assert.deepEqual(group.members, [app, peer])
  assert.equal(dependencies({ host, containers: [peer] })[0].owner, owner)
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
