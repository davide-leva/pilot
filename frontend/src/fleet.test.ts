import test from 'node:test'
import assert from 'node:assert/strict'
import { imageCheck, inventory, matchesLog, readLogs } from './fleet.ts'
import { hosts as inventoryHosts, services } from './inventory.fixture.ts'

test('Updates exclude stale data, offline hosts and stopped containers', () => {
  const hosts = inventoryHosts()
  const rows = () => inventory(hosts, services)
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
  const rows = inventory(inventoryHosts(), services)
  const data = {
    host_id: 1,
    container_id: 'app-0',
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
    container: '1:app-0',
    service: 'Grafana',
    level: 'warn',
    query: 'PIÙ',
  }
  assert.ok(matchesLog(events[0], filters))
  for (const key of Object.keys(filters))
    assert.equal(matchesLog(events[0], { ...filters, [key]: 'wrong' }), false)
})
test('Logs distinguish host ID from Docker environment and filter Compose services', async () => {
  const { logSources, mergeLogs } = await import('./fleet.ts')
  const rows = logSources(
    [{ host_id: 7, hostname: 'alpha' }],
    [
      {
        id: 19,
        hostNodeId: 7,
        containers: [
          {
            id: 'abc',
            names: ['/web'],
            labels: {
              'com.docker.compose.project': 'studio',
              'com.docker.compose.service': 'web',
            },
          },
        ],
      },
    ],
    [
      {
        name: 'Studio',
        domain: 'studio.example',
        docker_env_id: 19,
        docker_container_id: 'abc',
      },
      {
        name: 'Altro',
        domain: 'other.example',
        docker_env_id: 7,
        docker_container_id: 'abc',
      },
    ],
  )
  assert.deepEqual(rows[1].services, [
    'studio / web',
    'Pilot · Studio · studio.example',
  ])
  assert.deepEqual(
    rows.map((r) => r.key),
    ['7:host', '7:abc'],
  )
  assert.equal(rows[1].env, 19)
  const line = { ...rows[1], time: 23, message: 'start', id: 'first' }
  assert.ok(
    matchesLog(line, { host: '7', service: 'studio / web', query: 'start' }),
  )
  assert.equal(mergeLogs([line], [line]).length, 1)
  assert.equal(mergeLogs([line], [{ ...line, key: rows[0].key }]).length, 2)
  assert.equal(
    mergeLogs(
      [],
      Array.from({ length: 600 }, (_, id) => ({ ...line, id: String(id) })),
    ).length,
    500,
  )
})
test('SSE session expiry is handled separately from records', async () => {
  const events = []
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(new TextEncoder().encode('data: {"expired":true}\n\n'))
      controller.close()
    },
  })
  await readLogs(
    stream,
    [],
    () => assert.fail(),
    (e) => events.push(e),
  )
  assert.deepEqual(events, [{ expired: true }])
})

test('An accepted update waits for a verified replacement', async () => {
  const { followUpdate } = await import('./fleet.ts')
  const statuses = []
  const jobs: {
    state: string
    dispatched_at?: string
    verified_at?: string
    message?: string
  }[] = [
    { state: 'running', dispatched_at: 'now' },
    { state: 'completed', verified_at: 'now' },
  ]
  const run = () =>
    followUpdate(
      { id: 'job' },
      async () => ({ state: 'queued' }),
      async () => [{ id: 'job', ...jobs.shift() }],
      (status) => statuses.push(status),
      async () => {},
    )
  await run()
  assert.deepEqual(statuses, ['Queued', 'Update in progress'])
  assert.equal(jobs.length, 0)
  jobs.push({ state: 'completed' })
  await assert.rejects(run(), /not verified/)
  jobs.push({ state: 'failed', message: 'VPN non verificata' })
  await assert.rejects(run(), /VPN non verificata/)
})

test('Cached image checks stay visible without authorizing updates', () => {
  const prior = {
    checked_at: '2026-01-01T10:00:00Z',
    latest_version: 'digest',
    available: true,
  }
  const container = {
    id: 'id',
    state: 'running',
    image_update: { problem: 'Registro non verificabile' } as Partial<
      typeof prior
    > & { problem?: string },
    last_image_update: prior,
  }
  const host = {
    id: 1,
    containers: [container],
    stats: { reachable: true },
    can_scan: true,
  }
  assert.deepEqual(imageCheck(container), {
    ...prior,
    problem: 'Registro non verificabile',
    stale: true,
  })
  assert.equal(inventory([host], [])[0].eligible, false)
  container.image_update = { ...prior, checked_at: new Date().toISOString() }
  assert.equal(inventory([host], [])[0].eligible, true)
  assert.equal(imageCheck(container, Date.now() + 901000).stale, true)
  Object.assign(host, { readFailed: true })
  assert.equal(inventory([host], [])[0].eligible, false)
})
