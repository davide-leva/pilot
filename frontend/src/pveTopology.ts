import { locale } from './i18n.ts'
// Match against the complete inventory, even when a subnet hides some hosts.
// A match must be unique in both directions. Explicit choices take precedence.
const normalized = (name) => name?.trim().toLowerCase() || ''
const types = new Set(['pve', 'vm', 'lxc'])

export function matchPVE(hosts, map) {
  const resources = (map.pve || []).filter((r) => r.kind !== 'pvenet')
  const byID = new Map(resources.map((r) => [r.id, r]))
  const claimed = new Set(Object.values(map.pve_bindings || {}))
  const candidates = new Map()
  const matches = new Map()
  const counts = new Map()
  for (const host of hosts) {
    if (
      host.gateway ||
      host.id === 'pilot-router' ||
      host.id.startsWith('docker-')
    )
      continue
    const pinned = map.pve_bindings?.[host.id]
    if (pinned) {
      if (byID.has(pinned)) matches.set(host.id, byID.get(pinned))
      continue
    }
    const kind = map.host_kinds?.[host.id] || host.kind
    if (!types.has(kind) && (kind !== 'host' || host.manual)) continue
    const vmid = map.guest_ids?.[host.id]
    const name = normalized(host.name)
    const choices = resources.filter((r) => {
      if (claimed.has(r.id) || (kind !== 'host' && kind !== r.kind))
        return false
      return vmid ? r.vmid === vmid : name && normalized(r.name) === name
    })
    if (!choices.length) continue
    candidates.set(host.id, choices)
    for (const r of choices) counts.set(r.id, (counts.get(r.id) || 0) + 1)
  }
  for (const [id, choices] of candidates) {
    if (choices.length === 1 && counts.get(choices[0].id) === 1) {
      matches.set(id, choices[0])
      candidates.delete(id)
    }
  }
  return { matches, candidates }
}

export function projectPVE(nodes, hosts, map, view) {
  const { matches, candidates } = matchPVE(
    [
      ...hosts.map((n) => n.data),
      ...map.devices.map((d) => ({ ...d, manual: true })),
    ],
    map,
  )
  const aliases = new Map([...matches].map(([id, r]) => [r.id, id]))
  const resolve = (id) => aliases.get(id) || id
  const projected = nodes.map((n) => {
    const pve = matches.get(n.id)
    return { ...n, data: { ...n.data, pve, candidates: candidates.get(n.id) } }
  })
  const edges = []
  for (const r of map.pve || []) {
    if (!view && !aliases.has(r.id)) {
      const name = r.name || r.kind.toUpperCase() + ' ' + r.vmid
      projected.push({
        id: r.id,
        label: name + ' · ' + r.origin,
        width: 186,
        data: {
          id: r.id,
          name,
          kind: r.kind,
          pve: r,
          virtual: true,
          envs: [],
          services: [],
        },
      })
    }
    for (const [target, label] of Object.entries(r.links || {}))
      edges.push({
        id: 'network:' + r.id + ':' + target,
        source: r.id,
        target: resolve(target),
        network: label,
      })
    if (r.parent)
      edges.push({
        id: 'hosting:' + r.id,
        source: resolve(r.parent),
        target: resolve(r.id),
        hosting: true,
      })
  }
  return { nodes: projected, edges, resolve }
}

// Bridges and tagged segments are separate broadcast domains. A physical
// port is only a network of its own when it carries an address.
const domains = new Set([
  'bridge',
  'ovsbridge',
  'bridge-ref',
  'vnet',
  'segment',
  'vlan',
])
const domain = (nic) => domains.has(nic?.kind?.toLowerCase())
export function pveNetworks(resources = []) {
  return resources
    .filter((r) => r.interface && (domain(r.interface) || r.interface.address))
    .sort((a, b) =>
      [a.origin, a.node, a.name]
        .join('/')
        .localeCompare([b.origin, b.node, b.name].join('/'), locale, {
          numeric: true,
        }),
    )
}

// Stop at guests, shared uplinks and the parent of a VLAN.
export function focusNetwork(graph, id, positions = {}) {
  const root = graph.nodes.find((n) => n.id === id && n.data.pve?.interface)
  if (!root) return { nodes: [], edges: [] }
  const keep = new Set([id])
  const uplinks = new Set()
  const pending = [root.data]
  while (pending.length) {
    const current = pending.pop()
    for (const n of current.neighbors) {
      if (keep.has(n.id)) continue
      if (current.manualLinks.has(n.id) && n.manual && !n.pve) {
        keep.add(n.id)
        continue
      }
      if (!current.networkLinks.has(n.id)) continue
      const nic = n.pve?.interface
      if (domain(nic)) {
        // A child references its uplink. Do not follow reverse links
        // into sibling bridges or through a parent to untagged guests.
        if (current.id === id && Object.hasOwn(current.pve.links || {}, n.id)) {
          keep.add(n.id)
          uplinks.add(n.id)
        }
        continue
      }
      keep.add(n.id)
      if (nic) pending.push(n)
    }
  }
  const visible = graph.nodes.filter((n) => keep.has(n.id))
  const columns = new Map()
  for (const n of visible) {
    const level = n.id === id ? 1 : n.data.pve?.vmid ? 3 : n.data.manual ? 2 : 0
    if (!columns.has(level)) columns.set(level, [])
    columns.get(level).push(n)
  }
  const items = new Map()
  const nodes = [...columns.keys()].sort().flatMap((key, x) => {
    const group = columns.get(key)
    return group.map((n, i) => {
      const data = { ...n.data, neighbors: new Set() }
      items.set(n.id, data)
      return {
        ...n,
        data,
        position: positions[n.id] ||
          positions[n.data.pve?.id] || {
            x: x * 285,
            y: Math.round((i - (group.length - 1) / 2) * 125),
          },
      }
    })
  })
  const edges = graph.edges.filter(
    (e) =>
      (e.network || e.manual) &&
      keep.has(e.source) &&
      keep.has(e.target) &&
      (e.source === id ||
        e.target === id ||
        (!uplinks.has(e.source) && !uplinks.has(e.target))),
  )
  const xByID = new Map(nodes.map((n) => [n.id, n.position.x]))
  for (const e of edges) {
    const a = items.get(e.source),
      b = items.get(e.target)
    a.neighbors.add(b)
    b.neighbors.add(a)
  }
  return {
    nodes,
    edges: edges.map((e) =>
      xByID.get(e.source) > xByID.get(e.target)
        ? { ...e, source: e.target, target: e.source }
        : e,
    ),
  }
}
