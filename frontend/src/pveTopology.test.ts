import test from 'node:test'
import assert from 'node:assert/strict'
import { focusNetwork, pveNetworks } from './pveTopology.ts'
import { topology } from './network.ts'
import { overlay } from './topology.ts'

const host = { id: 1, name: 'Studio', kind: 'host' }
const graph = topology(
  [host],
  [{ hostNodeId: 1, id: 7, name: 'Docker' }],
  [{ docker_env_id: 7, name: 'App' }],
)
const a = {
  id: 'a',
  kind: 'pve',
  name: 'pve1',
  node: 'pve1',
  origin: 'Datacenter',
}
const b = { ...a, id: 'b', name: 'pve2', node: 'pve2' }
const vm = {
  id: 'vm',
  kind: 'vm',
  name: 'studio',
  vmid: 100,
  parent: 'a',
  node: 'pve1',
  origin: 'Datacenter',
}
const map = { devices: [], links: [], positions: {}, pve: [a, b, vm] }
test('one-to-one matches preserve agent data and follow migrations', () => {
  const first = overlay(graph, map)
  assert.equal(first.nodes.length, 3)
  assert.equal(first.nodes[0].data.services[0].name, 'App')
  assert.equal(first.nodes[0].data.guestId, 100)
  assert.equal(first.nodes[0].data.neighbors.values().next().value.id, 'a')
  const next = overlay(graph, {
    ...map,
    pve: [a, b, { ...vm, parent: 'b', node: 'pve2' }],
    links: [{ source: 'vm', target: 'a', label: 'LAN' }],
    positions: { vm: { x: 200, y: 40 } },
  })
  assert.equal(next.nodes[0].data.manualLinks.get('a').label, 'LAN')
  assert.deepEqual(next.nodes[0].position, { x: 200, y: 40 })
  assert.equal(next.edges.filter((e) => e.hosting).length, 1)
  assert.equal(next.nodes[0].data.neighbors.size, 2)
  assert.equal(graph.nodes[0].data.kind, 'host')
})
test('overlapping VMIDs require confirmation and can be excluded', () => {
  const config = {
    ...map,
    pve: [a, b, vm, { ...vm, id: 'vm2', origin: 'Other', parent: 'b' }],
    guest_ids: { 1: 100 },
    host_kinds: { 1: 'vm' },
  }
  const ambiguous = overlay(graph, config)
  assert.equal(ambiguous.nodes.length, 5)
  assert.equal(ambiguous.nodes[0].data.candidates.length, 2)
  const confirmed = overlay(graph, { ...config, pve_bindings: { 1: 'vm2' } })
  assert.equal(confirmed.nodes[0].data.pve.origin, 'Other')
  assert.equal(confirmed.nodes.length, 4)
  assert.equal(
    overlay(graph, { ...map, pve_bindings: { 1: 'none' } }).nodes.length,
    4,
  )
})
test('a subnet filter never disambiguates two hosts with the same name', () => {
  const hosts = topology([host, { ...host, id: 2 }]).nodes
  const partial = overlay(graph, map, {}, hosts)
  assert.equal(partial.nodes.length, 1)
  assert.equal(partial.nodes[0].data.pve, undefined)
  assert.equal(partial.edges.length, 0)
})

test('a VLAN, its untagged bridge and the second NIC stay in distinct views', () => {
  const net = { kind: 'pvenet', name: 'vmbr0', interface: { kind: 'bridge' } }
  const all = overlay(graph, {
    ...map,
    pve: [
      a,
      vm,
      { ...net, id: 'blue', links: { a: 'Interface', vm: 'net2' } },
      {
        ...net,
        id: 'tag',
        interface: { kind: 'segment' },
        links: { blue: 'VLAN 10', vm: 'net0' },
      },
      { ...net, id: 'red', links: { vm: 'net1' } },
    ],
  })
  const focused = focusNetwork(all, 'blue')
  assert.deepEqual(
    focused.nodes.map((n) => n.id),
    ['a', 'blue', '1'],
  )
  assert.equal(focused.edges.length, 2)
  const vlan = focusNetwork(all, 'tag')
  assert.deepEqual(
    vlan.nodes.map((n) => n.id),
    ['blue', 'tag', '1'],
  )
  assert.deepEqual(vlan.edges.map((e) => e.network).sort(), ['VLAN 10', 'net0'])
  assert.deepEqual(
    focusNetwork(all, 'red').nodes.map((n) => n.id),
    ['red', '1'],
  )
  assert.equal(all.nodes.find((n) => n.id === '1').data.neighbors.size, 4)
})

test('PVE offers logical networks, not every port of a bridge', () => {
  const nic = (name, kind, address?: string) => ({
    ...a,
    id: name,
    name,
    kind: 'pvenet',
    interface: { kind, address },
  })
  const nets = pveNetworks([
    a,
    vm,
    nic('eno1', 'eth'),
    nic('bond0', 'bond'),
    nic('vmbr10', 'bridge'),
    nic('vmbr2', 'OVSBridge'),
    nic('dmz', 'vnet'),
    nic('vlan20', 'vlan'),
    nic('wan', 'eth', '10.0.0.1/24'),
  ])
  assert.deepEqual(
    nets.map((n) => n.name),
    ['dmz', 'vlan20', 'vmbr2', 'vmbr10', 'wan'],
  )
})
