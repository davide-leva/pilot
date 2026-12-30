import { isFritz, routerName } from './router.ts'
import { address } from './dockerData.ts'

function identity(value) {
  const raw = value?.trim().toLowerCase()
  if (!raw) return ''
  try {
    return new URL(
      raw.includes('://') ? raw : 'http://' + raw,
    ).hostname.replace(/^\[|\]$/g, '')
  } catch {
    return raw
  }
}

export function topology(nodes, hosts = [], services = []) {
  const items = nodes.map((n) => ({
    ...n,
    id: String(n.id),
    envs: [],
    neighbors: new Set(),
  }))
  const byId = new Map<string, (typeof items)[number]>(
    items.map((item) => [item.id, item]),
  )
  for (const host of hosts) {
    const ip = address(host)
    let item = byId.get(String(host.hostNodeId))
    if (!item && ip)
      item = items.find(
        (n) =>
          ['host', 'vm', 'docker'].includes(n.kind) &&
          identity(n.address) === identity(ip),
      )
    if (!item) {
      item = {
        id: 'docker-' + host.id,
        name: host.name,
        kind: 'host',
        address: ip,
        envs: [],
        neighbors: new Set(),
      }
      items.push(item)
    }
    item.envs.push(host)
  }
  const edges = []
  for (const item of items) {
    item.services = services.filter(
      (s) =>
        item.service_ids?.includes(s.id) ||
        item.envs.some((env) => env.id === s.docker_env_id),
    )
    for (const id of item.linked_ids || []) {
      const other = byId.get(String(id))
      if (!other || other === item || item.neighbors.has(other)) continue
      item.neighbors.add(other)
      other.neighbors.add(item)
      const [source, target] = item.x > other.x ? [other, item] : [item, other]
      edges.push({
        id: source.id + '-' + target.id,
        source: source.id,
        target: target.id,
      })
    }
  }
  // Keep saved coordinates. Place overlapping and unpositioned nodes in free slots.
  const occupied = []
  let slot = 0
  const free = ({ x, y }) =>
    Number.isFinite(x) &&
    Number.isFinite(y) &&
    occupied.every((p) => Math.abs(p.x - x) >= 202 || Math.abs(p.y - y) >= 94)
  const positioned = items.map(({ x, y }) => {
    if (!free({ x, y })) return null
    occupied.push({ x, y })
    return { x, y }
  })
  const graphNodes = items.map((item, i) => {
    let position = positioned[i]
    if (!position) {
      do {
        position = { x: (slot % 3) * 260, y: Math.floor(slot / 3) * 140 }
        slot++
      } while (!free(position))
      occupied.push(position)
    }
    return { id: item.id, label: item.name, width: 186, position, data: item }
  })
  return { nodes: graphNodes, edges }
}

// Add the gateway to the map only. It has no agent, Docker environment or
// interface samples and must not become an editable inventory host.
export function withRouter(
  graph,
  status,
  views,
  active?: { members?: Map<string, string[]>; manual?: { gateway?: string } },
) {
  const { router, snapshot, error } = status || {}
  if (!router || graph.nodes.some((n) => n.data.kind === 'router')) return graph
  const { ipv4, network, mobile } = snapshot?.data || {}
  const address = [ipv4?.lan, network?.lan, identity(router.url)].find(
    (ip) => ip && ip !== '0.0.0.0',
  )
  const stale =
    !!error ||
    !Number.isFinite(Date.parse(snapshot?.checked_at)) ||
    Date.now() - Date.parse(snapshot.checked_at) > 240000
  const clients = new Set(
    (network?.devices || []).map((d) => d.ip).filter(Boolean),
  )
  const local = views.filter(
    (v) =>
      !v.tunnel &&
      v.port?.link_up !== false &&
      (!v.port || ['physical', 'bond', 'vlan'].includes(v.port.category)),
  )
  const matches = new Set()
  for (const view of local) {
    if (active && active !== view) continue
    for (const [id, ips] of view.members) {
      if (ips.some((ip) => clients.has(ip))) matches.add(id)
    }
  }
  if (
    active &&
    (!local.includes(active) ||
      (!matches.size && active.manual?.gateway !== address))
  )
    return graph
  const gateway = {
    id: 'pilot-router',
    kind: 'router',
    name: isFritz(router) ? routerName(router) : 'Archer NX200',
    address,
    envs: [],
    services: [],
    neighbors: new Set(),
    gateway: {
      model: router.model,
      stale,
      checked: snapshot?.checked_at,
      mobile,
      count: network?.devices?.length,
    },
  }
  // LAN membership determines visibility, not physical connectivity.
  const left = Math.min(0, ...graph.nodes.map((n) => n.position.x))
  const node = {
    id: gateway.id,
    label: gateway.name,
    width: 186,
    position: { x: left - 260, y: 0 },
    data: gateway,
  }
  return { nodes: [node, ...graph.nodes], edges: graph.edges }
}
