import { scrollMap, zoomAt } from './viewport.js'
import test from 'node:test'
import assert from 'node:assert/strict'
import { topology } from './network.js'
import { demoHosts, demoNetwork, initial } from './demo.js'

test('Merge Docker hosts, their stats and services without duplicating network links', () => {
  const graph = topology(demoNetwork(), demoHosts(), initial().services)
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
