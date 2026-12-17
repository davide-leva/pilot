import test from 'node:test'
import assert from 'node:assert/strict'
import { samples, uptime } from './metrics.js'
import { demoHistory } from './demo.js'

function snapshot(seconds, value) {
  return {
    node_id: 3,
    agent_id: 'orion',
    collected_at: new Date(seconds * 1000).toISOString(),
    metrics: {
      cpu: { usage_percent: 0 },
      disk: {
        filesystems: [
          { mountpoint: '/data', used_percent: 80 },
          { mountpoint: '/', used_percent: 20 },
        ],
      },
      network: {
        interfaces: [
          { name: 'eth0', physical: true },
          { name: 'lo', physical: false },
        ],
        io: ['eth0', 'lo'].map((name) => ({
          name,
          bytes_recv: value,
          bytes_sent: value / 2,
        })),
      },
    },
  }
}
test('Sort, deduplicate and isolate samples and calculate traffic for physical interfaces', () => {
  const first = snapshot(0, 0),
    last = snapshot(10, 10000000)
  const points = samples(
    [
      last,
      first,
      first,
      { ...last, node_id: 2 },
      { ...last, collected_at: 'invalid' },
    ],
    '3',
  )
  assert.equal(points.length, 2)
  assert.equal(points[0].down, undefined)
  assert.equal(points[1].down, 8)
  assert.equal(points[1].up, 4)
  assert.equal(points[1].cpu, 0)
  assert.equal(points[1].disk, 20)
  assert.equal(points[1].ram, undefined)
})
test('Traffic is unknown after a reset, a long gap or an agent change', () => {
  const points = samples(
    [
      snapshot(0, 100),
      snapshot(1, 10),
      snapshot(300, 500),
      { ...snapshot(310, 600), agent_id: 'new' },
    ],
    3,
  )
  assert.ok(points.every((p) => p.down === undefined && p.up === undefined))
})
test('Two hours of demo history are restricted to the demo hosts', () => {
  const points = samples(demoHistory('2'), '2')
  assert.equal(points.at(-1).cpu, 32.4)
  assert.ok(points.at(-1).time - points[0].time >= 7200000)
  assert.deepEqual(demoHistory('11'), [])
  assert.equal(uptime(90000), '1 g 1 h')
})

test('Per-interface traffic includes virtual adapters without mixing counters', () => {
  const first = snapshot(0, 0)
  const last = snapshot(10, 10000000)
  last.metrics.network.io[1].bytes_recv = 5000000
  assert.equal(samples([first, last], 3, 'lo')[1].down, 4)
  assert.equal(samples([first, last], 3, 'eth0')[1].down, 8)
  assert.equal(samples([first, last], 3, 'missing')[1].down, undefined)
})
