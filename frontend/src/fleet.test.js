import test from 'node:test'
import assert from 'node:assert/strict'
import { inventory, matchesLog, readLogs } from './fleet.js'
import { demoHosts, initial } from './demo.js'

test('Updates exclude stale data, offline hosts and stopped containers', () => {
  const hosts = demoHosts()
  const rows = () => inventory(hosts, initial().services)
  assert.deepEqual(
    rows()
      .filter((r) => r.eligible)
      .map((r) => r.name),
    ['grafana-1', 'immich-1'],
  )
  hosts[0].containers[0].image_update.stale = true
  hosts[1].stats = { reachable: false }
  assert.equal(
    rows().some((r) => r.eligible),
    false,
  )
  hosts[0].containers[0].image_update.stale = false
  hosts[0].containers[0].state = 'exited'
  assert.equal(
    rows().some((r) => r.eligible),
    false,
  )
})
test('Stream accepts fragmented UTF-8 events and combines filters on the same source', async () => {
  const rows = inventory(demoHosts(), initial().services)
  const data = {
    host_id: 1,
    container_id: 'demo-0',
    timestamp: new Date().toISOString(),
    level: 'WARN',
    message: 'Latenza più alta',
  }
  const bytes = new TextEncoder().encode(
    ': heartbeat\r\n\r\ndata: ' + JSON.stringify(data) + '\r\n\r\ndata: {}\n\n',
  )
  const stream = new ReadableStream({
    start(controller) {
      for (const b of bytes) controller.enqueue(Uint8Array.of(b))
      controller.close()
    },
  })
  const events = []
  await readLogs(stream, rows, (batch) => events.push(...batch))
  assert.equal(events.length, 1)
  const filters = {
    host: '1',
    container: '1:demo-0',
    service: 'Grafana',
    level: 'warn',
    query: 'PIÙ',
  }
  assert.ok(matchesLog(events[0], filters))
  for (const key of Object.keys(filters))
    assert.equal(matchesLog(events[0], { ...filters, [key]: 'wrong' }), false)
})
test('Demo persists the new image version and leaves other hosts untouched', async () => {
  globalThis.__DEMO__ = true
  const { list, containerAction } = await import('./api.js')
  const store = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v) },
  })
  const [host] = await list('docker')
  await containerAction(host, host.containers[0], 'update')
  const [first, second] = await list('docker')
  assert.equal(first.containers[0].image, 'grafana:11.5.2')
  assert.equal(first.containers[0].image_update.available, false)
  assert.equal(second.containers[1].image_update.available, true)
})
