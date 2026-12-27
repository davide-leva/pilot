import { scrollMap, zoomAt } from './viewport.js'
import test from 'node:test'
import assert from 'node:assert/strict'
import { topology, withRouter } from './network.js'
import {
  hosts as inventoryHosts,
  nodes,
  services,
} from './inventory.fixture.js'

test('Merge Docker hosts, their stats and services without duplicating network links', () => {
  const graph = topology(nodes, inventoryHosts(), services)
  assert.equal(graph.nodes.length, 6)
  assert.equal(graph.edges.length, 5)
  const atlas = graph.nodes.find((n) => n.label === 'Atlas').data
  assert.equal(atlas.envs[0].stats.num_containers, 14)
  assert.equal(atlas.services.length, 4)
  assert.deepEqual(
    [...atlas.neighbors].map((n) => n.name),
    ['Switch LAN'],
  )
})
test('Prefer the explicit Docker association, preserve isolated hosts and discard invalid edges', () => {
  const graph = topology(
    [
      {
        id: 7,
        kind: 'vm',
        address: '10.0.0.1',
        x: 0,
        y: 0,
        linked_ids: [7, 8, 8, 42],
        service_ids: [1],
      },
      { id: 8, kind: 'host', address: '10.0.0.2', x: 0, y: 0 },
    ],
    [
      { id: 1, hostNodeId: 7, ipAddr: '10.0.0.2' },
      { id: 2, ipAddr: '10.0.0.3' },
    ],
    [{ id: 1, docker_env_id: 1 }],
  )
  assert.equal(graph.edges.length, 1)
  assert.equal(graph.nodes[0].data.envs[0].id, 1)
  assert.equal(graph.nodes[0].data.services.length, 1)
  assert.equal(graph.nodes[2].data.neighbors.size, 0)
  assert.equal(
    new Set(graph.nodes.map((n) => JSON.stringify(n.position))).size,
    3,
  )
})

test('Wheel panning handles both axes and cannot lose the entire graph', () => {
  const view = { x: 0, y: 0, zoom: 1 }
  const bounds = { width: 800, height: 400, w: 800, h: 400, left: 0, top: 0 }
  const moved = scrollMap(view, { x: 20, y: -30 }, bounds)
  assert.deepEqual(moved, { x: -20, y: 30, zoom: 1 })
  assert.deepEqual(scrollMap(moved, { x: 2000, y: -1000 }, bounds), {
    x: -200,
    y: 100,
    zoom: 1,
  })
})

test('Zoom keeps the cursor over the same graph point, including at the limits', () => {
  const view = { x: -25, y: 50, zoom: 0.75 }
  for (const factor of [0.01, 0.8, 1.2, 10]) {
    const next = zoomAt(view, factor, 350, 200)
    assert.ok(next.zoom >= 0.15 && next.zoom <= 2)
    assert.ok(Math.abs((350 - next.x) / next.zoom - 500) < 1e-8)
    assert.ok(Math.abs((200 - next.y) / next.zoom - 200) < 1e-8)
  }
})

test('LAN clients determine router visibility without creating links', () => {
  const graph = topology([
    { id: 1, kind: 'host', name: 'Server' },
    { id: 2, kind: 'host', name: 'Laptop' },
  ])
  const status = {
    router: { url: 'http://10.0.0.1' },
    snapshot: {
      checked_at: new Date().toISOString(),
      data: { network: { devices: [{ ip: '10.0.0.2' }] } },
    },
  }
  const lan = {
    port: { category: 'physical' },
    members: new Map([
      ['1', ['10.0.0.2']],
      ['2', ['10.0.0.3']],
    ]),
  }
  const vpn = { ...lan, tunnel: true }
  const views = [lan, vpn]
  for (const active of [undefined, lan]) {
    const { nodes, edges } = withRouter(graph, status, views, active)
    assert.equal(nodes[0].data.address, '10.0.0.1')
    assert.equal(edges.length, 0)
    assert.equal(nodes[0].data.neighbors.size, 0)
    assert.equal(nodes[1].data.neighbors.size, 0)
    const manual = overlay(
      { nodes, edges },
      {
        devices: [],
        positions: {},
        host_kinds: { 1: 'vm', 2: 'pve' },
        links: [
          { source: 'pilot-router', target: '2' },
          { source: '2', target: '1' },
        ],
      },
    )
    assert.equal(manual.nodes[1].data.kind, 'vm')
    assert.equal(manual.nodes[2].data.kind, 'pve')
    assert.equal(graph.nodes[1].data.kind, 'host')
    assert.equal(manual.edges.length, 2)
    assert.deepEqual(
      [...manual.nodes[0].data.neighbors].map((n) => n.id),
      ['2'],
    )
  }
  assert.equal(graph.nodes[0].data.neighbors.size, 0)
  assert.equal(withRouter(graph, status, views, vpn), graph)
  assert.equal(withRouter(graph, {}, views), graph)
  status.snapshot.checked_at = '2020-01-01T00:00:00Z'
  const stale = withRouter(graph, status, views)
  assert.equal(stale.nodes[0].data.gateway.stale, true)
  assert.equal(stale.edges.length, 0)
})

import { overlay, linked, removeDevice, deviceFields } from './topology.js'
import { parseSubnet } from './subnets.js'

test('Manual equipment stays separate from agent data and respects network filters', () => {
  const base = topology([{ id: 1, name: 'Node', kind: 'host' }])
  const device = {
    id: 'a',
    kind: 'switch',
    name: 'Switch',
    cidr: '10.0.5.0/24',
  }
  const map = {
    devices: [
      device,
      { id: 'b', kind: 'nas', address: '10.0.6.1', name: 'NAS' },
    ],
    positions: { a: { x: 270, y: 20 } },
    links: [
      { source: '1', target: 'a', label: 'LAN' },
      { source: 'a', target: 'b' },
    ],
  }
  const graph = overlay(base, map, parseSubnet('10.0.5.0/24'))
  assert.equal(graph.nodes.length, 2)
  assert.equal(graph.edges.length, 1)
  assert.equal(graph.nodes[0].data.manualLinks.get('a').label, 'LAN')
  assert.equal(graph.nodes[1].data.neighbors.size, 1)
  assert.equal(graph.nodes[1].position.x, 270)
  assert.equal(base.nodes[0].data.neighbors.size, 0)
  assert.ok(linked(graph.edges, 'a', '1'))
  assert.equal(overlay(base, map).edges.length, 2)
  assert.deepEqual(removeDevice(map, 'a'), {
    devices: [map.devices[1]],
    positions: {},
    links: [],
  })
})
test('Device fields validate optional IPv4 and IPv6 addresses', () => {
  const fields = new URLSearchParams({
    name: ' SW ',
    kind: 'switch',
    address: '',
    cidr: 'fd00::/64',
    notes: '',
  })
  assert.equal(deviceFields(fields).name, 'SW')
  fields.set('address', '10.0.5.5')
  assert.throws(() => deviceFields(fields))
  fields.set('address', 'fd00::1')
  assert.equal(deviceFields(fields).address, 'fd00::1')
})
