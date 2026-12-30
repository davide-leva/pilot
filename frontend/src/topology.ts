import { tr } from './i18n.ts'
import { projectPVE } from './pveTopology.ts'
import ipaddr from 'ipaddr.js'
import { parseSubnet } from './subnets.ts'

export const deviceTypes = {
  switch: 'Switch',
  router: 'Router',
  firewall: 'Firewall',
  ap: 'Access point',
  nas: 'NAS',
  server: 'Server',
  pve: 'Proxmox VE (PVE)',
  vm: tr('Virtual machine (VM)'),
  lxc: 'Container LXC',
  pc: 'Computer',
  printer: tr('Printer'),
  camera: tr('Camera'),
  internet: 'Internet',
  other: tr('Other device'),
}

export function deviceFields(fields) {
  const name = fields.get('name').trim(),
    address = fields.get('address').trim(),
    cidr = fields.get('cidr') || ''
  if (!name) throw Error(tr('Indicates the name of the device.'))
  if (
    (address &&
      !ipaddr.IPv4.isValidFourPartDecimal(address) &&
      !ipaddr.IPv6.isValid(address)) ||
    address.includes('%')
  )
    throw Error(tr('Indicates a valid IPv4 or IPv6 address.'))
  const ip = address && ipaddr.parse(address)
  if (ip && cidr && !parseSubnet(cidr)?.contains(ip))
    throw Error(tr('The address does not belong to the selected network.'))
  return {
    name,
    address: ip ? ip.toString() : '',
    cidr,
    kind: fields.get('kind'),
    notes: fields.get('notes').trim(),
  }
}

export function inView(device, view) {
  if (!view) return true
  if (device.cidr) return device.cidr === view.cidr
  return !!device.address && view.contains(ipaddr.parse(device.address))
}

export function removeDevice(map, id) {
  const positions = { ...map.positions }
  delete positions[id]
  if (map.pve_bindings) {
    map = { ...map, pve_bindings: { ...map.pve_bindings } }
    delete map.pve_bindings[id]
  }
  if (map.guest_ids) {
    map = { ...map, guest_ids: { ...map.guest_ids } }
    delete map.guest_ids[id]
  }
  return {
    ...map,
    positions,
    devices: map.devices.filter((d) => d.id !== id),
    links: map.links.filter((l) => l.source !== id && l.target !== id),
  }
}

export function linked(edges, a, b) {
  return edges.some(
    (e) =>
      (e.source === a && e.target === b) || (e.source === b && e.target === a),
  )
}

// The inventory stays read-only. Rebuild neighbors after filtering so a link
// never exposes a node from a different view.
export function overlay(
  graph,
  map,
  view?: Partial<ReturnType<typeof import('./subnets').parseSubnet>>,
  hosts = graph.nodes,
) {
  if (!map) return graph
  const devices = map.devices.filter((d) => inView(d, view))
  const base = [
    ...graph.nodes,
    ...devices.map((d) => ({
      id: d.id,
      label: d.name,
      width: 186,
      data: { ...d, manual: true, envs: [], services: [] },
    })),
  ]
  const { nodes, edges: hosting, resolve } = projectPVE(base, hosts, map, view)
  const items = new Map()
  const occupied = []
  const free = (p) =>
    occupied.every(
      (q) => Math.abs(p.x - q.x) >= 204 || Math.abs(p.y - q.y) >= 96,
    )
  let slot = 0
  const placed = nodes.map((n) => {
    const data = {
      ...n.data,
      guestId: map.guest_ids?.[n.id],
      neighbors: new Set(),
      manualLinks: new Map(),
      networkLinks: new Map(),
    }
    const kind = map.host_kinds?.[n.id]
    if (!data.manual && !data.gateway && Object.hasOwn(deviceTypes, kind)) {
      data.kind = kind
      data.customKind = true
    }
    if (data.pve) {
      data.originalKind = data.kind
      data.originalGuestId = data.guestId
      data.kind = data.pve.kind
      data.guestId = data.pve.vmid
    }
    items.set(n.id, data)
    const position = map.positions[n.id] || map.positions[data.pve?.id]
    if (position) occupied.push(position)
    return { ...n, data, position }
  })
  for (const [i, n] of placed.entries()) {
    if (n.position) continue
    const automatic = nodes[i].position
    if (automatic && free(automatic)) {
      n.position = automatic
      occupied.push(automatic)
      continue
    }
    do {
      n.position = { x: (slot % 3) * 260, y: Math.floor(slot / 3) * 140 }
      slot++
    } while (!free(n.position))
    occupied.push(n.position)
  }
  const x = new Map(placed.map((n) => [n.id, n.position.x]))
  const edges = []
  const pairs = new Set()
  for (const edge of [
    ...map.links.map((l) => ({
      ...l,
      source: resolve(l.source),
      target: resolve(l.target),
      original: l,
      manual: true,
      id: 'manual:' + l.source + ':' + l.target,
    })),
    ...hosting,
    ...graph.edges,
  ]) {
    const a = items.get(edge.source),
      b = items.get(edge.target)
    if (!a || !b || a === b) continue
    const key = [a.id, b.id].sort().join(':')
    if (pairs.has(key)) continue
    pairs.add(key)
    a.neighbors.add(b)
    b.neighbors.add(a)
    if (edge.network) {
      a.networkLinks.set(b.id, edge.network)
      b.networkLinks.set(a.id, edge.network)
    }
    if (edge.manual) {
      a.manualLinks.set(b.id, edge.original)
      b.manualLinks.set(a.id, edge.original)
    }
    const reverse = x.get(a.id) > x.get(b.id)
    edges.push(reverse ? { ...edge, source: b.id, target: a.id } : edge)
  }
  return { nodes: placed, edges }
}
