import test from 'node:test'
import assert from 'node:assert/strict'
import { topology } from './network.js'
import {
  networkViews,
  filterGraph,
  manualNetwork,
  parseSubnet,
} from './subnets.js'
import {
  hosts as inventoryHosts,
  nodes,
  interfaces,
} from './inventory.fixture.js'

test('A multi-homed host keeps its identity and gets the correct address and neighbors per subnet', () => {
  const full = topology(nodes, inventoryHosts())
  const views = networkViews(full, interfaces)
  assert.deepEqual(
    views.map((v) => v.members.size),
    [6, 4, 4],
  )
  const storage = filterGraph(
    full,
    views.find((v) => v.cidr === '10.0.20.0/24'),
  )
  assert.equal(storage.edges.length, 3)
  assert.deepEqual(
    storage.nodes.find((n) => n.id === '11').data.neighbors.size,
    3,
  )
  assert.equal(
    storage.nodes.find((n) => n.id === '1').data.address,
    '10.0.20.101',
  )
  assert.equal(
    storage.nodes.find((n) => n.id === '1').data.envs[0].name,
    'Harbor',
  )
  assert.equal(full.nodes.find((n) => n.id === '1').data.address, '10.0.5.101')
  assert.equal(full.nodes.find((n) => n.id === '11').data.neighbors.size, 5)
})
test('Match primary and additional addresses without assuming /24', () => {
  const graph = topology([
    { id: 1, address: '10.0.0.5' },
    { id: 2, address: '10.0.0.130' },
  ])
  const views = networkViews(
    graph,
    [],
    [manualNetwork('Test', '10.0.0.1/25', { 2: '10.0.0.6' })],
  )
  assert.equal(views[0].cidr, '10.0.0.0/25')
  assert.deepEqual([...views[0].members.values()], [['10.0.0.5'], ['10.0.0.6']])
  assert.throws(() => manualNetwork('Test', '10.0.0.0/25', { 2: '10.0.0.130' }))
  assert.equal(parseSubnet('10.0.1.1/33'), undefined)
  assert.equal(networkViews(graph).length, 0)
})
test('Deduplicate interfaces and ignore link-local and older snapshots', () => {
  const snapshot = (time, addrs) => ({
    node_id: 1,
    collected_at: time,
    metrics: { network: { interfaces: [{ addrs }] } },
  })
  const graph = topology([{ id: 1 }])
  const views = networkViews(graph, [
    snapshot('2026-01-02', [
      '2001:db8::1/64',
      '2001:db8::1/64',
      'fe80::1/64',
      '127.0.0.1/8',
    ]),
    snapshot('2026-01-01', ['10.0.5.10/24']),
  ])
  assert.equal(views.length, 1)
  assert.equal(views[0].cidr, '2001:db8::/64')
  assert.deepEqual(views[0].members.get('1'), ['2001:db8::1'])
})
