import test from 'node:test'
import assert from 'node:assert/strict'
import { pveNodes } from './pveMetrics.ts'
import { cardOptions, cardRows } from './dashboardFilters.ts'

test('PVE filters scope identical nodes to one origin and keep allocations separate', () => {
  const sources = ['dc1', 'office'].map((id) => ({
    id,
    name: id,
    stale: id === 'dc1',
    resources: [
      { type: 'lxc', node: 'alpha', vmid: 100, maxmem: 40 },
      { type: 'node', node: 'alpha', cpu: 0, mem: 10 },
      { type: 'qemu', node: 'alpha', vmid: 101, template: 1 },
      { type: 'storage', node: 'alpha', disk: 25 },
    ],
  }))
  const pve = pveNodes(sources)
  const filters = { pveGuests: ['dc1:alpha'] }
  assert.equal(cardOptions('pveNodes', { pve }).items.length, 2)
  assert.deepEqual(cardRows('pveGuests', { pve }, filters), [pve[0]])
  assert.equal(pve[0].guests.length, 1)
  assert.equal(pve[0].guests[0].maxmem, 40)
  assert.equal(pve[0].host.mem, 10)
  assert.equal(pve[0].host.cpu, 0)
  assert.equal(pve[0].stale, true)
  assert.equal(pve[1].storage[0].disk, 25)
  assert.deepEqual(cardRows('pveStorage', { pve }, filters), pve)
  sources[0].resources[0].node = 'beta'
  assert.equal(
    cardRows('pveGuests', { pve: pveNodes(sources) }, filters)[0].guests.length,
    0,
  )
})
