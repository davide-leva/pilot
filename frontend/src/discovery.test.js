import test from 'node:test'
import assert from 'node:assert/strict'
import {
  defaults,
  discoveredViews,
  discoveredPorts,
  visibleTopology,
} from './discovery.js'
import { topology } from './network.js'
const graph = topology([
  { id: 1, name: 'Laptop', address: '172.17.0.1' },
  { id: 2, name: 'Studio' },
])
const sample = (node_id, interfaces) => ({
  node_id,
  metrics: { network: { interfaces } },
})
const lan = {
  name: 'wlan0',
  category: 'physical',
  link_up: true,
  addrs: ['192.168.1.12/24', '2001:db8::1/64', 'fe80::a/64'],
}
const vpn = {
  name: 'oci',
  technology: 'WireGuard',
  category: 'vpn',
  link_up: true,
  addrs: ['10.0.7.2/32', 'fd00::2/128'],
  routes: ['10.0.0.0/21', 'fd00:1::/64'],
}
const bridge = {
  name: 'docker0',
  category: 'docker',
  link_up: true,
  addrs: ['172.17.0.1/16'],
}
const snapshots = [
  sample(1, [lan, vpn, bridge, { ...lan, link_up: false, name: 'inactive' }]),
]
test('Physical IPv4 and VPN routes are visible by default without leaking hidden addresses', () => {
  const ports = discoveredPorts(graph, snapshots)
  const views = discoveredViews(ports)
  assert.deepEqual(
    views.map((v) => v.name),
    ['192.168.1.0/24', 'oci'],
  )
  assert.deepEqual(views[1].routes, ['10.0.0.0/21'])
  assert.deepEqual(views[1].members.get('1'), ['10.0.7.2'])
  assert.equal(
    visibleTopology(graph, views).nodes[0].data.address,
    '192.168.1.12',
  )
  assert.equal(
    discoveredViews(ports, [], { ...defaults, docker: true, inactive: true })
      .length,
    4,
  )
  assert.equal(ports.length, 4)
})
test('IPv6 is optional and its routes remain separate', () => {
  const views = discoveredViews(discoveredPorts(graph, snapshots), [], {
    ...defaults,
    ipv4: false,
    ipv6: true,
  })
  assert.deepEqual(
    views.map((v) => v.name),
    ['2001:db8::/64', 'oci'],
  )
  assert.deepEqual(views[1].routes, ['fd00:1::/64'])
})
test('Overlapping prefixes remain independent across hosts and interfaces', () => {
  const ports = discoveredPorts(graph, [
    sample(1, [lan, { ...lan, name: 'test' }]),
    sample(2, [lan]),
  ])
  const views = discoveredViews(ports)
  assert.equal(new Set(views.map((v) => v.key)).size, 3)
  const entry = {
    key: views[0].key,
    source: 'agent',
    cidr: views[0].cidr,
    name: 'Casa',
    ips: {},
  }
  assert.equal(
    discoveredViews(ports, [entry]).filter((v) => v.name === 'Casa').length,
    1,
  )
  assert.equal(
    discoveredViews(ports, [entry], { ...defaults, physical: false }).length,
    0,
  )
})
test('Manual overrides affect only the selected host and interface', () => {
  const key = discoveredPorts(graph, snapshots)[1].key
  const options = { ...defaults, overrides: { [key]: 'hidden' } }
  assert.equal(
    discoveredViews(discoveredPorts(graph, snapshots, options), [], options)
      .length,
    1,
  )
})
