import test from 'node:test'
import assert from 'node:assert/strict'
import { occupiedPorts, portRows } from './ports.ts'

const binding = {
  type: 'tcp',
  ip: '::',
  public_port: 9,
  private_port: 80,
  published: true,
}
const inventory = [
  {
    env: { id: 5 },
    rows: [
      {
        id: 'abcdef',
        names: ['/web'],
        ports: [
          binding,
          { ...binding, ip: '0.0.0.0' },
          { ...binding, public_port: 10, published: false },
        ],
      },
    ],
  },
]
const services = [
  {
    id: 2,
    name: 'Studio',
    docker_env_id: 5,
    docker_container_id: 'abc',
    upstream: 'http://host:9',
  },
]
const network = {
  listeners: [9, 4, 9, 65535]
    .map((port) => ({ protocol: 'tcp', ip: '::', port }))
    .concat({ protocol: 'udp', port: 1, ip: '::' }),
}
const ports = occupiedPorts('tcp', network, inventory, services)
test('ordina, raggruppa da quattro e rispetta i limiti', () => {
  assert.deepEqual(
    portRows(ports, true, 'all', '').map((r) => [r.first, r.last]),
    [
      [1, 1],
      [2, 2],
      [3, 3],
      [4, 4],
      [5, 8],
      [9, 9],
      [10, 65534],
      [65535, 65535],
    ],
  )
  assert.deepEqual(portRows(new Map(), true, 'free', ''), [
    { first: 1, last: 65535 },
  ])
  assert.deepEqual(
    portRows(ports, true, 'free', '7-10'),
    [7, 8, 10].map((first) => ({ first, last: first })),
  )
})
test('unisce socket e pubblicazioni, separa i protocolli e cerca il servizio', () => {
  assert.equal(ports.size, 3)
  assert.equal(ports.get(9).bindings.length, 1)
  assert.equal(portRows(ports, true, 'all', 'studio')[0].first, 9)
  assert.equal(portRows(ports, true, 'all', 'web')[0].first, 9)
  assert.deepEqual(
    [...occupiedPorts('udp', network, inventory, services).keys()],
    [1],
  )
})
test('con dati incompleti non deduce porte libere', () => {
  assert.equal(portRows(ports, false, 'all', '').length, 3)
  assert.deepEqual(portRows(ports, false, 'free', '80'), [])
})
